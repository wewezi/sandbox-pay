import { spawn } from 'node:child_process';
import { existsSync } from 'node:fs';
import { mkdir, readdir, rm } from 'node:fs/promises';
import { homedir } from 'node:os';
import { isAbsolute, join, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const projectRoot = fileURLToPath(new URL('../../', import.meta.url));
export const artifactRoot = resolve(projectRoot, 'output/frontend-tests');

async function chromeExecutable() {
  if (process.env.FRONTEND_TEST_CHROME) {
    if (!existsSync(process.env.FRONTEND_TEST_CHROME)) throw new Error('FRONTEND_TEST_CHROME does not exist');
    return process.env.FRONTEND_TEST_CHROME;
  }
  const candidates = [];
  if (process.platform === 'win32') {
    candidates.push(
      join(process.env.PROGRAMFILES || 'C:/Program Files', 'Google/Chrome/Application/chrome.exe'),
      join(process.env['PROGRAMFILES(X86)'] || 'C:/Program Files (x86)', 'Microsoft/Edge/Application/msedge.exe'),
    );
    const cache = join(process.env.LOCALAPPDATA || join(homedir(), 'AppData/Local'), 'ms-playwright');
    for (const directory of (await readdir(cache).catch(() => [])).sort().reverse()) {
      if (directory.startsWith('chromium_headless_shell-')) {
        candidates.push(join(cache, directory, 'chrome-headless-shell-win64/chrome-headless-shell.exe'));
      }
    }
  } else if (process.platform === 'darwin') {
    candidates.push('/Applications/Google Chrome.app/Contents/MacOS/Google Chrome');
  } else {
    candidates.push('/usr/bin/google-chrome', '/opt/google/chrome/chrome', '/usr/bin/chromium', '/usr/bin/chromium-browser');
  }
  const executable = candidates.find(existsSync);
  if (!executable) throw new Error('Install Chrome/Chromium or set FRONTEND_TEST_CHROME to its executable');
  return executable;
}

/** Chrome's pipe transport uses null-terminated CDP packets, without a port. */
export class Chromium {
  #process;
  #profile;
  #nextId = 0;
  #pending = new Map();
  #listeners = new Set();
  #buffer = '';
  #stderr = '';

  static async launch() {
    const executable = await chromeExecutable();
    await mkdir(artifactRoot, { recursive: true });
    const profile = resolve(artifactRoot, `profile-${process.pid}-${Date.now()}`);
    await mkdir(profile);
    const child = spawn(executable, [
      '--headless=new', '--disable-gpu', '--in-process-gpu', '--remote-debugging-pipe', `--user-data-dir=${profile}`,
      // Windows process isolation can prevent Chrome's nested sandbox from
      // starting. This instance loads only intercepted local test fixtures.
      ...(process.platform === 'win32' ? ['--no-sandbox'] : []),
      '--no-first-run', '--no-default-browser-check', '--disable-background-networking',
      '--disable-breakpad', '--disable-crash-reporter', '--disable-sync', '--disable-dev-shm-usage',
      '--password-store=basic', '--use-mock-keychain', '--mute-audio', 'about:blank',
    ], { stdio: ['ignore', 'ignore', 'pipe', 'pipe', 'pipe'], windowsHide: true });
    const browser = new Chromium(child, profile);
    try { await browser.send('Browser.getVersion'); }
    catch (error) { await browser.close(); throw error; }
    return browser;
  }

  constructor(child, profile) {
    this.#process = child;
    this.#profile = profile;
    child.stderr.on('data', chunk => { this.#stderr = (this.#stderr + chunk).slice(-2000); });
    child.stdio[4].setEncoding('utf8');
    child.stdio[4].on('data', chunk => {
      this.#buffer += chunk;
      let boundary;
      while ((boundary = this.#buffer.indexOf('\0')) !== -1) {
        const packet = this.#buffer.slice(0, boundary);
        this.#buffer = this.#buffer.slice(boundary + 1);
        if (packet) this.#receive(JSON.parse(packet));
      }
    });
    child.on('error', error => this.#rejectPending(error));
    child.on('exit', (code, signal) => this.#rejectPending(new Error(`Chrome exited (${code ?? signal}): ${this.#stderr}`)));
  }

  #rejectPending(error) {
    for (const pending of this.#pending.values()) { clearTimeout(pending.timer); pending.reject(error); }
    this.#pending.clear();
  }

  #receive(packet) {
    if (packet.id) {
      const pending = this.#pending.get(packet.id);
      if (!pending) return;
      clearTimeout(pending.timer);
      this.#pending.delete(packet.id);
      if (packet.error) pending.reject(new Error(packet.error.message));
      else pending.resolve(packet.result);
    } else {
      for (const listener of this.#listeners) listener(packet);
    }
  }

  send(method, params = {}, sessionId) {
    const id = ++this.#nextId;
    return new Promise((resolvePromise, reject) => {
      const timer = setTimeout(() => { this.#pending.delete(id); reject(new Error(`CDP timeout: ${method} ${this.#stderr}`)); }, 15_000);
      this.#pending.set(id, { resolve: resolvePromise, reject, timer });
      this.#process.stdio[3].write(JSON.stringify({ id, method, params, ...(sessionId ? { sessionId } : {}) }) + '\0', error => {
        if (error) { clearTimeout(timer); this.#pending.delete(id); reject(error); }
      });
    });
  }

  onEvent(listener) { this.#listeners.add(listener); return () => this.#listeners.delete(listener); }

  async close() {
    const running = () => this.#process.exitCode === null && this.#process.signalCode === null;
    if (running()) {
      const exited = new Promise(resolvePromise => this.#process.once('exit', resolvePromise));
      await this.send('Browser.close').catch(() => {});
      let graceTimer;
      await Promise.race([exited, new Promise(resolvePromise => { graceTimer = setTimeout(resolvePromise, 2000); })]);
      clearTimeout(graceTimer);
      if (running()) {
        if (!this.#process.kill() && running()) throw new Error('Chrome could not be stopped; preserving its profile');
        await exited;
      }
    }
    // The only recursively removed directory is this runner's validated profile.
    const offset = relative(artifactRoot, this.#profile);
    if (!offset || offset.startsWith('..') || isAbsolute(offset)) throw new Error('Refusing to remove a profile outside test artifacts');
    await rm(this.#profile, { recursive: true, force: true, maxRetries: 3, retryDelay: 100 });
  }
}

export async function waitFor(read, predicate, description, timeout = 5000) {
  const deadline = Date.now() + timeout;
  let value;
  do {
    value = await read();
    if (predicate(value)) return value;
    await new Promise(resolvePromise => setTimeout(resolvePromise, 25));
  } while (Date.now() < deadline);
  throw new Error(`Timed out waiting for ${description}; last value: ${JSON.stringify(value)}`);
}

// This runs in the browser and searches the actual Lit shadow roots.
export function findElement({ selector = 'button', text, root }) {
  function collect(scope) {
    const elements = [];
    for (const element of scope.querySelectorAll('*')) {
      elements.push(element);
      if (element.shadowRoot) elements.push(...collect(element.shadowRoot));
    }
    return elements;
  }
  const all = collect(document);
  const scope = root ? all.find(element => element.matches(root)) : document;
  if (!scope) return null;
  return collect(scope.shadowRoot || scope).find(element => element.matches(selector)
    && (text === undefined || element.textContent.trim() === text)) || null;
}

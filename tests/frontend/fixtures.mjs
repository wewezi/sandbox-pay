import assert from 'node:assert/strict';
import { after, before, test as nodeTest } from 'node:test';
import { readFile, writeFile } from 'node:fs/promises';
import { extname, isAbsolute, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { Chromium, artifactRoot, findElement, waitFor } from './chromium.mjs';

const origin = 'http://localhost:4175';
const dist = fileURLToPath(new URL('../../web/dist/', import.meta.url));
const contentTypes = {
  '.html': 'text/html; charset=utf-8', '.js': 'text/javascript; charset=utf-8',
  '.css': 'text/css; charset=utf-8', '.svg': 'image/svg+xml', '.json': 'application/json',
  '.png': 'image/png', '.woff2': 'font/woff2',
};
let browser;
before(async () => { await readFile(resolve(dist, 'index.html')); browser = await Chromium.launch(); });
after(async () => { await browser?.close(); });

function defaultReply(request) {
  if (request.path === '/auth/session') return { data: { userId: 1, username: 'root', role: 'SuperAdmin' } };
  if (request.path === '/auth/sessions') return { data: [] };
  if (request.path === '/admin/groups') return { data: [1, 2].map(id => ({
    id, name: `项目 ${id}`, isActive: true, createdAt: '2026-11-01T00:00:00.000Z', webhookConfigured: false, keys: [],
  })) };
  if (request.path === '/admin/team/users' && request.method === 'GET') return { data: [] };
  if (request.path === '/admin/team/users' && request.method === 'POST') {
    return { data: { id: 2, ...request.body, isActive: true, groupIds: [], createdAt: '2026-11-27T00:00:00.000Z' } };
  }
  if (request.path === '/auth/password') return { data: null };
  if (request.path === '/admin/stats') return { data: stats(0) };
  if (request.path === '/admin/transactions') return { data: orderPage([]) };
  return { status: 500, error: { message: `Unexpected fixture API request: ${request.method} ${request.path}` } };
}

export function stats(amount) { return { amount, successCount: amount ? 1 : 0, totalCount: amount ? 1 : 0, successRate: amount ? 1 : null }; }
export function order(overrides = {}) {
  return {
    id: 'fixture-order', orderNo: 'fixture-order', channel: 'NATIVE', amount: 10,
    refundedAmount: 0, fee: 0, settleAmount: 10, payMethod: 'native', productName: '测试商品',
    status: 'SUCCESS', rawStatus: 1, groupId: 1, groupName: '项目 1',
    createdAt: '2026-11-27T00:00:00.000Z', payAt: '2026-11-27T00:01:00.000Z', ...overrides,
  };
}
export function orderPage(items, page = 1, total = items.length) { return { items, page, pageSize: 20, total }; }
export function gate() {
  let open;
  const promise = new Promise(resolvePromise => { open = resolvePromise; });
  return { promise, open };
}

class App {
  requests = [];
  #handlers = new Map();
  #errors = [];
  #session;
  #context;
  #unsubscribe;
  #closed = false;

  static async create() {
    const app = new App();
    const { browserContextId } = await browser.send('Target.createBrowserContext');
    app.#context = browserContextId;
    const { targetId } = await browser.send('Target.createTarget', { url: 'about:blank', browserContextId });
    const { sessionId } = await browser.send('Target.attachToTarget', { targetId, flatten: true });
    app.#session = sessionId;
    app.#unsubscribe = browser.onEvent(packet => {
      if (packet.sessionId !== sessionId || app.#closed) return;
      if (packet.method === 'Runtime.exceptionThrown') app.#errors.push(packet.params.exceptionDetails.exception?.description || packet.params.exceptionDetails.text);
      if (packet.method === 'Fetch.requestPaused') void app.#respond(packet.params).catch(error => {
        if (!app.#closed) app.#errors.push(error.message);
      });
    });
    await app.send('Page.enable');
    await app.send('Runtime.enable');
    await app.send('Emulation.setDeviceMetricsOverride', { width: 1280, height: 900, deviceScaleFactor: 1, mobile: false });
    await app.send('Fetch.enable', { patterns: [{ urlPattern: '*', requestStage: 'Request' }] });
    return app;
  }

  send(method, params = {}) { return browser.send(method, params, this.#session); }
  handle(path, handler) { this.#handlers.set(path, handler); }
  async authenticate() { await this.send('Page.addScriptToEvaluateOnNewDocument', { source: "localStorage.setItem('token', 'fixture-token');" }); }
  async goto(path) { await this.send('Page.navigate', { url: origin + path }); }
  async reload() { await this.send('Page.reload', { ignoreCache: true }); }
  async url() { return this.evaluate('location.href'); }

  async evaluate(expression) {
    const result = await this.send('Runtime.evaluate', { expression, returnByValue: true, awaitPromise: true });
    if (result.exceptionDetails) throw new Error(result.exceptionDetails.exception?.description || result.exceptionDetails.text);
    return result.result.value;
  }

  dom(locator, expression) {
    return this.evaluate(`(() => { const element = (${findElement.toString()})(${JSON.stringify(locator)}); ${expression} })()`);
  }
  element(selector, root) {
    return this.dom({ selector, root }, `return element ? { exists: true, text: (element.shadowRoot || element).textContent,
      value: element.value, disabled: Boolean(element.disabled) } : { exists: false };`);
  }
  async text(selector, root) { return (await this.element(selector, root)).text || ''; }
  waitText(selector, text, root) { return waitFor(() => this.text(selector, root), value => value.includes(text), `${selector} containing ${text}`); }
  waitValue(selector, value, root) { return waitFor(() => this.element(selector, root), item => item.exists && item.value === value, `${selector} value ${value}`); }
  waitAbsent(selector) { return waitFor(() => this.element(selector), item => !item.exists, `${selector} removal`); }
  waitButton(text, root) {
    return waitFor(() => this.dom({ text, root }, 'return Boolean(element && !element.disabled && element.getClientRects().length);'), Boolean, `button ${text}`);
  }

  async fill(selector, value, root) {
    await waitFor(() => this.element(selector, root), item => item.exists && !item.disabled, `${selector} enabled`);
    await this.dom({ selector, root }, 'element.focus();');
    // Native editing events make browser form validity behave as it does for a user.
    await this.send('Input.dispatchKeyEvent', { type: 'rawKeyDown', key: 'a', code: 'KeyA',
      windowsVirtualKeyCode: 65, modifiers: 2, commands: ['selectAll'] });
    await this.send('Input.dispatchKeyEvent', { type: 'keyUp', key: 'a', code: 'KeyA', windowsVirtualKeyCode: 65, modifiers: 2 });
    if (value) await this.send('Input.insertText', { text: value });
    else {
      await this.send('Input.dispatchKeyEvent', { type: 'rawKeyDown', key: 'Backspace', code: 'Backspace', windowsVirtualKeyCode: 8 });
      await this.send('Input.dispatchKeyEvent', { type: 'keyUp', key: 'Backspace', code: 'Backspace', windowsVirtualKeyCode: 8 });
    }
    await this.waitValue(selector, value, root);
  }

  async click(text, root) {
    await this.waitButton(text, root);
    const point = await this.dom({ text, root }, 'element.scrollIntoView({ block: "center" }); const box = element.getBoundingClientRect(); return { x: box.x + box.width / 2, y: box.y + box.height / 2 };');
    await this.send('Input.dispatchMouseEvent', { type: 'mousePressed', ...point, button: 'left', clickCount: 1 });
    await this.send('Input.dispatchMouseEvent', { type: 'mouseReleased', ...point, button: 'left', clickCount: 1 });
  }

  async clickElement(selector, root) {
    const locator = { selector, root };
    await waitFor(() => this.dom(locator, 'return Boolean(element && !element.disabled && element.getClientRects().length);'), Boolean, `clickable ${selector}`);
    const point = await this.dom(locator, 'element.scrollIntoView({ block: "center" }); const box = element.getBoundingClientRect(); return { x: box.x + box.width / 2, y: box.y + box.height / 2 };');
    await this.send('Input.dispatchMouseEvent', { type: 'mousePressed', ...point, button: 'left', clickCount: 1 });
    await this.send('Input.dispatchMouseEvent', { type: 'mouseReleased', ...point, button: 'left', clickCount: 1 });
  }

  async #respond({ requestId, request }) {
    const url = new URL(request.url);
    const fulfill = (status, contentType, body) => this.send('Fetch.fulfillRequest', {
      requestId, responseCode: status, responseHeaders: [{ name: 'Content-Type', value: contentType }],
      body: Buffer.from(body).toString('base64'),
    });
    if (url.origin !== origin) { await this.send('Fetch.failRequest', { requestId, errorReason: 'BlockedByClient' }); return; }
    if (url.pathname.startsWith('/v1/api/')) {
      const record = { path: url.pathname.slice('/v1/api'.length), url, method: request.method,
        body: request.postData ? JSON.parse(request.postData) : null, completed: false };
      this.requests.push(record);
      try {
        const reply = await (this.#handlers.get(record.path)?.(record) ?? defaultReply(record));
        if (this.#closed) return;
        if (reply.abort) { await this.send('Fetch.failRequest', { requestId, errorReason: 'ConnectionFailed' }); return; }
        const status = reply.status ?? 200;
        const body = reply.error
          ? { code: status, msg: reply.error.message, ...(reply.error.errorCode ? { errorCode: reply.error.errorCode } : {}) }
          : { code: 200, msg: 'success', data: reply.data ?? null };
        await fulfill(status, 'application/json', JSON.stringify(body));
      } catch (error) {
        // Aborted stale fetches may no longer have an interception ID.
        if (!this.#closed && !/Invalid InterceptionId|Invalid interceptionId/i.test(error.message)) throw error;
      } finally { record.completed = true; }
      return;
    }
    const filename = extname(url.pathname) ? url.pathname.slice(1) : 'index.html';
    const path = resolve(dist, decodeURIComponent(filename));
    const offset = relative(dist, path);
    if (offset.startsWith('..') || isAbsolute(offset)) { await fulfill(403, 'text/plain', 'Forbidden'); return; }
    try { await fulfill(200, contentTypes[extname(path)] || 'application/octet-stream', await readFile(path)); }
    catch (error) {
      if (error.code !== 'ENOENT') throw error;
      await fulfill(404, 'text/plain', 'Not found');
    }
  }

  assertNoErrors() { assert.deepEqual(this.#errors, [], 'browser runtime or interception errors'); }
  async screenshot(name) {
    const { data } = await this.send('Page.captureScreenshot');
    await writeFile(resolve(artifactRoot, `${name.replace(/[^a-z0-9]+/gi, '-').slice(0, 100)}.png`), Buffer.from(data, 'base64'));
  }
  async close() {
    this.#closed = true;
    this.#unsubscribe();
    await browser.send('Target.disposeBrowserContext', { browserContextId: this.#context });
  }
}

export function test(name, run) {
  return nodeTest(name, { timeout: 30_000 }, async () => {
    const app = await App.create();
    try { await run({ app }); app.assertNoErrors(); }
    catch (error) { await app.screenshot(name).catch(() => {}); throw error; }
    finally { await app.close(); }
  });
}

export { assert, waitFor };

import { LitElement, css, html, nothing, type PropertyValues } from 'lit';
import { api, fail, isAbort, yuan } from '../app';
import type { AdminTransaction, RefundResult } from '../api-types';
import { sharedStyles, modalStyles } from '../styles/shared';
import { RequestController } from '../controllers/requests';
import { utf8Length, validateForm } from '../services/form';
import { ApiError } from '../services/api';

type RefundAttempt = { requestId: string; amount: number; reason: string };
// Preserve an unresolved attempt if its dialog is closed and reopened in this tab.
const unresolvedAttempts = new Map<string, RefundAttempt>();
const reasonLengthError = '退款原因最多允许 255 字节，请缩短后重试。';

class SpRefundDialog extends LitElement {
  static override properties = {
    order: { attribute: false },
    amount: { state: true },
    reason: { state: true },
    pending: { state: true },
    errorMessage: { state: true },
    retryMode: { state: true },
  };

  static override styles = [sharedStyles, modalStyles, css`
    :host { display: contents; }
    form { display: flex; flex-direction: column; gap: var(--s4); }
    .summary { margin: calc(var(--s2) * -1) 0 0; }
  `];

  declare order: AdminTransaction | null;
  declare private amount: string;
  declare private reason: string;
  declare private pending: boolean;
  declare private errorMessage: string;
  declare private retryMode: 'none' | 'unknown' | 'failed' | 'rejected';
  private requestId = '';
  private attempt: RefundAttempt | null = null;
  private request: AbortSignal | null = null;
  private readonly requests = new RequestController(this);
  private settled = false;

  constructor() {
    super();
    this.order = null;
    this.amount = '';
    this.reason = '';
    this.pending = false;
    this.errorMessage = '';
    this.retryMode = 'none';
  }

  private get max() {
    return this.order ? Number((this.order.amount - this.order.refundedAmount).toFixed(2)) : 0;
  }

  protected override willUpdate(changed: PropertyValues<this>) {
    if (changed.has('order')) {
      this.requests.abort('refund');
      this.request = null;
      this.attempt = this.order ? unresolvedAttempts.get(this.order.orderNo) ?? null : null;
      this.requestId = this.attempt?.requestId ?? crypto.randomUUID();
      this.settled = false;
      this.amount = String(this.attempt?.amount ?? this.max);
      this.reason = this.attempt?.reason ?? '';
      this.pending = false;
      this.errorMessage = '';
      this.retryMode = this.attempt ? 'unknown' : 'none';
    }
  }

  protected override updated(changed: PropertyValues<this>) {
    if (!changed.has('order') || !this.order || !this.isConnected) return;
    const dialog = this.renderRoot.querySelector<HTMLDialogElement>('dialog');
    if (!dialog) return;
    if (!dialog.open) dialog.showModal();
    this.renderRoot.querySelector<HTMLInputElement>('#refund-amount')?.focus();
  }

  override disconnectedCallback() {
    this.request = null;
    this.renderRoot.querySelector<HTMLDialogElement>('dialog')?.close();
    super.disconnectedCallback();
  }

  private finish(result: RefundResult | null = null) {
    if (this.settled || !this.isConnected) return;
    this.settled = true;
    this.renderRoot.querySelector<HTMLDialogElement>('dialog')?.close();
    this.dispatchEvent(new CustomEvent(result ? 'refund-complete' : 'refund-close', {
      detail: result, bubbles: true, composed: true,
    }));
  }

  private cancel(event?: Event) {
    event?.preventDefault();
    if (!this.pending) this.finish();
  }

  private backdrop(event: MouseEvent) {
    const dialog = event.currentTarget as HTMLDialogElement;
    if (event.target !== dialog || this.pending) return;
    const rect = dialog.getBoundingClientRect();
    if (event.clientX < rect.left || event.clientX > rect.right ||
      event.clientY < rect.top || event.clientY > rect.bottom) this.finish();
  }

  private submit(event: SubmitEvent) {
    event.preventDefault();
    if (this.pending) return;
    const form = event.currentTarget as HTMLFormElement;
    const reason = form.querySelector<HTMLInputElement>('#refund-reason');
    reason?.setCustomValidity(utf8Length(this.reason.trim()) > 255 ? reasonLengthError : '');
    this.errorMessage = validateForm(form) || '';
    if (!this.errorMessage) void this.send();
  }

  private async send() {
    const order = this.order;
    const previous = this.retryMode === 'unknown' ? this.attempt : null;
    const amount = previous?.amount ?? Number(this.amount);
    if (!order || !this.isConnected || this.pending) return;
    if (!Number.isFinite(amount) || amount <= 0 || (!previous && amount > this.max + 0.001)) {
      this.errorMessage = '请输入有效的退款金额';
      return;
    }
    const reason = previous?.reason ?? this.reason.trim();
    if (utf8Length(reason) > 255) {
      this.errorMessage = reasonLengthError;
      this.renderRoot.querySelector<HTMLInputElement>('#refund-reason')?.focus();
      return;
    }
    if (this.retryMode === 'failed' || this.retryMode === 'rejected') this.requestId = crypto.randomUUID();
    const attempt = previous ?? { requestId: this.requestId, amount, reason };
    this.attempt = attempt;
    unresolvedAttempts.set(order.orderNo, attempt);
    const request = this.requests.next('refund');
    this.request = request;
    this.pending = true;
    this.errorMessage = '';
    this.retryMode = 'none';
    try {
      const result = await api.post<RefundResult>('/admin/refund', {
        orderNo: order.orderNo, amount: attempt.amount, requestId: attempt.requestId,
        ...(attempt.reason ? { reason: attempt.reason } : {}),
      }, { signal: request });
      if (request.aborted || this.request !== request || !this.isConnected) return;
      unresolvedAttempts.delete(order.orderNo);
      this.attempt = null;
      this.pending = false;
      this.finish(result);
    } catch (error: unknown) {
      if (!isAbort(error) && !request.aborted && this.request === request && this.isConnected) {
        if (error instanceof ApiError && (error.errorCode === 'REFUND_FAILED' || error.errorCode === 'REFUND_NOT_STARTED')) {
          this.retryMode = error.errorCode === 'REFUND_FAILED' ? 'failed' : 'rejected';
          this.attempt = null;
          unresolvedAttempts.delete(order.orderNo);
        } else this.retryMode = 'unknown';
        this.errorMessage = error instanceof Error ? error.message : String(error);
        fail(error);
      }
    } finally {
      if (this.request === request) {
        this.request = null;
        this.pending = false;
      }
      this.requests.release('refund', request);
    }
  }

  protected override render() {
    const order = this.order;
    if (!order) return nothing;
    return html`<dialog class="modal" aria-labelledby="refund-title"
      @cancel=${this.cancel} @close=${() => this.finish()} @click=${this.backdrop}>
      <form novalidate @submit=${this.submit} @input=${(event: Event) => {
        if (event.target instanceof HTMLInputElement) event.target.setCustomValidity('');
        this.errorMessage = '';
      }}>
        <h3 id="refund-title">退款</h3>
        <p class="muted small summary">${order.orderNo} · 可退 ${yuan(this.max)}</p>
        <div class="field">
          <label for="refund-amount">退款金额（元）</label>
          <input id="refund-amount" data-amount type="number" step="0.01" min="0.01" max=${this.max}
            .value=${this.amount} ?disabled=${this.pending || this.retryMode === 'unknown'} required
            @input=${(event: Event) => { this.amount = (event.currentTarget as HTMLInputElement).value; }}>
        </div>
        <div class="field">
          <label for="refund-reason">退款原因</label>
          <input id="refund-reason" data-reason maxlength="255" placeholder="选填"
            .value=${this.reason} ?disabled=${this.pending || this.retryMode === 'unknown'}
            @input=${(event: Event) => { this.reason = (event.currentTarget as HTMLInputElement).value; }}>
        </div>
        ${this.errorMessage ? html`<p class="err-text small" role="alert">${this.errorMessage}</p>` : nothing}
        ${this.retryMode === 'failed' ? html`<p class="muted small">这笔退款已确认失败，可以重新发起。</p>`
          : this.retryMode === 'rejected' ? html`<p class="muted small">退款尚未发起，可以调整金额或原因后重新提交。</p>`
          : this.retryMode === 'unknown' ? html`<p class="muted small">退款结果尚未确认，重试会继续核对原退款。</p>` : nothing}
        <div class="acts">
          <button type="button" ?disabled=${this.pending} @click=${this.cancel}>取消</button>
          <button class="primary" type="submit" ?disabled=${this.pending}>${this.pending ? '提交中…'
            : this.retryMode === 'failed' ? '重新发起退款' : this.retryMode === 'rejected' ? '重新提交退款'
              : this.retryMode === 'unknown' ? '重试原退款' : '提交退款'}</button>
        </div>
      </form>
    </dialog>`;
  }
}

customElements.define('sp-refund-dialog', SpRefundDialog);

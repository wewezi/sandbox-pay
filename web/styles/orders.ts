import { css } from 'lit';

export const ordersStyles = css`
  .orders-head { display: flex; align-items: center; justify-content: space-between; gap: var(--s4); }
  .orders-head > button { flex: none; }
  .order-summary { display: flex; align-items: baseline; flex-wrap: wrap; gap: var(--s3) var(--s6); margin: 0; }
  .order-summary > div { display: flex; align-items: baseline; gap: var(--s3); padding-right: var(--s6); border-right: 1px solid var(--line); }
  .order-summary > div:last-child { border-right: 0; padding-right: 0; }
  .order-summary dt { color: var(--muted); font-size: 12px; }
  .order-summary dd { margin: 0; font-size: 22px; font-weight: 600; font-variant-numeric: tabular-nums; }
  .cell-note { display: block; margin-top: 6px; color: var(--muted); font-size: 11.5px; line-height: 1.5; }
  .order-number { padding: 0; font-size: 12px; text-align: left; }
  td[data-order] .cell-note { max-width: 240px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .product-cell { min-width: 210px; max-width: 300px; overflow-wrap: anywhere; }
  .trade-number { display: inline-block; max-width: 170px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; vertical-align: bottom; font-size: inherit; }
  .notify-note { max-width: 170px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .notify-error { color: var(--warn); }
  td[data-source] { max-width: 180px; }
  td[data-source] > span { display: block; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  td[data-source] .request-source { margin-top: 6px; line-height: 1.4; }
  .request-ip, .source-location { display: block; max-width: 180px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .request-ip { font-size: 11px; color: var(--text); }
  .source-location { margin-top: 2px; font-size: 11px; }
  td.acts { display: table-cell; }
  td.acts > button { margin-left: var(--s2); }
  td.acts > button:first-child { margin-left: 0; }
  .priority-action { padding: 4px 10px; font-size: 12px; color: var(--text); background: var(--warn-bg); border-color: color-mix(in srgb, var(--warn) 35%, var(--line)); }
  .order-table th:last-child, .order-table td.acts { position: sticky; right: 0; min-width: 160px; white-space: nowrap; box-shadow: inset 1px 0 var(--line); }
  .order-table th:last-child { z-index: 2; background: var(--panel-2); }
  .order-table td.acts { z-index: 1; background: var(--panel); }
  @media (max-width: 480px) {
    .orders-head { align-items: flex-start; }
    .page-head p { max-width: 200px; }
    .order-summary { gap: var(--s2) var(--s4); }
    .order-summary > div { gap: var(--s2); padding-right: var(--s4); }
    .order-summary dd { font-size: 18px; }
  }
`;

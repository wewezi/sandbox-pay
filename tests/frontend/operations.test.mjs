import { test, assert, waitFor, order, orderPage, stats } from './fixtures.mjs';

function dashboard() {
  const amounts = [125, 185, 160, 230, 210, 145, 180];
  const successes = [4, 6, 5, 6, 6, 5, 6];
  const totals = [5, 6, 6, 7, 6, 6, 6];
  return {
    days: 7, utcOffset: 480, dateFrom: '2026-11-21', dateTo: '2026-11-27', generatedAt: '2026-11-27T09:00:00Z',
    summary: { amount: 1235, successCount: 38, totalCount: 42, successRate: 38 / 42, refundedAmount: 30, fee: 6.18 },
    previous: { amount: 1100, successCount: 35, totalCount: 39, successRate: 35 / 39, refundedAmount: 15, fee: 5.5 },
    trend: amounts.map((amount, index) => ({ date: `2026-11-${21 + index}`, amount, successCount: successes[index], totalCount: totals[index] })),
    channels: [
      { payMethod: 'native', amount: 620, successCount: 20, totalCount: 22, successRate: 20 / 22, refundedAmount: 10 },
      { payMethod: 'alipay', amount: 615, successCount: 18, totalCount: 20, successRate: 0.9, refundedAmount: 20 },
    ],
    recentOrders: [{ orderNo: 'refund-order', productName: '退款待核对订单', payMethod: 'native', status: 'REFUNDING', amount: 10, createdAt: '2026-11-27T08:00:00Z' }],
    tasks: { pendingOrders: 4, refundingOrders: 2, pendingNotifications: 1, failedNotifications: 3, exhaustedNotifications: 1, activeGroups: 2, activeKeys: 3 },
  };
}

test('dashboard refund entry opens all pending refunds and reuses the reserved request', async ({ app }) => {
  await app.authenticate();
  await app.send('Emulation.setTimezoneOverride', { timezoneId: 'Asia/Hong_Kong' });
  app.handle('/admin/dashboard', () => ({ data: dashboard() }));
  app.handle('/admin/transactions', () => ({ data: orderPage([order({
    orderNo: 'refund-order', status: 'REFUNDING', rawStatus: 3, pendingRefundAmount: 2,
    refundRequestId: 'reserved-refund', productName: '退款待核对订单',
  })]) }));
  app.handle('/admin/stats', () => ({ data: stats(10) }));
  app.handle('/admin/refund', request => ({ data: {
    orderNo: 'refund-order', refundedAmount: 0, currency: 'CNY', refundTradeNo: '',
    status: 'pending', requestId: request.body.requestId,
  } }));
  await app.goto('/dashboard');
  await app.waitText('[data-check="refunds"]', '核对退款');
  await app.waitText('.dashboard-stats', '￥1,235.00');
  await app.screenshot('payment-overview-desktop');
  await app.send('Emulation.setDeviceMetricsOverride', { width: 390, height: 844, deviceScaleFactor: 1, mobile: true });
  await app.screenshot('payment-overview-mobile');
  await app.send('Emulation.setDeviceMetricsOverride', { width: 1280, height: 900, deviceScaleFactor: 1, mobile: false });
  await app.clickElement('[data-check="refunds"]');
  await app.waitText('#rows', '退款待核对订单');
  const url = new URL(await app.url());
  assert.equal(url.pathname, '/orders');
  assert.equal(url.searchParams.get('status'), '3');
  assert.equal(url.searchParams.has('dateFrom'), false);
  assert.equal(url.searchParams.has('dateTo'), false);
  assert.equal(await app.dom({ selector: '[data-refund-check]' }, 'const box = element.getBoundingClientRect(); return box.left >= 0 && box.right <= innerWidth;'), true,
    'refund lookup must be visible without horizontal scrolling');
  await app.screenshot('refund-check-orders');
  await app.click('查询退款');
  await waitFor(() => app.requests.find(request => request.path === '/admin/refund')?.completed, Boolean, 'refund lookup');
  assert.deepEqual(app.requests.find(request => request.path === '/admin/refund').body,
    { orderNo: 'refund-order', amount: 2, requestId: 'reserved-refund' });
});

test('callback shortcuts retain the order filter and can requeue an exhausted callback', async ({ app }) => {
  await app.authenticate();
  app.handle('/admin/api-keys', () => ({ data: [] }));
  let requeued = false;
  app.handle('/admin/notifications', request => {
    const status = Number(request.url.searchParams.get('status'));
    const items = requeued ? [] : [{ id: status === 3 ? 8 : 7, orderNo: 'callback-order',
      url: 'https://callback.example.test/payment', status, retryCount: status === 3 ? 10 : 2,
      lastError: status === 3 ? '连接超时' : 'HTTP 503', lastAttemptAt: '2026-11-27T08:00:00Z', createdAt: '2026-11-27T07:00:00Z' }];
    return { data: { items, total: items.length, page: 1, pageSize: 50 } };
  });
  app.handle('/admin/notifications/8/replay', () => { requeued = true; return { data: { success: true, id: 8 } }; });
  await app.goto('/notifications?tab=callbacks&orderNo=callback-order&status=2');
  await app.waitText('#rows', 'HTTP 503');
  await app.click('重试已用完');
  await app.waitText('#rows', '连接超时');
  const url = new URL(await app.url());
  assert.equal(url.searchParams.get('status'), '3');
  assert.equal(url.searchParams.get('orderNo'), 'callback-order');
  const request = app.requests.filter(request => request.path === '/admin/notifications').at(-1);
  assert.equal(request.url.searchParams.get('status'), '3');
  assert.equal(request.url.searchParams.get('orderNo'), 'callback-order');
  assert.equal(await app.dom({ selector: '[data-replay-callback]' }, 'const box = element.getBoundingClientRect(); return box.left >= 0 && box.right <= innerWidth;'), true,
    'callback retry must be visible without horizontal scrolling');
  await app.screenshot('failed-callbacks-desktop');
  await app.click('重发回调');
  await app.waitText('#empty', '没有符合条件的回调');
  assert.equal(app.requests.filter(request => request.path === '/admin/notifications/8/replay').length, 1);
});

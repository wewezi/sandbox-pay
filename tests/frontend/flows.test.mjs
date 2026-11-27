import { test, assert, waitFor, gate, order, orderPage, stats } from './fixtures.mjs';

for (const password of ['密码', '🔐🔐']) {
  test(`existing Chinese account logs in with Unicode password ${password}`, async ({ app }) => {
    app.handle('/auth/login', request => ({ data: {
      token: 'fixture-token', tokenType: 'Bearer', username: request.body.username, role: 'SuperAdmin',
    } }));
    await app.goto('/login?redirect=%2Fteam');
    await app.fill('#username', '张三');
    await app.fill('#password', password);
    await app.click('登录');
    await waitFor(() => app.url(), value => new URL(value).pathname === '/team', 'successful login redirect');
    assert.deepEqual(app.requests.find(request => request.path === '/auth/login')?.body, { username: '张三', password });
  });
}

test('login validates UTF-8 byte limits and lets corrected fields submit', async ({ app }) => {
  app.handle('/auth/login', () => ({ data: { token: 'fixture-token', tokenType: 'Bearer', username: '张三', role: 'SuperAdmin' } }));
  await app.goto('/login?redirect=%2Fteam');
  await app.fill('#username', '一二三四五六七');
  await app.fill('#password', 'valid-password');
  await app.click('登录');
  await app.waitText('#login-error', '用户名太长');
  assert.equal(app.requests.filter(request => request.path === '/auth/login').length, 0);
  await app.fill('#username', '张三');
  await app.fill('#password', '密'.repeat(25));
  await app.click('登录');
  await app.waitText('#login-error', '密码太长');
  assert.equal(app.requests.filter(request => request.path === '/auth/login').length, 0);
  await app.fill('#password', '密码');
  await app.click('登录');
  await waitFor(() => app.url(), value => new URL(value).pathname === '/team', 'successful corrected login');
  assert.equal(app.requests.filter(request => request.path === '/auth/login').length, 1);
});

test('team creation accepts Chinese usernames and preserves the stronger password policy', async ({ app }) => {
  await app.authenticate();
  await app.goto('/team');
  await app.fill('#newUsername', '张三');
  await app.fill('#newAccountPassword', '1234567');
  await app.click('创建账号');
  await app.waitText('.err-text', '密码至少需要 8 个字符');
  assert.equal(app.requests.filter(request => request.path === '/admin/team/users' && request.method === 'POST').length, 0);
  await app.fill('#newAccountPassword', '八字新密码示例呀');
  await app.click('创建账号');
  await app.waitValue('#newUsername', '');
  assert.deepEqual(app.requests.find(request => request.path === '/admin/team/users' && request.method === 'POST')?.body,
    { username: '张三', password: '八字新密码示例呀', role: 'Admin' });
  await app.fill('#newUsername', '李四');
  await app.fill('#newAccountPassword', '密'.repeat(25));
  await app.click('创建账号');
  await app.waitText('.err-text', '密码太长');
  assert.equal(app.requests.filter(request => request.path === '/admin/team/users' && request.method === 'POST').length, 1);
});

test('changing a password accepts a legacy current password and checks confirmation', async ({ app }) => {
  await app.authenticate();
  await app.goto('/team');
  await app.fill('#currentPassword', '密码');
  await app.fill('#newPassword', '新密码12345');
  await app.fill('#confirmPassword', '不同密码12345');
  await app.click('修改密码并重新登录');
  await app.waitText('.err-text', '两次输入的新密码不一致');
  assert.equal(app.requests.filter(request => request.path === '/auth/password').length, 0);
  await app.fill('#confirmPassword', '新密码12345');
  await app.click('修改密码并重新登录');
  await waitFor(() => app.url(), value => new URL(value).pathname === '/login', 'password change logout');
  assert.deepEqual(app.requests.find(request => request.path === '/auth/password')?.body,
    { currentPassword: '密码', newPassword: '新密码12345' });
});

test('order statistics, refresh and restored URL use the applied filters', async ({ app }) => {
  await app.authenticate();
  app.handle('/admin/transactions', request => ({ data: orderPage([order({
    productName: request.url.searchParams.get('keyword') || '初始筛选订单',
  })]) }));
  app.handle('/admin/stats', request => ({ data: stats(request.url.searchParams.has('keyword') ? 33 : 22) }));
  await app.goto('/orders?groupId=2&status=1&payMethod=native&dateFrom=2026-11-01&dateTo=2026-11-27&utcOffset=480');
  await app.waitText('#stats', '￥22.00');
  await app.fill('#keyword', '新筛选');
  await app.click('刷新订单');
  await app.waitText('#rows', '初始筛选订单');
  await app.waitButton('刷新订单');
  assert.equal(app.requests.filter(request => request.path === '/admin/stats').at(-1)?.url.searchParams.has('keyword'), false);
  await app.click('查询');
  await app.waitText('#stats', '￥33.00');
  await app.waitText('#rows', '新筛选');
  const list = app.requests.filter(request => request.path === '/admin/transactions').at(-1);
  const summary = app.requests.filter(request => request.path === '/admin/stats').at(-1);
  const currentURL = new URL(await app.url());
  for (const [key, value] of Object.entries({
    keyword: '新筛选', groupId: '2', status: '1', payMethod: 'native', dateFrom: '2026-11-01', dateTo: '2026-11-27', utcOffset: '480',
  })) {
    assert.equal(list.url.searchParams.get(key), value);
    assert.equal(summary.url.searchParams.get(key), value);
    assert.equal(currentURL.searchParams.get(key), value);
  }
  await app.reload();
  await app.waitValue('#keyword', '新筛选');
  await app.waitText('#stats', '￥33.00');
  await app.waitText('#rows', '新筛选');
});

test('a late statistics response cannot overwrite newer filtered results', async ({ app }) => {
  await app.authenticate();
  const slowStarted = gate();
  const releaseSlow = gate();
  app.handle('/admin/transactions', request => ({ data: orderPage([order({
    productName: request.url.searchParams.get('keyword') || '初始订单',
  })]) }));
  app.handle('/admin/stats', async request => {
    if (request.url.searchParams.get('keyword') === '慢筛选') {
      slowStarted.open();
      await releaseSlow.promise;
      return { data: stats(11) };
    }
    return { data: stats(request.url.searchParams.get('keyword') === '快筛选' ? 44 : 22) };
  });
  await app.goto('/orders');
  await app.waitText('#rows', '初始订单');
  await app.fill('#keyword', '慢筛选');
  await app.click('查询');
  await slowStarted.promise;
  await app.fill('#keyword', '快筛选');
  await app.click('查询');
  await app.waitText('#stats', '￥44.00');
  await app.waitText('#rows', '快筛选');
  releaseSlow.open();
  await waitFor(() => app.requests.find(request => request.path === '/admin/stats'
    && request.url.searchParams.get('keyword') === '慢筛选')?.completed, Boolean, 'late request completion');
  assert.ok((await app.text('#stats')).includes('￥44.00'));
  assert.ok((await app.text('#rows')).includes('快筛选'));
});

test('a failed paired load cancels its sibling before a refresh and late 401', async ({ app }) => {
  await app.authenticate();
  const oldStatisticsStarted = gate();
  const releaseOldStatistics = gate();
  let firstList = true;
  let firstStatistics = true;
  app.handle('/admin/transactions', async () => {
    if (firstList) {
      firstList = false;
      await oldStatisticsStarted.promise;
      return { status: 500, error: { message: '订单读取暂时失败' } };
    }
    return { data: orderPage([order({ productName: '刷新后的订单' })]) };
  });
  app.handle('/admin/stats', async () => {
    if (firstStatistics) {
      firstStatistics = false;
      oldStatisticsStarted.open();
      await releaseOldStatistics.promise;
      return { status: 401, error: { message: '旧请求已过期' } };
    }
    return { data: stats(55) };
  });
  await app.goto('/orders');
  await app.waitText('.err-text', '订单读取暂时失败');
  await app.click('刷新订单');
  await app.waitText('#stats', '￥55.00');
  await app.waitText('#rows', '刷新后的订单');
  releaseOldStatistics.open();
  await waitFor(() => app.requests.find(request => request.path === '/admin/stats')?.completed,
    Boolean, 'cancelled old statistics response');
  assert.equal(new URL(await app.url()).pathname, '/orders');
  assert.equal(await app.evaluate("localStorage.getItem('token')"), 'fixture-token');
  assert.ok((await app.text('#stats')).includes('￥55.00'));
  assert.ok((await app.text('#rows')).includes('刷新后的订单'));
});

test('refund reason byte validation permits correction before creating an attempt', async ({ app }) => {
  await app.authenticate();
  app.handle('/admin/transactions', () => ({ data: orderPage([order()]) }));
  app.handle('/admin/refund', request => ({ data: { orderNo: 'fixture-order', refundedAmount: 2,
    currency: 'CNY', refundTradeNo: 'fixture-refund', status: 'completed', requestId: request.body.requestId } }));
  await app.goto('/orders');
  await app.click('退款');
  const dialog = 'sp-refund-dialog';
  await app.fill('#refund-amount', '2', dialog);
  await app.fill('#refund-reason', '退'.repeat(100), dialog);
  await app.click('提交退款', dialog);
  await app.waitText('.err-text', '255 字节', dialog);
  assert.equal(app.requests.filter(request => request.path === '/admin/refund').length, 0);
  assert.equal((await app.element('#refund-reason', dialog)).disabled, false);
  await app.click('取消', dialog);
  await app.waitAbsent(dialog);
  await app.click('退款');
  await app.waitValue('#refund-reason', '', dialog);
  assert.equal((await app.element('#refund-reason', dialog)).disabled, false);
  await app.fill('#refund-amount', '2', dialog);
  await app.fill('#refund-reason', '退款核对成功', dialog);
  await app.click('提交退款', dialog);
  await app.waitAbsent(dialog);
  const attempts = app.requests.filter(request => request.path === '/admin/refund');
  assert.equal(attempts.length, 1);
  assert.equal(attempts[0].body.reason, '退款核对成功');
});

test('a pre-dispatch rejection allows a corrected full refund with a new ID', async ({ app }) => {
  await app.authenticate();
  app.handle('/admin/transactions', () => ({ data: orderPage([order({
    channel: 'PAYPAL', payMethod: 'paypal', amount: 0.02, settleAmount: 0.02,
  })]) }));
  app.handle('/admin/refund', request => app.requests.filter(item => item.path === '/admin/refund').length === 1
    ? { status: 400, error: { message: '部分退款金额无法分摊到渠道最小单位', errorCode: 'REFUND_NOT_STARTED' } }
    : { data: { orderNo: 'fixture-order', refundedAmount: 0.02, currency: 'CNY', foreignRefundedAmount: 0.01,
      foreignCurrency: 'USD', refundTradeNo: 'fixture-refund', status: 'completed', requestId: request.body.requestId } });
  await app.goto('/orders');
  await app.click('退款');
  const dialog = 'sp-refund-dialog';
  await app.fill('#refund-amount', '0.01', dialog);
  await app.fill('#refund-reason', '尝试部分退款', dialog);
  await app.click('提交退款', dialog);
  await app.waitButton('重新提交退款', dialog);
  assert.equal((await app.element('#refund-amount', dialog)).disabled, false);
  assert.equal((await app.element('#refund-reason', dialog)).disabled, false);
  await app.fill('#refund-amount', '0.02', dialog);
  await app.fill('#refund-reason', '改为全部退款', dialog);
  await app.click('重新提交退款', dialog);
  await app.waitAbsent(dialog);
  const attempts = app.requests.filter(request => request.path === '/admin/refund').map(request => request.body);
  assert.equal(attempts.length, 2);
  assert.notEqual(attempts[0].requestId, attempts[1].requestId);
  assert.equal(attempts[1].amount, 0.02);
  assert.equal(attempts[1].reason, '改为全部退款');
});

test('a definitively failed refund can start a fresh attempt in the same dialog', async ({ app }) => {
  await app.authenticate();
  app.handle('/admin/transactions', () => ({ data: orderPage([order()]) }));
  app.handle('/admin/refund', request => app.requests.filter(item => item.path === '/admin/refund').length === 1
    ? { status: 400, error: { message: '渠道拒绝了本次退款', errorCode: 'REFUND_FAILED' } }
    : { data: { orderNo: 'fixture-order', refundedAmount: 3, currency: 'CNY', refundTradeNo: 'fixture-refund',
      status: 'completed', requestId: request.body.requestId } });
  await app.goto('/orders');
  await app.click('退款');
  const dialog = 'sp-refund-dialog';
  await app.fill('#refund-amount', '2', dialog);
  await app.fill('#refund-reason', '首次尝试', dialog);
  await app.click('提交退款', dialog);
  await app.waitButton('重新发起退款', dialog);
  assert.equal((await app.element('#refund-amount', dialog)).disabled, false);
  await app.fill('#refund-amount', '3', dialog);
  await app.fill('#refund-reason', '调整后重试', dialog);
  await app.click('重新发起退款', dialog);
  await app.waitAbsent(dialog);
  const attempts = app.requests.filter(request => request.path === '/admin/refund').map(request => request.body);
  assert.equal(attempts.length, 2);
  assert.notEqual(attempts[1].requestId, attempts[0].requestId);
  assert.equal(attempts[1].amount, 3);
  assert.equal(attempts[1].reason, '调整后重试');
});

test('an unknown refund reuses the original attempt after closing and late completion', async ({ app }) => {
  await app.authenticate();
  let refundedAmount = 0;
  app.handle('/admin/transactions', () => ({ data: orderPage([order({ refundedAmount })]) }));
  app.handle('/admin/refund', request => {
    if (app.requests.filter(item => item.path === '/admin/refund').length === 1) {
      refundedAmount = 6; // The first refund completed, but its response was lost.
      return { abort: 'connectionfailed' };
    }
    return { data: { orderNo: 'fixture-order', refundedAmount: 6, currency: 'CNY', refundTradeNo: 'fixture-refund',
      status: 'completed', requestId: request.body.requestId } };
  });
  await app.goto('/orders');
  await app.click('退款');
  const dialog = 'sp-refund-dialog';
  await app.fill('#refund-amount', '6', dialog);
  await app.fill('#refund-reason', '保留原退款', dialog);
  await app.click('提交退款', dialog);
  await app.waitButton('重试原退款', dialog);
  assert.equal((await app.element('#refund-amount', dialog)).disabled, true);
  await app.click('取消', dialog);
  await app.waitAbsent(dialog);
  await app.click('刷新订单');
  await app.waitText('[data-refunded]', '￥6.00');
  await app.click('退款');
  await app.waitValue('#refund-amount', '6', dialog);
  assert.equal((await app.element('#refund-amount', dialog)).disabled, true);
  await app.click('重试原退款', dialog);
  await app.waitAbsent(dialog);
  const attempts = app.requests.filter(request => request.path === '/admin/refund').map(request => request.body);
  assert.equal(attempts.length, 2);
  assert.deepEqual(attempts[1], attempts[0]);
});

test('human-facing refund failure text alone never rotates the request ID', async ({ app }) => {
  await app.authenticate();
  app.handle('/admin/transactions', () => ({ data: orderPage([order()]) }));
  app.handle('/admin/refund', request => app.requests.filter(item => item.path === '/admin/refund').length === 1
    ? { status: 500, error: { message: '该退款请求已失败，请使用新的 requestId' } }
    : { data: { orderNo: 'fixture-order', refundedAmount: 10, currency: 'CNY', refundTradeNo: 'fixture-refund',
      status: 'completed', requestId: request.body.requestId } });
  await app.goto('/orders');
  await app.click('退款');
  const dialog = 'sp-refund-dialog';
  await app.click('提交退款', dialog);
  await app.waitButton('重试原退款', dialog);
  await app.click('重试原退款', dialog);
  await app.waitAbsent(dialog);
  const attempts = app.requests.filter(request => request.path === '/admin/refund').map(request => request.body);
  assert.equal(attempts.length, 2);
  assert.deepEqual(attempts[1], attempts[0]);
});

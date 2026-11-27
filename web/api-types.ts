/** 接口响应类型。金额为元，日期为 ISO 字符串；与后端 DTO 同步维护。 */

/** 后台与网关退款回执。 */
export type RefundResult = {
  orderNo: string;
  refundedAmount: number;
  refundTradeNo: string;
  /** 人民币退款金额；实际外币退款另行返回。 */
  currency: 'CNY';
  foreignRefundedAmount?: number;
  foreignCurrency?: string;
  status: 'completed' | 'pending';
  requestId: string;
};

export type GroupWithKeys = {
  id: number;
  name: string;
  isActive: boolean;
  createdAt: string;
  webhookConfigured: boolean;
  keys: GroupKey[];
};

/**
 * 列表只包含令牌元数据。完整 key 仅在创建回执中返回。
 */
export type GroupKey = {
  id: number;
  name: string;
  keyPrefix: string;
  keySuffix: string;
  key?: string;
  isActive: boolean;
  /** 未使用时不返回。 */
  lastUsedAt?: string;
  createdAt: string;
};

export type APIKeyDTO = GroupKey & {
  groupId: number;
  groupName: string;
  groupIsActive: boolean;
  updatedAt: string;
};

export type IssuedAPIKey = APIKeyDTO & { key: string };

/** `POST /auth/login` */
export type LoginResult = {
  token: string;
  tokenType: string;
  username: string;
  role: string;
};

/** 支付跳转信息。data 为链接；form 类型保留兼容旧接口。 */
export type GatewayPayResult = {
  type: 'url' | 'form';
  data: string;
};

export type AdminTestPayResult = GatewayPayResult & {
  orderNo: string;
  status: number;
  payMethod?: 'native' | 'alipay' | 'paypal';
  createdAt?: string;
  amount: number;
  expireAt: string;
  productName?: string;
  externalOrderNo?: string;
  notifyUrl?: string;
  returnUrl?: string;
  groupName?: string;
  apiKeyId?: number;
  apiKeyName?: string;
};

/** 订单统计；successRate 为 0–1 的比例，无订单时为 null。 */
export type AdminStats = {
  /** 元 */
  amount: number;
  successCount: number;
  totalCount: number;
  successRate: number | null;
};

/** 列表状态名；已过期订单用 rawStatus=-1 单独显示。 */
export type AdminTxStatus =
  | 'PENDING'
  | 'SUCCESS'
  | 'FAILED'
  | 'REFUNDING'
  | 'REFUNDED';

/** `GET /admin/transactions` 的一项。金额已经是元。 */
export type GeoIPLocation = {
  country?: string;
  region?: string;
  city?: string;
  isp?: string;
  network?: 'public' | 'private' | 'loopback' | 'link_local' | 'reserved' | 'unknown';
};

export type AdminTransaction = {
  id: string;
  orderNo: string;
  /** ALIPAY / PAYPAL / NATIVE。 */
  channel: string;
  amount: number;
  refundedAmount: number;
  fee: number;
  settleAmount: number;
  payMethod: string;
  productName: string;
  externalOrderNo?: string;
  thirdPartyTradeNo?: string;
  refundRequestId?: string;
  pendingRefundAmount?: number;
  status: AdminTxStatus;
  /** 数据库原始状态：-1 表示已过期，和支付失败分开显示。 */
  rawStatus?: number;
  groupId?: number;
  groupName?: string;
  apiKeyId?: number;
  apiKeyName?: string;
  notifyUrl?: string;
  notifyStatus?: number;
  notifyRetryCount?: number;
  notifyLastError?: string;
  channelCost?: number;
  clientIp?: string;
  clientLocation?: GeoIPLocation;
  /** ISO 时间字符串。 */
  createdAt: string;
  payAt?: string;
  updatedAt?: string;
  expireAt?: string;
};

export type AdminRefundOperation = {
  id: string;
  requestId: string;
  reason: string;
  amount: number;
  tradeNo?: string;
  status: 'processing' | 'pending' | 'unknown' | 'completed' | 'failed';
  createdAt: string;
  updatedAt: string;
};

/** 后台订单详情；所有金额均为主货币单位，凭证密钥不在此响应中。 */
export type AdminOrderDetail = AdminTransaction & {
  rawStatus: number;
  updatedAt: string;
  expireAt: string;
  channelCost: number;
  returnUrl?: string;
  providerOrderId?: string;
  exchangeRate?: number;
  foreignAmount?: number;
  foreignCurrency?: string;
  refundTradeNo?: string;
  refundAt?: string;
  refunds: AdminRefundOperation[];
  notifications: AdminOrderNotification[];
};

export type Page<T> = {
  items: T[];
  total: number;
  page: number;
  pageSize: number;
};

export type AdminTxPage = Page<AdminTransaction>;

/**
 * `GET /admin/notifications` 的一项。status 仍是状态数字：
 * 0=Pending, 1=Success, 2=Failed, 3=Exhausted。
 *
 * orderNo / lastError / lastAttemptAt 在库里的行是可空的，Go 那边
 * 不带 omitempty，所以没值时是 null 而不是字段缺失。
 */
export type AdminNotification = {
  id: number;
  orderNo: string | null;
  url: string;
  status: number;
  retryCount: number;
  lastError: string | null;
  lastAttemptAt: string | null;
  createdAt: string;
};

export type AdminNotifyPage = Page<AdminNotification>;

/** API 调用记录；只含请求元数据，不包含令牌、请求头或请求正文。 */
export type AdminUsageLog = {
  id: number;
  requestId: string;
  method: string;
  path: string;
  statusCode: number;
  durationMs: number;
  groupId?: number;
  groupName?: string;
  apiKeyId?: number;
  apiKeyName?: string;
  keyPrefix?: string;
  keySuffix?: string;
  clientIp?: string;
  clientLocation?: GeoIPLocation;
  orderNo?: string;
  errorMessage?: string;
  createdAt: string;
};

export type AdminUsageSummary = {
  totalCount: number;
  successCount: number;
  failureCount: number;
  averageDurationMs: number;
};

export type AdminUsagePage = Page<AdminUsageLog> & { summary: AdminUsageSummary };

export type AdminOrderNotification = AdminNotification & {
  body: string;
};

type CashierBase = {
  orderNo: string;
  externalOrderNo?: string;
  projectName?: string;
  createdAt?: string;
  amount: number;
  productName: string;
  returnUrl?: string;
};

/** `GET /native-pay/cashier`，按 status 分成三种。 */
export type CashierPending = CashierBase & {
  status: 'pending';
  expireAt: string;
  /** 待付订单当前选择的渠道，可在付款前更换。 */
  payMethod: string;
  availableChannels?: ('native' | 'alipay' | 'paypal')[];
  channelLockReason?: string;
  paypalQuote?: {
    amount: number | null;
    currency: 'USD';
    exchangeRate: number | null;
    available: boolean;
    reason?: string;
  };
  paymentInfo: {
    qrCodeUrl?: string;
    qrCodeChannel?: 'native' | 'alipay';
    accountName?: string;
    accountNo?: string;
    bankName?: string;
    remark?: string;
  };
};

export type CashierPaid = CashierBase & {
  status: 'paid';
  payMethod: string;
  thirdPartyTradeNo: string;
  payAt: string;
  foreignAmount?: number;
  foreignCurrency?: string;
  exchangeRate?: number;
};

export type CashierClosed = CashierBase & {
  status: 'expired' | 'failed';
};

export type CashierInfo = CashierPending | CashierPaid | CashierClosed;

/** 按所选期间创建的订单统计，金额为元。 */
export type DashboardSummary = {
  amount: number;
  successCount: number;
  totalCount: number;
  successRate: number | null;
  refundedAmount: number;
  fee: number;
};

export type DashboardTrend = {
  date: string;
  amount: number;
  successCount: number;
  totalCount: number;
};

export type DashboardChannel = {
  payMethod: string;
  amount: number;
  successCount: number;
  totalCount: number;
  successRate: number | null;
  refundedAmount: number;
};

/** 「最近订单」的一行。status 是后台订单页那套展示名，不是状态数字。 */
export type DashboardRecentOrder = {
  orderNo: string;
  productName: string;
  /** 小写：native / alipay / paypal */
  payMethod: string;
  status: AdminTxStatus;
  amount: number;
  createdAt: string;
};

/** 看板统计；待处理数量不受统计期间限制。 */
export type AdminDashboard = {
  days: number;
  utcOffset: number;
  dateFrom: string;
  dateTo: string;
  generatedAt: string;
  summary: DashboardSummary;
  previous: DashboardSummary;
  trend: DashboardTrend[];
  channels: DashboardChannel[];
  /** 全库最新的 8 笔，不受 days 限制。 */
  recentOrders: DashboardRecentOrder[];
  tasks: {
    pendingOrders: number;
    refundingOrders: number;
    pendingNotifications: number;
    failedNotifications: number;
    exhaustedNotifications: number;
    activeGroups: number;
    activeKeys: number;
  };
};

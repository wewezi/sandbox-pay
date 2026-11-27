package db

import "time"

// 数据库金额使用整数最小单位，元与分的转换只在 API 和网关边界进行。

// 订单状态（和库存储的整数一一对应）。
const (
	StatusExpired   = -1
	StatusPending   = 0
	StatusPaid      = 1
	StatusFailed    = 2
	StatusRefunding = 3
	StatusRefunded  = 4
)

// 通知队列状态。
const (
	NotifyPending   = 0
	NotifySuccess   = 1
	NotifyFailed    = 2
	NotifyExhausted = 3
)

// 用户角色。
const (
	RoleAdmin      = "Admin"
	RoleSuperAdmin = "SuperAdmin"
)

// User 后台用户。Password 是 bcrypt hash。
type User struct {
	ID             int64
	Username       string
	Password       string
	Role           string
	IsActive       bool
	SessionVersion int64
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Group 项目分组；停用后其名下所有 API 令牌均不可用。
type Group struct {
	ID        int64
	Name      string
	IsActive  bool
	CreatedAt time.Time
	UpdatedAt time.Time
	// WebhookSecret 是独立于 API 令牌的回调签名密钥。
	WebhookSecret string `json:"-"`
}

// APIKey 保存令牌哈希；Key 明文仅在签发回执中返回。
type APIKey struct {
	ID      int64
	GroupID int64
	// Name 是展示备注，不参与鉴权。
	Name      string
	Key       string `json:"-"`
	KeyHash   string `json:"-"`
	KeyPrefix string
	KeySuffix string
	IsActive  bool
	// LastUsedAt 在令牌通过鉴权后更新。
	LastUsedAt *time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// ActiveKeyHit 入站鉴权命中：Key + 它所属的分组。
type ActiveKeyHit struct {
	Key   *APIKey
	Group *Group
}

// PaymentOrder 支付订单，Amount、Fee 等本币金额使用人民币分。
type PaymentOrder struct {
	ID          string
	OrderNo     string
	Amount      int64
	ProductName string
	PayMethod   string
	Status      int
	CreatedAt   time.Time
	UpdatedAt   time.Time
	ExpireAt    time.Time
	PayAt       *time.Time
	// ExchangeRate 下单时记下的汇率（CNY → 外币），PayPal 单有值。
	ExchangeRate *float64
	// ForeignAmount foreignCurrency 的最小单位金额。
	ForeignAmount     *int64
	ForeignCurrency   *string
	ExternalOrderNo   *string
	ThirdPartyTradeNo *string
	// ProviderOrderID 绑定 PayPal 上游订单，回调 token 必须与它一致。
	ProviderOrderID *string
	// RefundedAmount 整数分。
	RefundedAmount int64
	RefundTradeNo  *string
	RefundAt       *time.Time
	// ChannelCost 上游渠道（支付宝/PayPal）收的成本，整数分。
	ChannelCost int64
	// Fee Mintweft 向接入方收的手续费，整数分。
	Fee int64
	// SettleAmount 扣掉 fee 后应结给接入方的金额，markPaid 时算出来，整数分。
	SettleAmount int64
	ReturnURL    *string
	NotifyURL    *string
	GroupID      *int64
	// ClientIP、ClientLocation 保存下单来源及离线 IP 归属地快照。
	ClientIP       *string
	ClientLocation *string
	// SigningSecret 是不对外返回的回调密钥快照。
	// 版本 1 沿用旧 API 凭证，版本 2 使用项目独立回调密钥。
	SigningSecret    *string `json:"-"`
	SignatureVersion int
	// APIKeyID 记录下单时使用的令牌。
	APIKeyID *int64
	UserID   int64
	// APIKey 是可选的令牌元数据，不含明文凭证。
	APIKey *APIKey
}

// NotifyQueue 异步通知队列的一行。
type NotifyQueue struct {
	ID            int64
	OrderNo       *string
	URL           string
	Body          string
	Signature     string // enqueueNotification 写的 JSON：{timestamp, nonce, sign}
	RetryCount    int64
	Status        int
	CreatedAt     time.Time
	LastAttemptAt *time.Time
	LastError     *string
	AvailableAt   *time.Time
}

const (
	RefundProcessing = "processing"
	RefundPending    = "pending"
	RefundUnknown    = "unknown"
	RefundCompleted  = "completed"
	RefundFailed     = "failed"
)

// RefundOperation 保留每次退款的请求标识、在途状态和上游单号。
type RefundOperation struct {
	ID        string
	RequestID string
	Reason    string
	OrderNo   string
	Amount    int64
	// ProviderAmount、ProviderCurrency 在派发前保存，重试使用原金额。
	// nil 表示无法核对上游金额的旧退款记录。
	ProviderAmount   *int64
	ProviderCurrency *string
	TradeNo          *string
	Status           string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// UsageLog 保存调用元数据与名称快照，不记录凭证、请求头或请求响应正文。
type UsageLog struct {
	ID             int64
	RequestID      string
	Method         string
	Path           string
	StatusCode     int
	DurationMs     float64
	GroupID        *int64
	GroupName      string
	APIKeyID       *int64
	APIKeyName     string
	KeyPrefix      string
	KeySuffix      string
	ClientIP       string
	ClientLocation string
	OrderNo        string
	ErrorMessage   string
	CreatedAt      time.Time
}

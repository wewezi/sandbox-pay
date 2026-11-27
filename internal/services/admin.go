package services

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"sandbox-pay/internal/db"
	"sandbox-pay/internal/geoip"
	"sandbox-pay/internal/httperr"
	"sandbox-pay/internal/logger"
	"sandbox-pay/internal/money"
)

// PageResult 通用分页结果。
type PageResult[T any] struct {
	Items    []T   `json:"items"`
	Total    int64 `json:"total"`
	Page     int64 `json:"page"`
	PageSize int64 `json:"pageSize"`
}

// StatsResult 金额单位为元；没有订单时成功率为 null。
type StatsResult struct {
	Amount       float64  `json:"amount"`
	SuccessCount int64    `json:"successCount"`
	TotalCount   int64    `json:"totalCount"`
	SuccessRate  *float64 `json:"successRate"`
}

// TransactionOpts 订单筛选条件及分页参数。
type TransactionOpts struct {
	GroupID    *int64
	ProjectIDs []int64
	Page       string
	PageSize   string
	Status     string
	PayMethod  string
	DateFrom   string
	DateTo     string
	UTCOffset  int
	Keyword    string
}

// TransactionItem 订单列表的一项。金额已经是元。
type TransactionItem struct {
	ID                  string          `json:"id"`
	OrderNo             string          `json:"orderNo"`
	Channel             string          `json:"channel"`
	Amount              float64         `json:"amount"`
	RefundedAmount      float64         `json:"refundedAmount"`
	Fee                 float64         `json:"fee"`
	SettleAmount        float64         `json:"settleAmount"`
	PayMethod           string          `json:"payMethod"`
	ProductName         string          `json:"productName"`
	ExternalOrderNo     *string         `json:"externalOrderNo,omitempty"`
	ThirdPartyTradeNo   *string         `json:"thirdPartyTradeNo,omitempty"`
	Status              string          `json:"status"`
	RefundRequestID     *string         `json:"refundRequestId,omitempty"`
	PendingRefundAmount *float64        `json:"pendingRefundAmount,omitempty"`
	RawStatus           int             `json:"rawStatus"`
	ChannelCost         float64         `json:"channelCost"`
	GroupID             *int64          `json:"groupId,omitempty"`
	GroupName           *string         `json:"groupName,omitempty"`
	APIKeyID            *int64          `json:"apiKeyId,omitempty"`
	APIKeyName          *string         `json:"apiKeyName,omitempty"`
	NotifyURL           *string         `json:"notifyUrl,omitempty"`
	NotifyStatus        *int            `json:"notifyStatus,omitempty"`
	NotifyRetryCount    *int64          `json:"notifyRetryCount,omitempty"`
	NotifyLastError     *string         `json:"notifyLastError,omitempty"`
	ClientIP            *string         `json:"clientIp,omitempty"`
	ClientLocation      *geoip.Location `json:"clientLocation,omitempty"`
	// 返回 UTC 时间戳，由浏览器按用户时区展示。
	CreatedAt string  `json:"createdAt"`
	UpdatedAt string  `json:"updatedAt"`
	ExpireAt  string  `json:"expireAt"`
	PayAt     *string `json:"payAt,omitempty"`
}

// NotificationItem 通知列表的一项。status 仍是 NotifyStatus 数字。
type NotificationItem struct {
	ID            int64   `json:"id"`
	OrderNo       *string `json:"orderNo"`
	URL           string  `json:"url"`
	Status        int     `json:"status"` // 0=Pending, 1=Success, 2=Failed, 3=Exhausted
	RetryCount    int64   `json:"retryCount"`
	LastError     *string `json:"lastError"`
	LastAttemptAt *string `json:"lastAttemptAt"`
	CreatedAt     string  `json:"createdAt"`
}

// SuccessResult 删单 / 重投的回执。
type SuccessResult struct {
	Success bool `json:"success"`
}

// ReplayResult 重投通知的回执。
type ReplayResult struct {
	Success bool    `json:"success"`
	ID      int64   `json:"id"`
	OrderNo *string `json:"orderNo,omitempty"`
}

// ResetResult 清库回执，告诉调用方各删了多少。
type ResetResult struct {
	Deleted struct {
		Orders        int64 `json:"orders"`
		Notifications int64 `json:"notifications"`
	} `json:"deleted"`
}

// AdminService 后台的统计、列表、删单、通知重投、清库。
type AdminService struct {
	log   *logger.Logger
	store *db.Store
}

// NewAdminService 构造。
func NewAdminService(store *db.Store) *AdminService {
	return &AdminService{log: logger.New("AdminService"), store: store}
}

// GetStats 汇总指定分组及权限范围内的订单。
func (s *AdminService) GetStats(groupID *int64, scopes ...[]int64) (*StatsResult, error) {
	var projectIDs []int64
	if len(scopes) > 0 {
		projectIDs = scopes[0]
	}
	return s.GetFilteredStats(TransactionOpts{GroupID: groupID, ProjectIDs: projectIDs})
}

func (s *AdminService) GetFilteredStats(opts TransactionOpts) (*StatsResult, error) {
	st, err := s.store.Orders.FilteredStats(db.SearchOpts{
		GroupID: opts.GroupID, ProjectIDs: opts.ProjectIDs, Status: parseStatus(opts.Status),
		PayMethod: opts.PayMethod, DateFrom: opts.DateFrom, DateTo: opts.DateTo,
		UTCOffset: opts.UTCOffset, Keyword: opts.Keyword,
	})
	if err != nil {
		return nil, err
	}
	out := &StatsResult{
		Amount:       money.ToYuan(st.TotalAmountCents),
		SuccessCount: st.SuccessCount,
		TotalCount:   st.TotalCount,
	}
	if st.TotalCount > 0 {
		rate := float64(st.SuccessCount) / float64(st.TotalCount)
		out.SuccessRate = &rate
	}
	return out, nil
}

// GetTransactions 订单列表：分页 + 过滤，状态转展示名。
func (s *AdminService) GetTransactions(opts TransactionOpts) (*PageResult[TransactionItem], error) {
	page, pageSize, offset, limit := paginate(opts.Page, opts.PageSize)

	orders, total, err := s.store.Orders.Search(db.SearchOpts{
		GroupID:    opts.GroupID,
		ProjectIDs: opts.ProjectIDs,
		Status:     parseStatus(opts.Status),
		PayMethod:  opts.PayMethod,
		DateFrom:   opts.DateFrom,
		DateTo:     opts.DateTo,
		UTCOffset:  opts.UTCOffset,
		Keyword:    opts.Keyword,
		Offset:     offset,
		Limit:      limit,
	})
	if err != nil {
		return nil, err
	}

	orderNos := make([]string, len(orders))
	for i, order := range orders {
		orderNos[i] = order.OrderNo
	}
	metadata, err := s.store.Orders.MetadataByOrderNos(orderNos)
	if err != nil {
		return nil, err
	}
	items := make([]TransactionItem, 0, len(orders))
	for _, order := range orders {
		items = append(items, transactionItem(order, metadata[order.OrderNo]))
	}
	return &PageResult[TransactionItem]{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

// DeleteTransaction 删单。
func (s *AdminService) DeleteTransaction(orderNo, actor string, ip *string) (*SuccessResult, error) {
	var order *db.PaymentOrder
	err := s.store.Do(func(tx *db.TxScope) error {
		var err error
		order, err = tx.Orders.FindByOrderNo(orderNo, false)
		if err != nil {
			return err
		}
		if order == nil {
			return httperr.NotFound("订单不存在")
		}
		if order.Status == db.StatusRefunding {
			return httperr.Conflict("退款处理中，不能删除对账记录")
		}
		return tx.Orders.DeleteByOrderNo(orderNo)
	})
	if err != nil {
		return nil, err
	}
	s.log.Log(fmt.Sprintf("Order %s deleted by %s%s (amount=%d channel=%s status=%d)",
		orderNo, actorName(actor), fromIP(ip), order.Amount, order.PayMethod, order.Status))
	return &SuccessResult{Success: true}, nil
}

// GetNotificationStatus 通知列表：分页 + 状态过滤，status 保持数字。
func (s *AdminService) GetNotificationStatus(page, pageSize, status string, orderNos ...string) (*PageResult[NotificationItem], error) {
	return s.GetNotificationStatusScoped(nil, page, pageSize, status, orderNos...)
}

func (s *AdminService) GetNotificationStatusScoped(projectIDs []int64, page, pageSize, status string, orderNos ...string) (*PageResult[NotificationItem], error) {
	p, size, offset, limit := paginate(page, pageSize)
	orderNo := ""
	if len(orderNos) > 0 {
		orderNo = strings.TrimSpace(orderNos[0])
	}

	items, total, err := s.store.Notifies.Search(db.NotifySearchOpts{
		ProjectIDs: projectIDs,
		Status:     parseStatus(status),
		OrderNo:    orderNo,
		Offset:     offset,
		Limit:      limit,
	})
	if err != nil {
		return nil, err
	}

	out := make([]NotificationItem, 0, len(items))
	for _, n := range items {
		out = append(out, NotificationItem{
			ID:            n.ID,
			OrderNo:       n.OrderNo,
			URL:           n.URL,
			Status:        n.Status,
			RetryCount:    n.RetryCount,
			LastError:     n.LastError,
			LastAttemptAt: jsTimePtr(n.LastAttemptAt),
			CreatedAt:     JsTime(n.CreatedAt),
		})
	}
	return &PageResult[NotificationItem]{Items: out, Total: total, Page: p, PageSize: size}, nil
}

// ReplayNotification 重新入队，并清除上一次投递的重试与错误记录。
func (s *AdminService) ReplayNotification(id int64, actor string, ip *string) (*ReplayResult, error) {
	notify, err := s.store.Notifies.FindByID(id)
	if err != nil {
		return nil, err
	}
	if notify == nil {
		return nil, httperr.NotFound("通知记录不存在")
	}
	requeued, err := s.store.Notifies.Requeue(id)
	if err != nil {
		return nil, err
	}
	if !requeued {
		return nil, httperr.Conflict("通知投递处理中，请稍后重发")
	}
	s.log.Log(fmt.Sprintf("Notification %d (order %s) requeued by %s%s",
		id, tsOpt(notify.OrderNo), actorName(actor), fromIP(ip)))
	return &ReplayResult{Success: true, ID: id, OrderNo: notify.OrderNo}, nil
}

// ResetData 清空订单和通知（沙箱用）。
func (s *AdminService) ResetData(actor string, ip *string) (*ResetResult, error) {
	var orderCount, notifyCount int64
	err := s.store.Do(func(tx *db.TxScope) error {
		active, err := tx.Refunds.CountActive()
		if err != nil {
			return err
		}
		if active != 0 {
			return httperr.Conflict("存在在途退款，不能重置对账记录")
		}
		refunding, err := tx.Orders.CountByStatus(db.StatusRefunding)
		if err != nil {
			return err
		}
		if refunding != 0 {
			return httperr.Conflict("存在在途退款，不能重置对账记录")
		}
		orderCount, err = tx.Orders.Count()
		if err != nil {
			return err
		}
		notifyCount, err = tx.Notifies.Count()
		if err != nil {
			return err
		}
		if err := tx.Notifies.Clear(); err != nil {
			return err
		}
		return tx.Orders.Clear()
	})
	if err != nil {
		return nil, err
	}

	s.log.Warn(fmt.Sprintf("Data reset by %s%s: %d orders, %d notifications deleted",
		actorName(actor), fromIP(ip), orderCount, notifyCount))

	out := &ResetResult{}
	out.Deleted.Orders = orderCount
	out.Deleted.Notifications = notifyCount
	return out, nil
}

// paginate 页码至少为 1，每页 1–200 条；空值及非法值使用默认值。
func paginate(page, pageSize string) (p, size, offset, limit int64) {
	pv := int64(math.Max(1, jsNumberOr(page, 1)))
	sv := int64(math.Min(200, math.Max(1, jsNumberOr(pageSize, 50))))
	return pv, sv, (pv - 1) * sv, sv
}

// jsNumberOr 对空值、零及解析失败的输入使用默认值。
func jsNumberOr(raw string, def float64) float64 {
	trimmed := strings.TrimSpace(raw)
	var n float64
	if trimmed == "" {
		n = 0
	} else {
		parsed, err := strconv.ParseFloat(trimmed, 64)
		if err != nil {
			return def // NaN 分支
		}
		n = parsed
	}
	if n == 0 {
		return def
	}
	return n
}

// parseStatus 忽略空值与非整数筛选条件。
func parseStatus(raw string) *int {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	n, err := strconv.Atoi(trimmed)
	if err != nil {
		return nil
	}
	return &n
}

// channelOf payMethod → 展示用渠道名。
func channelOf(payMethod string) string {
	if payMethod == "" {
		return "ALIPAY"
	}
	upper := strings.ToUpper(payMethod)
	for _, known := range []string{"PAYPAL", "WECHAT", "USDT", "NATIVE"} {
		if strings.Contains(upper, known) {
			return known
		}
	}
	return upper
}

// statusOf 订单状态 → 展示用状态名。
func statusOf(status int) string {
	switch status {
	case db.StatusPaid:
		return "SUCCESS"
	case db.StatusFailed, db.StatusExpired:
		return "FAILED"
	case db.StatusRefunding:
		return "REFUNDING"
	case db.StatusRefunded:
		return "REFUNDED"
	default:
		return "PENDING"
	}
}

// actorName 未提供操作者时使用 admin。
func actorName(actor string) string {
	if actor == "" {
		return "admin"
	}
	return actor
}

// fromIP 有 IP 才拼 " from <ip>"，没有就是空串。
func fromIP(ip *string) string {
	if ip == nil || *ip == "" {
		return ""
	}
	return " from " + *ip
}

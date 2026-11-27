package services

import (
	"sync"
	"time"

	"sandbox-pay/internal/db"
	"sandbox-pay/internal/httperr"
)

type cashierChannelOperation struct {
	mu    sync.Mutex
	users int
}

// 待支付订单可切换渠道，已有上游绑定保留供重试，首次核验付款记录实际渠道。
func CashierChannelCapabilities(order *db.PaymentOrder) ([]string, string) {
	if order == nil {
		return nil, "订单信息不可用"
	}
	if order.Status != db.StatusPending {
		return nil, ""
	}
	return []string{"native", "alipay", "paypal"}, ""
}

func CashierChannelAllowed(order *db.PaymentOrder, channel string) bool {
	channels, _ := CashierChannelCapabilities(order)
	for _, available := range channels {
		if available == channel {
			return true
		}
	}
	return false
}

// GetOrderForCashierChannel 在调用上游前检查资格，渠道切换时在事务内再次检查。
func (s *PaymentService) GetOrderForCashierChannel(orderNo, channel string) (*db.PaymentOrder, error) {
	order, err := s.store.Orders.FindByOrderNo(orderNo, false)
	if err != nil {
		return nil, err
	}
	if order == nil {
		return nil, httperr.NotFound("订单不存在")
	}
	if order.Status != db.StatusPending || !order.ExpireAt.After(time.Now()) {
		return nil, httperr.Conflict("订单状态不允许切换渠道")
	}
	if !CashierChannelAllowed(order, channel) {
		_, reason := CashierChannelCapabilities(order)
		return nil, httperr.Conflict(reason)
	}
	return order, nil
}

// LockCashierChannel 按订单串行处理渠道下单、恢复及核销。
// 上游调用不占用数据库事务，不同订单互不阻塞。
func (s *PaymentService) LockCashierChannel(orderNo string) func() {
	s.channelMu.Lock()
	if s.channelOperations == nil {
		s.channelOperations = make(map[string]*cashierChannelOperation)
	}
	operation := s.channelOperations[orderNo]
	if operation == nil {
		operation = &cashierChannelOperation{}
		s.channelOperations[orderNo] = operation
	}
	operation.users++
	s.channelMu.Unlock()
	operation.mu.Lock()
	return func() {
		operation.mu.Unlock()
		s.channelMu.Lock()
		operation.users--
		if operation.users == 0 {
			delete(s.channelOperations, orderNo)
		}
		s.channelMu.Unlock()
	}
}

// RestoreCashierChannel 仅在确认上游未建单时恢复选择。
// 已付款或新绑定不能回滚，已有重试快照继续保留。
func (s *PaymentService) RestoreCashierChannel(original *db.PaymentOrder, attempted string) error {
	if original == nil || original.Status != db.StatusPending {
		return nil
	}
	return s.store.Do(func(tx *db.TxScope) error {
		order, err := tx.Orders.FindByOrderNo(original.OrderNo, false)
		if err != nil || order == nil {
			return err
		}
		if order.Status != db.StatusPending || !order.ExpireAt.After(time.Now()) ||
			order.PayMethod != attempted || !sameChannelString(order.ProviderOrderID, original.ProviderOrderID) ||
			!sameChannelString(order.ThirdPartyTradeNo, original.ThirdPartyTradeNo) {
			return nil
		}
		return tx.Orders.Update(original.OrderNo, map[string]any{
			"payMethod": original.PayMethod,
		})
	})
}

func sameChannelString(left, right *string) bool {
	return left == nil && right == nil || left != nil && right != nil && *left == *right
}

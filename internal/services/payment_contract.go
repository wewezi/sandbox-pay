package services

import "sandbox-pay/internal/httperr"

// QueryByExternalOrderNo 在下单响应丢失后恢复查询，并保持项目隔离。
func (s *PaymentService) QueryByExternalOrderNo(groupID int64, externalOrderNo string) (*OrderGroupQueryResult, error) {
	order, err := s.store.Orders.FindLatestByExternalOrderNo(groupID, externalOrderNo)
	if err != nil {
		return nil, err
	}
	if order == nil {
		return nil, httperr.NotFound("订单不存在")
	}
	return s.QueryByGroup(groupID, order.OrderNo)
}

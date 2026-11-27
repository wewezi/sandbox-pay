package services

import (
	"context"
	"strings"

	"sandbox-pay/internal/db"
)

const exportBatchSize = 200

// ExportTransactions 从同一数据库快照分批导出订单。
func (s *AdminService) ExportTransactions(ctx context.Context, opts TransactionOpts, consume func([]TransactionItem) error) error {
	return s.store.ReadSnapshot(ctx, func(tx *db.TxScope) error {
		beforeID := ""
		for {
			if err := ctx.Err(); err != nil {
				return err
			}
			orders, err := tx.Orders.ExportPage(db.SearchOpts{
				GroupID: opts.GroupID, ProjectIDs: opts.ProjectIDs, Status: parseStatus(opts.Status),
				PayMethod: opts.PayMethod, Keyword: opts.Keyword, DateFrom: opts.DateFrom,
				DateTo: opts.DateTo, UTCOffset: opts.UTCOffset, Limit: exportBatchSize,
			}, beforeID)
			if err != nil {
				return err
			}
			orderNos := make([]string, len(orders))
			for i, order := range orders {
				orderNos[i] = order.OrderNo
			}
			metadata, err := tx.Orders.MetadataByOrderNos(orderNos)
			if err != nil {
				return err
			}
			items := make([]TransactionItem, 0, len(orders))
			for _, order := range orders {
				items = append(items, transactionItem(order, metadata[order.OrderNo]))
			}
			if err := consume(items); err != nil {
				return err
			}
			if len(orders) < exportBatchSize {
				return nil
			}
			beforeID = orders[len(orders)-1].ID
		}
	})
}

func (s *UsageService) ExportLogs(ctx context.Context, opts UsageLogOpts, consume func([]UsageLogDTO) error) error {
	opts.Method = strings.ToUpper(strings.TrimSpace(opts.Method))
	opts.Status = strings.ToLower(strings.TrimSpace(opts.Status))
	opts.Keyword = strings.TrimSpace(opts.Keyword)
	opts.DateFrom, opts.DateTo = strings.TrimSpace(opts.DateFrom), strings.TrimSpace(opts.DateTo)
	if err := validateUsageOpts(opts); err != nil {
		return err
	}
	return s.store.ReadSnapshot(ctx, func(tx *db.TxScope) error {
		var beforeID int64
		for {
			if err := ctx.Err(); err != nil {
				return err
			}
			logs, err := tx.UsageLogs.ExportPage(db.UsageSearchOpts{
				ProjectIDs: opts.ProjectIDs, GroupID: opts.GroupID, APIKeyID: opts.APIKeyID,
				Method: opts.Method, Status: opts.Status, Keyword: opts.Keyword,
				DateFrom: opts.DateFrom, DateTo: opts.DateTo, UTCOffset: opts.UTCOffset, Limit: exportBatchSize,
			}, beforeID)
			if err != nil {
				return err
			}
			items := make([]UsageLogDTO, 0, len(logs))
			for _, log := range logs {
				items = append(items, usageLogDTO(log))
			}
			if err := consume(items); err != nil {
				return err
			}
			if len(logs) < exportBatchSize {
				return nil
			}
			beforeID = logs[len(logs)-1].ID
		}
	})
}

package db

import "database/sql"

// RefundRepo 退款操作记录用于在途抢占和历史去重。
type RefundRepo struct{ ex executor }

const refundColumns = `"id", "requestId", "reason", "orderNo", "amount", "providerAmount", "providerCurrency", "tradeNo", "status", "createdAt", "updatedAt"`

func scanRefund(row scanner) (*RefundOperation, error) {
	var op RefundOperation
	var providerAmount sql.NullInt64
	var providerCurrency, tradeNo sql.NullString
	var created, updated string
	if err := row.Scan(&op.ID, &op.RequestID, &op.Reason, &op.OrderNo, &op.Amount,
		&providerAmount, &providerCurrency, &tradeNo, &op.Status, &created, &updated); err != nil {
		return nil, err
	}
	if providerAmount.Valid {
		op.ProviderAmount = &providerAmount.Int64
	}
	op.ProviderCurrency = nullString(providerCurrency)
	op.TradeNo = nullString(tradeNo)
	op.CreatedAt, op.UpdatedAt = fromSQL(created), fromSQL(updated)
	return &op, nil
}

func (r *RefundRepo) find(where string, args ...any) (*RefundOperation, error) {
	op, err := scanRefund(r.ex.QueryRow(`SELECT `+refundColumns+` FROM "refund_operations" WHERE `+where, args...))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return op, err
}

func (r *RefundRepo) FindByID(id string) (*RefundOperation, error) {
	return r.find(`"id" = ?`, id)
}

func (r *RefundRepo) FindByTradeNo(orderNo, tradeNo string) (*RefundOperation, error) {
	return r.find(`"orderNo" = ? AND "tradeNo" = ?`, orderNo, tradeNo)
}

func (r *RefundRepo) FindActiveByOrderNo(orderNo string) (*RefundOperation, error) {
	return r.find(`"orderNo" = ? AND "status" IN ('processing', 'pending', 'unknown')`, orderNo)
}

func (r *RefundRepo) CountActive() (int64, error) {
	var count int64
	err := r.ex.QueryRow(`SELECT COUNT(*) FROM "refund_operations" WHERE "status" IN ('processing', 'pending', 'unknown')`).Scan(&count)
	return count, err
}

func (r *RefundRepo) Insert(op *RefundOperation) error {
	// 自有和支付宝退款不换汇，上游金额与人民币分相同。
	if op.ProviderAmount == nil && op.ProviderCurrency == nil {
		var method string
		err := r.ex.QueryRow(`SELECT "payMethod" FROM "payment_orders" WHERE "orderNo" = ?`, op.OrderNo).Scan(&method)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		if method == "native" || method == "alipay" {
			amount, currency := op.Amount, "CNY"
			op.ProviderAmount, op.ProviderCurrency = &amount, &currency
		}
	}
	_, err := r.ex.Exec(`INSERT INTO "refund_operations" ("id", "requestId", "reason", "orderNo", "amount", "providerAmount", "providerCurrency", "tradeNo", "status", "createdAt", "updatedAt") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		op.ID, op.RequestID, op.Reason, op.OrderNo, op.Amount, op.ProviderAmount, op.ProviderCurrency, op.TradeNo, op.Status, nowSQL(), nowSQL())
	return err
}

func (r *RefundRepo) Update(id, status string, tradeNo *string) error {
	_, err := r.ex.Exec(`UPDATE "refund_operations" SET "status" = ?, "tradeNo" = ?, "updatedAt" = ? WHERE "id" = ?`, status, tradeNo, nowSQL(), id)
	return err
}

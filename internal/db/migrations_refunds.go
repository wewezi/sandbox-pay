package db

import (
	"database/sql"
	"math"
)

// 仅在原退款金额及汇率快照可核对时回填上游金额。
// 无法核对的 PayPal 历史记录保持为空，等待人工对账。
func migrateRefundAmountsVersion6(tx *sql.Tx) error {
	if _, err := tx.Exec(`
ALTER TABLE "refund_operations" ADD COLUMN "providerAmount" integer CHECK ("providerAmount" IS NULL OR "providerAmount" > 0);
ALTER TABLE "refund_operations" ADD COLUMN "providerCurrency" varchar(10)
  CHECK (("providerAmount" IS NULL AND "providerCurrency" IS NULL) OR
         ("providerAmount" IS NOT NULL AND "providerCurrency" IS NOT NULL AND "providerCurrency" <> ''));
UPDATE "refund_operations" SET "providerAmount"="amount", "providerCurrency"='CNY'
  WHERE "orderNo" IN (SELECT "orderNo" FROM "payment_orders" WHERE "payMethod" IN ('native','alipay'));`); err != nil {
		return err
	}
	rows, err := tx.Query(`SELECT r."id", r."requestId", r."amount", o."amount", o."foreignAmount", o."foreignCurrency"
  FROM "refund_operations" r JOIN "payment_orders" o ON o."orderNo"=r."orderNo"
  WHERE o."payMethod"='paypal'`)
	if err != nil {
		return err
	}
	type recovered struct {
		id, currency string
		amount       int64
	}
	updates := []recovered{}
	for rows.Next() {
		var id, requestID string
		var amount, total int64
		var foreign sql.NullInt64
		var currency sql.NullString
		if err := rows.Scan(&id, &requestID, &amount, &total, &foreign, &currency); err != nil {
			rows.Close()
			return err
		}
		if requestID == "" || amount <= 0 || total <= 0 || amount > total || !foreign.Valid || foreign.Int64 <= 0 {
			continue
		}
		// 保留旧请求实际使用的换算及一分下限，不重新分配已派发金额。
		rounded := math.Round(float64(amount) / float64(total) * float64(foreign.Int64))
		if math.IsNaN(rounded) || math.IsInf(rounded, 0) || rounded >= float64(math.MaxInt64) {
			continue
		}
		converted := int64(rounded)
		if converted < 1 {
			converted = 1
		}
		if converted > foreign.Int64 {
			continue
		}
		code := currency.String
		if code == "" {
			code = "USD"
		}
		updates = append(updates, recovered{id: id, amount: converted, currency: code})
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, item := range updates {
		if _, err := tx.Exec(`UPDATE "refund_operations" SET "providerAmount"=?, "providerCurrency"=? WHERE "id"=?`, item.amount, item.currency, item.id); err != nil {
			return err
		}
	}
	return nil
}

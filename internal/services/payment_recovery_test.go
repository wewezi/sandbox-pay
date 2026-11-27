package services

import (
	"testing"
	"time"

	"sandbox-pay/internal/db"
)

func TestExpiredPaymentRecoveryRequiresExternalVerification(t *testing.T) {
	for _, channel := range []string{"", "native", "alipay", "paypal"} {
		name := channel
		if name == "" {
			name = "unverified"
		}
		t.Run(name, func(t *testing.T) {
			store := newTestStore(t)
			svc, _ := createPaymentService(store)
			order := &db.PaymentOrder{
				ID: "late", OrderNo: "PAY-LATE", Amount: 1000, PayMethod: "native", Status: db.StatusExpired,
				ExpireAt: time.Now().Add(-time.Hour), NotifyURL: strPtr("https://merchant.example/notify"),
				SigningSecret: strPtr("late-payment-signing-secret"), SignatureVersion: 2,
			}
			cents, currency := int64(1000), "CNY"
			if channel == "paypal" {
				order.ForeignAmount, order.ForeignCurrency = i64Ptr(140), strPtr("USD")
				cents, currency = 140, "USD"
			}
			insertOrder(t, store, order)
			var err error
			if channel == "" {
				_, err = svc.MarkPaid(order.OrderNo, strPtr("LATE-TRADE"), cents, currency)
			} else {
				_, err = svc.MarkPaidForChannel(channel, order.OrderNo, strPtr("LATE-TRADE"), cents, currency)
			}
			if err != nil {
				t.Fatal(err)
			}
			stored := reloadOrder(t, store, order.OrderNo)
			wantStatus, wantEvents := db.StatusExpired, int64(0)
			if channel == "alipay" || channel == "paypal" {
				wantStatus, wantEvents = db.StatusPaid, 1
				if stored.PayMethod != channel || stored.ThirdPartyTradeNo == nil || *stored.ThirdPartyTradeNo != "LATE-TRADE" || stored.PayAt == nil {
					t.Fatalf("verified payment lost its source or receipt: %+v", stored)
				}
			}
			if stored.Status != wantStatus {
				t.Fatalf("status=%d, want %d", stored.Status, wantStatus)
			}
			count, err := store.Notifies.Count()
			if err != nil || count != wantEvents {
				t.Fatalf("notifications=%d error=%v, want %d", count, err, wantEvents)
			}
		})
	}
}

func TestExpiredPaymentRecoveryRejectsInvalidReceipt(t *testing.T) {
	for _, input := range []struct {
		name     string
		trade    *string
		cents    int64
		currency string
	}{
		{name: "wrong amount", trade: strPtr("TRADE"), cents: 900, currency: "CNY"},
		{name: "wrong currency", trade: strPtr("TRADE"), cents: 1000, currency: "EUR"},
		{name: "missing trade", cents: 1000, currency: "CNY"},
	} {
		t.Run(input.name, func(t *testing.T) {
			store := newTestStore(t)
			svc, _ := createPaymentService(store)
			order := &db.PaymentOrder{ID: "invalid", OrderNo: "PAY-INVALID", Amount: 1000, PayMethod: "alipay", Status: db.StatusExpired, ExpireAt: time.Now().Add(-time.Hour)}
			insertOrder(t, store, order)
			_, err := svc.MarkPaidForChannel("alipay", order.OrderNo, input.trade, input.cents, input.currency)
			requireErrStatus(t, err, 409)
			stored := reloadOrder(t, store, order.OrderNo)
			if stored.Status != db.StatusExpired || stored.ThirdPartyTradeNo != nil || stored.PayAt != nil {
				t.Fatalf("invalid receipt recovered an expired order: %+v", stored)
			}
		})
	}
}

func TestLatePaymentDoesNotReopenRefundState(t *testing.T) {
	for _, status := range []int{db.StatusRefunding, db.StatusRefunded} {
		store := newTestStore(t)
		svc, _ := createPaymentService(store)
		paidAt := time.Now().Add(-2 * time.Hour).UTC().Truncate(time.Millisecond)
		refunded := int64(400)
		if status == db.StatusRefunded {
			refunded = 1000
		}
		order := &db.PaymentOrder{
			ID: "refund", OrderNo: "PAY-REFUND", Amount: 1000, PayMethod: "alipay", Status: status,
			ExpireAt: time.Now().Add(-time.Hour), PayAt: &paidAt, ThirdPartyTradeNo: strPtr("ORIGINAL-TRADE"),
			RefundedAmount: refunded, RefundTradeNo: strPtr("ORIGINAL-REFUND"), Fee: 10, SettleAmount: 990,
		}
		insertOrder(t, store, order)
		if _, err := svc.MarkPaidForChannel("alipay", order.OrderNo, strPtr("ORIGINAL-TRADE"), 1000, "CNY"); err != nil {
			t.Fatal(err)
		}
		stored := reloadOrder(t, store, order.OrderNo)
		if stored.Status != status || stored.RefundedAmount != refunded || *stored.RefundTradeNo != "ORIGINAL-REFUND" ||
			stored.PayAt == nil || !stored.PayAt.Equal(paidAt) || stored.Fee != 10 || stored.SettleAmount != 990 {
			t.Fatalf("late payment changed an existing refund: %+v", stored)
		}
	}
}

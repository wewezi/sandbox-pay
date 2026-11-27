package services

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"testing"

	"sandbox-pay/internal/db"
	"sandbox-pay/internal/httperr"
)

func insertCurrencyRefundOrder(t *testing.T, store *db.Store, groupID, amount, foreign int64) *db.PaymentOrder {
	t.Helper()
	order := createMockRefundOrder()
	order.PayMethod, order.GroupID, order.NotifyURL = "paypal", &groupID, nil
	order.Amount, order.ForeignAmount, order.ForeignCurrency = amount, &foreign, strPtr("USD")
	order.ThirdPartyTradeNo = strPtr("currency-capture")
	insertOrder(t, store, order)
	return order
}

func TestPayPalSplitRefundsConserveCapturedAmount(t *testing.T) {
	service, store, gateway, groupID, _ := newIsolationRefundService(t)
	order := insertCurrencyRefundOrder(t, store, groupID, 100, 14)
	remaining := int64(14)
	gateway.respond = func(call isolationRefundCall) (string, string, error) {
		if call.cents <= 0 || call.cents > remaining {
			return "", "FAILED", nil
		}
		remaining -= call.cents
		return "trade-" + call.requestID, "COMPLETED", nil
	}
	amounts, expected := []float64{0.33, 0.33, 0.34}, []int64{5, 4, 5}
	for i, amount := range amounts {
		input := RefundInput{OrderNo: order.OrderNo, Amount: amount, RequestID: fmt.Sprintf("split-%d", i)}
		result, err := service.Execute(input, RefundOptions{GroupID: &groupID})
		if err != nil {
			t.Fatalf("refund %d: %v", i, err)
		}
		if result.Currency != "CNY" || result.RefundedAmount != amount || result.ForeignCurrency != "USD" ||
			result.ForeignRefundedAmount == nil || *result.ForeignRefundedAmount != float64(expected[i])/100 {
			t.Fatalf("refund %d receipt has incorrect amount units: %+v", i, result)
		}
		if gateway.calls[i].cents != expected[i] {
			t.Fatalf("refund %d sent %d provider cents, want %d", i, gateway.calls[i].cents, expected[i])
		}
		op, err := store.Refunds.FindByID(refundOperationID(order.OrderNo, input.RequestID))
		if err != nil || op == nil || op.Status != db.RefundCompleted || op.ProviderAmount == nil ||
			*op.ProviderAmount != expected[i] || op.ProviderCurrency == nil || *op.ProviderCurrency != "USD" {
			t.Fatalf("refund %d did not persist its exact provider amount: %+v, %v", i, op, err)
		}
	}
	row := reloadOrder(t, store, order.OrderNo)
	if remaining != 0 || row.Status != db.StatusRefunded || row.RefundedAmount != 100 {
		t.Fatalf("split refunds left mismatched balances: provider=%d order=%+v", remaining, row)
	}
	// A replay after all later refunds still reports the first operation's
	// original currency amounts and never debits the provider again.
	result, err := service.Execute(RefundInput{OrderNo: order.OrderNo, Amount: 0.33, RequestID: "split-0"}, RefundOptions{GroupID: &groupID})
	if err != nil || len(gateway.calls) != 3 || result.RefundedAmount != 0.33 || result.Currency != "CNY" ||
		result.ForeignRefundedAmount == nil || *result.ForeignRefundedAmount != 0.05 {
		t.Fatalf("completed replay changed amounts or dispatched again: %+v, %v", result, err)
	}
}

func TestPayPalMinimumRefundLeavesRepresentableFinalBalance(t *testing.T) {
	for _, foreign := range []int64{1, 2} {
		t.Run(fmt.Sprintf("%d provider cents", foreign), func(t *testing.T) {
			service, store, gateway, groupID, _ := newIsolationRefundService(t)
			order := insertCurrencyRefundOrder(t, store, groupID, 100, foreign)
			first := RefundInput{OrderNo: order.OrderNo, Amount: 0.01, RequestID: "tiny-first"}
			result, err := service.Execute(first, RefundOptions{GroupID: &groupID})
			refundedCNY := int64(0)
			if foreign == 1 {
				requireErrStatus(t, err, 400)
				if rejected := httperr.As(err); rejected == nil || rejected.Code != RefundNotStartedCode {
					t.Fatalf("pre-dispatch rejection was classified as unknown: %v", err)
				}
				if len(gateway.calls) != 0 {
					t.Fatal("an impossible split reached the provider")
				}
			} else {
				if err != nil || result == nil || len(gateway.calls) != 1 || gateway.calls[0].cents != 1 {
					t.Fatalf("representable minimum was rejected: %+v, %v", result, err)
				}
				refundedCNY = 1
				_, err = service.Execute(RefundInput{OrderNo: order.OrderNo, Amount: 0.01, RequestID: "tiny-second"}, RefundOptions{GroupID: &groupID})
				requireErrStatus(t, err, 400)
				if len(gateway.calls) != 1 {
					t.Fatal("second minimum consumed the final provider cent")
				}
			}
			if row := reloadOrder(t, store, order.OrderNo); row.Status != db.StatusPaid || row.RefundedAmount != refundedCNY {
				t.Fatalf("invalid split changed the CNY balance: %+v", row)
			}
			result, err = service.Execute(RefundInput{OrderNo: order.OrderNo, Amount: float64(100-refundedCNY) / 100, RequestID: "final"}, RefundOptions{GroupID: &groupID})
			if err != nil || result == nil || gateway.calls[len(gateway.calls)-1].cents != 1 {
				t.Fatalf("final remaining provider cent could not be refunded: %+v, %v", result, err)
			}
			if row := reloadOrder(t, store, order.OrderNo); row.Status != db.StatusRefunded || row.RefundedAmount != 100 {
				t.Fatalf("final refund did not close CNY balance: %+v", row)
			}
		})
	}
}

func TestPayPalUnknownRetryKeepsPersistedProviderAmountAfterRestart(t *testing.T) {
	service, store, gateway, groupID, _ := newIsolationRefundService(t)
	order := insertCurrencyRefundOrder(t, store, groupID, 100, 14)
	gateway.respond = func(call isolationRefundCall) (string, string, error) {
		if len(gateway.calls) == 1 {
			return "", "UNKNOWN", errors.New("timeout after dispatch")
		}
		return "trade-" + call.requestID, "COMPLETED", nil
	}
	input := RefundInput{OrderNo: order.OrderNo, Amount: 0.33, RequestID: "retry-fixed-amount"}
	result, err := service.Execute(input, RefundOptions{GroupID: &groupID})
	if err != nil || result.Status != "pending" || result.Currency != "CNY" || result.RefundedAmount != 0 || result.ForeignRefundedAmount != nil {
		t.Fatalf("unknown result was reported as completed: %+v, %v", result, err)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var receipt map[string]any
	if err := json.Unmarshal(encoded, &receipt); err != nil {
		t.Fatal(err)
	}
	if _, present := receipt["foreignRefundedAmount"]; present || receipt["currency"] != "CNY" || receipt["refundedAmount"] != float64(0) {
		t.Fatalf("pending JSON reports unconfirmed foreign funds: %s", encoded)
	}
	path := store.DatabasePath()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := db.Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reopened.Close() })
	// Provider metadata must not be recalculated on a retry, even if a later
	// administrative reconciliation corrected an order's FX snapshot.
	if err := reopened.Orders.Update(order.OrderNo, map[string]any{"foreignAmount": int64(20)}); err != nil {
		t.Fatal(err)
	}
	restarted := NewRefundService(reopened, NewPaymentService(reopened, &fakeNotify{}, NewFeeCalculator(testFeeConfig())), newFakeAlipay("unused"), gateway)
	changed := input
	changed.Amount = 0.34
	_, err = restarted.Execute(changed, RefundOptions{GroupID: &groupID})
	requireErrStatus(t, err, 409)
	if len(gateway.calls) != 1 {
		t.Fatal("changed request amount was redispatched")
	}
	result, err = restarted.Execute(input, RefundOptions{GroupID: &groupID})
	if err != nil || result.Status != "completed" || result.ForeignRefundedAmount == nil || *result.ForeignRefundedAmount != 0.05 {
		t.Fatalf("persisted retry receipt changed: %+v, %v", result, err)
	}
	if len(gateway.calls) != 2 || gateway.calls[0].cents != 5 || gateway.calls[1].cents != 5 || gateway.calls[0].requestID != gateway.calls[1].requestID {
		t.Fatalf("retry changed provider amount or idempotency key: %+v", gateway.calls)
	}
}

func TestPayPalFailedRefundDoesNotConsumeForeignBalance(t *testing.T) {
	service, store, gateway, groupID, _ := newIsolationRefundService(t)
	order := insertCurrencyRefundOrder(t, store, groupID, 100, 14)
	remaining := int64(14)
	gateway.respond = func(call isolationRefundCall) (string, string, error) {
		if len(gateway.calls) == 1 {
			return "", "FAILED", nil
		}
		if call.cents > remaining {
			return "", "FAILED", nil
		}
		remaining -= call.cents
		return "trade-" + call.requestID, "COMPLETED", nil
	}
	input := RefundInput{OrderNo: order.OrderNo, Amount: 0.33, RequestID: "failed-first"}
	_, err := service.Execute(input, RefundOptions{GroupID: &groupID})
	requireErrStatus(t, err, 400)
	if he := httperr.As(err); he == nil || he.Code != "REFUND_FAILED" {
		t.Fatalf("definite rejection lacks stable business code: %v", err)
	}
	_, err = service.Execute(input, RefundOptions{GroupID: &groupID})
	requireErrStatus(t, err, 409)
	if he := httperr.As(err); he == nil || he.Code != "REFUND_FAILED" || len(gateway.calls) != 1 {
		t.Fatalf("failed operation was reissued or lacked failure code: %v", err)
	}
	input.RequestID = "replacement-first"
	if _, err := service.Execute(input, RefundOptions{GroupID: &groupID}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Execute(RefundInput{OrderNo: order.OrderNo, Amount: 0.67, RequestID: "final"}, RefundOptions{GroupID: &groupID}); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 || len(gateway.calls) != 3 || gateway.calls[1].cents != 5 || gateway.calls[2].cents != 9 {
		t.Fatalf("failed request altered allocation: balance=%d calls=%+v", remaining, gateway.calls)
	}
}

func TestPayPalUnverifiableLegacyHistoryRequiresReconciliation(t *testing.T) {
	for _, history := range []string{"missing", "unknown provider amount", "wrong currency", "foreign balance exhausted"} {
		t.Run(history, func(t *testing.T) {
			service, store, gateway, groupID, _ := newIsolationRefundService(t)
			order := insertCurrencyRefundOrder(t, store, groupID, 100, 14)
			if err := store.Orders.Update(order.OrderNo, map[string]any{"refundedAmount": int64(33)}); err != nil {
				t.Fatal(err)
			}
			if history != "missing" {
				op := &db.RefundOperation{ID: "legacy", OrderNo: order.OrderNo, Amount: 33, Status: db.RefundCompleted, TradeNo: strPtr("legacy-trade")}
				if history == "wrong currency" {
					op.ProviderAmount, op.ProviderCurrency = i64Ptr(5), strPtr("EUR")
				} else if history == "foreign balance exhausted" {
					op.ProviderAmount, op.ProviderCurrency = i64Ptr(14), strPtr("USD")
				}
				if err := store.Refunds.Insert(op); err != nil {
					t.Fatal(err)
				}
			}
			_, err := service.Execute(RefundInput{OrderNo: order.OrderNo, Amount: 0.67, RequestID: "new-final"}, RefundOptions{GroupID: &groupID})
			requireErrStatus(t, err, 409)
			if he := httperr.As(err); he == nil || he.Code != RefundNotStartedCode || len(gateway.calls) != 0 {
				t.Fatalf("unverified history was sent to provider: %v calls=%+v", err, gateway.calls)
			}
			if row := reloadOrder(t, store, order.OrderNo); row.Status != db.StatusPaid || row.RefundedAmount != 33 {
				t.Fatalf("unverified history altered balance: %+v", row)
			}
		})
	}
}

func TestPayPalAllocationUsesRecoveredHistoricalProviderAmounts(t *testing.T) {
	service, store, gateway, groupID, _ := newIsolationRefundService(t)
	order := insertCurrencyRefundOrder(t, store, groupID, 100, 14)
	for i := 0; i < 2; i++ {
		op := &db.RefundOperation{ID: fmt.Sprintf("legacy-%d", i), OrderNo: order.OrderNo, Amount: 33,
			ProviderAmount: i64Ptr(5), ProviderCurrency: strPtr("USD"), Status: db.RefundCompleted, TradeNo: strPtr(fmt.Sprintf("legacy-trade-%d", i))}
		if err := store.Refunds.Insert(op); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Orders.Update(order.OrderNo, map[string]any{"refundedAmount": int64(66)}); err != nil {
		t.Fatal(err)
	}
	result, err := service.Execute(RefundInput{OrderNo: order.OrderNo, Amount: 0.34, RequestID: "legacy-final"}, RefundOptions{GroupID: &groupID})
	if err != nil || len(gateway.calls) != 1 || gateway.calls[0].cents != 4 || result.ForeignRefundedAmount == nil || *result.ForeignRefundedAmount != 0.04 {
		t.Fatalf("legacy rounding was reallocated instead of preserving its actual balance: %+v, %v", result, err)
	}
}

func TestProportionalRefundAmountIsExactAtLargeCentAmounts(t *testing.T) {
	for _, amount := range []int64{1, 1<<53 + 1, math.MaxInt64 / 2, math.MaxInt64 - 1} {
		if got := proportionalRefundAmount(amount, math.MaxInt64, math.MaxInt64); got != amount {
			t.Fatalf("equal currency totals changed %d cents to %d", amount, got)
		}
	}
	if got := proportionalRefundAmount(1, 2, 3); got != 2 {
		t.Fatalf("half cent was not rounded up: %d", got)
	}
}

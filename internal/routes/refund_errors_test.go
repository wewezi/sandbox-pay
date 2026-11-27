package routes

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"sandbox-pay/internal/db"
	"sandbox-pay/internal/services"
)

type declinedRefund struct{ calls int }

func (r *declinedRefund) Refund(string, int64, string) string {
	r.calls++
	return ""
}

type acceptedPayPalRefund struct {
	calls int
	cents int64
}

func (r *acceptedPayPalRefund) Refund(_ string, cents int64, _, _ string) string {
	r.calls++
	r.cents = cents
	return "accepted-provider-refund"
}

func TestRefundRejectedBeforeDispatchCanBeCorrected(t *testing.T) {
	h := newHarness(t, nil)
	foreign, currency, capture := int64(1), "USD", "tiny-capture"
	if err := h.store.Orders.Insert(&db.PaymentOrder{ID: "tiny-refund", OrderNo: "tiny-refund",
		Amount: 100, ProductName: "refund fixture", PayMethod: "paypal", Status: db.StatusPaid,
		ExpireAt: time.Now().Add(time.Hour), GroupID: &h.groupID, ForeignAmount: &foreign,
		ForeignCurrency: &currency, ThirdPartyTradeNo: &capture}); err != nil {
		t.Fatal(err)
	}
	gateway := &acceptedPayPalRefund{}
	h.c.Refund = services.NewRefundService(h.store, h.c.Payment, nil, gateway)
	for _, body := range []map[string]any{
		{"orderNo": "tiny-refund", "amount": 1, "requestId": "corrected-request", "reason": strings.Repeat("中", 100)},
		{"orderNo": "tiny-refund", "amount": 0.01, "requestId": "corrected-request"},
	} {
		response := h.do(t, reqSpec{Method: "POST", Path: "/v1/api/admin/refund", Headers: h.auth, Body: body})
		var reply struct {
			ErrorCode string `json:"errorCode"`
		}
		if err := json.Unmarshal([]byte(response.Raw), &reply); err != nil {
			t.Fatal(err)
		}
		if response.Status != 400 || reply.ErrorCode != services.RefundNotStartedCode || gateway.calls != 0 {
			t.Fatalf("pre-dispatch rejection was unsafe to correct: status=%d reply=%+v calls=%d", response.Status, reply, gateway.calls)
		}
		operations, err := h.store.Refunds.ListByOrderNo("tiny-refund")
		if err != nil || len(operations) != 0 {
			t.Fatalf("rejected request reserved a refund: %+v %v", operations, err)
		}
	}
	response := h.do(t, reqSpec{Method: "POST", Path: "/v1/api/admin/refund", Headers: h.auth,
		Body: map[string]any{"orderNo": "tiny-refund", "amount": 1, "requestId": "corrected-request", "reason": "corrected"}})
	var reply struct {
		Data services.RefundResult `json:"data"`
	}
	if err := json.Unmarshal([]byte(response.Raw), &reply); err != nil {
		t.Fatal(err)
	}
	if response.Status != 200 || gateway.calls != 1 || gateway.cents != 1 || reply.Data.Status != "completed" ||
		reply.Data.Currency != "CNY" || reply.Data.RefundedAmount != 1 || reply.Data.ForeignCurrency != "USD" ||
		reply.Data.ForeignRefundedAmount == nil || *reply.Data.ForeignRefundedAmount != 0.01 {
		t.Fatalf("corrected full refund failed: status=%d reply=%+v calls=%d", response.Status, reply, gateway.calls)
	}
}

func TestDefinitiveRefundFailureHasStableClientReason(t *testing.T) {
	h := newHarness(t, nil)
	if err := h.store.Orders.Insert(&db.PaymentOrder{ID: "declined-refund", OrderNo: "declined-refund",
		Amount: 100, ProductName: "refund fixture", PayMethod: "alipay", Status: db.StatusPaid,
		ExpireAt: time.Now().Add(time.Hour), GroupID: &h.groupID}); err != nil {
		t.Fatal(err)
	}
	gateway := &declinedRefund{}
	h.c.Refund = services.NewRefundService(h.store, h.c.Payment, gateway, nil)
	for _, status := range []int{400, 409} {
		response := h.do(t, reqSpec{Method: "POST", Path: "/v1/api/admin/refund", Headers: h.auth,
			Body: map[string]any{"orderNo": "declined-refund", "amount": 1, "requestId": "same-refund"}})
		var body struct {
			Code      int    `json:"code"`
			ErrorCode string `json:"errorCode"`
		}
		if err := json.Unmarshal([]byte(response.Raw), &body); err != nil {
			t.Fatal(err)
		}
		if response.Status != status || body.Code != status || body.ErrorCode != "REFUND_FAILED" {
			t.Fatalf("failure lost client reason: status=%d %+v", response.Status, body)
		}
	}
	if gateway.calls != 1 {
		t.Fatal("failed request ID was dispatched again")
	}
}

package routes

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"sandbox-pay/internal/db"
	"sandbox-pay/internal/services"
)

type recoveryPayPalTransport func(*http.Request) (*http.Response, error)

func (f recoveryPayPalTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPayPalCallbackRecoversExpiredPaymentWithoutCapture(t *testing.T) {
	h := newHarness(t, map[string]string{"PAYPAL_CLIENT_ID": "recovery-client", "PAYPAL_CLIENT_SECRET": "recovery-secret"})
	created, err := h.c.Payment.CreateOrder(services.OrderCaller{GroupID: h.groupID}, services.CreateOrderInput{Amount: 100, ProductName: "expired capture", PayMethod: "paypal"})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.store.Orders.BindProviderOrder(created.OrderNo, "PP-ROUTE-RECOVERY", .14, 1400, "USD"); err != nil {
		t.Fatal(err)
	}
	if err := h.store.Orders.Update(created.OrderNo, map[string]any{"status": db.StatusExpired, "expireAt": time.Now().Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	originalTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = originalTransport })
	queries, captures := 0, 0
	http.DefaultTransport = recoveryPayPalTransport(func(r *http.Request) (*http.Response, error) {
		var result any
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/oauth2/token":
			result = map[string]any{"access_token": "route-recovery-token", "token_type": "Bearer", "expires_in": 3600}
		case r.Method == http.MethodGet && r.URL.Path == "/v2/checkout/orders/PP-ROUTE-RECOVERY":
			queries++
			result = map[string]any{
				"id": "PP-ROUTE-RECOVERY", "status": "COMPLETED", "purchase_units": []any{map[string]any{
					"reference_id": created.OrderNo, "payments": map[string]any{"captures": []any{map[string]any{
						"id": "CAP-ROUTE-RECOVERY", "status": "COMPLETED", "amount": map[string]string{"currency_code": "USD", "value": "14.00"},
					}}},
				}},
			}
		default:
			captures++
			return nil, fmt.Errorf("unexpected provider mutation in expiry recovery")
		}
		body, err := json.Marshal(result)
		if err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
	})
	callback := "/v1/api/paypal/callback?orderNo=" + url.QueryEscape(created.OrderNo) + "&token=PP-ROUTE-RECOVERY"
	for attempt := 0; attempt < 2; attempt++ {
		response := h.do(t, reqSpec{Method: http.MethodGet, Path: callback})
		location, err := url.Parse(response.Header.Get("Location"))
		if err != nil || response.Status != http.StatusFound || location.Query().Get("status") != "success" {
			t.Fatalf("expired provider return did not recover: status=%d location=%s error=%v", response.Status, response.Header.Get("Location"), err)
		}
	}
	stored, err := h.store.Orders.FindByOrderNo(created.OrderNo, false)
	if err != nil || stored.Status != db.StatusPaid || stored.ThirdPartyTradeNo == nil || *stored.ThirdPartyTradeNo != "CAP-ROUTE-RECOVERY" || queries != 1 || captures != 0 {
		t.Fatalf("provider callback recovery: order=%+v queries=%d captures=%d error=%v", stored, queries, captures, err)
	}
}

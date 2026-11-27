package gateways

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/smartwalle/alipay/v3"

	"sandbox-pay/internal/config"
	"sandbox-pay/internal/db"
	"sandbox-pay/internal/httpclient"
	"sandbox-pay/internal/money"
	"sandbox-pay/internal/services"
)

func verifiedAlipayFixture(t *testing.T) (*Alipay, *rsa.PrivateKey) {
	t.Helper()
	store, err := db.Open(filepath.Join(t.TempDir(), "late-alipay.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	publicDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Map{
		"ALIPAY_APP_ID": "late-payment-test", "ALIPAY_SERVER_URL": "https://alipay.test.invalid/gateway.do",
		"ALIPAY_PRIVATE_KEY": string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})),
		"ALIPAY_PUBLIC_KEY":  string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: publicDER})),
		"FEE_RATE_ALIPAY":    "0.03", "CHANNEL_COST_ALIPAY": "0.01",
	}
	payments := services.NewPaymentService(store, services.NewNotifyService(store.Notifies, httpclient.New()), services.NewFeeCalculator(cfg))
	return NewAlipay(cfg, store, payments), key
}

func alipayRecoveryOrder(t *testing.T, store *db.Store, number string, status int) *db.PaymentOrder {
	t.Helper()
	notifyURL, secret := "https://merchant.example/notify", "late-payment-test-signing-secret"
	order := &db.PaymentOrder{
		ID: number, OrderNo: number, Amount: 1000, ProductName: "late payment", PayMethod: "alipay", Status: status,
		CreatedAt: time.Now().Add(-2 * time.Hour), ExpireAt: time.Now().Add(-time.Hour),
		NotifyURL: &notifyURL, SigningSecret: &secret, SignatureVersion: 2,
	}
	if err := store.Orders.Insert(order); err != nil {
		t.Fatal(err)
	}
	return order
}

func alipayRecoverySignature(t *testing.T, key *rsa.PrivateKey, data []byte) string {
	t.Helper()
	sum := sha256.Sum256(data)
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(sig)
}

func signedAlipayRecoveryParams(t *testing.T, key *rsa.PrivateKey, number, trade, amount string) map[string]string {
	t.Helper()
	params := map[string]string{
		"app_id": "late-payment-test", "out_trade_no": number, "trade_no": trade,
		"total_amount": amount, "trade_status": "TRADE_SUCCESS", "sign_type": "RSA2",
	}
	keys := make([]string, 0, len(params))
	for key := range params {
		if key != "sign_type" {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+params[key])
	}
	params["sign"] = alipayRecoverySignature(t, key, []byte(strings.Join(parts, "&")))
	return params
}

func TestAlipaySignedLatePaymentAndDuplicate(t *testing.T) {
	a, key := verifiedAlipayFixture(t)
	order := alipayRecoveryOrder(t, a.store, "PAY-LATE-ALIPAY", db.StatusPending)
	if count, err := a.store.Orders.ExpirePending(1); err != nil || count != 1 {
		t.Fatalf("expiry did not close the order: count=%d error=%v", count, err)
	}
	params := signedAlipayRecoveryParams(t, key, order.OrderNo, "ALIPAY-LATE-TRADE", "10.00")
	for attempt := 0; attempt < 2; attempt++ {
		if ack, err := a.HandleNotify(params); err != nil || ack != "success" {
			t.Fatalf("verified late callback: ack=%q error=%v", ack, err)
		}
	}
	stored, err := a.store.Orders.FindByOrderNo(order.OrderNo, false)
	if err != nil || stored.Status != db.StatusPaid || stored.ThirdPartyTradeNo == nil || *stored.ThirdPartyTradeNo != "ALIPAY-LATE-TRADE" ||
		stored.PayAt == nil || stored.Fee != 30 || stored.ChannelCost != 10 || stored.SettleAmount != 970 {
		t.Fatalf("late callback did not settle its verified payment: order=%+v error=%v", stored, err)
	}
	if count, err := a.store.Notifies.Count(); err != nil || count != 1 {
		t.Fatalf("late callback replay created %d events: %v", count, err)
	}
}

func TestAlipayLatePaymentRejectsInvalidProof(t *testing.T) {
	for _, test := range []struct {
		name, amount, trade string
		tamper              bool
	}{
		{name: "wrong amount", amount: "9.00", trade: "TRADE"},
		{name: "fractional cent", amount: "10.001", trade: "TRADE"},
		{name: "missing transaction", amount: "10.00"},
		{name: "invalid signature", amount: "10.00", trade: "TRADE", tamper: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			a, key := verifiedAlipayFixture(t)
			order := alipayRecoveryOrder(t, a.store, "PAY-INVALID-LATE", db.StatusExpired)
			params := signedAlipayRecoveryParams(t, key, order.OrderNo, test.trade, test.amount)
			if test.tamper {
				params["trade_no"] = "TAMPERED"
			}
			if ack, err := a.HandleNotify(params); err != nil || ack != "failure" {
				t.Fatalf("invalid callback accepted: ack=%q error=%v", ack, err)
			}
			stored, _ := a.store.Orders.FindByOrderNo(order.OrderNo, false)
			if stored.Status != db.StatusExpired || stored.PayAt != nil || stored.ThirdPartyTradeNo != nil {
				t.Fatalf("invalid callback changed the expired order: %+v", stored)
			}
		})
	}
}

func TestAlipayLatePaymentPreservesRefundAndTradeUniqueness(t *testing.T) {
	for _, status := range []int{db.StatusRefunding, db.StatusRefunded} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			a, key := verifiedAlipayFixture(t)
			order := alipayRecoveryOrder(t, a.store, "PAY-REFUND-LATE", status)
			refunded := int64(400)
			if status == db.StatusRefunded {
				refunded = 1000
			}
			if err := a.store.Orders.Update(order.OrderNo, map[string]any{"thirdPartyTradeNo": "ORIGINAL-TRADE", "refundedAmount": refunded}); err != nil {
				t.Fatal(err)
			}
			if ack, err := a.HandleNotify(signedAlipayRecoveryParams(t, key, order.OrderNo, "ORIGINAL-TRADE", "10.00")); err != nil || ack != "success" {
				t.Fatalf("original callback after refund: ack=%q error=%v", ack, err)
			}
			stored, _ := a.store.Orders.FindByOrderNo(order.OrderNo, false)
			if stored.Status != status || stored.RefundedAmount != refunded {
				t.Fatalf("late callback reopened a refund: %+v", stored)
			}
			if count, err := a.store.Notifies.Count(); err != nil || count != 0 {
				t.Fatalf("refund callback replay created payment events: count=%d error=%v", count, err)
			}
		})
	}
	a, key := verifiedAlipayFixture(t)
	first := alipayRecoveryOrder(t, a.store, "PAY-FIRST-LATE", db.StatusExpired)
	second := alipayRecoveryOrder(t, a.store, "PAY-SECOND-LATE", db.StatusExpired)
	if ack, err := a.HandleNotify(signedAlipayRecoveryParams(t, key, first.OrderNo, "SAME-PROVIDER-TRADE", "10.00")); err != nil || ack != "success" {
		t.Fatalf("first callback: ack=%q error=%v", ack, err)
	}
	if ack, err := a.HandleNotify(signedAlipayRecoveryParams(t, key, second.OrderNo, "SAME-PROVIDER-TRADE", "10.00")); err != nil || ack != "failure" {
		t.Fatalf("same transaction settled two orders: ack=%q error=%v", ack, err)
	}
	stored, _ := a.store.Orders.FindByOrderNo(second.OrderNo, false)
	if stored.Status != db.StatusExpired || stored.ThirdPartyTradeNo != nil {
		t.Fatalf("duplicate transaction was not rolled back: %+v", stored)
	}
}

func TestAlipayExpiredCashierUsesVerifiedQueryOnly(t *testing.T) {
	for _, validSignature := range []bool{true, false} {
		t.Run(fmt.Sprint(validSignature), func(t *testing.T) {
			a, key := verifiedAlipayFixture(t)
			order := alipayRecoveryOrder(t, a.store, "PAY-QUERY-LATE", db.StatusExpired)
			sdk, err := a.client()
			if err != nil {
				t.Fatal(err)
			}
			queries := 0
			alipay.WithHTTPClient(&http.Client{Transport: alipayQueryTransport(func(r *http.Request) (*http.Response, error) {
				queries++
				if err := r.ParseForm(); err != nil || r.Form.Get("method") != "alipay.trade.query" {
					t.Fatal("expired cashier issued a mutating provider request")
				}
				biz, err := json.Marshal(map[string]string{"code": "10000", "out_trade_no": order.OrderNo, "trade_no": "QUERY-VERIFIED-TRADE", "trade_status": "TRADE_SUCCESS", "total_amount": "10.00"})
				if err != nil {
					t.Fatal(err)
				}
				sign := alipayRecoverySignature(t, key, biz)
				if !validSignature {
					biz = []byte(strings.ReplaceAll(string(biz), "QUERY-VERIFIED-TRADE", "QUERY-TAMPERED-TRADE"))
				}
				encodedSign, _ := json.Marshal(sign)
				body, _ := json.Marshal(map[string]json.RawMessage{"alipay_trade_query_response": biz, "sign": encodedSign})
				return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(body)))}, nil
			})})(sdk)
			cashier := NewNativePay(a.cfg, a.store, a.payments, a)
			info, err := cashier.GetCashierInfo(order.OrderNo, "https://merchant.example")
			if err != nil || queries != 1 {
				t.Fatalf("expired cashier query: info=%+v queries=%d error=%v", info, queries, err)
			}
			wantStatus := "expired"
			if validSignature {
				wantStatus = "paid"
			}
			if info.Status != wantStatus || len(info.AvailableChannels) != 0 || info.PaymentInfo != nil {
				t.Fatalf("unverified or closed order offered a payment action: %+v", info)
			}
		})
	}
}

func TestPayPalExpiredRecoveryQueriesPreviouslyCompletedCapture(t *testing.T) {
	for _, test := range []struct {
		name               string
		status             int
		cnyCents, usdCents int64
	}{
		{name: "expired", status: db.StatusExpired, cnyCents: 10000, usdCents: 1400},
		{name: "deadline passed", status: db.StatusPending, cnyCents: 10000, usdCents: 1400},
		{name: "legacy captured minimum", status: db.StatusExpired, cnyCents: 1, usdCents: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			queries, captures := 0, 0
			p := testPayPalGateway(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/oauth2/token" {
					writePayPalToken(t, w, r, 1)
					return
				}
				if r.Method != http.MethodGet || r.URL.Path != "/v2/checkout/orders/PP-LATE" {
					captures++
					t.Error("expired order issued a payment mutation")
				}
				queries++
				writePayPalJSON(t, w, map[string]any{
					"id": "PP-LATE", "status": "COMPLETED", "purchase_units": []any{map[string]any{
						"reference_id": "PAY-LATE", "payments": map[string]any{"captures": []any{map[string]any{
							"id": "CAP-LATE", "status": "COMPLETED", "amount": map[string]string{"currency_code": "USD", "value": money.ToYuanString(test.usdCents)},
						}}},
					}},
				})
			})
			insertPayPalOrder(t, p, "PAY-LATE")
			if err := p.store.Orders.Update("PAY-LATE", map[string]any{"amount": test.cnyCents}); err != nil {
				t.Fatal(err)
			}
			if err := p.store.Orders.BindProviderOrder("PAY-LATE", "PP-LATE", .14, test.usdCents, "USD"); err != nil {
				t.Fatal(err)
			}
			if err := p.store.Orders.Update("PAY-LATE", map[string]any{"status": test.status, "expireAt": time.Now().Add(-time.Hour)}); err != nil {
				t.Fatal(err)
			}
			if _, err := p.CreateOrder("PAY-LATE", "https://merchant.example"); err == nil {
				t.Fatal("expired order created or reissued a provider payment")
			}
			for attempt := 0; attempt < 2; attempt++ {
				result, err := p.CaptureOrder("PAY-LATE", "PP-LATE")
				if err != nil || !result.Success || result.CaptureID == nil || *result.CaptureID != "CAP-LATE" {
					t.Fatalf("completed capture did not recover: result=%+v error=%v", result, err)
				}
			}
			if queries != 1 || captures != 0 {
				t.Fatalf("recovery/replay contacted provider incorrectly: queries=%d mutations=%d", queries, captures)
			}
			requirePayPalOrderStatus(t, p, "PAY-LATE", db.StatusPaid)
		})
	}
}

func TestPayPalExpiredRecoveryNeverCapturesApprovedOrder(t *testing.T) {
	requests := 0
	p := testPayPalGateway(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/oauth2/token" {
			writePayPalToken(t, w, r, 1)
			return
		}
		requests++
		if r.Method != http.MethodGet {
			t.Error("approved order was captured after expiry")
		}
		writePayPalJSON(t, w, map[string]any{"id": "PP-LATE", "status": "APPROVED"})
	})
	insertPayPalOrder(t, p, "PAY-LATE")
	if err := p.store.Orders.BindProviderOrder("PAY-LATE", "PP-LATE", .14, 1400, "USD"); err != nil {
		t.Fatal(err)
	}
	if err := p.store.Orders.Update("PAY-LATE", map[string]any{"status": db.StatusExpired, "expireAt": time.Now().Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if result, err := p.CaptureOrder("PAY-LATE", "PP-OTHER"); err != nil || result.Success || requests != 0 {
		t.Fatalf("cross-order token contacted provider: result=%+v requests=%d error=%v", result, requests, err)
	}
	if result, err := p.CaptureOrder("PAY-LATE", "PP-LATE"); err != nil || result.Success || requests != 1 {
		t.Fatalf("approved order was recovered as paid: result=%+v requests=%d error=%v", result, requests, err)
	}
	requirePayPalOrderStatus(t, p, "PAY-LATE", db.StatusExpired)
}

func TestPayPalLateQueryRejectsMismatchedCapture(t *testing.T) {
	for _, test := range []struct {
		name, reference, currency, value string
	}{
		{name: "wrong order", reference: "PAY-OTHER", currency: "USD", value: "14.00"},
		{name: "wrong amount", reference: "PAY-LATE", currency: "USD", value: "13.99"},
		{name: "wrong currency", reference: "PAY-LATE", currency: "CNY", value: "14.00"},
	} {
		t.Run(test.name, func(t *testing.T) {
			p := testPayPalGateway(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/oauth2/token" {
					writePayPalToken(t, w, r, 1)
					return
				}
				if r.Method != http.MethodGet {
					t.Error("late reconciliation issued a capture")
				}
				writePayPalJSON(t, w, map[string]any{
					"id": "PP-LATE", "status": "COMPLETED", "purchase_units": []any{map[string]any{
						"reference_id": test.reference, "payments": map[string]any{"captures": []any{map[string]any{
							"id": "CAP-LATE", "status": "COMPLETED", "amount": map[string]string{"currency_code": test.currency, "value": test.value},
						}}},
					}},
				})
			})
			insertPayPalOrder(t, p, "PAY-LATE")
			if err := p.store.Orders.BindProviderOrder("PAY-LATE", "PP-LATE", .14, 1400, "USD"); err != nil {
				t.Fatal(err)
			}
			if err := p.store.Orders.Update("PAY-LATE", map[string]any{"status": db.StatusExpired, "expireAt": time.Now().Add(-time.Hour)}); err != nil {
				t.Fatal(err)
			}
			if result, err := p.CaptureOrder("PAY-LATE", "PP-LATE"); err != nil || result.Success {
				t.Fatalf("mismatched capture recovered: result=%+v error=%v", result, err)
			}
			requirePayPalOrderStatus(t, p, "PAY-LATE", db.StatusExpired)
		})
	}
}

func TestPayPalExpiryDuringOAuthBlocksPaymentMutation(t *testing.T) {
	for _, operation := range []string{"create", "capture"} {
		t.Run(operation, func(t *testing.T) {
			mutations := 0
			var p *PayPal
			p = testPayPalGateway(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/oauth2/token" {
					if err := p.store.Orders.Update("PAY-WINDOW", map[string]any{"status": db.StatusExpired, "expireAt": time.Now().Add(-time.Hour)}); err != nil {
						t.Error(err)
					}
					writePayPalToken(t, w, r, 1)
					return
				}
				if r.Method != http.MethodGet {
					mutations++
				}
				writePayPalJSON(t, w, map[string]string{"id": "PP-WINDOW", "status": "APPROVED"})
			})
			insertPayPalOrder(t, p, "PAY-WINDOW")
			if operation == "capture" {
				if err := p.store.Orders.BindProviderOrder("PAY-WINDOW", "PP-WINDOW", .14, 1400, "USD"); err != nil {
					t.Fatal(err)
				}
				if result, err := p.CaptureOrder("PAY-WINDOW", "PP-WINDOW"); err != nil || result.Success {
					t.Fatalf("expired during OAuth: result=%+v error=%v", result, err)
				}
			} else if _, err := p.CreateOrder("PAY-WINDOW", "https://merchant.example"); err == nil {
				t.Fatal("creation succeeded after the payment window closed")
			}
			if mutations != 0 {
				t.Fatalf("expiry during OAuth issued %d mutating requests", mutations)
			}
			requirePayPalOrderStatus(t, p, "PAY-WINDOW", db.StatusExpired)
		})
	}
}

func TestExpiredNativePaymentRemainsClosed(t *testing.T) {
	for _, status := range []int{db.StatusPending, db.StatusExpired} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			store, err := db.Open(filepath.Join(t.TempDir(), "native-expiry.db"), "")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = store.Close() })
			payment := services.NewPaymentService(store, nil, services.NewFeeCalculator(config.Map{}))
			order := &db.PaymentOrder{ID: "native", OrderNo: "PAY-EXPIRED-NATIVE", Amount: 1000, PayMethod: "native", Status: status, ExpireAt: time.Now().Add(-time.Hour)}
			if err := store.Orders.Insert(order); err != nil {
				t.Fatal(err)
			}
			cashier := NewNativePay(config.Map{}, store, payment, nil)
			if _, err := cashier.ConfirmPayment(order.OrderNo, "NATIVE-TRADE", "wallet-user", "wallet-password"); err == nil {
				t.Fatal("expired native order accepted manual confirmation")
			}
			trade := "NATIVE-TRADE"
			if result, err := payment.MarkPaidForChannel("native", order.OrderNo, &trade, 1000, "CNY"); err == nil && result.Status == db.StatusPaid {
				t.Fatal("native state transition bypassed its expired payment window")
			}
			stored, err := store.Orders.FindByOrderNo(order.OrderNo, false)
			if err != nil || stored.Status != status || stored.PayAt != nil || stored.ThirdPartyTradeNo != nil {
				t.Fatalf("native expiry guard changed the closed receipt: order=%+v error=%v", stored, err)
			}
		})
	}
}

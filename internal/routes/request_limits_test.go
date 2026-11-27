package routes

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"sandbox-pay/internal/httpx"
	"sandbox-pay/internal/services"
)

type trackedBody struct{ reads int }

func (body *trackedBody) Read([]byte) (int, error) {
	body.reads++
	return 0, io.EOF
}

func TestLoginRateLimitRunsBeforeReadingRequestBody(t *testing.T) {
	h := newHarness(t, nil)
	ip := h.nextIP()
	for i := 0; i < 5; i++ {
		response := h.do(t, reqSpec{Method: "POST", Path: "/v1/api/auth/login", IP: ip, Body: map[string]any{}})
		if response.Status != 400 {
			t.Fatalf("unexpected initial login status: %d", response.Status)
		}
	}
	body := &trackedBody{}
	request := httptest.NewRequest("POST", "/v1/api/auth/login", body)
	request.RemoteAddr = ip + ":12345"
	recorder := httptest.NewRecorder()
	h.handler.ServeHTTP(recorder, request)
	if recorder.Code != 429 || body.reads != 0 {
		t.Fatalf("rate-limited login read body: status=%d reads=%d", recorder.Code, body.reads)
	}
}

func TestPublicAPIRoutesRejectOversizedBodies(t *testing.T) {
	h := newHarness(t, nil)
	for _, path := range []string{"/v1/api/auth/login", "/v1/api/gateway/pay", "/v1/api/alipay/notify"} {
		request := httptest.NewRequest("POST", path, strings.NewReader(strings.Repeat("x", int(httpx.MaxRequestBodyBytes)+1)))
		request.RemoteAddr = h.nextIP() + ":12345"
		request.Header.Set("Authorization", h.groupAuth["Authorization"])
		recorder := httptest.NewRecorder()
		h.handler.ServeHTTP(recorder, request)
		var response struct {
			Code      int    `json:"code"`
			ErrorCode string `json:"errorCode"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		if recorder.Code != 413 || response.Code != 413 || response.ErrorCode != "REQUEST_TOO_LARGE" {
			t.Fatalf("route %s did not enforce the shared body limit: %d %+v", path, recorder.Code, response)
		}
	}
	logs, err := h.c.Usage.GetLogs(services.UsageLogOpts{PageSize: "10"})
	if err != nil || logs.Total != 1 || logs.Items[0].StatusCode != 413 {
		t.Fatalf("gateway body rejection was not recorded: %+v %v", logs, err)
	}
}

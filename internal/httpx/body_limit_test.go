package httpx

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRequestBodyLimitRejectsKnownAndStreamedOversize(t *testing.T) {
	for _, knownLength := range []bool{true, false} {
		t.Run(fmt.Sprint(knownLength), func(t *testing.T) {
			called := false
			handler := LimitRequestBody(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
			request := httptest.NewRequest("POST", "/auth/login", strings.NewReader(strings.Repeat("x", int(MaxRequestBodyBytes)+1)))
			if !knownLength {
				request.ContentLength = -1
				request.TransferEncoding = []string{"chunked"}
			}
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)
			var response struct {
				ErrorCode string `json:"errorCode"`
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if recorder.Code != 413 || response.ErrorCode != "REQUEST_TOO_LARGE" || called {
				t.Fatalf("status=%d reason=%s handlerCalled=%t", recorder.Code, response.ErrorCode, called)
			}
		})
	}
}

func TestRequestBodyLimitPreservesAllowedBody(t *testing.T) {
	payload := strings.Repeat("x", int(MaxRequestBodyBytes))
	handler := LimitRequestBody(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil || string(data) != payload {
			t.Fatalf("allowed body changed: length=%d err=%v", len(data), err)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest("POST", "/", strings.NewReader(payload)))
	if recorder.Code != http.StatusNoContent {
		t.Fatal(recorder.Code)
	}
}

func TestSlowRequestBodyStopsBeforeHandler(t *testing.T) {
	called := make(chan struct{}, 1)
	server := httptest.NewUnstartedServer(LimitRequestBody(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called <- struct{}{} })))
	server.Config.ReadTimeout = 200 * time.Millisecond
	server.Start()
	defer server.Close()
	connection, err := net.DialTimeout("tcp", server.Listener.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	if err := connection.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(connection, "POST /auth/login HTTP/1.1\r\nHost: localhost\r\nContent-Length: 2\r\n\r\n{"); err != nil {
		t.Fatal(err)
	}
	response, err := http.ReadResponse(bufio.NewReader(connection), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusRequestTimeout {
		t.Fatalf("slow request status = %d", response.StatusCode)
	}
	select {
	case <-called:
		t.Fatal("timed-out request reached the handler")
	default:
	}
}

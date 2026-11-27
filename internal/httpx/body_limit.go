package httpx

import (
	"bytes"
	"errors"
	"io"
	"net"
	"net/http"
)

const MaxRequestBodyBytes int64 = 1 << 20

// LimitRequestBody 在业务处理前限制 JSON 和表单正文大小。
// 未提供 Content-Length 的流式请求也受同一上限约束。
func LimitRequestBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength > MaxRequestBodyBytes {
			writeErrorBody(w, r, http.StatusRequestEntityTooLarge, "请求内容过大", "REQUEST_TOO_LARGE")
			return
		}
		if r.Body == nil || r.Body == http.NoBody {
			next.ServeHTTP(w, r)
			return
		}
		limited := http.MaxBytesReader(w, r.Body, MaxRequestBodyBytes)
		body, err := io.ReadAll(limited)
		if err != nil {
			var sizeErr *http.MaxBytesError
			var timeout net.Error
			switch {
			case errors.As(err, &sizeErr):
				writeErrorBody(w, r, http.StatusRequestEntityTooLarge, "请求内容过大", "REQUEST_TOO_LARGE")
			case errors.As(err, &timeout) && timeout.Timeout():
				writeErrorBody(w, r, http.StatusRequestTimeout, "读取请求超时", "REQUEST_TIMEOUT")
			default:
				writeErrorBody(w, r, http.StatusBadRequest, "无法读取请求内容")
			}
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		next.ServeHTTP(w, r)
	})
}

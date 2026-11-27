package httpx

import (
	"fmt"
	"net/http"
	"runtime/debug"
	"strconv"
	"time"

	"sandbox-pay/internal/httperr"
	"sandbox-pay/internal/logger"
)

var errorLogger = logger.New("ExceptionFilter")

// Handler 返回 error 即进入统一错误信封。
type Handler func(w http.ResponseWriter, r *http.Request) error

// H 统一处理业务错误和 panic，不向客户端返回调用栈。
func H(h Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				errorLogger.Error(
					"Http Status: 500 Error Message: "+strconv.Quote(panicText(rec)),
					string(debug.Stack()),
				)
				writeErrorBody(w, r, http.StatusInternalServerError, "Internal server error")
			}
		}()
		if err := h(w, r); err != nil {
			writeError(w, r, err)
		}
	}
}

func panicText(v any) string {
	switch t := v.(type) {
	case error:
		return t.Error()
	case string:
		return t
	default:
		return fmt.Sprintf("%v", v)
	}
}

// writeError 保留业务状态和消息，隐藏非业务错误的内部细节。
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	status := http.StatusInternalServerError
	message := "Internal server error"
	code := ""
	if he := httperr.As(err); he != nil {
		status = he.Status
		message = he.Message
		code = he.Code
	}

	stack := ""
	if status >= http.StatusInternalServerError {
		stack = err.Error()
	}
	errorLogger.Error(
		"Http Status: "+strconv.Itoa(status)+" Error Message: "+strconv.Quote(err.Error()),
		stack,
	)
	writeErrorBody(w, r, status, message, code)
}

// writeErrorBody 输出统一错误响应，保留 message、msg 兼容字段。
func writeErrorBody(w http.ResponseWriter, r *http.Request, status int, message string, codes ...string) {
	bindUsageError(r.Context(), status, message)
	body := map[string]any{
		"statusCode":    status,
		"code":          status,
		"timestamp":     time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
		"path":          r.URL.Path,
		"message":       message,
		"msg":           message,
		"correlationId": CorrelationID(r.Context()),
	}
	if len(codes) > 0 && codes[0] != "" {
		body["errorCode"] = codes[0]
	}
	writeJSON(w, status, body)
}

// WriteNotFound 404：统一成同一套信封。
func WriteNotFound(w http.ResponseWriter, r *http.Request) {
	writeErrorBody(w, r, http.StatusNotFound, "Cannot "+r.Method+" "+r.URL.Path)
}

// WriteMethodNotAllowed 路径存在，但不支持请求方法。
func WriteMethodNotAllowed(w http.ResponseWriter, r *http.Request) {
	writeErrorBody(w, r, http.StatusMethodNotAllowed, "Method not allowed")
}

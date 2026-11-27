package httpx

import (
	"net/http"
	"net/url"
	"strings"
)

// CSP 允许二维码图片和 HTTPS 支付表单，脚本与样式仅加载同源文件。
// 页面不使用内联脚本或样式，支付宝表单中的脚本由前端移除。
const csp = "default-src 'self'; " +
	"script-src 'self'; " +
	"style-src 'self'; " +
	"img-src 'self' data: https://api.qrserver.com; " +
	"connect-src 'self'; " +
	"form-action 'self' https:; " +
	"object-src 'none'; " +
	"base-uri 'self'; " +
	"font-src 'self' https: data:; " +
	"frame-ancestors 'self'; " +
	"script-src-attr 'none'"

var securityHeaders = map[string]string{
	"Content-Security-Policy":           csp,
	"Cross-Origin-Resource-Policy":      "same-origin",
	"Origin-Agent-Cluster":              "?1",
	"Referrer-Policy":                   "no-referrer",
	"Strict-Transport-Security":         "max-age=31536000; includeSubDomains",
	"X-Content-Type-Options":            "nosniff",
	"X-DNS-Prefetch-Control":            "off",
	"X-Download-Options":                "noopen",
	"X-Frame-Options":                   "SAMEORIGIN",
	"X-Permitted-Cross-Domain-Policies": "none",
	"X-XSS-Protection":                  "0",
}

// Correlation 在业务处理前设置请求关联 ID，并写入响应头。
func Correlation(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, id := WithCorrelation(r.Context(), r.Header.Get("X-Correlation-ID"))
		w.Header().Set("X-Correlation-ID", id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// SecurityHeaders 在业务处理前设置安全响应头。
// 不启用 COOP/COEP，以兼容第三方收银台流程。
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for k, v := range securityHeaders {
			w.Header().Set(k, v)
		}
		next.ServeHTTP(w, r)
	})
}

// IsCorsAllowed 只放行 localhost（任意端口）和 *.we29.cn。
func IsCorsAllowed(origin string) bool {
	// 服务端调用可能没有 Origin。
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	host := u.Hostname()
	return host == "localhost" ||
		host == "127.0.0.1" ||
		strings.HasSuffix(host, ".we29.cn") ||
		host == "we29.cn"
}

const (
	allowedMethods = "GET, POST, PUT, DELETE, PATCH, OPTIONS"
	allowedHeaders = "Content-Type, Authorization, X-Request-Id"
)

// CORS 预检直接回，不进业务 handler。
func CORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		allowed := IsCorsAllowed(origin)

		if r.Method == http.MethodOptions {
			if !allowed {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			if origin != "" {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Credentials", "true")
			}
			w.Header().Set("Access-Control-Allow-Methods", allowedMethods)
			w.Header().Set("Access-Control-Allow-Headers", allowedHeaders)
			w.Header().Set("Access-Control-Max-Age", "86400")
			w.WriteHeader(http.StatusNoContent)
			return
		}

		if allowed && origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		}
		next.ServeHTTP(w, r)
	})
}

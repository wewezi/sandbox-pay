package httpx

import (
	"net/http"
	"strings"

	"sandbox-pay/internal/config"
	"sandbox-pay/internal/db"
	"sandbox-pay/internal/httperr"
	"sandbox-pay/internal/jwt"
)

// AccessCookie 是 HttpOnly 会话 Cookie 的名称。
const AccessCookie = "sandbox_pay_access_token"

// bearerToken 保留凭证原值，忽略 Bearer 方案名称的大小写。
func bearerToken(auth string) string {
	parts := strings.Fields(auth)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return parts[1]
}

// APIKeyLookupRepo 提供令牌校验及使用时间更新。
type APIKeyLookupRepo interface {
	FindActiveByKey(key string) (*db.ActiveKeyHit, error)
	Touch(id int64) error
}

// userFromPayload 从 JWT payload 组装 JwtUser（sub/username/role）。
func userFromPayload(payload map[string]any) *JwtUser {
	u := &JwtUser{}
	if sub, ok := payload["sub"]; ok {
		u.UserID = sub
	}
	if name, ok := payload["username"].(string); ok {
		u.Username = name
	}
	if role, ok := payload["role"].(string); ok {
		u.Role = role
	}
	return u
}

// SessionValidator 校验 JWT 对应的用户会话。
type SessionValidator func(map[string]any) (*JwtUser, error)

// RequestToken 优先读取 Bearer 凭证，再读取会话 Cookie。
func RequestToken(r *http.Request) string {
	token := bearerToken(r.Header.Get("Authorization"))
	if token == "" {
		if cookie, err := r.Cookie(AccessCookie); err == nil {
			token = cookie.Value
		}
	}
	return token
}

// RequireAuth 校验 JWT 并执行用户会话检查。
func RequireAuth(cfg config.Config, validators ...SessionValidator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token := RequestToken(r)
			if token == "" {
				writeError(w, r, httperr.Unauthorized())
				return
			}

			payload := jwt.Verify(token, cfg.Get("JWT_SECRET"))
			if payload == nil {
				writeError(w, r, httperr.Unauthorized())
				return
			}

			user := userFromPayload(payload)
			if len(validators) != 0 {
				var err error
				user, err = validators[0](payload)
				if err != nil {
					writeError(w, r, err)
					return
				}
				if user == nil {
					writeError(w, r, httperr.Unauthorized())
					return
				}
			}
			ctx := WithUser(r.Context(), user)
			if id, ok := payload["jti"].(string); ok {
				ctx = WithSessionID(ctx, id)
			}
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// RequireSandbox 沙箱开关。ENABLE_SANDBOX 不为 true 时挡掉演示接口。
func RequireSandbox(cfg config.Config) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !config.Bool(cfg, "ENABLE_SANDBOX") {
				writeError(w, r, httperr.Forbidden("沙箱接口已关闭"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireAPIKey 校验 Bearer 令牌及所属项目的启用状态。
// 项目限制数据访问范围，回调使用独立 WebhookSecret；令牌通过 HTTPS 传输。
func RequireAPIKey(repo APIKeyLookupRepo) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rawKey := bearerToken(r.Header.Get("Authorization"))
			if rawKey == "" {
				writeError(w, r, httperr.Unauthorized("缺少 API Key，请带上 Authorization: Bearer <apiKey>"))
				return
			}

			hit, err := repo.FindActiveByKey(rawKey)
			if err != nil {
				writeError(w, r, err)
				return
			}
			if hit == nil {
				writeError(w, r, httperr.Unauthorized("无效的 API Key，或该 Key / 分组已停用"))
				return
			}

			// 刷新 lastUsedAt，失败不影响鉴权
			_ = repo.Touch(hit.Key.ID)
			BindUsageAPIKey(r.Context(), hit.Group, hit.Key)

			ctx := WithGroup(r.Context(), hit.Group)
			ctx = WithAPIKey(ctx, hit.Key)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

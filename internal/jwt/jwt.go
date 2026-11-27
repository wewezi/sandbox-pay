// Package jwt 提供 JWT 签发与校验，仅接受 HS256 算法。
package jwt

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

func b64url(input []byte) string {
	return base64.RawURLEncoding.EncodeToString(input)
}

func b64urlDecode(input string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(input, "="))
}

func computeSig(data, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(data))
	return b64url(mac.Sum(nil))
}

// ParseExpiresIn 把 "1440m" / "24h" / "3600" 这类写法解析成秒。
// 认不出来的按秒当数字读，读不出来回落到 24 小时。
func ParseExpiresIn(value string) int {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return 86400
	}
	i := 0
	for i < len(raw) && raw[i] >= '0' && raw[i] <= '9' {
		i++
	}
	if i == 0 {
		return 86400
	}
	n, err := strconv.Atoi(raw[:i])
	if err != nil || n <= 0 {
		return 86400
	}
	factor := 1
	if i < len(raw) {
		if i+1 != len(raw) {
			return 86400
		}
		factor = map[byte]int{'s': 1, 'm': 60, 'h': 3600, 'd': 86400}[raw[i]]
		if factor == 0 {
			return 86400
		}
	}
	if n > int(^uint(0)>>1)/factor {
		return 86400
	}
	return n * factor
}

// Sign 将业务 claims 写入 JWT 并签名。
func Sign(claims map[string]any, secret string, expiresInSeconds int) string {
	now := time.Now().Unix()
	body := make(map[string]any, len(claims)+2)
	for k, v := range claims {
		body[k] = v
	}
	body["iat"] = now
	body["exp"] = now + int64(expiresInSeconds)

	head := b64url([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payload, err := json.Marshal(body)
	if err != nil {
		panic(err)
	}
	data := head + "." + b64url(payload)
	return data + "." + computeSig(data, secret)
}

// Verify 校验签名、算法和有效期，失败返回 nil。
// 数字保留为 json.Number，避免浮点转换影响声明值。
func Verify(token, secret string) map[string]any {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil
	}
	head, body, sig := parts[0], parts[1], parts[2]

	expected := computeSig(head+"."+body, secret)
	if !hmac.Equal([]byte(expected), []byte(sig)) {
		return nil
	}

	var header map[string]any
	if err := json.Unmarshal(mustDecode(head), &header); err != nil {
		return nil
	}
	// 拒绝非 HS256 算法。
	if alg, _ := header["alg"].(string); alg != "HS256" {
		return nil
	}

	dec := json.NewDecoder(strings.NewReader(string(mustDecode(body))))
	dec.UseNumber()
	var payload map[string]any
	if err := dec.Decode(&payload); err != nil {
		return nil
	}

	exp, ok := payload["exp"].(json.Number)
	if !ok {
		return nil
	}
	secs, err := exp.Int64()
	if err != nil || secs <= time.Now().Unix() {
		return nil
	}
	return payload
}

func mustDecode(input string) []byte {
	b, err := b64urlDecode(input)
	if err != nil {
		return nil
	}
	return b
}

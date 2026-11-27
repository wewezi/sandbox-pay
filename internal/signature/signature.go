// Package signature 提供出站回调的 HMAC-SHA256 签名及接收方验签工具。
package signature

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// Sign HMAC-SHA256 hex（小写）。
func Sign(payload, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(payload))
	return strings.ToLower(hex.EncodeToString(mac.Sum(nil)))
}

// Verify 以定长比较校验回调签名。
func Verify(payload, secret, sig string) bool {
	if sig == "" {
		return false
	}
	expected := Sign(payload, secret)
	got := strings.ToLower(sig)
	return hmac.Equal([]byte(expected), []byte(got))
}

// BuildPayload 拼待签名串：body + "&timestamp=" + ts + "&nonce=" + nonce。
func BuildPayload(body, timestamp, nonce string) string {
	return body + "&timestamp=" + timestamp + "&nonce=" + nonce
}

// CreateOrderNo 生成订单号：前缀（转大写）+ 随机 hex（大写）。
func CreateOrderNo(prefix string, byteLength int) string {
	if byteLength <= 0 {
		byteLength = 12
	}
	buf := make([]byte, byteLength)
	if _, err := rand.Read(buf); err != nil {
		panic(err) // 随机源失败时停止生成订单号。
	}
	return strings.ToUpper(prefix) + strings.ToUpper(hex.EncodeToString(buf))
}

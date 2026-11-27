// Package services 实现支付、退款、回调、权限及后台统计。
package services

import (
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"time"
)

// JsTime 返回含毫秒的 UTC 时间戳。
func JsTime(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z07:00")
}

// jsTimePtr 保留空时间，供 JSON 省略可选字段。
func jsTimePtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := JsTime(*t)
	return &s
}

// tsOpt 在日志中区分未提供的字段与空字符串。
func tsOpt(p *string) string {
	if p == nil {
		return "undefined"
	}
	return *p
}

// tsOptInt 将缺失的金额标记为 n/a。
func tsOptInt(p *int64) string {
	if p == nil {
		return "n/a"
	}
	return strconv.FormatInt(*p, 10)
}

// strDeref 为未提供的字符串使用默认值。
func strDeref(p *string, def string) string {
	if p == nil {
		return def
	}
	return *p
}

// randomHex 将安全随机字节编码为十六进制。
func randomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	return hex.EncodeToString(buf)
}

const base36 = "0123456789abcdefghijklmnopqrstuvwxyz"

// nonce8 使用安全随机源生成 8 位回调 nonce。
func nonce8() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	for i := range buf {
		buf[i] = base36[int(buf[i])%len(base36)]
	}
	return string(buf)
}

// abs64 绝对值。金额比较的容差逻辑都用它。
func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

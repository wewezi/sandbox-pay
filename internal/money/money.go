// Package money 提供人民币元与整数分的边界转换。
// 业务和持久化金额使用整数；上游金额使用两位小数字符串。
package money

import (
	"math"
	"strconv"
	"strings"
)

// YuanToCents 元（数字）→ 整数分：10 → 1000。
func YuanToCents(yuan float64) int64 {
	return int64(math.Round(yuan * 100))
}

// YuanStringToCents 元（"10.00" 这类字符串）→ 整数分，空串/解析失败返回 0。
func YuanStringToCents(value string) int64 {
	s := strings.TrimSpace(value)
	if s == "" {
		return 0
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return int64(math.Round(f * 100))
}

// ToYuan 整数分 → 元（数字）：1000 → 10。
func ToYuan(cents int64) float64 {
	return math.Round(float64(cents)) / 100
}

// ToYuanString 整数分 → 固定两位小数的字符串（给网关 API 用）。
func ToYuanString(cents int64) string {
	return strconv.FormatFloat(ToYuan(cents), 'f', 2, 64)
}

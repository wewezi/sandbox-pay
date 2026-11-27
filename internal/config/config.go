// Package config 读取环境配置及默认值。
package config

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

// Defaults 提供未配置时使用的默认值。
var Defaults = map[string]string{
	// 沙箱
	"ENABLE_SANDBOX":               "true",
	"DEMO_DATA_MODE":               "false",
	"NOTIFY_ALLOW_PRIVATE_NETWORK": "false",

	// 限流
	"THROTTLE_TTL_MS": "60000",
	"THROTTLE_LIMIT":  "60",

	// 手续费（小数：0.006 = 0.6%）
	"FEE_RATE_ALIPAY":     "0.006",
	"FEE_RATE_PAYPAL":     "0.044",
	"FEE_RATE_NATIVE":     "0",
	"CHANNEL_COST_ALIPAY": "0.006",
	"CHANNEL_COST_PAYPAL": "0.044",
	"CHANNEL_COST_NATIVE": "0",
	"FEE_MIN_CENTS":       "0",

	// 汇率
	"EXCHANGE_RATE_PROVIDER":     "open-er-api",
	"EXCHANGE_RATE_CACHE_TTL_MS": "3600000",
	"FALLBACK_CNY_TO_USD":        "0.14",
	"EXCHANGE_RATE_MARGIN":       "1",

	// 支付宝
	"ALIPAY_SERVER_URL": "https://openapi-sandbox.dl.alipaydev.com/gateway.do",

	// PayPal
	"PAYPAL_ENVIRONMENT": "sandbox",

	// 官方存管（自有渠道）
	"NATIVE_PAY_QR_URL":       "",
	"NATIVE_PAY_ACCOUNT_NAME": "Mintweft Official",
	"NATIVE_PAY_ACCOUNT_NO":   "",
	"NATIVE_PAY_BANK_NAME":    "",
}

// Config 是配置读取接口。
type Config interface {
	Get(key string) string
}

// EnvConfig 从进程环境变量读取配置。
type EnvConfig struct{}

func (EnvConfig) Get(key string) string { return os.Getenv(key) }

// Map 从字符串映射读取配置，供测试使用。
type Map map[string]string

func (m Map) Get(key string) string { return m[key] }

// String 读字符串，空串按未设置处理，回落到默认值。
func String(c Config, key string) string {
	if v := strings.TrimSpace(c.Get(key)); v != "" {
		return v
	}
	return Defaults[key]
}

// Number 读数字，非法值回落到默认值。
func Number(c Config, key string) float64 {
	if v := strings.TrimSpace(c.Get(key)); v != "" {
		if n, err := strconv.ParseFloat(v, 64); err == nil {
			return n
		}
	}
	n, _ := strconv.ParseFloat(Defaults[key], 64)
	return n
}

// Int 读整数，非法值回落到默认值。
func Int(c Config, key string) int { return int(Number(c, key)) }

// Bool 读布尔，只认 "true" / "1"。
func Bool(c Config, key string) bool {
	v := strings.TrimSpace(c.Get(key))
	if v == "" {
		v = Defaults[key]
	}
	return v == "true" || v == "1"
}

// Rate 读带渠道后缀的费率 key（如 FEE_RATE_ALIPAY）。
// 渠道未知时返回 0，不报错。
func Rate(c Config, prefix, method string) float64 {
	key := prefix + "_" + strings.ToUpper(method)
	if _, ok := Defaults[key]; !ok {
		v := strings.TrimSpace(c.Get(key))
		if v == "" {
			return 0
		}
		n, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return 0
		}
		return n
	}
	return Number(c, key)
}

// LoadEnv 加载 .env；文件不存在时跳过，已有环境变量不被覆盖。
func LoadEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return // 没有 .env 文件，用现成的环境变量
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		eq := strings.Index(line, "=")
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		val := strings.TrimSpace(line[eq+1:])
		// 去除成对引号，不解析行内注释。
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') ||
			(val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}
		if key != "" && os.Getenv(key) == "" {
			os.Setenv(key, val)
		}
	}
}

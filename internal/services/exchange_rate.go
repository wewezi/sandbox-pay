package services

import (
	"fmt"
	"math"
	"net/url"
	"sync"
	"time"

	"sandbox-pay/internal/config"
	"sandbox-pay/internal/httpclient"
	"sandbox-pay/internal/logger"
)

type cachedRate struct {
	value     float64
	expiresAt int64 // Unix 毫秒
}

// ExchangeRateService 缓存汇率，上游不可用时使用配置中的固定汇率。
type ExchangeRateService struct {
	log  *logger.Logger
	http httpclient.Client
	cfg  config.Config

	mu    sync.Mutex
	cache map[string]cachedRate
}

// NewExchangeRateService 构造。
func NewExchangeRateService(http httpclient.Client, cfg config.Config) *ExchangeRateService {
	return &ExchangeRateService{
		log:   logger.New("ExchangeRateService"),
		http:  http,
		cfg:   cfg,
		cache: map[string]cachedRate{},
	}
}

// GetCnyToUsdRate CNY→USD 汇率。
func (s *ExchangeRateService) GetCnyToUsdRate() float64 { return s.GetRate("CNY", "USD") }

// GetRate 返回含调整系数的汇率，固定汇率也按相同 TTL 缓存。
func (s *ExchangeRateService) GetRate(from, to string) float64 {
	key := from + "->" + to

	now := time.Now().UnixMilli()

	s.mu.Lock()
	cached, ok := s.cache[key]
	s.mu.Unlock()
	if ok && cached.expiresAt > now {
		return cached.value
	}

	provider := config.String(s.cfg, "EXCHANGE_RATE_PROVIDER")
	cacheTtlMs := config.Number(s.cfg, "EXCHANGE_RATE_CACHE_TTL_MS")
	fallback := config.Number(s.cfg, "FALLBACK_CNY_TO_USD")
	margin := config.Number(s.cfg, "EXCHANGE_RATE_MARGIN")

	var rate *float64
	if provider == "open-er-api" {
		rate = s.fetchOpenErApi(from, to)
	}
	if rate == nil || math.IsNaN(*rate) || math.IsInf(*rate, 0) || *rate <= 0 {
		s.log.Warn(fmt.Sprintf("Exchange rate fetch failed for %s, using fallback %v", key, fallback))
		rate = &fallback
	}

	effective := *rate * margin
	s.mu.Lock()
	s.cache[key] = cachedRate{value: effective, expiresAt: now + int64(cacheTtlMs)}
	s.mu.Unlock()
	return effective
}

// fetchOpenErApi 拉 open.er-api.com 的 /v6/latest/{from}。
//
// 判定只看 rates[to] 是不是数字 —— 不查响应里的 status 字段：
// 非 2xx 的响应体里 rates 要么缺失要么不含目标币种，结果一样是回落。
func (s *ExchangeRateService) fetchOpenErApi(from, to string) *float64 {
	fetchURL := "https://open.er-api.com/v6/latest/" + url.PathEscape(from)
	resp, err := s.http.Get(fetchURL, 5*time.Second)
	if err != nil {
		s.log.Warn(fmt.Sprintf("open.er-api fetch error: %s", err))
		return nil
	}
	if resp == nil {
		return nil
	}
	data, ok := resp.Data.(map[string]any)
	if !ok {
		return nil
	}
	rates, ok := data["rates"].(map[string]any)
	if !ok {
		return nil
	}
	v, ok := rates[to].(float64)
	if !ok {
		return nil
	}
	return &v
}

package routes

import (
	"sandbox-pay/internal/config"
	"sandbox-pay/internal/db"
	"sandbox-pay/internal/gateways"
	"sandbox-pay/internal/geoip"
	"sandbox-pay/internal/httpclient"
	"sandbox-pay/internal/services"
)

// Container 统一装配服务、存储及支付渠道。
type Container struct {
	Config      config.Config
	Store       *db.Store
	Geolocation *geoip.Locator

	Admin      *services.AdminService
	Usage      *services.UsageService
	Auth       *services.AuthService
	Fees       *services.FeeCalculator
	Rates      *services.ExchangeRateService
	Notify     *services.NotifyService
	Groups     *services.GroupService
	Payment    *services.PaymentService
	Refund     *services.RefundService
	Operations *services.OperationsService

	Alipay    *gateways.Alipay
	PayPal    *gateways.PayPal
	NativePay *gateways.NativePay
}

// NewContainer 按通知、订单状态机、支付渠道的依赖顺序构造服务。
func NewContainer(cfg config.Config, store *db.Store) *Container {
	httpc := httpclient.New()

	fees := services.NewFeeCalculator(cfg)
	rates := services.NewExchangeRateService(httpc, cfg)
	notifyHTTP := httpclient.NewWithOptions(httpclient.Options{
		AllowPrivateNetwork: config.Bool(cfg, "NOTIFY_ALLOW_PRIVATE_NETWORK"),
	})
	notify := services.NewNotifyService(store.Notifies, notifyHTTP)
	groups := services.NewGroupService(store, cfg)
	payment := services.NewPaymentService(store, notify, fees)

	alipay := gateways.NewAlipay(cfg, store, payment)
	paypal := gateways.NewPayPal(cfg, store, rates, payment)
	nativePay := gateways.NewNativePay(cfg, store, payment, alipay, rates)

	return &Container{
		Config:      cfg,
		Store:       store,
		Geolocation: geoip.New(),
		Admin:       services.NewAdminService(store),
		Usage:       services.NewUsageService(store),
		Auth:        services.NewAuthService(store, cfg),
		Fees:        fees,
		Rates:       rates,
		Notify:      notify,
		Groups:      groups,
		Payment:     payment,
		Refund:      services.NewRefundService(store, payment, alipay, paypal),
		Operations:  services.NewOperationsService(store, cfg),
		Alipay:      alipay,
		PayPal:      paypal,
		NativePay:   nativePay,
	}
}

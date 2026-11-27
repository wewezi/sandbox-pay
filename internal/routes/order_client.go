package routes

import (
	"encoding/json"
	"net/http"
	"net/netip"

	"sandbox-pay/internal/httpx"
	"sandbox-pay/internal/services"
)

// orderClient 仅使用连接地址或已核验的代理链，请求体不能覆盖来源信息。
func (a *App) orderClient(r *http.Request, caller services.OrderCaller) services.OrderCaller {
	caller.ClientIP, caller.ClientLocation = nil, nil
	addr, err := netip.ParseAddr(httpx.ClientIP(r))
	if err != nil || addr.Zone() != "" || addr.IsUnspecified() || addr.IsMulticast() {
		return caller
	}
	ip := addr.Unmap().String()
	caller.ClientIP = &ip
	if a.c.Geolocation != nil {
		if data, err := json.Marshal(a.c.Geolocation.Lookup(ip)); err == nil {
			location := string(data)
			caller.ClientLocation = &location
		}
	}
	return caller
}

package routes

import (
	"net/http"

	"sandbox-pay/internal/httperr"
	"sandbox-pay/internal/httpx"
	"sandbox-pay/internal/services"
	"sandbox-pay/internal/validate"
)

func checkRefundInput(r *http.Request) (*validate.Result, error) {
	body, err := validate.Check(httpx.JSONBody(r), refundSchema)
	if invalid := httperr.As(err); invalid != nil {
		return nil, httperr.WithCode(invalid, services.RefundNotStartedCode)
	}
	return body, err
}

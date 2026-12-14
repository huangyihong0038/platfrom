// Package contract exposes the gateway configuration, server, and authentication contract.
package contract

import (
	"context"

	authcontract "mainplatform/module/auth/contract"

	"mainplatform/module/gateway/internal/httpapi"
	"mainplatform/module/gateway/internal/httpapi/model"

)

type (
	Config        = model.Config
	Server        = httpapi.Server
	Authenticator = httpapi.Authenticator
	LoginService  = httpapi.LoginService
	LoginResult   = authcontract.LoginResult
	Principal     = authcontract.Principal

)

var ErrInvalidConfig = model.ErrInvalidConfig

// PrincipalFromContext looks up the identity established by the gateway.
func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	return httpapi.PrincipalFromContext(ctx)
}

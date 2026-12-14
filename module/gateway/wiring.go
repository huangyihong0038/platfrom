// Package gateway assembles the public HTTP server with its injected dependencies.
package gateway

import (
	"mainplatform/module/gateway/contract"
	"mainplatform/module/gateway/internal/httpapi"
	orchestratorcontract "mainplatform/module/orchestrator/contract"
	registrationcontract "mainplatform/module/registration/contract"

)

// New constructs the HTTP server with an optional login service for password authentication.
func New(cfg contract.Config, orch orchestratorcontract.Orchestrator, auth contract.Authenticator, registrar registrationcontract.RegisterService , login ...contract.LoginService) (*contract.Server, error) {
	return httpapi.New(cfg, orch, auth, registrar, login...)
}

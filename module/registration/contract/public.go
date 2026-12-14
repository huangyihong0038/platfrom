// Package contract exposes the registration service, its inputs, results and errors.
package contract

import (
	"mainplatform/module/registration/internal/engine/model"
	"mainplatform/module/registration/internal/register"
	request "mainplatform/module/registration/internal/register/model"
)

type (
	RegisterService = register.RegisterService
	Service         = register.Service
	Config          = model.Config
	RegisterRequest = request.RegisterRequest
	Account         = model.Account
)

var (
	ErrInvalidConfig = model.ErrInvalidConfig
	ErrInvalidEmail  = model.ErrInvalidEmail
	ErrEmptyName     = model.ErrEmptyName
	ErrWeakPassword  = model.ErrWeakPassword
	ErrEmailExists   = model.ErrEmailExists
	ErrUnavailable   = model.ErrUnavailable
)

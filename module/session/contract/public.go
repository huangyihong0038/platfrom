// Package contract is the public entry point for Session types, configuration, and errors.
package contract

import (
	"mainplatform/module/session/internal/engine"
	enginemodel "mainplatform/module/session/internal/engine/model"
	"mainplatform/module/session/internal/manager"
	managermodel "mainplatform/module/session/internal/manager/model"
)

type (
	Session     = manager.Session
	Message     = enginemodel.Message
	Config      = managermodel.Config
	Store       = manager.Store
	MessageRepo = engine.MessageRepo
	Cache       = engine.Cache
)

const DefaultBudget = managermodel.DefaultBudget

var (
	ErrEmptySessionID    = managermodel.ErrEmptySessionID
	ErrSessionIDMismatch = managermodel.ErrSessionIDMismatch
	ErrInvalidBudget     = managermodel.ErrInvalidBudget
	ErrMissingStore      = managermodel.ErrMissingStore
	ErrMissingCache      = enginemodel.ErrMissingCache
	ErrMissingRepo       = enginemodel.ErrMissingRepo
)

// Package contract exposes the public LLM interfaces, data types, and errors.
// Constructors are provided by the parent llmprovider package.
package contract

import (
	"mainplatform/module/llmprovider/internal/engine/model"
	"mainplatform/module/llmprovider/internal/provider"
)

type (
	ChatProvider    = provider.ChatProvider
	ModelRouter     = provider.ModelRouter
	ProviderAdapter = provider.ProviderAdapter
	RetryPolicy     = provider.RetryPolicy
)

type (
	AgentRole      = model.AgentRole
	ChatRequest    = model.ChatRequest
	ChatResponse   = model.ChatResponse
	Message        = model.Message
	Usage          = model.Usage
	RouteHint      = model.RouteHint
	Route          = model.Route
	CapabilitySet  = model.CapabilitySet
	ModelConfig    = model.ModelConfig
	APIError       = model.APIError
	ProviderConfig = model.ProviderConfig
	ModelOptions   = model.ModelOptions
)

const (
	RoleAnalyst    = model.RoleAnalyst
	RoleArchitect  = model.RoleArchitect
	RoleReviewer   = model.RoleReviewer
	RoleController = model.RoleController
)

var (
	ErrRouteNotConfigured = model.ErrRouteNotConfigured
	ErrStreamingDisabled  = model.ErrStreamingDisabled
	ErrContextOverflow    = model.ErrContextOverflow
	ErrQuotaUnavailable   = model.ErrQuotaUnavailable
)

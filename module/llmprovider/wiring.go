// Package llmprovider assembles the provider and its engines for callers.
package llmprovider

import (
	"fmt"
	"maps"
	"strings"
	"time"

	"mainplatform/module/llmprovider/contract"
	"mainplatform/module/llmprovider/internal/engine"
	"mainplatform/module/llmprovider/internal/provider"
)

// Concrete types returned by the constructors below.
type (
	Provider               = provider.Provider
	FixedRouter            = engine.FixedRouter
	OpenAIAdapter          = engine.OpenAIAdapter
	ExponentialRetryPolicy = engine.ExponentialRetryPolicy
)

var (
	_ contract.ModelRouter     = (*engine.FixedRouter)(nil)
	_ contract.ProviderAdapter = (*engine.OpenAIAdapter)(nil)
	_ contract.RetryPolicy     = engine.ExponentialRetryPolicy{}
)

// NewProvider registers one adapter per provider name and checks all route bindings.
// A nil policy gives each call up to two retries after its first attempt.
func NewProvider(routes map[contract.AgentRole]contract.Route, adapters []contract.ProviderAdapter, retry contract.RetryPolicy) (*Provider, error) {
	routes = maps.Clone(routes)
	router, err := NewFixedRouter(routes)
	if err != nil {
		return nil, err
	}
	registry := make(map[string]contract.ProviderAdapter, len(adapters))
	for _, adapter := range adapters {
		if adapter == nil {
			return nil, fmt.Errorf("LLM adapter is nil")
		}
		name := adapter.Name()
		if strings.TrimSpace(name) == "" {
			return nil, fmt.Errorf("LLM adapter name is required")
		}
		if _, exists := registry[name]; exists {
			return nil, fmt.Errorf("duplicate LLM adapter %q", name)
		}
		registry[name] = adapter
	}
	for role, route := range routes {
		if _, ok := registry[route.Provider]; !ok {
			return nil, fmt.Errorf("LLM role %q refers to unregistered provider %q", role, route.Provider)
		}
	}
	if retry == nil {
		retry = engine.DefaultRetryPolicy()
	}
	return provider.New(provider.ProviderDependencies{
		Router:   router,
		Adapters: registry,
		Retry:    retry,
	}), nil
}

func NewFixedRouter(routes map[contract.AgentRole]contract.Route) (*FixedRouter, error) {
	return engine.NewFixedRouter(routes)
}

func NewOpenAIAdapter(cfg contract.ProviderConfig) (*OpenAIAdapter, error) {
	return engine.NewOpenAIAdapter(cfg)
}

func NewExponentialRetryPolicy(maxRetries int, initial, maximum time.Duration) (ExponentialRetryPolicy, error) {
	return engine.NewExponentialRetryPolicy(maxRetries, initial, maximum)
}

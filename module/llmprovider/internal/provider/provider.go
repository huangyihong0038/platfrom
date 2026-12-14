// Package provider coordinates role-based LLM calls through injected engine interfaces.
package provider

import (
	"context"
	"errors"
	"fmt"
	"time"

	"mainplatform/module/llmprovider/internal/engine/model"
)

type ModelRouter interface {
	Resolve(ctx context.Context, role model.AgentRole, hint model.RouteHint) (model.Route, error)
}

type ProviderAdapter interface {
	Name() string
	Capabilities() model.CapabilitySet
	Chat(ctx context.Context, m model.ModelConfig, req model.ChatRequest) (*model.ChatResponse, error)
	ChatStream(ctx context.Context, m model.ModelConfig, req model.ChatRequest, onDelta func(string) error) error
	Health(ctx context.Context) error
}

type RetryPolicy interface {
	// attempt is the number of the failed call, starting at 1.
	ShouldRetry(err error, attempt int) bool
	Backoff(attempt int) time.Duration
}

// ProviderDependencies contains the engines registered for chat calls.
type ProviderDependencies struct {
	Router   ModelRouter
	Adapters map[string]ProviderAdapter
	Retry    RetryPolicy
}

// Provider is safe for concurrent use when its engines are.
type Provider struct {
	engines ProviderDependencies
}

// New accepts the engines and adapter registry prepared by the assembly package.
func New(engines ProviderDependencies) *Provider {
	return &Provider{engines: engines}
}

type ChatProvider interface {
	Chat(ctx context.Context, req model.ChatRequest) (*model.ChatResponse, error)
	ChatStream(ctx context.Context, req model.ChatRequest, onDelta func(string) error) error
}

var _ ChatProvider = (*Provider)(nil)

func (p *Provider) Chat(ctx context.Context, req model.ChatRequest) (*model.ChatResponse, error) {
	route, err := p.engines.Router.Resolve(ctx, req.Role, req.Hints)
	if err != nil {
		return nil, err
	}
	adapter := p.engines.Adapters[route.Provider]
	modelConfig := model.ModelConfig{Model: route.Model}

	for attempt := 1; ; attempt++ {
		response, err := adapter.Chat(ctx, modelConfig, req)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		if err == nil {
			if response == nil {
				return nil, fmt.Errorf("LLM provider %q returned no response", route.Provider)
			}
			return response, nil
		}
		if !p.engines.Retry.ShouldRetry(err, attempt) {
			return nil, err
		}
		delay := max(p.engines.Retry.Backoff(attempt), retryAfter(err))
		if err := wait(ctx, delay); err != nil {
			return nil, err
		}
	}
}

func (*Provider) ChatStream(context.Context, model.ChatRequest, func(string) error) error {
	return model.ErrStreamingDisabled
}

func retryAfter(err error) time.Duration {
	var upstream *model.APIError
	if errors.As(err, &upstream) {
		return upstream.RetryAfter
	}
	return 0
}

func wait(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}

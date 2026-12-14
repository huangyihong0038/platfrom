// Package engine implements the built-in LLM engines.
//
// This file validates and resolves fixed role-to-model bindings.
package engine

import (
	"context"
	"fmt"
	"strings"

	"mainplatform/module/llmprovider/internal/engine/model"
)

// FixedRouter keeps a private copy of the role bindings.
type FixedRouter struct {
	routes map[model.AgentRole]model.Route
}

func NewFixedRouter(routes map[model.AgentRole]model.Route) (*FixedRouter, error) {
	if len(routes) == 0 {
		return nil, fmt.Errorf("at least one LLM role binding is required")
	}
	bindings := make(map[model.AgentRole]model.Route, len(routes))
	for role, route := range routes {
		switch role {
		case model.RoleAnalyst, model.RoleArchitect, model.RoleReviewer, model.RoleController:
		default:
			return nil, fmt.Errorf("unknown LLM role %q", role)
		}
		if strings.TrimSpace(route.Provider) == "" || strings.TrimSpace(route.Model) == "" {
			return nil, fmt.Errorf("LLM role %q requires a provider and model", role)
		}
		bindings[role] = route
	}
	return &FixedRouter{routes: bindings}, nil
}

func (r *FixedRouter) Resolve(ctx context.Context, role model.AgentRole, _ model.RouteHint) (model.Route, error) {
	if err := ctx.Err(); err != nil {
		return model.Route{}, err
	}
	route, ok := r.routes[role]
	if !ok {
		return model.Route{}, fmt.Errorf("%w: %q", model.ErrRouteNotConfigured, role)
	}
	return route, nil
}

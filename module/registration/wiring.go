// Package registration assembles the account creation service and its MySQL store.
package registration

import (
	"context"
	"fmt"

	"golang.org/x/crypto/bcrypt"

	"mainplatform/module/registration/contract"
	"mainplatform/module/registration/internal/engine"
	"mainplatform/module/registration/internal/register"
)

// New opens a pool for the existing users table. The caller closes the service at shutdown.
func New(ctx context.Context, cfg contract.Config) (*contract.Service, error) {
	const minimumCost = 12
	cost := cfg.BcryptCost
	if cost == 0 {
		cost = minimumCost
	}
	if cost < minimumCost || cost > bcrypt.MaxCost {
		return nil, fmt.Errorf("%w: bcrypt cost must be between %d and %d", contract.ErrInvalidConfig, minimumCost, bcrypt.MaxCost)
	}
	users, err := engine.NewUserStore(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return register.New(users, cost), nil
}

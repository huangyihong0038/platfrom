// Package auth assembles JWT, user storage, and login services.
package auth

import (
	"context"
	"fmt"

	"mainplatform/module/auth/contract"
	"mainplatform/module/auth/internal/engine"
	"mainplatform/module/auth/internal/login"
	"mainplatform/module/auth/internal/token"
)

func NewIssuer(cfg contract.Config) (contract.TokenIssuer, error) {
	issuer, err := token.NewIssuer(cfg)
	if err != nil {
		return nil, err
	}
	return issuer, nil
}

func NewVerifier(cfg contract.Config) (contract.Authenticator, error) {
	verifier, err := token.NewVerifier(cfg)
	if err != nil {
		return nil, err
	}
	return verifier, nil
}

// NewMySQL applies the users migration and opens a store the caller must close.
func NewMySQL(ctx context.Context, cfg contract.LoginConfig) (contract.UserStore, error) {
	users, err := engine.NewMySQLUserRepository(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return users, nil
}

// NewLogin assembles credential validation and seeds an administrator when configured.
func NewLogin(ctx context.Context, cfg contract.LoginConfig, users contract.UserRepository, issuer contract.TokenIssuer) (contract.LoginService, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	service, err := login.New(cfg.BcryptCost, users, issuer)
	if err != nil {
		return nil, err
	}
	if err := service.SeedAdmin(ctx, cfg.SeedEmail, cfg.SeedPassword); err != nil {
		return nil, fmt.Errorf("seed administrator: %w", err)
	}
	return service, nil
}

// HashPassword hashes a password before creating a user through the repository.
func HashPassword(password string, cost int) (string, error) {
	return login.HashPassword(password, cost)
}

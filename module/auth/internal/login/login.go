// This file validates passwords, issues login tokens, and provisions the optional seed administrator.
package login

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"time"

	"golang.org/x/crypto/bcrypt"

	"mainplatform/module/auth/internal/model"
)

type UserRepository interface {
	GetUserByEmail(ctx context.Context, email string) (model.User, bool, error)
	CreateUser(ctx context.Context, user model.User) error
}

type TokenIssuer interface {
	Issue(ctx context.Context, principal model.Principal) (model.Token, error)
}

type Service struct {
	users     UserRepository
	issuer    TokenIssuer
	cost      int
	dummyHash []byte
}

func New(cost int, users UserRepository, issuer TokenIssuer) (*Service, error) {
	if users == nil || issuer == nil {
		return nil, fmt.Errorf("%w: user repository and token issuer are required", model.ErrInvalidConfig)
	}
	cost, err := passwordCost(cost)
	if err != nil {
		return nil, err
	}
	// Keep an unknown email on the same bcrypt path as a password mismatch.
	dummy, err := bcrypt.GenerateFromPassword(nil, cost)
	if err != nil {
		return nil, fmt.Errorf("initialize password check: %w", err)
	}
	return &Service{users: users, issuer: issuer, cost: cost, dummyHash: dummy}, nil
}

func (s *Service) Login(ctx context.Context, email, password string) (model.LoginResult, error) {
	if err := ctx.Err(); err != nil {
		return model.LoginResult{}, err
	}
	email = model.NormalizeEmail(email)
	if email == "" || len(email) > model.MaxEmailBytes || !validPasswordLength(password) {
		return model.LoginResult{}, model.ErrInvalidCredentials
	}
	user, found, err := s.users.GetUserByEmail(ctx, email)
	if err != nil {
		return model.LoginResult{}, fmt.Errorf("%w: read user: %w", model.ErrUnavailable, err)
	}
	hash := s.dummyHash
	if found {
		hash = []byte(user.PasswordHash)
	}
	if err := bcrypt.CompareHashAndPassword(hash, []byte(password)); err != nil || !found {
		return model.LoginResult{}, model.ErrInvalidCredentials
	}
	if user.Status != model.StatusActive {
		return model.LoginResult{}, model.ErrUserDisabled
	}
	principal := model.Principal{Subject: user.ID, Roles: slices.Clone(user.Roles)}
	if principal.Roles == nil {
		principal.Roles = []string{}
	}
	token, err := s.issuer.Issue(ctx, principal)
	if err != nil {
		return model.LoginResult{}, fmt.Errorf("issue login token: %w", err)
	}
	return model.LoginResult{Token: token.Value, ExpiresAt: token.ExpiresAt, Principal: principal}, nil
}

func (s *Service) SeedAdmin(ctx context.Context, email, password string) error {
	email = model.NormalizeEmail(email)
	if email == "" && password == "" {
		return nil
	}
	if email == "" || len(email) > model.MaxEmailBytes || !validPasswordLength(password) {
		return fmt.Errorf("%w: seed administrator requires an email and a password of 1 to 72 bytes", model.ErrInvalidConfig)
	}
	_, found, err := s.users.GetUserByEmail(ctx, email)
	if err != nil || found {
		return err
	}
	hash, err := HashPassword(password, s.cost)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	err = s.users.CreateUser(ctx, model.User{
		ID: "user_" + rand.Text(), Name: "Administrator", Email: email, PasswordHash: hash,
		Roles: []string{"admin"}, Status: model.StatusActive, CreatedAt: now, UpdatedAt: now,
	})
	if errors.Is(err, model.ErrUserExists) {
		// A second instance may have seeded this email since the initial lookup.
		_, found, lookupErr := s.users.GetUserByEmail(ctx, email)
		if lookupErr != nil || found {
			return lookupErr
		}
	}
	return err
}

func HashPassword(password string, cost int) (string, error) {
	cost, err := passwordCost(cost)
	if err != nil {
		return "", err
	}
	if !validPasswordLength(password) {
		return "", fmt.Errorf("%w: password must be 1 to 72 bytes", model.ErrInvalidCredentials)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), cost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(hash), nil
}

func passwordCost(cost int) (int, error) {
	const minimumCost = 12
	if cost == 0 {
		cost = minimumCost
	}
	if cost < minimumCost || cost > bcrypt.MaxCost {
		return 0, fmt.Errorf("%w: bcrypt cost must be between %d and %d", model.ErrInvalidConfig, minimumCost, bcrypt.MaxCost)
	}
	return cost, nil
}

func validPasswordLength(password string) bool {
	return len(password) > 0 && len(password) <= 72
}

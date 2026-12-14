// Package contract exposes authentication capabilities and shared data types.
package contract

import (
	"context"
	"io"

	"mainplatform/module/auth/internal/model"
)

type (
	Config      = model.Config
	LoginConfig = model.LoginConfig
	Principal   = model.Principal
	Token       = model.Token
	LoginResult = model.LoginResult
	User        = model.User
	UserStatus  = model.UserStatus
)

const (
	StatusActive   = model.StatusActive
	StatusDisabled = model.StatusDisabled
	MaxEmailBytes  = model.MaxEmailBytes
)

var (
	ErrInvalidConfig      = model.ErrInvalidConfig
	ErrInvalidToken       = model.ErrInvalidToken
	ErrExpiredToken       = model.ErrExpiredToken
	ErrInvalidCredentials = model.ErrInvalidCredentials
	ErrUserDisabled       = model.ErrUserDisabled
	ErrUserNotFound       = model.ErrUserNotFound
	ErrUserExists         = model.ErrUserExists
	ErrUnavailable        = model.ErrUnavailable
)

type Authenticator interface {
	Authenticate(ctx context.Context, token string) (Principal, error)
}

type TokenIssuer interface {
	Issue(ctx context.Context, principal Principal) (Token, error)
}

type LoginService interface {
	Login(ctx context.Context, email, password string) (LoginResult, error)
}

type UserRepository interface {
	CreateUser(ctx context.Context, user User) error
	GetUserByEmail(ctx context.Context, email string) (User, bool, error)
	GetUserByID(ctx context.Context, id string) (User, bool, error)
}

type UserStore interface {
	UserRepository
	io.Closer
}

// NormalizeEmail returns the key used for user lookup and login throttling.
func NormalizeEmail(email string) string {
	return model.NormalizeEmail(email)
}

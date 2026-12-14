// This file defines errors used by the authentication and user services.
package model

import "errors"

var (
	ErrInvalidConfig      = errors.New("invalid auth configuration")
	ErrInvalidToken       = errors.New("invalid token")
	ErrExpiredToken       = errors.New("token expired")
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrUserDisabled       = errors.New("user disabled")
	ErrUserNotFound       = errors.New("user not found")
	ErrUserExists         = errors.New("user already exists")
	ErrUnavailable        = errors.New("user store unavailable")
)

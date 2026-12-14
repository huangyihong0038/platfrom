// This file defines registration errors that callers can map to public responses.
package model

import "errors"

var (
	ErrInvalidConfig = errors.New("invalid registration configuration")
	ErrInvalidEmail  = errors.New("invalid email")
	ErrEmptyName     = errors.New("name must contain 1 to 64 characters")
	ErrWeakPassword  = errors.New("password must contain 8 to 72 bytes")
	ErrEmailExists   = errors.New("email already exists")
	ErrUnavailable   = errors.New("registration store unavailable")
)

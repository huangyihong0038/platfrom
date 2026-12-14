// This file defines Session input and configuration errors.
package model

import "errors"

var (
	ErrEmptySessionID    = errors.New("session ID is required")
	ErrSessionIDMismatch = errors.New("message belongs to a different session")
	ErrInvalidBudget     = errors.New("token budget must be positive")
	ErrMissingStore      = errors.New("session message store is required")
)

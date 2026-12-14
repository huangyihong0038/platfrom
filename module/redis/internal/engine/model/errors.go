// This file defines Redis cache errors that callers can identify.
package model

import "errors"

var (
	ErrInvalidURL      = errors.New("invalid Redis cache URL")
	ErrInvalidTTL      = errors.New("Redis cache TTL must be nonnegative")
	ErrCorruptSnapshot = errors.New("corrupt Redis session snapshot")
)

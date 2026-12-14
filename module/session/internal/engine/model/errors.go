// Package model defines configuration errors for the message storage engine.
package model

import "errors"

var (
	ErrMissingCache = errors.New("session message cache is required")
	ErrMissingRepo  = errors.New("session message repository is required")
)

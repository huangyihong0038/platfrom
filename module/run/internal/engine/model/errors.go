// This file defines run module errors and standard execution error codes.
package model

import "errors"

const (
	ErrorCodeContextOverflow = "context_overflow"
	ErrorCodeProviderTimeout = "provider_timeout"
	ErrorCodeParseFailed     = "parse_failed"
)

var (
	ErrInvalidTransition = errors.New("invalid run status transition")
	ErrRunNotFound       = errors.New("run not found")
	ErrInvalidConfig     = errors.New("invalid MySQL run repository configuration")
)

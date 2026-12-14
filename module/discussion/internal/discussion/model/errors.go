// This file defines the errors reported by the discussion module.

package model

import "errors"

var (
	ErrNoRoles       = errors.New("no discussion roles configured")
	ErrInvalidConfig = errors.New("invalid discussion configuration")
	ErrParseFailed   = errors.New("could not parse discussion model output")
)

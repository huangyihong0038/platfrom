// This file defines the errors returned by the task module.
package model

import "errors"

var (
	// ErrInvalidTransition indicates that the requested status change is forbidden.
	ErrInvalidTransition = errors.New("invalid task status transition")
	// ErrInvalidConfig indicates that the MySQL connection settings are invalid.
	ErrInvalidConfig = errors.New("invalid MySQL task repository configuration")
)

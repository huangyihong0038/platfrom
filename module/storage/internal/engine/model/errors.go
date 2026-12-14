// This file defines storage errors that callers can identify.
package model

import "errors"

var (
	ErrInvalidMySQLConfig = errors.New("invalid MySQL storage configuration")
	ErrIDTooLong          = errors.New("storage session or message ID exceeds the byte limit")
)

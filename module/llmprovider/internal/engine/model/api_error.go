// This file defines LLM engine errors and maps upstream failures to them.

package model

import (
	"errors"
	"fmt"
	"net/http"
	"time"
)

var (
	ErrRouteNotConfigured = errors.New("LLM route is not configured for role")
	ErrStreamingDisabled  = errors.New("LLM streaming is reserved for the SSE phase")
	ErrContextOverflow    = errors.New("LLM context window exceeded")
	ErrQuotaUnavailable   = errors.New("LLM quota is unavailable")
)

// APIError contains the upstream HTTP status and any structured error details.
type APIError struct {
	Provider   string
	StatusCode int
	Code       string
	Message    string
	RetryAfter time.Duration
}

func (e *APIError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("LLM provider %q returned HTTP %d", e.Provider, e.StatusCode)
	}
	return fmt.Sprintf("LLM provider %q returned HTTP %d: %s", e.Provider, e.StatusCode, e.Message)
}

func (e *APIError) Is(target error) bool {
	switch target {
	case ErrContextOverflow:
		switch e.Code {
		case "context_length_exceeded", "context_window_exceeded", "context_overflow":
			return true
		}
	case ErrQuotaUnavailable:
		return e.Code == "insufficient_quota" || e.StatusCode == http.StatusPaymentRequired
	}
	return false
}

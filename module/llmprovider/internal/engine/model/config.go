// Package model defines the inputs, outputs, and HTTP payloads of the LLM engines.
//
// This file defines the endpoint settings and per-model generation options.
package model

import (
	"net/http"
	"time"
)

// ProviderConfig describes one OpenAI-compatible provider endpoint.
type ProviderConfig struct {
	Name               string
	BaseURL            string // API prefix, including any version segment.
	APIKey             string // When set, sent as a Bearer token.
	Headers            http.Header
	Capabilities       CapabilitySet
	ModelOptions       map[string]ModelOptions // keyed by the configured model name
	HealthPath         string                  // relative to BaseURL, defaults to "models" or "user/balance"
	CheckBalance       bool                    // validates is_available from a DeepSeek-compatible balance API
	Timeout            time.Duration           // per HTTP request, defaults to 30 seconds
	MinRequestInterval time.Duration           // per adapter, zero disables local pacing
}

type ModelOptions struct {
	UseMaxCompletionTokens bool // sends max_completion_tokens in place of max_tokens
	OmitTemperature        bool // for models that do not accept temperature overrides
}

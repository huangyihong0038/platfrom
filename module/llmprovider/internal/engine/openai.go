// This file implements OpenAI-compatible chat, health checks, and HTTP request pacing.

package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"mainplatform/module/llmprovider/internal/engine/model"
)

// OpenAIAdapter implements Chat Completions for a single named provider.
type OpenAIAdapter struct {
	name         string
	capabilities model.CapabilitySet
	modelOptions map[string]model.ModelOptions
	headers      http.Header
	chatURL      string
	healthURL    string
	checkBalance bool
	client       *http.Client

	requestInterval time.Duration
	gate            chan struct{} // serializes access to nextRequest when pacing is enabled
	nextRequest     time.Time
}

func NewOpenAIAdapter(cfg model.ProviderConfig) (*OpenAIAdapter, error) {
	if strings.TrimSpace(cfg.Name) == "" {
		return nil, fmt.Errorf("LLM provider name is required")
	}
	base, err := url.Parse(cfg.BaseURL)
	if err != nil || (base.Scheme != "https" && base.Scheme != "http") ||
		base.Hostname() == "" || base.User != nil || base.ForceQuery || base.RawQuery != "" || base.Fragment != "" {
		return nil, fmt.Errorf("LLM provider %q requires an HTTP(S) API base URL without credentials, query or fragment", cfg.Name)
	}
	if cfg.Timeout < 0 || cfg.MinRequestInterval < 0 {
		return nil, fmt.Errorf("LLM provider %q has an invalid timeout or request interval", cfg.Name)
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 30 * time.Second
	}
	if cfg.HealthPath == "" {
		cfg.HealthPath = "models"
		if cfg.CheckBalance {
			cfg.HealthPath = "user/balance"
		}
	}
	headers := cfg.Headers.Clone()
	if headers == nil {
		headers = make(http.Header)
	}
	if cfg.APIKey != "" {
		headers.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	adapter := &OpenAIAdapter{
		name:            cfg.Name,
		capabilities:    cfg.Capabilities,
		modelOptions:    maps.Clone(cfg.ModelOptions),
		headers:         headers,
		chatURL:         base.JoinPath("chat", "completions").String(),
		healthURL:       base.JoinPath(cfg.HealthPath).String(),
		checkBalance:    cfg.CheckBalance,
		requestInterval: cfg.MinRequestInterval,
		client: &http.Client{
			Timeout: cfg.Timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
	if adapter.requestInterval > 0 {
		adapter.gate = make(chan struct{}, 1)
	}
	return adapter, nil
}

func (a *OpenAIAdapter) Name() string                      { return a.name }
func (a *OpenAIAdapter) Capabilities() model.CapabilitySet { return a.capabilities }

func (a *OpenAIAdapter) Chat(ctx context.Context, m model.ModelConfig, req model.ChatRequest) (*model.ChatResponse, error) {
	if strings.TrimSpace(m.Model) == "" {
		return nil, fmt.Errorf("LLM model is required")
	}
	if req.MaxTokens < 0 {
		return nil, fmt.Errorf("LLM max tokens cannot be negative")
	}
	messages := make([]model.Message, 0, len(req.Messages)+1)
	if req.System != "" {
		messages = append(messages, model.Message{Role: "system", Content: req.System})
	}
	for i, msg := range req.Messages {
		switch msg.Role {
		case "system", "user", "assistant":
			messages = append(messages, msg)
		default:
			return nil, fmt.Errorf("invalid role %q for LLM message %d", msg.Role, i)
		}
	}
	if len(messages) == 0 {
		return nil, fmt.Errorf("at least one LLM message is required")
	}

	payload := model.CompletionRequest{Model: m.Model, Messages: messages}
	options := a.modelOptions[m.Model]
	if options.UseMaxCompletionTokens {
		payload.MaxCompletionTokens = req.MaxTokens
	} else {
		payload.MaxTokens = req.MaxTokens
	}
	if !options.OmitTemperature {
		payload.Temperature = &req.Temperature
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode LLM request: %w", err)
	}
	resp, err := a.send(ctx, http.MethodPost, a.chatURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var result model.CompletionResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decode LLM response from %q: %w", a.name, err)
	}
	if len(result.Choices) == 0 {
		return nil, fmt.Errorf("LLM provider %q returned no completion choices", a.name)
	}
	if result.Model == "" {
		result.Model = m.Model
	}
	if result.Usage.TotalTokens == 0 {
		result.Usage.TotalTokens = result.Usage.PromptTokens + result.Usage.CompletionTokens
	}
	choice := result.Choices[0]
	finish := choice.FinishReason
	switch finish {
	case "context_length_exceeded", "context_window_exceeded":
		finish = "context_overflow"
	}
	return &model.ChatResponse{
		Content:      choice.Message.Content,
		Model:        result.Model,
		Provider:     a.name,
		Usage:        result.Usage,
		FinishReason: finish,
	}, nil
}

func (*OpenAIAdapter) ChatStream(context.Context, model.ModelConfig, model.ChatRequest, func(string) error) error {
	return model.ErrStreamingDisabled
}

func (a *OpenAIAdapter) Health(ctx context.Context) error {
	resp, err := a.send(ctx, http.MethodGet, a.healthURL, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body := io.LimitReader(resp.Body, 64<<10)
	if a.checkBalance {
		var balance model.BalanceResponse
		if err := json.NewDecoder(body).Decode(&balance); err != nil {
			return fmt.Errorf("decode balance response from LLM provider %q: %w", a.name, err)
		}
		if balance.Available == nil {
			return fmt.Errorf("LLM provider %q returned no balance availability", a.name)
		}
		if !*balance.Available {
			return fmt.Errorf("%w: %q", model.ErrQuotaUnavailable, a.name)
		}
		return nil
	}
	_, err = io.Copy(io.Discard, body)
	if err != nil {
		return fmt.Errorf("read health response from LLM provider %q: %w", a.name, err)
	}
	return nil
}

func (a *OpenAIAdapter) send(ctx context.Context, method, endpoint string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, fmt.Errorf("create request for LLM provider %q: %w", a.name, err)
	}
	req.Header = a.headers.Clone()
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if err := a.waitForRequestSlot(ctx); err != nil {
		return nil, err
	}

	resp, err := a.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("call LLM provider %q: %w", a.name, err)
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp, nil
	}
	defer resp.Body.Close()

	upstream := &model.APIError{
		Provider:   a.name,
		StatusCode: resp.StatusCode,
		RetryAfter: parseRetryAfter(resp.Header.Get("Retry-After"), time.Now()),
	}
	var envelope model.ErrorResponse
	_ = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&envelope)
	upstream.Code = envelope.Error.Code
	upstream.Message = envelope.Error.Message
	return nil, upstream
}

func (a *OpenAIAdapter) waitForRequestSlot(ctx context.Context) error {
	if a.gate == nil {
		return ctx.Err()
	}
	select {
	case a.gate <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-a.gate }()
	if delay := time.Until(a.nextRequest); delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	a.nextRequest = time.Now().Add(a.requestInterval)
	return nil
}

func parseRetryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if seconds, err := strconv.ParseUint(value, 10, 64); err == nil {
		const maxDuration = time.Duration(1<<63 - 1)
		if seconds > uint64(maxDuration/time.Second) {
			return maxDuration
		}
		return time.Duration(seconds) * time.Second
	}
	if until, err := http.ParseTime(value); err == nil {
		return max(0, until.Sub(now))
	}
	return 0
}

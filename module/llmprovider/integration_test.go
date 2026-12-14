// This file verifies the assembled public LLM API against local HTTP servers.

package llmprovider_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"mainplatform/module/llmprovider"
	"mainplatform/module/llmprovider/contract"
)

func TestChatRetriesFixedRoute(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/fixed/v1/chat/completions" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("unexpected authorization header")
		}
		var body map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var messages []contract.Message
		if err := json.Unmarshal(body["messages"], &messages); err != nil {
			t.Errorf("decode messages: %v", err)
		}
		expected := []contract.Message{{Role: "system", Content: "分析师"}, {Role: "user", Content: "你好"}}
		if string(body["model"]) != `"fixed-model"` || !reflect.DeepEqual(messages, expected) ||
			string(body["max_tokens"]) != "200" || string(body["temperature"]) != "0" {
			t.Errorf("unexpected body: %+v", body)
		}
		switch calls.Add(1) {
		case 1:
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
		case 2:
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			io.WriteString(w, `{"model":"fixed-revision","choices":[{"message":{"content":"分析结果"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`)
		}
	}))
	defer server.Close()

	fixed := testAdapter(t, contract.ProviderConfig{Name: "fixed", BaseURL: server.URL + "/fixed/v1/", APIKey: "test-key"})
	cheap := testAdapter(t, contract.ProviderConfig{Name: "cheap", BaseURL: server.URL + "/cheap/v1"})
	routes := map[contract.AgentRole]contract.Route{
		contract.RoleAnalyst:   {Provider: "fixed", Model: "fixed-model"},
		contract.RoleArchitect: {Provider: "cheap", Model: "cheap-model", CostTier: "low"},
	}
	provider := testProvider(t, routes, []contract.ProviderAdapter{fixed, cheap}, 2)
	routes[contract.RoleAnalyst] = routes[contract.RoleArchitect]
	messages := []contract.Message{{Role: "user", Content: "你好"}}
	response, err := provider.Chat(context.Background(), contract.ChatRequest{
		Role: contract.RoleAnalyst, Messages: messages, System: "分析师", MaxTokens: 200,
		Hints: contract.RouteHint{PreferCheap: true, NeedReasoning: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := contract.ChatResponse{
		Content: "分析结果", Provider: "fixed", Model: "fixed-revision", FinishReason: "stop",
		Usage: contract.Usage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15},
	}
	if *response != want || calls.Load() != 3 || messages[0].Role != "user" {
		t.Fatalf("response = %+v, calls = %d, original messages = %+v", response, calls.Load(), messages)
	}
}

func TestChatErrorClassification(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		calls  int32
		want   error
	}{
		{"exhausted", http.StatusBadGateway, `{"error":{"message":"server failure"}}`, 3, nil},
		{"unauthorized", http.StatusUnauthorized, `{"error":{"code":"invalid_api_key"}}`, 1, nil},
		{"context overflow", http.StatusBadRequest, `{"error":{"code":"context_length_exceeded"}}`, 1, contract.ErrContextOverflow},
		{"quota exhausted", http.StatusTooManyRequests, `{"error":{"code":"insufficient_quota"}}`, 1, contract.ErrQuotaUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			}))
			defer server.Close()
			adapter := testAdapter(t, contract.ProviderConfig{Name: "test", BaseURL: server.URL})
			routes := map[contract.AgentRole]contract.Route{contract.RoleReviewer: {Provider: "test", Model: "model"}}
			provider := testProvider(t, routes, []contract.ProviderAdapter{adapter}, 2)
			response, err := provider.Chat(context.Background(), contract.ChatRequest{Role: contract.RoleReviewer, System: "review"})
			var upstream *contract.APIError
			if response != nil || !errors.As(err, &upstream) || upstream.StatusCode != tc.status || calls.Load() != tc.calls {
				t.Fatalf("response = %+v, error = %v, calls = %d", response, err, calls.Load())
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, expected %v", err, tc.want)
			}
			if _, err := provider.Chat(context.Background(), contract.ChatRequest{Role: contract.RoleAnalyst}); !errors.Is(err, contract.ErrRouteNotConfigured) {
				t.Fatalf("error for unconfigured role = %v", err)
			}
		})
	}
}

func TestChatTimeoutAndModelOptions(t *testing.T) {
	var calls atomic.Int32
	unblock := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			<-unblock
			return
		}
		var body map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if string(body["max_completion_tokens"]) != "50" || body["max_tokens"] != nil || body["temperature"] != nil {
			t.Errorf("unexpected body: %+v", body)
		}
		io.WriteString(w, `{"choices":[{"message":{"content":"ok"},"finish_reason":"length"}],"usage":{"prompt_tokens":3,"completion_tokens":2}}`)
	}))
	defer server.Close()
	defer close(unblock)

	adapter := testAdapter(t, contract.ProviderConfig{
		Name: "test", BaseURL: server.URL, Timeout: 200 * time.Millisecond,
		ModelOptions: map[string]contract.ModelOptions{"model": {UseMaxCompletionTokens: true, OmitTemperature: true}},
	})
	routes := map[contract.AgentRole]contract.Route{contract.RoleController: {Provider: "test", Model: "model"}}
	provider := testProvider(t, routes, []contract.ProviderAdapter{adapter}, 1)
	response, err := provider.Chat(context.Background(), contract.ChatRequest{Role: contract.RoleController, System: "plan", MaxTokens: 50})
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 || response.Model != "model" || response.FinishReason != "length" || response.Usage.TotalTokens != 5 {
		t.Fatalf("response = %+v, calls = %d", response, calls.Load())
	}
}

func TestHealthBalanceAndPacing(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/user/balance" || r.Header.Get("X-Test") != "yes" {
			t.Errorf("unexpected health request %s %s", r.Method, r.URL.Path)
		}
		io.WriteString(w, `{"is_available":false}`)
	}))
	defer server.Close()

	adapter := testAdapter(t, contract.ProviderConfig{
		Name: "test", BaseURL: server.URL, CheckBalance: true,
		Headers: http.Header{"X-Test": {"yes"}}, MinRequestInterval: time.Minute,
	})
	if err := adapter.Health(context.Background()); !errors.Is(err, contract.ErrQuotaUnavailable) {
		t.Fatalf("health error = %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()
	if err := adapter.Health(ctx); !errors.Is(err, context.DeadlineExceeded) || calls.Load() != 1 {
		t.Fatalf("paced health error = %v, calls = %d", err, calls.Load())
	}
	if err := adapter.ChatStream(ctx, contract.ModelConfig{}, contract.ChatRequest{}, nil); !errors.Is(err, contract.ErrStreamingDisabled) {
		t.Fatalf("stream error = %v", err)
	}
}

func TestExponentialBackoff(t *testing.T) {
	policy, err := llmprovider.NewExponentialRetryPolicy(4, time.Second, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []time.Duration{time.Second, 2 * time.Second, 3 * time.Second, 3 * time.Second} {
		if got := policy.Backoff(i + 1); got != want {
			t.Errorf("backoff after attempt %d = %s, want %s", i+1, got, want)
		}
	}
}

func testAdapter(t *testing.T, config contract.ProviderConfig) contract.ProviderAdapter {
	t.Helper()
	adapter, err := llmprovider.NewOpenAIAdapter(config)
	if err != nil {
		t.Fatal(err)
	}
	return adapter
}

func testProvider(t *testing.T, routes map[contract.AgentRole]contract.Route, adapters []contract.ProviderAdapter, maxRetries int) contract.ChatProvider {
	t.Helper()
	policy, err := llmprovider.NewExponentialRetryPolicy(maxRetries, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	provider, err := llmprovider.NewProvider(routes, adapters, policy)
	if err != nil {
		t.Fatal(err)
	}
	return provider
}

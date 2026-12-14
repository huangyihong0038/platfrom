// This file exercises the assembled HTTP service with memory and MySQL repositories.
package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"mainplatform/cmd/app/model"
	authcontract "mainplatform/module/auth/contract"
	"mainplatform/module/docgen"
	docgencontract "mainplatform/module/docgen/contract"
	"mainplatform/module/document"
	orchestratorcontract "mainplatform/module/orchestrator/contract"
	"mainplatform/module/redis"
	runstore "mainplatform/module/run"
	"mainplatform/module/session"
	"mainplatform/module/storage"
	"mainplatform/module/task"
	taskcontract "mainplatform/module/task/contract"
)

func TestAssemblyWithMemory(t *testing.T) {
	cfg, cacheServer := smokeConfig(t, "")
	disc, err := newDiscussion(cfg)
	if err != nil {
		t.Fatal(err)
	}
	issuer, verifier, err := newTokens(t.Context(), cfg.JWT)
	if err != nil {
		t.Fatal(err)
	}
	cache, err := redis.NewRedisCache(t.Context(), cfg.Redis)
	if err != nil {
		t.Fatal(err)
	}
	defer closeResource("test Redis", cache)
	store, err := session.NewCachedStore(cache, storage.NewMemory().Messages)
	if err != nil {
		t.Fatal(err)
	}
	history, err := session.New(store, cfg.Session)
	if err != nil {
		t.Fatal(err)
	}
	server, err := newGateway(t.Context(), cfg, orchestratorcontract.Dependencies{
		Discussion: disc,
		Session:    history,
		Tasks:      task.NewMemory(),
		Runs:       runstore.NewMemory(),
		Documents:  document.NewMemory(),
		Generator:  docgen.New(docgencontract.Config{}),
	}, &memoryUsers{}, issuer, verifier, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			t.Error(err)
		}
	}()
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()
	exerciseTaskFlow(t, httpServer.URL, cfg)
	if keys := cacheServer.Keys(); len(keys) != 1 || !strings.HasPrefix(keys[0], cfg.Redis.KeyPrefix+":") {
		t.Fatalf("expected a cached session, got %v", keys)
	}
}

func TestAssemblyWithMySQL(t *testing.T) {
	dsn := os.Getenv("AUTH_MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("set AUTH_MYSQL_TEST_DSN to an isolated MySQL database")
	}
	cfg, _ := smokeConfig(t, dsn)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Gateway.Address = listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	finished := make(chan struct{})
	var serveErr error
	go func() {
		serveErr = serve(ctx, cfg)
		close(finished)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-finished:
			if serveErr != nil {
				t.Errorf("HTTP server stopped with %v", serveErr)
			}
		case <-time.After(5 * time.Second):
			t.Error("HTTP server did not stop after cancellation")
		}
	})

	baseURL := "http://" + cfg.Gateway.Address
	client := &http.Client{Timeout: time.Second}
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	for {
		resp, err := client.Get(baseURL + "/healthz")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("health check returned %d", resp.StatusCode)
			}
			break
		}
		select {
		case <-ticker.C:
		case <-finished:
			t.Fatalf("server stopped during startup: %v", serveErr)
		case <-deadline.C:
			t.Fatalf("server did not start: %v", err)
		}
	}
	exerciseTaskFlow(t, baseURL, cfg)
}

func smokeConfig(t *testing.T, dsn string) (model.Config, *miniredis.Miniredis) {
	t.Helper()
	cache := miniredis.RunT(t)
	llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" ||
			r.Header.Get("Authorization") != "Bearer test-api-key" || req.Model != "smoke-model" ||
			len(req.Messages) == 0 || req.Messages[0].Role != "system" {
			t.Error("unexpected request to fake LLM")
			http.Error(w, "wrong chat request", http.StatusBadRequest)
			return
		}
		var content string
		switch prompt := req.Messages[0].Content; {
		case strings.Contains(prompt, `"questions"`):
			content = `{"questions":[{"from":"analyst","category":"user","text":"Who uses it?"}]}`
		case strings.Contains(prompt, "disputes"):
			content = `{"summary":"Agreed","disputes":[],"modules":[{"name":"Operations dashboard","responsibility":"Display the latest metrics"}]}`
		default:
			content = "Show the latest metrics."
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%q},"finish_reason":"stop"}],"usage":{"completion_tokens":12}}`, content)
	}))
	t.Cleanup(llm.Close)
	env := testEnvironment(t)
	if dsn != "" {
		env["MYSQL_DSN"] = dsn
	}
	env["REDIS_URL"] = "redis://" + cache.Addr() + "/0"
	env["LLM_PROVIDER_FIXTURE_BASE_URL"] = llm.URL + "/v1"
	env["AUTH_SEED_EMAIL"] = rand.Text() + "@example.test"
	env["AUTH_SEED_PASSWORD"] = "fixture password"
	cfg, err := loadConfig(func(key string) string { return env[key] })
	if err != nil {
		t.Fatal(err)
	}
	return cfg, cache
}

func exerciseTaskFlow(t *testing.T, baseURL string, cfg model.Config) {
	t.Helper()
	client := &http.Client{Timeout: 3 * time.Second}
	var token string
	request := func(method, path, body string, wantStatus int) []byte {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, baseURL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != wantStatus {
			t.Fatalf("%s %s returned %d, want %d: %s", method, path, resp.StatusCode, wantStatus, data)
		}
		return data
	}
	request(http.MethodGet, "/healthz", "", http.StatusOK)
	credentials, err := json.Marshal(map[string]string{"email": cfg.Login.SeedEmail, "password": cfg.Login.SeedPassword})
	if err != nil {
		t.Fatal(err)
	}
	var login authcontract.LoginResult
	data := request(http.MethodPost, "/api/v1/auth/login", string(credentials), http.StatusOK)
	if err := json.Unmarshal(data, &login); err != nil || login.Token == "" || !slices.Contains(login.Principal.Roles, "admin") {
		t.Fatal("login did not return an administrator token")
	}
	token = login.Token
	var result struct {
		ID     string                  `json:"id"`
		Status taskcontract.TaskStatus `json:"status"`
	}
	data = request(http.MethodPost, "/api/v1/tasks", `{"requirement":"Build an operations dashboard"}`, http.StatusCreated)
	if err := json.Unmarshal(data, &result); err != nil || result.ID == "" || result.Status != taskcontract.StatusClarifying {
		t.Fatalf("unexpected created task: %s", data)
	}
	taskPath := "/api/v1/tasks/" + result.ID
	request(http.MethodPost, taskPath+"/clarify/answers", `{"answers":{"Who uses it?":"Operations"}}`, http.StatusOK)
	request(http.MethodPost, taskPath+"/advance", "", http.StatusAccepted)
	deadline := time.Now().Add(5 * time.Second)
	for {
		data := request(http.MethodGet, taskPath, "", http.StatusOK)
		if err := json.Unmarshal(data, &result); err != nil {
			t.Fatal(err)
		}
		if result.Status == taskcontract.StatusDone {
			break
		}
		if result.Status == taskcontract.StatusFailed || time.Now().After(deadline) {
			t.Fatalf("task did not complete: %s", data)
		}
		time.Sleep(20 * time.Millisecond)
	}
	markdown := request(http.MethodGet, taskPath+"/export", "", http.StatusOK)
	if !strings.Contains(string(markdown), "Operations dashboard") {
		t.Fatalf("export did not include the discussion result: %s", markdown)
	}
}

type memoryUsers struct {
	user authcontract.User
}

func (r *memoryUsers) GetUserByEmail(_ context.Context, email string) (authcontract.User, bool, error) {
	return r.user, r.user.ID != "" && r.user.Email == email, nil
}

func (r *memoryUsers) GetUserByID(_ context.Context, id string) (authcontract.User, bool, error) {
	return r.user, r.user.ID != "" && r.user.ID == id, nil
}

func (r *memoryUsers) CreateUser(_ context.Context, user authcontract.User) error {
	r.user = user
	return nil
}

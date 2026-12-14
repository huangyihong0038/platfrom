// This file verifies the public HTTP interface against the real task coordinator.
package gateway_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	discussioncontract "mainplatform/module/discussion/contract"
	"mainplatform/module/docgen"
	docgencontract "mainplatform/module/docgen/contract"
	"mainplatform/module/document"
	"mainplatform/module/gateway"
	"mainplatform/module/gateway/contract"
	llmcontract "mainplatform/module/llmprovider/contract"
	"mainplatform/module/orchestrator"
	orchestratorcontract "mainplatform/module/orchestrator/contract"
	"mainplatform/module/run"
	"mainplatform/module/session"
	sessioncontract "mainplatform/module/session/contract"
	"mainplatform/module/storage"
	"mainplatform/module/task"
	taskcontract "mainplatform/module/task/contract"
)

func TestGatewayTaskFlow(t *testing.T) {
	started := make(chan context.Context, 1)
	proceed := make(chan struct{})
	coordinator, _ := newCoordinator(t, discussionStub{
		clarify: func(ctx context.Context, req discussioncontract.ClarifyRequest) {
			principal, ok := contract.PrincipalFromContext(ctx)
			if !ok || principal.Subject != "operator" || len(principal.Roles) != 1 {
				t.Errorf("unexpected identity: %+v", principal)
			}
			if req.Constraints.BackendLanguage != "Go" || req.Constraints.Database != "MySQL" || len(req.Constraints.Notes) != 1 ||
				len(req.Roles) != 1 || req.Roles[0] != (discussioncontract.RoleConfig{
				Role: llmcontract.RoleAnalyst, SystemPrompt: "Ask questions", Temperature: 0.2, MaxTokens: 2000,
			}) {
				t.Errorf("request data was not passed through: %+v", req)
			}
		},
		round: func(ctx context.Context, req discussioncontract.RoundRequest) (*discussioncontract.RoundResult, error) {
			started <- ctx
			select {
			case <-proceed:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			if req.Answers["Who uses it?"] != "Operations" {
				return nil, errors.New("missing clarification answer")
			}
			return &discussioncontract.RoundResult{
				Round: discussioncontract.Round{Index: req.Index, Messages: []discussioncontract.AgentMessage{
					{Role: llmcontract.RoleArchitect, Kind: "opinion", Content: "Use an HTTP API", Tokens: 120},
				}},
				Conclusion: discussioncontract.RoundConclusion{Done: true},
			}, nil
		},
	})
	server := newServer(t, contract.Config{}, coordinator)
	handler := server.Handler()

	created := decode[taskSnapshot](t, request(handler, http.MethodPost, "/api/v1/tasks", `{
		"requirement":"Build an operations dashboard",
		"constraints":{"backend_language":"Go","database":"MySQL","notes":["One server"]},
		"roles":[{"role":"analyst","system_prompt":"Ask questions","temperature":0.2,"max_tokens":2000}]
	}`), http.StatusCreated)
	if created.ID == "" || created.Status != "clarifying" || created.Requirement != "Build an operations dashboard" ||
		len(created.Questions) != 1 || created.Questions[0].Text != "Who uses it?" ||
		created.Answers == nil || created.Error != "" || created.CreatedAt.IsZero() || created.UpdatedAt.IsZero() {
		t.Fatalf("unexpected created task: %+v", created)
	}
	path := "/api/v1/tasks/" + created.ID
	assertError(t, request(handler, http.MethodPost, path+"/advance", ""), http.StatusConflict, "invalid_state")
	answered := decode[taskSnapshot](t, request(handler, http.MethodPost, path+"/clarify/answers",
		`{"answers":{"Who uses it?":"Operations"}}`), http.StatusOK)
	if answered.Status != "clarifying_answered" || answered.Answers["Who uses it?"] != "Operations" {
		t.Fatalf("unexpected answered task: %+v", answered)
	}
	history := decode[messageList](t, request(handler, http.MethodGet, path+"/messages", ""), http.StatusOK)
	if len(history.Messages) != 2 || history.Messages[0].Kind != "question" || history.Messages[1].Kind != "answer" ||
		history.NextCursor != history.Messages[1].ID || history.NextCursor == "" {
		t.Fatalf("unexpected clarification history: %+v", history)
	}

	ctx, cancel := context.WithCancel(t.Context())
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, path+"/advance", nil)
	r.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	cancel()
	accepted := decode[taskSnapshot](t, w, http.StatusAccepted)
	if accepted.Status != "clarifying_answered" || accepted.ID != created.ID {
		t.Fatalf("unexpected accepted snapshot: %+v", accepted)
	}
	workerCtx := receive(t, started)
	principal, ok := contract.PrincipalFromContext(workerCtx)
	if workerCtx.Err() != nil || !ok || principal.Subject != "operator" {
		t.Fatalf("unexpected worker context: %v, principal %+v", workerCtx.Err(), principal)
	}
	assertError(t, request(handler, http.MethodPost, path+"/advance", ""), http.StatusConflict, "invalid_state")
	assertError(t, request(handler, http.MethodGet, path+"/document", ""), http.StatusConflict, "invalid_state")
	if discussing := decode[taskSnapshot](t, request(handler, http.MethodGet, path, ""), http.StatusOK); discussing.Status != "discussing" {
		t.Fatalf("unexpected in-progress task: %+v", discussing)
	}
	close(proceed)
	drainCtx, drainCancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer drainCancel()
	if err := server.Shutdown(drainCtx); err != nil {
		t.Fatal(err)
	}
	if done := decode[taskSnapshot](t, request(handler, http.MethodGet, path, ""), http.StatusOK); done.Status != "done" {
		t.Fatalf("unexpected completed task: %+v", done)
	}

	delta := decode[messageList](t, request(handler, http.MethodGet, path+"/messages?since="+url.QueryEscape(history.NextCursor), ""), http.StatusOK)
	if len(delta.Messages) != 1 || delta.NextCursor != delta.Messages[0].ID || delta.Messages[0].Content != "Use an HTTP API" ||
		delta.Messages[0].Agent != "architect" || delta.Messages[0].Role != "assistant" || delta.Messages[0].Tokens != 120 {
		t.Fatalf("unexpected message delta: %+v", delta)
	}
	latest := decode[messageList](t, request(handler, http.MethodGet, path+"/messages?since="+url.QueryEscape(delta.NextCursor), ""), http.StatusOK)
	if latest.Messages == nil || len(latest.Messages) != 0 || latest.NextCursor != delta.NextCursor {
		t.Fatalf("unexpected empty delta: %+v", latest)
	}
	replay := decode[messageList](t, request(handler, http.MethodGet, path+"/messages?since=stale", ""), http.StatusOK)
	if len(replay.Messages) != 3 || replay.NextCursor != delta.NextCursor {
		t.Fatalf("unexpected replay for stale cursor: %+v", replay)
	}
	runs := decode[runList](t, request(handler, http.MethodGet, path+"/runs", ""), http.StatusOK)
	if len(runs.Runs) != 2 || runs.Runs[0].Phase != "clarify" || runs.Runs[1].ID != delta.Messages[0].RunID ||
		runs.Runs[1].Phase != "discuss" || runs.Runs[1].Status != "completed" || runs.Runs[1].Round != 1 || runs.Runs[1].Rounds != 1 ||
		runs.Runs[1].StartedAt.IsZero() || runs.Runs[1].FinishedAt == nil {
		t.Fatalf("unexpected execution records: %+v", runs)
	}
	doc := decode[struct {
		ID       string `json:"id"`
		TaskID   string `json:"task_id"`
		Title    string `json:"title"`
		Markdown string `json:"markdown"`
		Format   string `json:"format"`
		Version  int    `json:"version"`
		Status   string `json:"status"`
	}](t, request(handler, http.MethodGet, path+"/document", ""), http.StatusOK)
	if doc.ID == "" || doc.TaskID != created.ID || doc.Title == "" || doc.Format != "markdown" || doc.Version != 1 ||
		doc.Status != "final" || !strings.Contains(doc.Markdown, "Operations") {
		t.Fatalf("unexpected document: %+v", doc)
	}
	export := request(handler, http.MethodGet, path+"/export", "")
	if export.Code != http.StatusOK || export.Header().Get("Content-Type") != "text/markdown; charset=utf-8" ||
		export.Header().Get("Content-Disposition") != `attachment; filename="`+created.ID+`.md"` || export.Body.String() != doc.Markdown {
		t.Fatalf("unexpected export: %d %v %s", export.Code, export.Header(), export.Body)
	}
}

func TestGatewayTaskOwnership(t *testing.T) {
	coordinator, tasks := newCoordinator(t, discussionStub{})
	handler := newServer(t, contract.Config{}, coordinator).Handler()
	created := decode[taskSnapshot](t, request(handler, http.MethodPost, "/api/v1/tasks",
		`{"requirement":"Build an internal dashboard","user_id":"other-user"}`), http.StatusCreated)
	task, found, err := tasks.GetTask(t.Context(), created.ID)
	if err != nil || !found || task.UserID != "operator" {
		t.Fatalf("task owner did not come from the authenticated principal: found=%t, error=%v, user_id=%q", found, err, task.UserID)
	}

	path := "/api/v1/tasks/" + created.ID
	for _, tc := range []struct{ method, suffix, body string }{
		{http.MethodGet, "", ""},
		{http.MethodGet, "/messages", ""},
		{http.MethodGet, "/runs", ""},
		{http.MethodGet, "/document", ""},
		{http.MethodGet, "/export", ""},
		{http.MethodPost, "/clarify/answers", `{"answers":{"Who uses it?":"Other team"}}`},
		{http.MethodPost, "/advance", ""},
	} {
		t.Run(tc.method+" "+path+tc.suffix, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, path+tc.suffix, strings.NewReader(tc.body))
			r.Header.Set("Authorization", "Bearer other-token")
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			assertError(t, w, http.StatusNotFound, "task_not_found")
		})
	}
	owned := decode[taskSnapshot](t, request(handler, http.MethodGet, path, ""), http.StatusOK)
	if owned.Status != "clarifying" || len(owned.Answers) != 0 {
		t.Fatalf("an unauthorized request changed the task: %+v", owned)
	}

	if err := tasks.SaveTask(t.Context(), taskcontract.Task{ID: "legacy-task", Status: taskcontract.StatusDone}); err != nil {
		t.Fatal(err)
	}
	assertError(t, request(handler, http.MethodGet, "/api/v1/tasks/legacy-task", ""), http.StatusNotFound, "task_not_found")
}

func TestGatewayErrorsAndMiddleware(t *testing.T) {
	coordinator, tasks := newCoordinator(t, discussionStub{})
	if err := tasks.SaveTask(t.Context(), taskcontract.Task{ID: "no-document", UserID: "operator", Status: taskcontract.StatusDone}); err != nil {
		t.Fatal(err)
	}
	server := newServer(t, contract.Config{MaxBodyBytes: 64, AllowedOrigins: []string{"https://ui.example"}},
		failingTaskReader{Orchestrator: coordinator})
	h := server.Handler()
	for _, tc := range []struct {
		name, method, path, body, code string
		status                         int
	}{
		{"empty requirement", http.MethodPost, "/api/v1/tasks", `{"requirement":" "}`, "invalid_argument", 400},
		{"empty ID", http.MethodGet, "/api/v1/tasks/%20", "", "invalid_argument", 400},
		{"malformed JSON", http.MethodPost, "/api/v1/tasks", `{"requirement":`, "invalid_json", 400},
		{"trailing JSON", http.MethodPost, "/api/v1/tasks", `{} {}`, "invalid_json", 400},
		{"null JSON", http.MethodPost, "/api/v1/tasks", `null`, "invalid_json", 400},
		{"large JSON", http.MethodPost, "/api/v1/tasks", strings.Repeat("a", 65), "payload_too_large", 413},
		{"unknown task", http.MethodGet, "/api/v1/tasks/missing", "", "task_not_found", 404},
		{"unknown task on advance", http.MethodPost, "/api/v1/tasks/missing/advance", "", "task_not_found", 404},
		{"no final document", http.MethodGet, "/api/v1/tasks/no-document/document", "", "document_not_found", 404},
		{"timeout", http.MethodGet, "/api/v1/tasks/timeout", "", "timeout", 504},
		{"internal error", http.MethodGet, "/api/v1/tasks/failure", "", "internal_error", 500},
		{"wrong method", http.MethodGet, "/api/v1/tasks", "", "method_not_allowed", 405},
		{"unknown route", http.MethodGet, "/absent", "", "not_found", 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := request(h, tc.method, tc.path, tc.body)
			assertError(t, w, tc.status, tc.code)
			if strings.Contains(w.Body.String(), "confidential SQL detail") {
				t.Fatalf("internal error leaked: %s", w.Body)
			}
		})
	}

	for _, path := range []string{"/api/v1/tasks", "/api/v1/tasks/no-document/advance"} {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(strings.Repeat("a", 65)))
		r.ContentLength = -1
		r.Header.Set("X-API-Key", "valid-token")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		assertError(t, w, http.StatusRequestEntityTooLarge, "payload_too_large")
	}
	for _, tc := range []struct{ path, token string }{
		{"/api/v1/tasks/no-document", ""}, {"/api/v1/tasks/no-document", "Bearer wrong"},
	} {
		r := httptest.NewRequest(http.MethodGet, tc.path, nil)
		r.Header.Set("Origin", "https://ui.example")
		r.Header.Set("Authorization", tc.token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		assertError(t, w, http.StatusUnauthorized, "unauthorized")
		if w.Header().Get("Access-Control-Allow-Origin") != "https://ui.example" {
			t.Fatalf("CORS header missing from API error: %v", w.Header())
		}
	}
	for origin, status := range map[string]int{"https://ui.example": http.StatusNoContent, "https://denied.example": http.StatusForbidden} {
		r := httptest.NewRequest(http.MethodOptions, "/api/v1/tasks", nil)
		r.Header.Set("Origin", origin)
		r.Header.Set("Access-Control-Request-Method", http.MethodPost)
		r.Header.Set("Access-Control-Request-Headers", "authorization, content-type")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status || status == http.StatusNoContent && (w.Header().Get("Access-Control-Allow-Origin") != origin ||
			!strings.Contains(w.Header().Get("Access-Control-Allow-Headers"), "Authorization")) ||
			status == http.StatusForbidden && w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatalf("unexpected preflight for %s: %d %v", origin, w.Code, w.Header())
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if health := decode[map[string]string](t, w, http.StatusOK); health["status"] != "ok" {
		t.Fatalf("unexpected health: %v", health)
	}
}

func TestGatewayAdvanceCancellation(t *testing.T) {
	for _, reason := range []string{"advance timeout", "shutdown deadline"} {
		t.Run(reason, func(t *testing.T) {
			started := make(chan context.Context, 1)
			coordinator, tasks := newCoordinator(t, discussionStub{round: func(ctx context.Context, _ discussioncontract.RoundRequest) (*discussioncontract.RoundResult, error) {
				started <- ctx
				<-ctx.Done()
				return nil, fmt.Errorf("confidential SQL detail: %w", ctx.Err())
			}})
			if err := tasks.SaveTask(t.Context(), taskcontract.Task{ID: "pending", UserID: "operator", Status: taskcontract.StatusClarifyingAnswered}); err != nil {
				t.Fatal(err)
			}
			cfg := contract.Config{}
			if reason == "advance timeout" {
				cfg.AdvanceTimeout = 100 * time.Millisecond
			}
			server := newServer(t, cfg, coordinator)
			h := server.Handler()
			path := "/api/v1/tasks/pending"
			decode[taskSnapshot](t, request(h, http.MethodPost, path+"/advance", ""), http.StatusAccepted)
			workerCtx := receive(t, started)
			if reason == "shutdown deadline" {
				ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
				defer cancel()
				if err := server.Shutdown(ctx); !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("shutdown returned %v", err)
				}
				assertError(t, request(h, http.MethodPost, path+"/advance", ""), http.StatusServiceUnavailable, "service_unavailable")
			}
			receive(t, workerCtx.Done())
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			if err := server.Shutdown(ctx); err != nil {
				t.Fatal(err)
			}
			failed := decode[taskSnapshot](t, request(h, http.MethodGet, path, ""), http.StatusOK)
			if failed.Status != "failed" || failed.Error != "task execution failed" {
				t.Fatalf("unexpected failure snapshot: %+v", failed)
			}
			runs := decode[runList](t, request(h, http.MethodGet, path+"/runs", ""), http.StatusOK)
			if len(runs.Runs) != 1 || runs.Runs[0].Status != "failed" || runs.Runs[0].ErrorMessage == "" ||
				strings.Contains(runs.Runs[0].ErrorMessage, "confidential SQL detail") {
				t.Fatalf("unexpected failed run: %+v", runs)
			}
			if reason == "advance timeout" && runs.Runs[0].ErrorCode != "provider_timeout" {
				t.Fatalf("unexpected timeout code: %+v", runs.Runs[0])
			}
		})
	}
}

func TestGatewayStart(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	coordinator, _ := newCoordinator(t, discussionStub{})
	server := newServer(t, contract.Config{Address: address}, coordinator)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- server.Start(ctx) }()
	client := &http.Client{Timeout: time.Second}
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		resp, err := client.Get("http://" + address + "/healthz")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("health returned %d", resp.StatusCode)
			}
			break
		}
		select {
		case <-ticker.C:
		case err := <-done:
			t.Fatalf("server stopped before serving health: %v", err)
		case <-ctx.Done():
			t.Fatalf("server did not serve health: %v", err)
		}
	}
	cancel()
	if err := receive(t, done); err != nil {
		t.Fatalf("server returned %v after cancellation", err)
	}
}

type taskSnapshot struct {
	ID          string                               `json:"id"`
	Requirement string                               `json:"requirement"`
	Status      string                               `json:"status"`
	Questions   []discussioncontract.ClarifyQuestion `json:"questions"`
	Answers     map[string]string                    `json:"answers"`
	Error       string                               `json:"error"`
	CreatedAt   time.Time                            `json:"created_at"`
	UpdatedAt   time.Time                            `json:"updated_at"`
}

type messageList struct {
	Messages   []sessioncontract.Message `json:"messages"`
	NextCursor string                    `json:"next_cursor"`
}

type runList struct {
	Runs []struct {
		ID           string     `json:"id"`
		Phase        string     `json:"phase"`
		Status       string     `json:"status"`
		Round        int        `json:"round"`
		Rounds       int        `json:"rounds"`
		ErrorCode    string     `json:"error_code"`
		ErrorMessage string     `json:"error_message"`
		StartedAt    time.Time  `json:"started_at"`
		FinishedAt   *time.Time `json:"finished_at"`
	} `json:"runs"`
}

type discussionStub struct {
	clarify func(context.Context, discussioncontract.ClarifyRequest)
	round   func(context.Context, discussioncontract.RoundRequest) (*discussioncontract.RoundResult, error)
}

func (s discussionStub) Clarify(ctx context.Context, req discussioncontract.ClarifyRequest) (*discussioncontract.ClarifyResult, error) {
	if s.clarify != nil {
		s.clarify(ctx, req)
	}
	return &discussioncontract.ClarifyResult{Merged: []discussioncontract.ClarifyQuestion{
		{From: llmcontract.RoleAnalyst, Category: "user", Text: "Who uses it?"},
	}}, nil
}

func (s discussionStub) Discuss(context.Context, discussioncontract.DiscussRequest) (*discussioncontract.DiscussResult, error) {
	return nil, errors.New("expected round-level discussion")
}

func (s discussionStub) DiscussRound(ctx context.Context, req discussioncontract.RoundRequest) (*discussioncontract.RoundResult, error) {
	return s.round(ctx, req)
}

type failingTaskReader struct {
	orchestratorcontract.Orchestrator
}

func (f failingTaskReader) GetTask(ctx context.Context, id string) (*taskcontract.Task, error) {
	switch id {
	case "timeout":
		return nil, fmt.Errorf("load task: %w", context.DeadlineExceeded)
	case "failure":
		return nil, errors.New("confidential SQL detail")
	default:
		return f.Orchestrator.GetTask(ctx, id)
	}
}

type authenticator struct{}

func (authenticator) Authenticate(_ context.Context, token string) (contract.Principal, error) {
	switch token {
	case "valid-token":
		return contract.Principal{Subject: "operator", Roles: []string{"user"}}, nil
	case "other-token":
		return contract.Principal{Subject: "other-user", Roles: []string{"user"}}, nil
	default:
		return contract.Principal{}, errors.New("invalid token")
	}
}

func newCoordinator(t *testing.T, discussion discussioncontract.Discussion) (orchestratorcontract.Orchestrator, taskcontract.Repository) {
	t.Helper()
	history, err := session.New(storage.NewMemory().Messages, sessioncontract.Config{})
	if err != nil {
		t.Fatal(err)
	}
	tasks := task.NewMemory()
	coordinator, err := orchestrator.New(orchestratorcontract.Dependencies{
		Discussion: discussion, Session: history, Tasks: tasks, Runs: run.NewMemory(),
		Documents: document.NewMemory(), Generator: docgen.New(docgencontract.Config{}),
	})
	if err != nil {
		t.Fatal(err)
	}
	return coordinator, tasks
}

func newServer(t *testing.T, cfg contract.Config, coordinator orchestratorcontract.Orchestrator) *contract.Server {
	t.Helper()
	server, err := gateway.New(cfg, coordinator, authenticator{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	})
	return server
}

func request(handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer valid-token")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}

func decode[T any](t *testing.T, w *httptest.ResponseRecorder, status int) T {
	t.Helper()
	if w.Code != status || w.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("unexpected response: %d %v %s", w.Code, w.Header(), w.Body)
	}
	var body T
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body
}

func assertError(t *testing.T, w *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	result := decode[struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}](t, w, status)
	if result.Error.Code != code || result.Error.Message == "" {
		t.Fatalf("unexpected error response: %s", w.Body)
	}
}

func receive[T any](t *testing.T, values <-chan T) T {
	t.Helper()
	select {
	case value := <-values:
		return value
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for server")
		var zero T
		return zero
	}
}

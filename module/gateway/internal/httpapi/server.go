// Package httpapi implements the gateway routes, middleware, and server lifecycle.
package httpapi

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	authcontract "mainplatform/module/auth/contract"
	"mainplatform/module/gateway/internal/httpapi/model"
	orchestratorcontract "mainplatform/module/orchestrator/contract"
	registrationcontract "mainplatform/module/registration/contract"
	taskcontract "mainplatform/module/task/contract"
)

// Authenticator verifies a credential and returns its identity.
type Authenticator interface {
	Authenticate(ctx context.Context, token string) (authcontract.Principal, error)
}

// LoginService exchanges user credentials for an access token.
type LoginService interface {
	Login(ctx context.Context, email, password string) (authcontract.LoginResult, error)
}

type principalKey struct{}

// PrincipalFromContext returns the identity established by the authentication middleware.
func PrincipalFromContext(ctx context.Context) (authcontract.Principal, bool) {
	principal, ok := ctx.Value(principalKey{}).(authcontract.Principal)
	return principal, ok
}

// Server exposes the orchestrator as HTTP endpoints and owns accepted advances until they finish.
type Server struct {
	cfg        model.Config
	orch       orchestratorcontract.Orchestrator
	auth       Authenticator
	login      LoginService
	registrar registrationcontract.RegisterService
	loginLimit *loginLimiter
	httpServer *http.Server
	lifecycle  context.Context
	cancel     context.CancelFunc

	mu       sync.Mutex
	closing  bool
	advances int
	drained  chan struct{}
}

func New(cfg model.Config, orch orchestratorcontract.Orchestrator, auth Authenticator, registrar registrationcontract.RegisterService ,login ...LoginService) (*Server, error) {
	if orch == nil || auth == nil {
		return nil, fmt.Errorf("%w: orchestrator and authenticator are required", model.ErrInvalidConfig)
	}
	if len(login) > 1 {
		return nil, fmt.Errorf("%w: at most one login service can be supplied", model.ErrInvalidConfig)
	}
	if cfg.ReadTimeout < 0 || cfg.WriteTimeout < 0 || cfg.IdleTimeout < 0 || cfg.AdvanceTimeout < 0 || cfg.MaxBodyBytes < 0 {
		return nil, fmt.Errorf("%w: timeouts and body limit must be nonnegative", model.ErrInvalidConfig)
	}
	cfg.Address = cmp.Or(cfg.Address, ":8080")
	cfg.ReadTimeout = cmp.Or(cfg.ReadTimeout, 10*time.Second)
	cfg.WriteTimeout = cmp.Or(cfg.WriteTimeout, time.Minute)
	cfg.IdleTimeout = cmp.Or(cfg.IdleTimeout, time.Minute)
	cfg.AdvanceTimeout = cmp.Or(cfg.AdvanceTimeout, 5*time.Minute)
	cfg.MaxBodyBytes = cmp.Or(cfg.MaxBodyBytes, 1<<20)
	cfg.AllowedOrigins = slices.Clone(cfg.AllowedOrigins)

	lifecycle, cancel := context.WithCancel(context.Background())
	s := &Server{cfg: cfg, orch: orch, auth: auth, registrar: registrar, lifecycle: lifecycle, cancel: cancel, drained: make(chan struct{})}
	if len(login) == 1 && login[0] != nil {
		s.login = login[0]
		s.loginLimit = newLoginLimiter()
	}

	s.httpServer = &http.Server{
		Addr: cfg.Address, Handler: s.routes(), ReadTimeout: cfg.ReadTimeout,
		WriteTimeout: cfg.WriteTimeout, IdleTimeout: cfg.IdleTimeout,
		BaseContext: func(net.Listener) context.Context { return lifecycle },
	}
	return s, nil
}

// Handler returns the configured gateway for use with an existing HTTP server.
func (s *Server) Handler() http.Handler {
	return s.httpServer.Handler
}

// Start serves HTTP until the application context is canceled or Shutdown is called.
func (s *Server) Start(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	shutdown := make(chan error, 1)
	stop := context.AfterFunc(ctx, func() {
		s.cancel()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		shutdown <- s.Shutdown(shutdownCtx)
	})
	err := s.httpServer.ListenAndServe()
	canceled := !stop()
	if !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	if canceled {
		return <-shutdown
	}
	return nil
}

// Shutdown stops accepting advances and drains requests and workers within ctx's deadline.
func (s *Server) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	if !s.closing {
		s.closing = true
		if s.advances == 0 {
			close(s.drained)
		}
	}
	s.mu.Unlock()
	defer s.cancel()

	err := s.httpServer.Shutdown(ctx)
	select {
	case <-s.drained:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Server) routes() http.Handler {
	api := http.NewServeMux()
	api.Handle("/api/v1/tasks", allowMethod(http.MethodPost, s.createTask))
	api.Handle("/api/v1/tasks/{id}", s.ownedTaskHandler(http.MethodGet, s.getTask))
	api.Handle("/api/v1/tasks/{id}/runs", s.ownedTaskHandler(http.MethodGet, s.listRuns))
	api.Handle("/api/v1/tasks/{id}/clarify/answers", s.ownedTaskHandler(http.MethodPost, s.submitAnswers))
	api.Handle("/api/v1/tasks/{id}/advance", s.ownedTaskHandler(http.MethodPost, s.advanceTask))
	api.Handle("/api/v1/tasks/{id}/messages", s.ownedTaskHandler(http.MethodGet, s.getMessages))
	api.Handle("/api/v1/tasks/{id}/document", s.ownedTaskHandler(http.MethodGet, s.getDocument))
	api.Handle("/api/v1/tasks/{id}/export", s.ownedTaskHandler(http.MethodGet, s.exportDocument))

	api.HandleFunc("/", notFound)

	mux := http.NewServeMux()
	mux.Handle("/api/v1/", s.authenticate(s.limitBody(api)))
	if s.login != nil {
		loginRoute := allowMethod(http.MethodPost, s.limitBody(http.HandlerFunc(s.loginUser)).ServeHTTP)
		mux.HandleFunc("/api/v1/auth/login", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			loginRoute.ServeHTTP(w, r)
		})
	}
	if s.registrar != nil {
    	mux.Handle("/api/v1/auth/register",
        s.limitBody(allowMethod(http.MethodPost, s.registerUser)))
	}
	mux.Handle("/healthz", allowMethod(http.MethodGet, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}))
	mux.HandleFunc("/", notFound)
	return s.withCORS(mux)
}

func (s *Server) loginUser(w http.ResponseWriter, r *http.Request) {
	var req model.LoginRequest
	if err := readJSON(r, &req); err != nil {
		writeRequestError(w, r, err)
		return
	}
	email := authcontract.NormalizeEmail(req.Email)
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if retryAfter := s.loginLimit.retryAfter(host, email, time.Now()); retryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many login attempts")
		return
	}
	result, err := s.login.Login(r.Context(), email, req.Password)
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, result)
	case errors.Is(err, authcontract.ErrInvalidCredentials):
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "invalid credentials")
	case errors.Is(err, authcontract.ErrUserDisabled):
		writeError(w, http.StatusForbidden, "forbidden", "user disabled")
	case errors.Is(err, authcontract.ErrUnavailable):
		writeError(w, http.StatusServiceUnavailable, "service_unavailable", "login service unavailable")
	case errors.Is(err, context.DeadlineExceeded):
		writeError(w, http.StatusGatewayTimeout, "timeout", "operation timed out")
	default:
		slog.ErrorContext(r.Context(), "login failed")
		writeError(w, http.StatusInternalServerError, "internal_error", "internal server error")
	}
}

func (s *Server) registerUser(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")

	var req registrationcontract.RegisterRequest
	if err := readJSON(r, &req); err != nil {
		writeRequestError(w, r, err)
		return
	}

	account, err := s.registrar.Register(r.Context(), req)
	switch {
	case err == nil:
		writeJSON(w, http.StatusCreated, account)
	case errors.Is(err, registrationcontract.ErrInvalidEmail):
		writeError(w, http.StatusBadRequest, "invalid_email", "invalid email")
	case errors.Is(err, registrationcontract.ErrEmptyName):
		writeError(w, http.StatusBadRequest, "invalid_name", "name must contain 1 to 64 characters")
	case errors.Is(err, registrationcontract.ErrWeakPassword):
		writeError(w, http.StatusBadRequest, "weak_password", "password must contain 8 to 72 bytes")
	case errors.Is(err, registrationcontract.ErrEmailExists):
		writeError(w, http.StatusConflict, "email_exists", "email already exists")
	case errors.Is(err, registrationcontract.ErrUnavailable):
		writeError(w, http.StatusServiceUnavailable, "service_unavailable", "registration service unavailable")
	default:
		writeRequestError(w, r, err)
	}
}

func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		token := strings.TrimSpace(r.Header.Get("X-API-Key"))
		authorization := strings.Fields(r.Header.Get("Authorization"))
		if len(authorization) == 2 && strings.EqualFold(authorization[0], "Bearer") {
			token = authorization[1]
		}
		if token != "" {
			principal, err := s.auth.Authenticate(r.Context(), token)
			if err == nil && strings.TrimSpace(principal.Subject) != "" {
				ctx := context.WithValue(r.Context(), principalKey{}, principal)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}
		}
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication failed")
	})
}

func (s *Server) withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Add("Vary", "Origin")
		origin := r.Header.Get("Origin")
		allowedOrigin := ""
		if origin != "" {
			if slices.Contains(s.cfg.AllowedOrigins, "*") {
				allowedOrigin = "*"
			} else if slices.Contains(s.cfg.AllowedOrigins, origin) {
				allowedOrigin = origin
			}
		}
		if allowedOrigin != "" {
			header.Set("Access-Control-Allow-Origin", allowedOrigin)
			header.Set("Access-Control-Expose-Headers", "Content-Disposition, Retry-After")
		}
		method := r.Header.Get("Access-Control-Request-Method")
		if r.Method == http.MethodOptions && origin != "" && method != "" {
			header.Add("Vary", "Access-Control-Request-Method")
			header.Add("Vary", "Access-Control-Request-Headers")
			if allowedOrigin == "" || (method != http.MethodGet && method != http.MethodPost) {
				writeError(w, http.StatusForbidden, "cors_forbidden", "cross-origin request is not allowed")
				return
			}
			header.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			header.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-API-Key")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength > s.cfg.MaxBodyBytes {
			writeRequestError(w, r, &http.MaxBytesError{Limit: s.cfg.MaxBodyBytes})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxBodyBytes)
		next.ServeHTTP(w, r)
	})
}

func (s *Server) createTask(w http.ResponseWriter, r *http.Request) {
	var req model.CreateTaskRequest
	if err := readJSON(r, &req); err != nil {
		writeRequestError(w, r, err)
		return
	}
	principal, _ := PrincipalFromContext(r.Context())
	create := req.OrchestratorRequest()
	create.UserID = principal.Subject
	task, err := s.orch.CreateTask(r.Context(), create)
	if task == nil {
		writeRequestError(w, r, err)
		return
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "task clarification failed", "task_id", task.ID, "error", err)
	}
	writeJSON(w, http.StatusCreated, model.NewTaskResponse(task))
}

func (s *Server) ownedTaskHandler(method string, handler func(http.ResponseWriter, *http.Request, *taskcontract.Task)) http.Handler {
	return allowMethod(method, func(w http.ResponseWriter, r *http.Request) {
		task, err := s.orch.GetTask(r.Context(), r.PathValue("id"))
		if err != nil {
			writeRequestError(w, r, err)
			return
		}
		principal, ok := PrincipalFromContext(r.Context())
		// Treat another user's task and a legacy task without an owner as absent.
		if !ok || task.UserID == "" || task.UserID != principal.Subject {
			writeRequestError(w, r, orchestratorcontract.ErrTaskNotFound)
			return
		}
		handler(w, r, task)
	})
}

func (s *Server) getTask(w http.ResponseWriter, _ *http.Request, task *taskcontract.Task) {
	writeJSON(w, http.StatusOK, model.NewTaskResponse(task))
}

func (s *Server) submitAnswers(w http.ResponseWriter, r *http.Request, ownedTask *taskcontract.Task) {
	var req model.SubmitAnswersRequest
	if err := readJSON(r, &req); err != nil {
		writeRequestError(w, r, err)
		return
	}
	task, err := s.orch.SubmitAnswers(r.Context(), orchestratorcontract.SubmitAnswersRequest{
		TaskID: ownedTask.ID, Answers: req.Answers,
	})
	if err != nil {
		writeRequestError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, model.NewTaskResponse(task))
}

func (s *Server) advanceTask(w http.ResponseWriter, r *http.Request, ownedTask *taskcontract.Task) {
	if _, err := io.Copy(io.Discard, r.Body); err != nil {
		writeRequestError(w, r, err)
		return
	}
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		writeError(w, http.StatusServiceUnavailable, "service_unavailable", "server is shutting down")
		return
	}
	s.advances++
	s.mu.Unlock()

	taskID := ownedTask.ID
	task, execute, err := s.orch.PrepareAdvance(r.Context(), taskID)
	if err != nil {
		s.finishAdvance()
		writeRequestError(w, r, err)
		return
	}
	principal, _ := PrincipalFromContext(r.Context())
	workerCtx := context.WithValue(s.lifecycle, principalKey{}, principal)
	go func() {
		defer s.finishAdvance()
		ctx, cancel := context.WithTimeout(workerCtx, s.cfg.AdvanceTimeout)
		defer cancel()
		if _, err := execute(ctx); err != nil {
			slog.ErrorContext(ctx, "gateway advance failed", "task_id", taskID, "error", err)
		}
	}()
	writeJSON(w, http.StatusAccepted, model.NewTaskResponse(task))
}

func (s *Server) finishAdvance() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.advances--
	if s.closing && s.advances == 0 {
		close(s.drained)
	}
}

func (s *Server) getMessages(w http.ResponseWriter, r *http.Request, task *taskcontract.Task) {
	messages, err := s.orch.GetMessages(r.Context(), task.ID)
	if err != nil {
		writeRequestError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, model.NewMessagesResponse(messages, r.URL.Query().Get("since")))
}

func (s *Server) listRuns(w http.ResponseWriter, r *http.Request, task *taskcontract.Task) {
	runs, err := s.orch.ListRuns(r.Context(), task.ID)
	if err != nil {
		writeRequestError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, model.NewRunsResponse(runs))
}

func (s *Server) getDocument(w http.ResponseWriter, r *http.Request, task *taskcontract.Task) {
	doc, err := s.orch.GetDocument(r.Context(), task.ID)
	if err != nil {
		writeRequestError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, model.NewDocumentResponse(doc))
}

func (s *Server) exportDocument(w http.ResponseWriter, r *http.Request, task *taskcontract.Task) {
	doc, err := s.orch.GetDocument(r.Context(), task.ID)
	if err != nil {
		writeRequestError(w, r, err)
		return
	}
	name := strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' {
			return r
		}
		return '_'
	}, doc.TaskID)
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.md"`)
	_, _ = io.WriteString(w, doc.Markdown)
}

func allowMethod(method string, handler http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != method {
			w.Header().Set("Allow", method)
			writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
			return
		}
		handler(w, r)
	})
}

func notFound(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotFound, "not_found", "route not found")
}

func readJSON(r *http.Request, dest any) error {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return errors.Join(model.ErrInvalidJSON, err)
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' || json.Unmarshal(body, dest) != nil {
		return model.ErrInvalidJSON
	}
	return nil
}

func writeRequestError(w http.ResponseWriter, r *http.Request, err error) {
	var oversized *http.MaxBytesError
	switch {
	case errors.As(err, &oversized):
		writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "request body is too large")
	case errors.Is(err, context.DeadlineExceeded):
		writeError(w, http.StatusGatewayTimeout, "timeout", "operation timed out")
	case errors.Is(err, model.ErrInvalidJSON):
		writeError(w, http.StatusBadRequest, "invalid_json", model.ErrInvalidJSON.Error())
	case errors.Is(err, orchestratorcontract.ErrEmptyRequirement):
		writeError(w, http.StatusBadRequest, "invalid_argument", orchestratorcontract.ErrEmptyRequirement.Error())
	case errors.Is(err, orchestratorcontract.ErrEmptyTaskID):
		writeError(w, http.StatusBadRequest, "invalid_argument", orchestratorcontract.ErrEmptyTaskID.Error())
	case errors.Is(err, orchestratorcontract.ErrTaskNotFound):
		writeError(w, http.StatusNotFound, "task_not_found", orchestratorcontract.ErrTaskNotFound.Error())
	case errors.Is(err, orchestratorcontract.ErrDocumentNotFound):
		writeError(w, http.StatusNotFound, "document_not_found", orchestratorcontract.ErrDocumentNotFound.Error())
	case errors.Is(err, orchestratorcontract.ErrInvalidState):
		writeError(w, http.StatusConflict, "invalid_state", orchestratorcontract.ErrInvalidState.Error())
	default:
		slog.ErrorContext(r.Context(), "gateway request failed", "method", r.Method, "path", r.URL.Path, "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "internal server error")
	}
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, model.ErrorResponse{Error: model.ErrorDetail{Code: code, Message: message}})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

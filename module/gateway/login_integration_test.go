// This file verifies the public login route, its error mapping, and bearer authentication.
package gateway_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"mainplatform/module/auth"
	authcontract "mainplatform/module/auth/contract"
	discussioncontract "mainplatform/module/discussion/contract"
	"mainplatform/module/gateway"
	"mainplatform/module/gateway/contract"
)

func TestMySQLLoginThroughGateway(t *testing.T) {
	dsn := os.Getenv("AUTH_MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("set AUTH_MYSQL_TEST_DSN to an isolated MySQL database")
	}
	ctx := t.Context()
	loginCfg := authcontract.LoginConfig{
		DSN: dsn, SeedEmail: "gateway-" + strings.ToLower(rand.Text()) + "@example.com", SeedPassword: "test seed password",
	}
	users, err := auth.NewMySQL(ctx, loginCfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = users.Close() })
	jwtCfg := authcontract.Config{Issuer: "gateway-integration", Secret: strings.Repeat("s", 32)}
	issuer, err := auth.NewIssuer(jwtCfg)
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := auth.NewVerifier(jwtCfg)
	if err != nil {
		t.Fatal(err)
	}
	login, err := auth.NewLogin(ctx, loginCfg, users, issuer)
	if err != nil {
		t.Fatal(err)
	}

	var principal contract.Principal
	coordinator, _ := newCoordinator(t, discussionStub{
		clarify: func(ctx context.Context, _ discussioncontract.ClarifyRequest) {
			principal, _ = contract.PrincipalFromContext(ctx)
		},
	})
	server, err := gateway.New(contract.Config{}, coordinator, verifier, nil, login)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Shutdown(context.Background()) })

	body, err := json.Marshal(map[string]string{"email": strings.ToUpper(loginCfg.SeedEmail), "password": loginCfg.SeedPassword})
	if err != nil {
		t.Fatal(err)
	}
	w := sendLogin(server.Handler(), http.MethodPost, string(body), "192.0.2.1:10001")
	result := decode[contract.LoginResult](t, w, http.StatusOK)
	if result.Token == "" || result.ExpiresAt.IsZero() || result.Principal.Subject == "" ||
		!slices.Equal(result.Principal.Roles, []string{"admin"}) || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("missing login result or no-store header")
	}
	for _, key := range []string{`"token"`, `"expires_at"`, `"principal"`, `"subject"`, `"roles"`} {
		if !strings.Contains(w.Body.String(), key) {
			t.Errorf("login JSON missing %s", key)
		}
	}
	if err := users.Close(); err != nil {
		t.Fatal(err)
	}

	r := httptest.NewRequest(http.MethodPost, "/api/v1/tasks", strings.NewReader(`{"requirement":"Build a reporting tool"}`))
	r.Header.Set("Authorization", "Bearer "+result.Token)
	w = httptest.NewRecorder()
	server.Handler().ServeHTTP(w, r)
	decode[taskSnapshot](t, w, http.StatusCreated)
	if principal.Subject != result.Principal.Subject || !slices.Equal(principal.Roles, result.Principal.Roles) {
		t.Fatalf("unexpected request identity: %+v", principal)
	}
	w = sendLogin(server.Handler(), http.MethodPost, string(body), "192.0.2.1:10002")
	assertError(t, w, http.StatusServiceUnavailable, "service_unavailable")
}

func TestLoginStatusAndRateLimits(t *testing.T) {
	coordinator, _ := newCoordinator(t, discussionStub{})
	server, err := gateway.New(contract.Config{MaxBodyBytes: 128}, coordinator, authenticator{}, nil, loginStub{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Shutdown(context.Background()) })
	handler := server.Handler()
	for _, tc := range []struct {
		method, body, code string
		status             int
	}{
		{http.MethodPost, `{"email":"missing@example.com","password":"x"}`, "invalid_credentials", 401},
		{http.MethodPost, `{"email":"disabled@example.com","password":"x"}`, "forbidden", 403},
		{http.MethodPost, `{"email":"unavailable@example.com","password":"x"}`, "service_unavailable", 503},
		{http.MethodPost, `{"email":`, "invalid_json", 400},
		{http.MethodPost, strings.Repeat("x", 129), "payload_too_large", 413},
		{http.MethodGet, "", "method_not_allowed", 405},
	} {
		w := sendLogin(handler, tc.method, tc.body, "192.0.2.2:10000")
		assertError(t, w, tc.status, tc.code)
		if strings.Contains(w.Body.String(), "database detail") {
			t.Fatal("login response exposed a storage error")
		}
	}
	for range 5 {
		w := sendLogin(handler, http.MethodPost, `{"email":" throttle@example.com ","password":"x"}`, "192.0.2.3:10000")
		assertError(t, w, http.StatusUnauthorized, "invalid_credentials")
	}
	w := sendLogin(handler, http.MethodPost, `{"email":"THROTTLE@example.com","password":"x"}`, "192.0.2.4:10000")
	assertError(t, w, http.StatusTooManyRequests, "rate_limited")
	if w.Header().Get("Retry-After") == "" {
		t.Fatal("rate limit response missing Retry-After")
	}
	for attempt := range 21 {
		email := rand.Text() + "@example.com"
		body := `{"email":"` + email + `","password":"x"}`
		w := sendLogin(handler, http.MethodPost, body, "192.0.2.5:10000")
		if attempt == 20 {
			assertError(t, w, http.StatusTooManyRequests, "rate_limited")
		} else {
			assertError(t, w, http.StatusUnauthorized, "invalid_credentials")
		}
	}
}

type loginStub struct{}

func (loginStub) Login(_ context.Context, email, _ string) (contract.LoginResult, error) {
	switch email {
	case "disabled@example.com":
		return contract.LoginResult{}, authcontract.ErrUserDisabled
	case "unavailable@example.com":
		return contract.LoginResult{}, errors.Join(authcontract.ErrUnavailable, errors.New("database detail"))
	default:
		return contract.LoginResult{}, authcontract.ErrInvalidCredentials
	}
}

func sendLogin(handler http.Handler, method, body, address string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/api/v1/auth/login", strings.NewReader(body))
	r.RemoteAddr = address
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}

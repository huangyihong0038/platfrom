// This file verifies environment defaults, file loading, and startup validation.
package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	llmcontract "mainplatform/module/llmprovider/contract"
)

func TestLoadConfig(t *testing.T) {
	env := testEnvironment(t)
	env["APP_ALLOWED_ORIGINS"] = " https://example.test, , http://localhost:3000 "
	env["MYSQL_MAX_OPEN_CONNS"] = "12"
	env["MYSQL_MAX_IDLE_CONNS"] = "4"
	env["MYSQL_CONN_MAX_LIFETIME"] = "2m"
	env["REDIS_TTL"] = "45s"
	env["AUTH_SEED_EMAIL"] = " Operator@Example.Test "
	env["AUTH_SEED_PASSWORD"] = " fixture password "
	env["DISCUSSION_MAX_ROUNDS"] = "2"
	env["DISCUSSION_CONCURRENCY"] = "1"
	env["LLM_ROUTE_ANALYST"] = "fixture:example/model:variant"
	cfg, err := loadConfig(func(key string) string { return env[key] })
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Gateway.Address != ":8080" || cfg.Gateway.ReadTimeout != 10*time.Second || cfg.Gateway.WriteTimeout != time.Minute ||
		cfg.Gateway.IdleTimeout != time.Minute || cfg.Gateway.AdvanceTimeout != 5*time.Minute || cfg.Gateway.MaxBodyBytes != 1<<20 ||
		!slices.Equal(cfg.Gateway.AllowedOrigins, []string{"https://example.test", "http://localhost:3000"}) {
		t.Fatalf("unexpected HTTP configuration: %+v", cfg.Gateway)
	}
	if cfg.MySQL.MaxOpenConns != 12 || cfg.MySQL.MaxIdleConns != 4 || cfg.MySQL.ConnMaxLifetime != 2*time.Minute ||
		cfg.Login.DSN != cfg.MySQL.DSN || cfg.Login.MaxOpenConns != 12 || cfg.Login.MaxIdleConns != 4 {
		t.Fatal("MySQL pool settings were not mapped to the repositories")
	}
	if cfg.Redis.KeyPrefix != "mainplatform:session" || cfg.Redis.TTL != 45*time.Second || cfg.Session.DefaultBudget != 8000 {
		t.Fatal("unexpected Redis or session configuration")
	}
	if cfg.JWT.Algorithm != "HS256" || cfg.JWT.Issuer != "mainplatform" || cfg.JWT.AccessTTL != time.Hour || cfg.JWT.Leeway != time.Minute ||
		cfg.Login.BcryptCost != 12 || cfg.Login.SeedEmail != "operator@example.test" || cfg.Login.SeedPassword != env["AUTH_SEED_PASSWORD"] {
		t.Fatal("unexpected JWT or login configuration")
	}
	if len(cfg.LLM) != 1 || cfg.LLM[0].Timeout != 30*time.Second || len(cfg.Routes) != 4 || cfg.Routes[llmcontract.RoleAnalyst].Model != "example/model:variant" {
		t.Fatal("unexpected LLM configuration")
	}
	if cfg.Discussion.MaxRounds != 2 || cfg.Discussion.Concurrency != 1 || len(cfg.Discussion.Roles) != 1 {
		t.Fatalf("unexpected discussion configuration: %+v", cfg.Discussion)
	}
	if role := cfg.Discussion.Roles[0]; role.Role != llmcontract.RoleAnalyst || role.SystemPrompt != "Analyze the brief" ||
		role.Temperature != 0.2 || role.MaxTokens != 2000 {
		t.Fatalf("unexpected discussion role: %+v", role)
	}
}

func TestLoadConfigRejectsInvalidSettings(t *testing.T) {
	for _, test := range []struct {
		name, key, value string
	}{
		{"missing DSN", "MYSQL_DSN", ""},
		{"no database in DSN", "MYSQL_DSN", "user@tcp(localhost:3306)/"},
		{"missing Redis URL", "REDIS_URL", ""},
		{"invalid Redis URL", "REDIS_URL", "http://localhost:6379"},
		{"missing API key", "LLM_PROVIDER_FIXTURE_API_KEY", ""},
		{"short HS256 secret", "JWT_SECRET", "too short"},
		{"unsupported JWT algorithm", "JWT_ALGORITHM", "HS512"},
		{"invalid duration", "APP_READ_TIMEOUT", "10"},
		{"negative duration", "REDIS_TTL", "-1s"},
		{"negative pool size", "MYSQL_MAX_OPEN_CONNS", "-1"},
		{"invalid body limit", "APP_MAX_BODY_BYTES", "9223372036854775808"},
		{"invalid route", "LLM_ROUTE_ARCHITECT", "fixture:"},
		{"unknown provider", "LLM_ROUTE_REVIEWER", "other:smoke-model"},
		{"roles file missing", "DISCUSSION_ROLES_FILE", filepath.Join(t.TempDir(), "missing.json")},
		{"roles file malformed", "DISCUSSION_ROLES_FILE", writeFixture(t, "malformed.json", `{`)},
		{"roles file empty", "DISCUSSION_ROLES_FILE", writeFixture(t, "empty.json", `{"roles":[]}`)},
		{"invalid bcrypt cost", "AUTH_BCRYPT_COST", "11"},
		{"incomplete seed", "AUTH_SEED_EMAIL", "operator@example.test"},
	} {
		t.Run(test.name, func(t *testing.T) {
			env := testEnvironment(t)
			env[test.key] = test.value
			_, err := loadConfig(func(key string) string { return env[key] })
			if err == nil || !strings.Contains(err.Error(), test.key) {
				t.Fatalf("expected error for %s, got %v", test.key, err)
			}
		})
	}
}

func TestLoadConfigUsesDefaultControllerRoute(t *testing.T) {
	env := testEnvironment(t)
	env["LLM_PROVIDERS"] = "fixture,deepseek"
	env["LLM_PROVIDER_DEEPSEEK_BASE_URL"] = "https://deepseek.example.test/v1"
	env["LLM_PROVIDER__DEEPSEEK_API_KEY"] = "test-api-key"
	delete(env, "LLM_ROUTE_CONTROLLER")

	cfg, err := loadConfig(func(key string) string { return env[key] })
	if err != nil {
		t.Fatal(err)
	}

	route := cfg.Routes[llmcontract.RoleController]
	if route.Provider != "openai" || route.Model == "" {
		t.Fatalf("expected the default OpenAI controller route, got %+v", route)
	}
}

func TestRS256KeyFiles(t *testing.T) {
	env := testEnvironment(t)
	env["JWT_ALGORITHM"] = "RS256"
	load := func(key string) string { return env[key] }
	_, err := loadConfig(load)
	if err == nil || !strings.Contains(err.Error(), "JWT_PRIVATE_KEY_FILE") || !strings.Contains(err.Error(), "JWT_PUBLIC_KEY_FILE") {
		t.Fatalf("expected both key files to be required, got %v", err)
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	other, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	private := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	public := pem.EncodeToMemory(&pem.Block{Type: "RSA PUBLIC KEY", Bytes: x509.MarshalPKCS1PublicKey(&key.PublicKey)})
	env["JWT_PRIVATE_KEY_FILE"] = writeFixture(t, "private.pem", string(private))
	env["JWT_PUBLIC_KEY_FILE"] = writeFixture(t, "public.pem", string(public))
	cfg, err := loadConfig(load)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := newTokens(t.Context(), cfg.JWT); err != nil {
		t.Fatal(err)
	}
	cfg.JWT.PublicKey = string(pem.EncodeToMemory(&pem.Block{Type: "RSA PUBLIC KEY", Bytes: x509.MarshalPKCS1PublicKey(&other.PublicKey)}))
	if _, _, err := newTokens(t.Context(), cfg.JWT); err == nil || !strings.Contains(err.Error(), "key pair") {
		t.Fatalf("expected mismatched key pair error, got %v", err)
	}
}

func testEnvironment(t *testing.T) map[string]string {
	t.Helper()
	return map[string]string{
		"MYSQL_DSN":                     "user@tcp(localhost:3306)/testdb",
		"REDIS_URL":                     "redis://localhost:6379/0",
		"JWT_SECRET":                    strings.Repeat("k", 32),
		"LLM_PROVIDERS":                 "fixture",
		"LLM_PROVIDER_FIXTURE_BASE_URL": "https://api.example.test/v1",
		"LLM_PROVIDER_FIXTURE_API_KEY":  "test-api-key",
		"LLM_ROUTE_ANALYST":             "fixture:smoke-model",
		"LLM_ROUTE_ARCHITECT":           "fixture:smoke-model",
		"LLM_ROUTE_REVIEWER":            "fixture:smoke-model",
		"LLM_ROUTE_CONTROLLER":          "fixture:smoke-model",
		"DISCUSSION_ROLES_FILE":         writeFixture(t, "roles.json", `{"roles":[{"role":"analyst","system_prompt":"Analyze the brief","temperature":0.2,"max_tokens":2000}]}`),
	}
}

func writeFixture(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

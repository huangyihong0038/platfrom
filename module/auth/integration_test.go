// This file exercises JWT contracts and the MySQL user and login assembly.
package auth_test

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"mainplatform/module/auth"
	"mainplatform/module/auth/contract"
)

func TestJWTClaims(t *testing.T) {
	ctx := t.Context()
	cfg := contract.Config{Issuer: "test-platform", Secret: strings.Repeat("s", 32)}
	issuer, err := auth.NewIssuer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := auth.NewVerifier(cfg)
	if err != nil {
		t.Fatal(err)
	}
	want := contract.Principal{Subject: "user_1", Roles: []string{"admin", "user"}}
	token, err := issuer.Issue(ctx, want)
	if err != nil {
		t.Fatal(err)
	}
	if ttl := time.Until(token.ExpiresAt); ttl > time.Hour || ttl < time.Hour-2*time.Second {
		t.Fatalf("unexpected token lifetime %s", ttl)
	}
	got, err := verifier.Authenticate(ctx, token.Value)
	if err != nil || got.Subject != want.Subject || !slices.Equal(got.Roles, want.Roles) {
		t.Fatalf("authenticate = %+v, %v", got, err)
	}

	now := time.Now()
	base := jwt.MapClaims{
		"iss": cfg.Issuer, "sub": "user_1", "roles": []string{"admin"},
		"iat": now.Add(-time.Hour).Unix(), "exp": now.Add(time.Hour).Unix(),
	}
	for _, tc := range []struct {
		name  string
		claim string
		value any
		err   error
	}{
		{"wrong issuer", "iss", "other-platform", contract.ErrInvalidToken},
		{"missing subject", "sub", nil, contract.ErrInvalidToken},
		{"missing roles", "roles", nil, contract.ErrInvalidToken},
		{"missing expiration", "exp", nil, contract.ErrInvalidToken},
		{"missing issue time", "iat", nil, contract.ErrInvalidToken},
		{"future issue time", "iat", now.Add(2 * time.Minute).Unix(), contract.ErrInvalidToken},
		{"expired", "exp", now.Add(-2 * time.Minute).Unix(), contract.ErrExpiredToken},
		{"expiration within leeway", "exp", now.Add(-30 * time.Second).Unix(), nil},
		{"issued within leeway", "iat", now.Add(30 * time.Second).Unix(), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			claims := maps.Clone(base)
			if tc.value == nil {
				delete(claims, tc.claim)
			} else {
				claims[tc.claim] = tc.value
			}
			value, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(cfg.Secret))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := verifier.Authenticate(ctx, value); !errors.Is(err, tc.err) {
				t.Fatalf("authenticate error = %v, want %v", err, tc.err)
			}
		})
	}

	unsigned, err := jwt.NewWithClaims(jwt.SigningMethodNone, base).SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatal(err)
	}
	otherSignature, err := jwt.NewWithClaims(jwt.SigningMethodHS256, base).SignedString([]byte(strings.Repeat("q", 32)))
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{unsigned, otherSignature, token.Value + "x", "malformed"} {
		if _, err := verifier.Authenticate(ctx, value); !errors.Is(err, contract.ErrInvalidToken) {
			t.Fatalf("authenticate invalid input: %v", err)
		}
	}
}

func TestRS256UsesSeparateSigningAndVerificationKeys(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	privateKey := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	publicBytes, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	publicKey := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: publicBytes})

	issuer, err := auth.NewIssuer(contract.Config{Algorithm: "RS256", Issuer: "test-platform", PrivateKey: string(privateKey)})
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := auth.NewVerifier(contract.Config{Algorithm: "RS256", Issuer: "test-platform", PublicKey: string(publicKey)})
	if err != nil {
		t.Fatal(err)
	}
	token, err := issuer.Issue(t.Context(), contract.Principal{Subject: "user_2"})
	if err != nil {
		t.Fatal(err)
	}
	principal, err := verifier.Authenticate(t.Context(), token.Value)
	if err != nil || principal.Subject != "user_2" || principal.Roles == nil || len(principal.Roles) != 0 {
		t.Fatalf("authenticate = %+v, %v", principal, err)
	}
}

func TestMySQLUsersAndSeed(t *testing.T) {
	dsn := os.Getenv("AUTH_MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("set AUTH_MYSQL_TEST_DSN to an isolated MySQL database")
	}
	ctx := t.Context()
	suffix := strings.ToLower(rand.Text())
	cfg := contract.LoginConfig{DSN: dsn, SeedEmail: "admin-" + suffix + "@example.com", SeedPassword: "seed password"}
	users, err := auth.NewMySQL(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer users.Close()
	issuer, err := auth.NewIssuer(contract.Config{Issuer: "test-platform", Secret: strings.Repeat("s", 32)})
	if err != nil {
		t.Fatal(err)
	}

	failures := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := auth.NewLogin(ctx, cfg, users, issuer)
			failures <- err
		}()
	}
	for range 2 {
		if err := <-failures; err != nil {
			t.Fatal(err)
		}
	}
	admin, found, err := users.GetUserByEmail(ctx, strings.ToUpper(cfg.SeedEmail))
	if err != nil || !found || admin.Status != contract.StatusActive || !slices.Equal(admin.Roles, []string{"admin"}) {
		t.Fatalf("unexpected seeded user: found=%v, err=%v", found, err)
	}
	if admin.PasswordHash == cfg.SeedPassword || !strings.HasPrefix(admin.PasswordHash, "$2a$12$") {
		t.Fatal("seed password was not hashed with the configured default cost")
	}

	originalPassword := cfg.SeedPassword
	cfg.SeedPassword = "different seed password"
	service, err := auth.NewLogin(ctx, cfg, users, issuer)
	if err != nil {
		t.Fatal(err)
	}
	stored, found, err := users.GetUserByID(ctx, admin.ID)
	if err != nil || !found || stored.PasswordHash != admin.PasswordHash || !stored.CreatedAt.Equal(admin.CreatedAt) {
		t.Fatalf("seed changed existing credentials: found=%v, err=%v", found, err)
	}

	disabled := contract.User{
		ID: "disabled-" + suffix, Email: " disabled-" + suffix + "@EXAMPLE.COM ",
		PasswordHash: admin.PasswordHash, Roles: []string{"user"}, Status: contract.StatusDisabled,
	}
	if err := users.CreateUser(ctx, disabled); err != nil {
		t.Fatal(err)
	}
	duplicate := disabled
	duplicate.ID += "-duplicate"
	duplicate.Email = strings.ToLower(strings.TrimSpace(duplicate.Email))
	if err := users.CreateUser(ctx, duplicate); !errors.Is(err, contract.ErrUserExists) {
		t.Fatalf("duplicate email error = %v", err)
	}

	login, err := service.Login(ctx, cfg.SeedEmail, originalPassword)
	if err != nil || login.Token == "" || login.ExpiresAt.IsZero() || login.Principal.Subject != admin.ID {
		t.Fatalf("login failed: %v", err)
	}
	for _, tc := range []struct {
		email    string
		password string
		err      error
	}{
		{cfg.SeedEmail, cfg.SeedPassword, contract.ErrInvalidCredentials},
		{"missing-" + suffix + "@example.com", originalPassword, contract.ErrInvalidCredentials},
		{disabled.Email, "incorrect", contract.ErrInvalidCredentials},
		{disabled.Email, originalPassword, contract.ErrUserDisabled},
	} {
		if _, err := service.Login(ctx, tc.email, tc.password); !errors.Is(err, tc.err) {
			t.Fatalf("login error = %v, want %v", err, tc.err)
		}
	}
}

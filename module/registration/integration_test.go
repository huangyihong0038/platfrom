// This file checks concurrent registration and the persisted login credentials in MySQL.
package registration_test

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"

	"mainplatform/module/registration"
	"mainplatform/module/registration/contract"
)

func TestMySQLConcurrentRegistration(t *testing.T) {
	dsn := os.Getenv("REGISTRATION_MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("set REGISTRATION_MYSQL_TEST_DSN to an isolated database with the users migration applied")
	}
	ctx := t.Context()
	service, err := registration.New(ctx, contract.Config{DSN: dsn})
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	var registrar contract.RegisterService = service

	options, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	options.ParseTime = true
	options.Loc = time.UTC
	connector, err := mysql.NewConnector(options)
	if err != nil {
		t.Fatal(err)
	}
	db := sql.OpenDB(connector)
	defer db.Close()
	email := strings.ToLower(rand.Text()) + "@example.com"
	defer func() {
		if _, err := db.ExecContext(ctx, "DELETE FROM users WHERE email = ?", email); err != nil {
			t.Errorf("clean up test account: %v", err)
		}
	}()

	type result struct {
		account *contract.Account
		err     error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	name := strings.Repeat("李", 64)
	password := strings.Repeat("密", 23) + "abc"
	for _, variant := range []string{email, " " + strings.ToUpper(email) + " "} {
		go func() {
			<-start
			account, err := registrar.Register(ctx, contract.RegisterRequest{Email: variant, Name: " " + name + " ", Password: password})
			results <- result{account, err}
		}()
	}
	close(start)
	first, second := <-results, <-results
	if first.err != nil {
		first, second = second, first
	}
	if first.err != nil || first.account == nil || !errors.Is(second.err, contract.ErrEmailExists) || second.account != nil {
		t.Fatalf("expected one account and one email conflict, got errors %v and %v", first.err, second.err)
	}
	account := first.account
	if account.Email != email || account.Name != name || account.ID == "" || account.CreatedAt.IsZero() {
		t.Fatalf("unexpected account: %+v", account)
	}
	var id, storedName, hash, storedRoles, status string
	var created, updated time.Time
	err = db.QueryRowContext(ctx, `SELECT id, name, password_hash, roles, status, created_at, updated_at
		FROM users WHERE email = ?`, email).Scan(&id, &storedName, &hash, &storedRoles, &status, &created, &updated)
	if err != nil {
		t.Fatal(err)
	}
	var roles []string
	if err := json.Unmarshal([]byte(storedRoles), &roles); err != nil {
		t.Fatal(err)
	}
	if id != account.ID || storedName != name || !created.Equal(account.CreatedAt) || !updated.Equal(created) ||
		status != "active" || !slices.Equal(roles, []string{"user"}) {
		t.Fatal("persisted account does not match the registration response and login defaults")
	}
	if cost, err := bcrypt.Cost([]byte(hash)); err != nil || cost != 12 {
		t.Fatalf("unexpected bcrypt cost: %d, %v", cost, err)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err != nil {
		t.Fatal("stored password hash does not verify")
	}
}

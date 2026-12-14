// This file checks field validation before any user can be inserted.
package register

import (
	"context"
	"errors"
	"strings"
	"testing"

	"mainplatform/module/registration/internal/engine/model"
	request "mainplatform/module/registration/internal/register/model"
)

type unexpectedStore struct{ t *testing.T }

func (s unexpectedStore) Insert(context.Context, model.Account, []byte) error {
	s.t.Fatal("invalid request reached the user store")
	return nil
}

func (unexpectedStore) Close() error { return nil }

func TestRegisterRejectsInvalidFields(t *testing.T) {
	for _, tc := range []struct {
		label, email, name, password string
		want                         error
	}{
		{"missing email", "", "Li", "password", model.ErrInvalidEmail},
		{"missing local part", "@example.com", "Li", "password", model.ErrInvalidEmail},
		{"missing domain", "li@", "Li", "password", model.ErrInvalidEmail},
		{"multiple at signs", "li@@example.com", "Li", "password", model.ErrInvalidEmail},
		{"display address", "Li <li@example.com>", "Li", "password", model.ErrInvalidEmail},
		{"long email", strings.Repeat("a", 243) + "@example.com", "Li", "password", model.ErrInvalidEmail},
		{"blank name", "li@example.com", " \t ", "password", model.ErrEmptyName},
		{"long name", "li@example.com", strings.Repeat("李", 65), "password", model.ErrEmptyName},
		{"short password", "li@example.com", "Li", "1234567", model.ErrWeakPassword},
		{"long password", "li@example.com", "Li", strings.Repeat("密", 24) + "!", model.ErrWeakPassword},
	} {
		t.Run(tc.label, func(t *testing.T) {
			svc := New(unexpectedStore{t}, 12)
			account, err := svc.Register(t.Context(), request.RegisterRequest{Email: tc.email, Name: tc.name, Password: tc.password})
			if account != nil || !errors.Is(err, tc.want) {
				t.Fatalf("Register returned (%v, %v), want (nil, %v)", account, err, tc.want)
			}
		})
	}
}

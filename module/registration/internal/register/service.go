// This file validates registration requests and prepares accounts for insertion.
package register

import (
	"context"
	"crypto/rand"
	"io"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"mainplatform/module/registration/internal/engine/model"
	request "mainplatform/module/registration/internal/register/model"
)

type RegisterService interface {
	Register(context.Context, request.RegisterRequest) (*model.Account, error)
}

type UserStore interface {
	Insert(ctx context.Context, account model.Account, passwordHash []byte) error
	io.Closer
}

type Service struct {
	users UserStore
	cost  int
}

func New(users UserStore, cost int) *Service {
	return &Service{users: users, cost: cost}
}

func (s *Service) Register(ctx context.Context, req request.RegisterRequest) (*model.Account, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if len(email) > 254 {
		return nil, model.ErrInvalidEmail
	}
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email {
		return nil, model.ErrInvalidEmail
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || utf8.RuneCountInString(name) > 64 {
		return nil, model.ErrEmptyName
	}
	if len(req.Password) < 8 || len(req.Password) > 72 {
		return nil, model.ErrWeakPassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), s.cost)
	if err != nil {
		return nil, err
	}
	account := model.Account{
		ID: "user_" + rand.Text(), Email: email, Name: name,
		CreatedAt: time.Now().UTC().Truncate(time.Microsecond),
	}
	if err := s.users.Insert(ctx, account, hash); err != nil {
		return nil, err
	}
	return &account, nil
}

func (s *Service) Close() error {
	return s.users.Close()
}

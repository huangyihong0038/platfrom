// This file manages the users schema and stores accounts in MySQL.
package engine

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"

	"mainplatform/module/auth/internal/model"
)

//go:embed migrations/001_users.sql
var createUsers string

const insertUser = `INSERT INTO users (id, name, email, password_hash, roles, status, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?)`
const selectUser = `SELECT id, name, email, password_hash, roles, status, created_at, updated_at FROM users`

type MySQLUserRepository struct {
	db *sql.DB
}

func NewMySQLUserRepository(ctx context.Context, cfg model.LoginConfig) (*MySQLUserRepository, error) {
	if cfg.MaxOpenConns < 0 || cfg.MaxIdleConns < 0 {
		return nil, fmt.Errorf("%w: pool settings must be nonnegative", model.ErrInvalidConfig)
	}
	options, err := mysql.ParseDSN(cfg.DSN)
	if err != nil || options.DBName == "" {
		return nil, fmt.Errorf("%w: a valid MySQL DSN with a database is required", model.ErrInvalidConfig)
	}
	options.ParseTime = true
	options.Loc = time.UTC
	connector, err := mysql.NewConnector(options)
	if err != nil {
		return nil, fmt.Errorf("%w: cannot configure MySQL connector", model.ErrInvalidConfig)
	}

	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(cfg.MaxOpenConns)
	if cfg.MaxIdleConns > 0 {
		db.SetMaxIdleConns(cfg.MaxIdleConns)
	}
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("%w: ping MySQL: %w", model.ErrUnavailable, err)
	}
	if _, err := db.ExecContext(ctx, createUsers); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("%w: migrate users: %w", model.ErrUnavailable, err)
	}
	return &MySQLUserRepository{db: db}, nil
}

func (r *MySQLUserRepository) CreateUser(ctx context.Context, user model.User) error {
	user.Email = model.NormalizeEmail(user.Email)
	if user.ID == "" || user.ID != strings.TrimSpace(user.ID) || user.Email == "" || len(user.Email) > model.MaxEmailBytes {
		return errors.New("user ID and email are required and must be valid")
	}
	if user.Status != model.StatusActive && user.Status != model.StatusDisabled {
		return errors.New("user status must be active or disabled")
	}
	if _, err := bcrypt.Cost([]byte(user.PasswordHash)); err != nil {
		return errors.New("user password hash must be bcrypt")
	}
	if user.Roles == nil {
		user.Roles = []string{}
	}
	roles, err := json.Marshal(user.Roles)
	if err != nil {
		return fmt.Errorf("encode user roles: %w", err)
	}
	if user.CreatedAt.IsZero() {
		user.CreatedAt = time.Now()
	}
	if user.UpdatedAt.IsZero() {
		user.UpdatedAt = user.CreatedAt
	}
	_, err = r.db.ExecContext(ctx, insertUser, user.ID, user.Name, user.Email, user.PasswordHash, string(roles),
		user.Status, user.CreatedAt.UTC().Truncate(time.Microsecond), user.UpdatedAt.UTC().Truncate(time.Microsecond))
	if mysqlErr, ok := errors.AsType[*mysql.MySQLError](err); ok && mysqlErr.Number == 1062 {
		return model.ErrUserExists
	}
	if err != nil {
		return fmt.Errorf("%w: insert MySQL user: %w", model.ErrUnavailable, err)
	}
	return nil
}

func (r *MySQLUserRepository) GetUserByEmail(ctx context.Context, email string) (model.User, bool, error) {
	return r.get(ctx, selectUser+" WHERE email = ?", model.NormalizeEmail(email))
}

func (r *MySQLUserRepository) GetUserByID(ctx context.Context, id string) (model.User, bool, error) {
	return r.get(ctx, selectUser+" WHERE id = ?", id)
}

func (r *MySQLUserRepository) get(ctx context.Context, query, value string) (model.User, bool, error) {
	var user model.User
	var roles []byte
	err := r.db.QueryRowContext(ctx, query, value).Scan(
		&user.ID, &user.Name, &user.Email, &user.PasswordHash, &roles, &user.Status, &user.CreatedAt, &user.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return model.User{}, false, nil
	}
	if err != nil {
		return model.User{}, false, fmt.Errorf("%w: read MySQL user: %w", model.ErrUnavailable, err)
	}
	if err := json.Unmarshal(roles, &user.Roles); err != nil {
		return model.User{}, false, fmt.Errorf("%w: decode user roles: %w", model.ErrUnavailable, err)
	}
	return user, true, nil
}

func (r *MySQLUserRepository) Close() error {
	return r.db.Close()
}

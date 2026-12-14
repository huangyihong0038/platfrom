// This file opens the registration pool and inserts accounts into the existing users table.
package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/go-sql-driver/mysql"

	"mainplatform/module/registration/internal/engine/model"
)

type UserStore struct {
	db *sql.DB
}

func NewUserStore(ctx context.Context, cfg model.Config) (*UserStore, error) {
	if cfg.MaxOpenConns < 0 || cfg.MaxIdleConns < 0 {
		return nil, fmt.Errorf("%w: negative pool size", model.ErrInvalidConfig)
	}
	options, err := mysql.ParseDSN(cfg.DSN)
	if err != nil || options.DBName == "" {
		return nil, fmt.Errorf("%w: a MySQL DSN with a database is required", model.ErrInvalidConfig)
	}
	options.Loc = time.UTC
	connector, err := mysql.NewConnector(options)
	if err != nil {
		return nil, fmt.Errorf("%w: could not configure MySQL connector", model.ErrInvalidConfig)
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(cfg.MaxOpenConns)
	if cfg.MaxIdleConns > 0 {
		db.SetMaxIdleConns(cfg.MaxIdleConns)
	}
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, storeError(ctx, "ping", err)
	}
	return &UserStore{db: db}, nil
}

func (s *UserStore) Insert(ctx context.Context, account model.Account, passwordHash []byte) error {
	const query = `INSERT INTO users (id, name, email, password_hash, roles, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, '["user"]', 'active', ?, ?)`
	_, err := s.db.ExecContext(ctx, query, account.ID, account.Name, account.Email, passwordHash, account.CreatedAt, account.CreatedAt)
	if err == nil {
		return nil
	}
	if mysqlErr, ok := errors.AsType[*mysql.MySQLError](err); ok && mysqlErr.Number == 1062 {
		return model.ErrEmailExists
	}
	return storeError(ctx, "insert", err)
}

func storeError(ctx context.Context, operation string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// MySQL error messages may include submitted values. Log only the error class.
	if mysqlErr, ok := errors.AsType[*mysql.MySQLError](err); ok {
		slog.Error("registration database failure", "operation", operation, "mysql_code", mysqlErr.Number)
	} else {
		slog.Error("registration database failure", "operation", operation, "error_type", fmt.Sprintf("%T", err))
	}
	return model.ErrUnavailable
}

func (s *UserStore) Close() error {
	return s.db.Close()
}

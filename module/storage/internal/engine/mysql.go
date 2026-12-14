// This file opens the MySQL pool and applies the initial schema.
package engine

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"

	"github.com/go-sql-driver/mysql"

	"mainplatform/module/storage/internal/engine/model"
)

//go:embed migrations/001_message_sessions.sql
var createMessageSessions string

//go:embed migrations/002_messages.sql
var createMessages string

func OpenMySQL(ctx context.Context, cfg model.MySQLConfig) (*sql.DB, error) {
	if cfg.MaxOpenConns < 0 || cfg.MaxIdleConns < 0 || cfg.ConnMaxLifetime < 0 {
		return nil, fmt.Errorf("%w: pool settings must be nonnegative", model.ErrInvalidMySQLConfig)
	}
	options, err := mysql.ParseDSN(cfg.DSN)
	if err != nil {
		return nil, fmt.Errorf("%w: malformed DSN", model.ErrInvalidMySQLConfig)
	}
	if options.DBName == "" {
		return nil, fmt.Errorf("%w: DSN must select a database", model.ErrInvalidMySQLConfig)
	}
	// List and Count must only observe committed rows, regardless of the server default.
	if options.Params == nil {
		options.Params = make(map[string]string)
	}
	options.Params["transaction_isolation"] = "'READ-COMMITTED'"
	connector, err := mysql.NewConnector(options)
	if err != nil {
		return nil, fmt.Errorf("%w: cannot configure MySQL connector", model.ErrInvalidMySQLConfig)
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(cfg.MaxOpenConns)
	if cfg.MaxIdleConns > 0 {
		db.SetMaxIdleConns(cfg.MaxIdleConns)
	}
	db.SetConnMaxLifetime(cfg.ConnMaxLifetime)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping MySQL storage: %w", err)
	}
	for _, migration := range []string{createMessageSessions, createMessages} {
		if _, err := db.ExecContext(ctx, migration); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("migrate MySQL message storage: %w", err)
		}
	}
	return db, nil
}

// Package run assembles repositories for execution records.
package run

import (
	"context"
	"io"

	"mainplatform/module/run/contract"
	"mainplatform/module/run/internal/engine"
)

var _ io.Closer = (*engine.MySQLRepository)(nil)

// NewMemory returns a repository backed by process memory.
func NewMemory() contract.Repository {
	return engine.NewMemoryRepository()
}

// NewMySQL verifies the connection and creates the runs table if needed.
// The returned repository implements io.Closer for use during shutdown.
func NewMySQL(ctx context.Context, cfg contract.MySQLConfig) (contract.Repository, error) {
	repo, err := engine.NewMySQLRepository(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return repo, nil
}

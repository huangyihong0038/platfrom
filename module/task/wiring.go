// Package task assembles repositories for the task aggregate.
package task

import (
	"context"
	"io"

	"mainplatform/module/task/contract"
	"mainplatform/module/task/internal/engine"
)

var _ io.Closer = (*engine.MySQLRepository)(nil)

// NewMemory returns a repository backed by process memory.
func NewMemory() contract.Repository {
	return engine.NewMemoryRepository()
}

// NewMySQL verifies the connection and creates the tasks table if needed.
// The returned repository implements io.Closer for use during shutdown.
func NewMySQL(ctx context.Context, cfg contract.MySQLConfig) (contract.Repository, error) {
	repo, err := engine.NewMySQLRepository(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return repo, nil
}

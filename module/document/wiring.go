// Package document assembles repositories for the document aggregate.
package document

import (
	"context"
	"io"

	"mainplatform/module/document/contract"
	"mainplatform/module/document/internal/engine"
)

var _ io.Closer = (*engine.MySQLRepository)(nil)

// NewMemory returns a repository backed by process memory.
func NewMemory() contract.Repository {
	return engine.NewMemoryRepository()
}

// NewMySQL verifies the connection and creates the document tables if needed.
// The returned repository implements io.Closer for use during shutdown.
func NewMySQL(ctx context.Context, cfg contract.MySQLConfig) (contract.Repository, error) {
	repo, err := engine.NewMySQLRepository(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return repo, nil
}

// Package storage assembles message repositories for the session module.
package storage

import (
	"context"

	sessioncontract "mainplatform/module/session/contract"
	"mainplatform/module/storage/contract"
	"mainplatform/module/storage/internal/engine"
	"mainplatform/module/storage/internal/engine/model"
)

var (
	_ sessioncontract.MessageRepo = (*engine.MemoryMessageRepo)(nil)
	_ sessioncontract.MessageRepo = (*engine.MySQLMessageRepo)(nil)
)

// NewMemory returns repositories backed by process memory.
func NewMemory() *contract.Repos {
	return model.NewRepos(engine.NewMemoryMessageRepo(), nil)
}

// NewMySQL verifies the connection, applies the schema, and opens the repositories.
// Call Close on the returned repositories during shutdown.
func NewMySQL(ctx context.Context, cfg contract.MySQLConfig) (*contract.Repos, error) {
	db, err := engine.OpenMySQL(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return model.NewRepos(engine.NewMySQLMessageRepo(db), db.Close), nil
}

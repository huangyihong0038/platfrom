// Package session assembles the conversation manager and its injected storage services.
package session

import (
	"mainplatform/module/session/contract"
	"mainplatform/module/session/internal/engine"
	"mainplatform/module/session/internal/manager"
)

type (
	Manager     = manager.Manager
	CachedStore = engine.CachedStore
)

var _ contract.Store = (*engine.CachedStore)(nil)

// New constructs the session service using the supplied message store.
func New(store contract.Store, cfg contract.Config) (*Manager, error) {
	return manager.New(store, cfg)
}

// NewCachedStore combines an injected Redis cache with the authoritative Storage repository.
func NewCachedStore(hot contract.Cache, cold contract.MessageRepo) (*CachedStore, error) {
	return engine.NewCachedStore(hot, cold)
}

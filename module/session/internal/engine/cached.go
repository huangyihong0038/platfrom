// Package engine combines the authoritative message repository and hot cache.
package engine

import (
	"context"
	"fmt"
	"log/slog"

	"mainplatform/module/session/internal/engine/model"
)

// MessageRepo is the append-only message service supplied by Storage.
type MessageRepo interface {
	// Append commits the batch atomically in the supplied order. Retried message IDs keep their original positions.
	Append(ctx context.Context, sessionID string, messages []model.Message) error
	// List returns a consistent snapshot of all committed messages in append order.
	List(ctx context.Context, sessionID string) ([]model.Message, error)
	// Count returns the current committed length of the same append-only history.
	Count(ctx context.Context, sessionID string) (int, error)
}

// Cache stores complete history snapshots through the injected Redis service.
type Cache interface {
	// List returns a complete ordered repository snapshot. An empty result means a cache miss.
	List(ctx context.Context, sessionID string) ([]model.Message, error)
	// Replace atomically publishes the supplied snapshot for this session.
	Replace(ctx context.Context, sessionID string, messages []model.Message) error
}

type CachedStore struct {
	hot  Cache
	cold MessageRepo
}

func NewCachedStore(hot Cache, cold MessageRepo) (*CachedStore, error) {
	if hot == nil {
		return nil, model.ErrMissingCache
	}
	if cold == nil {
		return nil, model.ErrMissingRepo
	}
	return &CachedStore{hot: hot, cold: cold}, nil
}

func (s *CachedStore) Append(ctx context.Context, sessionID string, messages []model.Message) error {
	if err := s.cold.Append(ctx, sessionID, messages); err != nil {
		return fmt.Errorf("append session messages: %w", err)
	}
	if _, err := s.loadFromRepo(ctx, sessionID); err != nil {
		slog.WarnContext(ctx, "could not refresh cache after saving session messages", "session_id", sessionID, "error", err)
	}
	return nil
}

func (s *CachedStore) List(ctx context.Context, sessionID string) ([]model.Message, error) {
	messages, err := s.hot.List(ctx, sessionID)
	if err != nil {
		slog.WarnContext(ctx, "could not read session message cache", "session_id", sessionID, "error", err)
	} else if len(messages) > 0 {
		// For append-only history, the committed length identifies the current snapshot.
		count, err := s.cold.Count(ctx, sessionID)
		if err == nil && count == len(messages) {
			return messages, nil
		}
	}
	return s.loadFromRepo(ctx, sessionID)
}

func (s *CachedStore) loadFromRepo(ctx context.Context, sessionID string) ([]model.Message, error) {
	messages, err := s.cold.List(ctx, sessionID)
	if err != nil {
		return nil, fmt.Errorf("list session messages: %w", err)
	}
	if len(messages) > 0 {
		if err := s.hot.Replace(ctx, sessionID, messages); err != nil {
			slog.WarnContext(ctx, "could not update session message cache", "session_id", sessionID, "error", err)
		}
	}
	return messages, nil
}

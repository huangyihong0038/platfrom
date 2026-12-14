// This file implements in-memory storage for append-only session histories.
package engine

import (
	"context"
	"slices"
	"sync"

	sessioncontract "mainplatform/module/session/contract"
)

type memoryHistory struct {
	messages []sessioncontract.Message
	ids      map[string]struct{}
}

type MemoryMessageRepo struct {
	mu        sync.RWMutex
	histories map[string]*memoryHistory
}

func NewMemoryMessageRepo() *MemoryMessageRepo {
	return &MemoryMessageRepo{histories: make(map[string]*memoryHistory)}
}

func (r *MemoryMessageRepo) Append(ctx context.Context, sessionID string, messages []sessioncontract.Message) error {
	if len(messages) == 0 {
		return ctx.Err()
	}
	if err := validateBatch(sessionID, messages); err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	history := r.histories[sessionID]
	if history == nil {
		history = &memoryHistory{ids: make(map[string]struct{})}
		r.histories[sessionID] = history
	}
	for _, message := range messages {
		if message.ID != "" {
			if _, exists := history.ids[message.ID]; exists {
				continue
			}
			history.ids[message.ID] = struct{}{}
		}
		message.SessionID = sessionID
		history.messages = append(history.messages, message)
	}
	return nil
}

func (r *MemoryMessageRepo) List(ctx context.Context, sessionID string) ([]sessioncontract.Message, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if history := r.histories[sessionID]; history != nil {
		return slices.Clone(history.messages), nil
	}
	return nil, nil
}

func (r *MemoryMessageRepo) Count(ctx context.Context, sessionID string) (int, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if history := r.histories[sessionID]; history != nil {
		return len(history.messages), nil
	}
	return 0, nil
}

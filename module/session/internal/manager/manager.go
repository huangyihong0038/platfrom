// Package manager manages conversation history and token windows over an injected store.
package manager

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	enginemodel "mainplatform/module/session/internal/engine/model"
	"mainplatform/module/session/internal/manager/model"
)

// Session is the conversation service consumed by the task state machine.
type Session interface {
	// Save appends a batch of messages in the supplied order.
	Save(ctx context.Context, sessionID string, messages []enginemodel.Message) error
	// Load returns the entire conversation in append order.
	Load(ctx context.Context, sessionID string) ([]enginemodel.Message, error)
	// Trim returns the latest contiguous window and keeps the last message if it alone exceeds the budget.
	Trim(ctx context.Context, sessionID string, maxTokens int) ([]enginemodel.Message, error)
	// TrimByRunIDs applies the same window to messages from the supplied runs, in append order.
	TrimByRunIDs(ctx context.Context, sessionID string, runIDs []string, maxTokens int) ([]enginemodel.Message, error)
}

// Store is the manager's dependency for atomic appends and ordered history reads.
type Store interface {
	Append(ctx context.Context, sessionID string, messages []enginemodel.Message) error
	List(ctx context.Context, sessionID string) ([]enginemodel.Message, error)
}

type Manager struct {
	store         Store
	defaultBudget int
}

var _ Session = (*Manager)(nil)

func New(store Store, cfg model.Config) (*Manager, error) {
	if store == nil {
		return nil, model.ErrMissingStore
	}
	if cfg.DefaultBudget < 0 {
		return nil, model.ErrInvalidBudget
	}
	if cfg.DefaultBudget == 0 {
		cfg.DefaultBudget = model.DefaultBudget
	}
	return &Manager{store: store, defaultBudget: cfg.DefaultBudget}, nil
}

func (m *Manager) Save(ctx context.Context, sessionID string, messages []enginemodel.Message) error {
	if strings.TrimSpace(sessionID) == "" {
		return model.ErrEmptySessionID
	}
	if len(messages) == 0 {
		return nil
	}

	batch := slices.Clone(messages)
	for i := range batch {
		message := &batch[i]
		if message.SessionID != "" && message.SessionID != sessionID {
			return fmt.Errorf("message at index %d: %w", i, model.ErrSessionIDMismatch)
		}
		message.SessionID = sessionID
		fillTokens(message)
	}
	return m.store.Append(ctx, sessionID, batch)
}

func (m *Manager) Load(ctx context.Context, sessionID string) ([]enginemodel.Message, error) {
	if strings.TrimSpace(sessionID) == "" {
		return nil, model.ErrEmptySessionID
	}
	history, err := m.store.List(ctx, sessionID)
	if err != nil {
		return nil, err
	}

	messages := make([]enginemodel.Message, len(history))
	copy(messages, history)
	for i := range messages {
		fillTokens(&messages[i])
	}
	return messages, nil
}

func (m *Manager) Trim(ctx context.Context, sessionID string, maxTokens int) ([]enginemodel.Message, error) {
	messages, err := m.Load(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	return m.window(messages, maxTokens), nil
}

func (m *Manager) TrimByRunIDs(ctx context.Context, sessionID string, runIDs []string, maxTokens int) ([]enginemodel.Message, error) {
	messages, err := m.Load(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	allowed := make(map[string]struct{}, len(runIDs))
	for _, id := range runIDs {
		allowed[id] = struct{}{}
	}
	messages = slices.DeleteFunc(messages, func(message enginemodel.Message) bool {
		_, keep := allowed[message.RunID]
		return !keep
	})
	return m.window(messages, maxTokens), nil
}

func (m *Manager) window(messages []enginemodel.Message, maxTokens int) []enginemodel.Message {
	if len(messages) == 0 {
		return messages
	}
	if maxTokens <= 0 {
		maxTokens = m.defaultBudget
	}

	start := len(messages) - 1
	remaining := maxTokens - messages[start].Tokens
	for start > 0 && messages[start-1].Tokens <= remaining {
		start--
		remaining -= messages[start].Tokens
	}
	return messages[start:]
}

func fillTokens(message *enginemodel.Message) {
	if message.Tokens <= 0 {
		message.Tokens = utf8.RuneCountInString(message.Content)
	}
}

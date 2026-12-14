// This file validates message batches consistently across storage backends.
package engine

import (
	"fmt"
	"strings"

	sessioncontract "mainplatform/module/session/contract"
	"mainplatform/module/storage/internal/engine/model"
)

func validateBatch(sessionID string, messages []sessioncontract.Message) error {
	if strings.TrimSpace(sessionID) == "" {
		return sessioncontract.ErrEmptySessionID
	}
	if len(sessionID) > model.MaxIDBytes {
		return fmt.Errorf("session ID exceeds %d bytes: %w", model.MaxIDBytes, model.ErrIDTooLong)
	}
	for i, message := range messages {
		if message.SessionID != "" && message.SessionID != sessionID {
			return fmt.Errorf("message at index %d: %w", i, sessioncontract.ErrSessionIDMismatch)
		}
		if len(message.ID) > model.MaxIDBytes {
			return fmt.Errorf("message ID at index %d exceeds %d bytes: %w", i, model.MaxIDBytes, model.ErrIDTooLong)
		}
	}
	return nil
}

// This file implements transactional session history storage in MySQL.
package engine

import (
	"context"
	"database/sql"
	"fmt"

	sessioncontract "mainplatform/module/session/contract"
)

const lockMessageSession = `INSERT INTO message_sessions (session_id) VALUES (?)
	ON DUPLICATE KEY UPDATE session_id = session_id`

const insertMessage = `INSERT INTO messages
	(session_id, id, run_id, phase, role, agent, content, kind, tokens, created_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON DUPLICATE KEY UPDATE seq = seq`

const listMessages = `SELECT COALESCE(id, ''), run_id, phase, role, agent, content, kind, tokens, created_at
	FROM messages WHERE session_id = ? ORDER BY seq`

const countMessages = `SELECT COUNT(*) FROM messages WHERE session_id = ?`

type MySQLMessageRepo struct {
	db *sql.DB
}

func NewMySQLMessageRepo(db *sql.DB) *MySQLMessageRepo {
	return &MySQLMessageRepo{db: db}
}

func (r *MySQLMessageRepo) Append(ctx context.Context, sessionID string, messages []sessioncontract.Message) error {
	if len(messages) == 0 {
		return ctx.Err()
	}
	if err := validateBatch(sessionID, messages); err != nil {
		return err
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin MySQL message batch: %w", err)
	}
	defer tx.Rollback()

	// Hold the session row until commit so concurrent batches cannot interleave.
	sessionKey := []byte(sessionID)
	if _, err := tx.ExecContext(ctx, lockMessageSession, sessionKey); err != nil {
		return fmt.Errorf("lock MySQL message session: %w", err)
	}
	stmt, err := tx.PrepareContext(ctx, insertMessage)
	if err != nil {
		return fmt.Errorf("prepare MySQL message insert: %w", err)
	}
	defer stmt.Close()
	for i, message := range messages {
		var id any // A NULL ID allows fresh appends without an idempotency key.
		if message.ID != "" {
			id = []byte(message.ID)
		}
		createdAt, err := message.CreatedAt.MarshalText()
		if err != nil {
			return fmt.Errorf("encode timestamp for message at index %d: %w", i, err)
		}
		if _, err := stmt.ExecContext(ctx, sessionKey, id, message.RunID, message.Phase,
			message.Role, message.Agent, message.Content, message.Kind, message.Tokens, string(createdAt)); err != nil {
			return fmt.Errorf("insert MySQL message at index %d: %w", i, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit MySQL message batch: %w", err)
	}
	return nil
}

func (r *MySQLMessageRepo) List(ctx context.Context, sessionID string) ([]sessioncontract.Message, error) {
	rows, err := r.db.QueryContext(ctx, listMessages, []byte(sessionID))
	if err != nil {
		return nil, fmt.Errorf("query MySQL session history: %w", err)
	}
	defer rows.Close()

	var messages []sessioncontract.Message
	for rows.Next() {
		message := sessioncontract.Message{SessionID: sessionID}
		var createdAt []byte
		if err := rows.Scan(&message.ID, &message.RunID, &message.Phase, &message.Role,
			&message.Agent, &message.Content, &message.Kind, &message.Tokens, &createdAt); err != nil {
			return nil, fmt.Errorf("scan MySQL message: %w", err)
		}
		if err := message.CreatedAt.UnmarshalText(createdAt); err != nil {
			return nil, fmt.Errorf("decode MySQL message timestamp: %w", err)
		}
		messages = append(messages, message)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read MySQL session history: %w", err)
	}
	return messages, nil
}

func (r *MySQLMessageRepo) Count(ctx context.Context, sessionID string) (int, error) {
	var count int
	if err := r.db.QueryRowContext(ctx, countMessages, []byte(sessionID)).Scan(&count); err != nil {
		return 0, fmt.Errorf("count MySQL session messages: %w", err)
	}
	return count, nil
}

// Package model defines the message data shared by Session and its storage services.
package model

import "time"

// Message is one entry in a session's ordered conversation history.
type Message struct {
	ID        string    `json:"id"`
	SessionID string    `json:"session_id"`
	RunID     string    `json:"run_id"`
	Phase     string    `json:"phase"`
	Role      string    `json:"role"`
	Agent     string    `json:"agent,omitempty"`
	Content   string    `json:"content"`
	Kind      string    `json:"kind"`
	Tokens    int       `json:"tokens"` // Nonpositive values indicate an unknown token count.
	CreatedAt time.Time `json:"created_at"`
}

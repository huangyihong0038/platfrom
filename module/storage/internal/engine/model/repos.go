// This file defines the repositories returned by storage and their shared lifetime.
package model

import sessioncontract "mainplatform/module/session/contract"

// Repos contains the repositories supplied by the selected storage backend.
type Repos struct {
	// Messages treats nonempty IDs as idempotency keys within each session.
	Messages sessioncontract.MessageRepo
	close    func() error
}

func NewRepos(messages sessioncontract.MessageRepo, close func() error) *Repos {
	return &Repos{Messages: messages, close: close}
}

// Close releases backend resources.
func (r *Repos) Close() error {
	if r.close == nil {
		return nil
	}
	return r.close()
}

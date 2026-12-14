// Package discussion assembles the discussion orchestrator with its chat engine.
package discussion

import (
	"mainplatform/module/discussion/contract"
	"mainplatform/module/discussion/internal/discussion"
)

type Orchestrator = discussion.Orchestrator

func New(chat contract.ChatEngine, cfg contract.Config) (*Orchestrator, error) {
	return discussion.New(chat, cfg)
}

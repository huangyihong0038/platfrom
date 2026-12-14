// Package orchestrator assembles the task state machine with its injected services.
package orchestrator

import (
	"mainplatform/module/orchestrator/contract"
	"mainplatform/module/orchestrator/internal/orchestrator"
)

type (
	Coordinator  = orchestrator.Coordinator
	Dependencies = contract.Dependencies
)

// New constructs a coordinator using the supplied services and repositories.
func New(deps contract.Dependencies) (*Coordinator, error) {
	return orchestrator.New(deps)
}

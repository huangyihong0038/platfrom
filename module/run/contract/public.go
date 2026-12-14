// Package contract exposes run records, lifecycle rules, and repository types.
package contract

import (
	"context"

	"mainplatform/module/run/internal/engine/model"
)

type (
	Run         = model.Run
	RunStatus   = model.RunStatus
	RunPhase    = model.RunPhase
	RunResult   = model.RunResult
	MySQLConfig = model.MySQLConfig
)

const (
	PhaseClarify = model.PhaseClarify
	PhaseDiscuss = model.PhaseDiscuss

	RunQueued      = model.RunQueued
	RunRunning     = model.RunRunning
	RunCompleted   = model.RunCompleted
	RunFailed      = model.RunFailed
	RunCancelled   = model.RunCancelled
	RunInterrupted = model.RunInterrupted

	ErrorCodeContextOverflow = model.ErrorCodeContextOverflow
	ErrorCodeProviderTimeout = model.ErrorCodeProviderTimeout
	ErrorCodeParseFailed     = model.ErrorCodeParseFailed
)

var (
	ErrInvalidTransition = model.ErrInvalidTransition
	ErrRunNotFound       = model.ErrRunNotFound
	ErrInvalidConfig     = model.ErrInvalidConfig
)

// Repository stores execution snapshots for the task orchestrator.
type Repository interface {
	// SaveRun inserts a run or replaces the snapshot for its ID.
	SaveRun(ctx context.Context, run Run) error
	// ListRuns orders a task's runs by round, then start time and ID.
	ListRuns(ctx context.Context, taskID string) ([]Run, error)
	// GetRun returns a zero run, false, and nil when the ID is absent.
	GetRun(ctx context.Context, runID string) (Run, bool, error)
}

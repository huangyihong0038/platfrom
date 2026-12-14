// Package contract exposes the task aggregate, repository, and configuration.
package contract

import (
	"context"

	"mainplatform/module/task/internal/engine/model"
)

type (
	Task        = model.Task
	TaskStatus  = model.TaskStatus
	MySQLConfig = model.MySQLConfig
)

// Repository stores and retrieves complete task snapshots by ID.
type Repository interface {
	// SaveTask inserts a task or replaces its snapshot while preserving the original UserID.
	SaveTask(ctx context.Context, task Task) error
	// GetTask returns a zero task, false, and nil when the ID is absent.
	GetTask(ctx context.Context, taskID string) (Task, bool, error)
}

const (
	StatusCreated            = model.StatusCreated
	StatusClarifying         = model.StatusClarifying
	StatusClarifyingAnswered = model.StatusClarifyingAnswered
	StatusDiscussing         = model.StatusDiscussing
	StatusSummarizing        = model.StatusSummarizing
	StatusDone               = model.StatusDone
	StatusFailed             = model.StatusFailed
)

var (
	ErrInvalidTransition = model.ErrInvalidTransition
	ErrInvalidConfig     = model.ErrInvalidConfig
)

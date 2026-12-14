// This file defines errors exposed by the task orchestrator.
package model

import "errors"

var (
	ErrTaskNotFound     = errors.New("task not found")
	ErrEmptyTaskID      = errors.New("task ID is required")
	ErrInvalidState     = errors.New("task is not in a state that allows this operation")
	ErrEmptyRequirement = errors.New("requirement is required")
	ErrDocumentNotFound = errors.New("final document not found")
	ErrInvalidConfig    = errors.New("invalid orchestrator dependencies")
)

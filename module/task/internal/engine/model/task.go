// This file defines the task aggregate and applies validated status changes.
package model

import (
	"time"

	discussioncontract "mainplatform/module/discussion/contract"
)

// Task holds the requirement, clarification data, and current status of a task.
type Task struct {
	ID          string
	UserID      string
	Requirement string
	Constraints discussioncontract.TechConstraints
	Roles       []discussioncontract.RoleConfig
	Status      TaskStatus
	Questions   []discussioncontract.ClarifyQuestion
	Answers     map[string]string
	Error       string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Transit validates the next status and records the time of a successful change.
func (t *Task) Transit(next TaskStatus) error {
	if !t.Status.CanTransitionTo(next) {
		return ErrInvalidTransition
	}
	t.Status = next
	t.UpdatedAt = time.Now().UTC()
	return nil
}

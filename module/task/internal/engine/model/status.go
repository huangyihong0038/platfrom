// This file defines task statuses and the transitions between them.
package model

// TaskStatus identifies the current stage or outcome of a task.
type TaskStatus string

const (
	StatusCreated            TaskStatus = "created"
	StatusClarifying         TaskStatus = "clarifying"
	StatusClarifyingAnswered TaskStatus = "clarifying_answered"
	StatusDiscussing         TaskStatus = "discussing"
	StatusSummarizing        TaskStatus = "summarizing"
	StatusDone               TaskStatus = "done"
	StatusFailed             TaskStatus = "failed"
)

// CanTransitionTo reports whether next is allowed from the current status.
func (s TaskStatus) CanTransitionTo(next TaskStatus) bool {
	var successor TaskStatus
	switch s {
	case StatusCreated:
		successor = StatusClarifying
	case StatusClarifying:
		successor = StatusClarifyingAnswered
	case StatusClarifyingAnswered:
		successor = StatusDiscussing
	case StatusDiscussing:
		successor = StatusSummarizing
	case StatusSummarizing:
		successor = StatusDone
	default:
		return false
	}
	return next == successor || next == StatusFailed
}

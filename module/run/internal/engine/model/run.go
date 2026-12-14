// This file defines a run and applies validated lifecycle changes to it.
package model

import (
	"time"

	discussioncontract "mainplatform/module/discussion/contract"
)

// RunPhase identifies the phase that produced the execution record.
type RunPhase string

const (
	PhaseClarify RunPhase = "clarify"
	PhaseDiscuss RunPhase = "discuss"
)

// Run records a phase execution or a single discussion round.
type Run struct {
	ID           string
	TaskID       string
	Phase        RunPhase
	Round        int // Zero is a phase-level execution.
	Rounds       int // Total rounds recorded after the phase completes.
	Status       RunStatus
	ErrorCode    string
	ErrorMessage string
	Result       RunResult
	StartedAt    time.Time
	FinishedAt   *time.Time
}

// Transit applies a legal status change and records the corresponding timestamp.
func (r *Run) Transit(next RunStatus) error {
	if !r.Status.CanTransitionTo(next) {
		return ErrInvalidTransition
	}
	now := time.Now().UTC()
	if next == RunRunning {
		if r.StartedAt.IsZero() {
			r.StartedAt = now
		}
	} else {
		r.FinishedAt = &now
	}
	r.Status = next
	return nil
}

// Fail records the failure details when the run is running.
func (r *Run) Fail(code, message string) {
	if r.Transit(RunFailed) != nil {
		return
	}
	r.ErrorCode = code
	r.ErrorMessage = message
}

// Complete records a conclusion snapshot when the run is running.
func (r *Run) Complete(c discussioncontract.RoundConclusion) {
	if r.Transit(RunCompleted) != nil {
		return
	}
	r.Result = RunResult{
		Modules: c.Modules, TechChoices: c.TechChoices, OpenIssues: c.OpenIssues, Disputes: c.Disputes,
	}.clone()
}

// CloneRun returns a separate copy of the execution snapshot.
func CloneRun(run Run) Run {
	if run.FinishedAt != nil {
		finishedAt := *run.FinishedAt
		run.FinishedAt = &finishedAt
	}
	run.Result = run.Result.clone()
	return run
}

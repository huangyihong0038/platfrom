// This file verifies the task transition rules through the public contract.
package contract_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"mainplatform/module/task/contract"
)

func TestTaskTransitions(t *testing.T) {
	cases := []struct {
		status  contract.TaskStatus
		allowed []contract.TaskStatus
	}{
		{contract.StatusCreated, []contract.TaskStatus{"clarifying", "failed"}},
		{contract.StatusClarifying, []contract.TaskStatus{"clarifying_answered", "failed"}},
		{contract.StatusClarifyingAnswered, []contract.TaskStatus{"discussing", "failed"}},
		{contract.StatusDiscussing, []contract.TaskStatus{"summarizing", "failed"}},
		{contract.StatusSummarizing, []contract.TaskStatus{"done", "failed"}},
		{contract.StatusDone, nil},
		{contract.StatusFailed, nil},
		{"", nil},
		{"unknown", nil},
	}
	created := time.Unix(1, 0).UTC()
	updated := time.Unix(2, 0).UTC()
	for _, current := range cases {
		for _, target := range cases {
			next := target.status
			t.Run(fmt.Sprintf("%q to %q", current.status, next), func(t *testing.T) {
				allowed := slices.Contains(current.allowed, next)
				if got := current.status.CanTransitionTo(next); got != allowed {
					t.Fatalf("CanTransitionTo = %t, want %t", got, allowed)
				}

				task := contract.Task{Status: current.status, CreatedAt: created, UpdatedAt: updated}
				err := task.Transit(next)
				if allowed {
					if err != nil || task.Status != next || !task.UpdatedAt.After(updated) {
						t.Fatalf("expected successful transition, got task %+v and error %v", task, err)
					}
				} else if !errors.Is(err, contract.ErrInvalidTransition) || task.Status != current.status || task.UpdatedAt != updated {
					t.Fatalf("expected rejected transition with no changes, got task %+v and error %v", task, err)
				}
				if task.CreatedAt != created {
					t.Errorf("CreatedAt = %v, want %v", task.CreatedAt, created)
				}
			})
		}
	}
}

// This file verifies the run lifecycle through its public contract.
package contract_test

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	discussioncontract "mainplatform/module/discussion/contract"
	"mainplatform/module/run/contract"
)

func TestRunTransitions(t *testing.T) {
	cases := []struct {
		status  contract.RunStatus
		allowed []contract.RunStatus
	}{
		{contract.RunQueued, []contract.RunStatus{"running", "cancelled"}},
		{contract.RunRunning, []contract.RunStatus{"completed", "failed", "cancelled", "interrupted"}},
		{contract.RunCompleted, nil},
		{contract.RunFailed, nil},
		{contract.RunCancelled, nil},
		{contract.RunInterrupted, nil},
		{"", nil},
		{"unknown", nil},
	}
	for _, current := range cases {
		for _, target := range cases {
			next := target.status
			t.Run(fmt.Sprintf("%s to %s", current.status, next), func(t *testing.T) {
				allowed := slices.Contains(current.allowed, next)
				if got := current.status.CanTransitionTo(next); got != allowed {
					t.Fatalf("CanTransitionTo = %t, want %t", got, allowed)
				}
				initial := contract.Run{Status: current.status}
				record := initial
				err := record.Transit(next)
				if !allowed {
					if !errors.Is(err, contract.ErrInvalidTransition) || !reflect.DeepEqual(record, initial) {
						t.Fatalf("expected rejected transition with no changes, got %+v, %v", record, err)
					}
					return
				}
				if err != nil || record.Status != next {
					t.Fatalf("Transit = %+v, %v, want status %s", record, err, next)
				}
				if next == contract.RunRunning {
					if record.StartedAt.IsZero() || record.FinishedAt != nil {
						t.Fatalf("unexpected timestamps for a started run: %+v", record)
					}
				} else if record.FinishedAt == nil || record.FinishedAt.IsZero() {
					t.Fatalf("missing finish time for %s", next)
				}
			})
		}
	}
}

func TestRunCompleteAndFail(t *testing.T) {
	started := time.Unix(10, 0).UTC()
	conclusion := discussioncontract.RoundConclusion{
		Modules:     []discussioncontract.ModuleSpec{{Name: "API", Interfaces: []string{"GET /"}}},
		TechChoices: []discussioncontract.TechChoice{{Topic: "storage", Chosen: "MySQL"}},
		OpenIssues:  []discussioncontract.OpenIssue{{Topic: "cache"}},
		Disputes:    []discussioncontract.OpenIssue{{Topic: "pool", Positions: []string{"shared"}}},
		Done:        true,
	}
	completed := contract.Run{Phase: contract.PhaseDiscuss, Status: contract.RunRunning, StartedAt: started}
	completed.Complete(conclusion)
	if completed.Status != contract.RunCompleted || completed.FinishedAt == nil ||
		!completed.FinishedAt.After(started) || completed.StartedAt != started {
		t.Fatalf("Complete = %+v", completed)
	}
	want := contract.RunResult{
		Modules:     []discussioncontract.ModuleSpec{{Name: "API", Interfaces: []string{"GET /"}}},
		TechChoices: conclusion.TechChoices,
		OpenIssues:  conclusion.OpenIssues,
		Disputes:    []discussioncontract.OpenIssue{{Topic: "pool", Positions: []string{"shared"}}},
	}
	conclusion.Modules[0].Interfaces[0] = "changed"
	conclusion.Disputes[0].Positions[0] = "changed"
	completed.Fail(contract.ErrorCodeParseFailed, "late failure")
	completed.Complete(discussioncontract.RoundConclusion{})
	if !reflect.DeepEqual(completed.Result, want) || completed.Status != contract.RunCompleted || completed.ErrorCode != "" {
		t.Fatalf("completed run changed: %+v", completed)
	}

	failed := contract.Run{Status: contract.RunRunning, StartedAt: started}
	failed.Fail(contract.ErrorCodeProviderTimeout, "provider timed out")
	failed.Complete(conclusion)
	failed.Fail(contract.ErrorCodeContextOverflow, "second failure")
	if failed.Status != contract.RunFailed || failed.ErrorCode != contract.ErrorCodeProviderTimeout ||
		failed.ErrorMessage != "provider timed out" || failed.FinishedAt == nil || !failed.FinishedAt.After(started) {
		t.Fatalf("failed run changed: %+v", failed)
	}

	clarify := contract.Run{Phase: contract.PhaseClarify, Status: contract.RunRunning}
	clarify.Complete(discussioncontract.RoundConclusion{})
	if clarify.Status != contract.RunCompleted || !reflect.DeepEqual(clarify.Result, contract.RunResult{}) {
		t.Fatalf("clarify completion = %+v", clarify)
	}
}

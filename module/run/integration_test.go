// This file exercises both run repositories through their public constructors.
package run_test

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"reflect"
	"sync"
	"testing"
	"time"

	discussioncontract "mainplatform/module/discussion/contract"
	"mainplatform/module/run"
	"mainplatform/module/run/contract"
)

func TestMemoryRepository(t *testing.T) {
	repo := run.NewMemory()
	t.Run("Snapshots", func(t *testing.T) { testRepository(t, repo) })
	t.Run("ConcurrentUpserts", func(t *testing.T) { testConcurrentUpserts(t, repo) })
}

func TestMySQLRepository(t *testing.T) {
	dsn := os.Getenv("RUN_MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("set RUN_MYSQL_TEST_DSN to an isolated MySQL database")
	}
	cfg := contract.MySQLConfig{DSN: dsn, MaxOpenConns: 4, MaxIdleConns: 2}
	repo := openMySQLRepository(t, cfg)
	t.Run("Snapshots", func(t *testing.T) { testRepository(t, repo) })
	t.Run("ConcurrentUpserts", func(t *testing.T) { testConcurrentUpserts(t, repo) })

	want := completedRun(rand.Text(), rand.Text())
	saved := completedRun(want.ID, want.TaskID)
	saved.StartedAt = saved.StartedAt.In(time.FixedZone("UTC+08", 8*60*60))
	*saved.FinishedAt = saved.FinishedAt.Add(time.Nanosecond)
	if err := repo.SaveRun(t.Context(), saved); err != nil {
		t.Fatal(err)
	}
	if err := repo.(io.Closer).Close(); err != nil {
		t.Fatal(err)
	}
	reopened := openMySQLRepository(t, cfg)
	assertRun(t, reopened, want)
	assertRuns(t, reopened, want.TaskID, []contract.Run{want})
}

func TestMySQLRepositoryRejectsInvalidConfiguration(t *testing.T) {
	for _, cfg := range []contract.MySQLConfig{
		{},
		{DSN: "not-a-dsn"},
		{DSN: "user@tcp(localhost:3306)/run_test", MaxIdleConns: -1},
	} {
		repo, err := run.NewMySQL(t.Context(), cfg)
		if repo != nil || !errors.Is(err, contract.ErrInvalidConfig) {
			t.Fatalf("NewMySQL = %v, %v, want invalid configuration", repo, err)
		}
	}
}

func testRepository(t *testing.T, repo contract.Repository) {
	t.Helper()
	ctx := t.Context()
	taskID := rand.Text()
	if got, found, err := repo.GetRun(ctx, taskID); err != nil || found || !reflect.DeepEqual(got, contract.Run{}) {
		t.Fatalf("GetRun for missing ID = %+v, %t, %v", got, found, err)
	}
	assertRuns(t, repo, taskID, nil)

	clarify := contract.Run{ID: taskID + "-clarify", TaskID: taskID, Phase: contract.PhaseClarify, Status: contract.RunQueued}
	first := contract.Run{
		ID: taskID + "-A", TaskID: taskID, Phase: contract.PhaseDiscuss, Round: 1,
		Status: contract.RunFailed, StartedAt: time.Unix(10, 0).UTC(),
		ErrorCode: contract.ErrorCodeProviderTimeout, ErrorMessage: "服务超时",
	}
	second := first
	second.ID = taskID + "-a"
	retry := first
	retry.ID = taskID + "-0"
	retry.StartedAt = first.StartedAt.Add(time.Second)
	last := completedRun(taskID+"-last", taskID)
	other := contract.Run{ID: taskID + "-other", TaskID: taskID + " ", Status: contract.RunRunning}
	running := last
	running.Status = contract.RunRunning
	running.Rounds = 0
	running.Result = contract.RunResult{}
	running.FinishedAt = nil
	for _, record := range []contract.Run{running, retry, second, other, first, clarify} {
		if err := repo.SaveRun(ctx, record); err != nil {
			t.Fatal(err)
		}
	}
	assertRun(t, repo, running)
	assertRuns(t, repo, taskID, []contract.Run{clarify, first, second, retry, running})
	assertRuns(t, repo, other.TaskID, []contract.Run{other})

	for range 2 {
		if err := repo.SaveRun(ctx, last); err != nil {
			t.Fatal(err)
		}
	}
	assertRun(t, repo, last)
	want := completedRun(last.ID, taskID)
	last.Result.Modules[0].Interfaces[0] = "changed by writer"
	last.Result.TechChoices[0].Risks[0] = "changed by writer"
	*last.FinishedAt = time.Time{}
	listed := assertRuns(t, repo, taskID, []contract.Run{clarify, first, second, retry, want})
	listed[len(listed)-1].Result.Disputes[0].Positions[0] = "changed by list reader"
	loaded := assertRun(t, repo, want)
	loaded.Result.OpenIssues[0].Positions[0] = "changed by reader"
	*loaded.FinishedAt = time.Time{}
	assertRun(t, repo, want)

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := repo.SaveRun(canceled, running); !errors.Is(err, context.Canceled) {
		t.Fatalf("SaveRun with canceled context = %v", err)
	}
	if _, found, err := repo.GetRun(canceled, last.ID); found || !errors.Is(err, context.Canceled) {
		t.Fatalf("GetRun with canceled context = %t, %v", found, err)
	}
	if _, err := repo.ListRuns(canceled, taskID); !errors.Is(err, context.Canceled) {
		t.Fatalf("ListRuns with canceled context = %v", err)
	}
	assertRun(t, repo, want)
}

func testConcurrentUpserts(t *testing.T, repo contract.Repository) {
	t.Helper()
	id := rand.Text()
	var writers sync.WaitGroup
	for round := 1; round <= 12; round++ {
		writers.Go(func() {
			record := contract.Run{ID: id, TaskID: id, Round: round, Rounds: round, Status: contract.RunCompleted}
			if err := repo.SaveRun(t.Context(), record); err != nil {
				t.Error(err)
				return
			}
			runs, err := repo.ListRuns(t.Context(), id)
			if err != nil || len(runs) != 1 || runs[0].Round == 0 || runs[0].Round != runs[0].Rounds {
				t.Errorf("ListRuns during concurrent upserts = %+v, %v", runs, err)
			}
		})
	}
	writers.Wait()
}

func completedRun(id, taskID string) contract.Run {
	finished := time.Unix(30, 654321000).UTC()
	return contract.Run{
		ID: id, TaskID: taskID, Phase: contract.PhaseDiscuss, Round: 2, Rounds: 2, Status: contract.RunCompleted,
		StartedAt: time.Unix(20, 123456000).UTC(), FinishedAt: &finished,
		Result: contract.RunResult{
			Modules: []discussioncontract.ModuleSpec{
				{Name: "API", Interfaces: []string{"GET /"}, DependsOn: []string{}},
			},
			TechChoices: []discussioncontract.TechChoice{{Topic: "storage", Chosen: "MySQL", Risks: []string{"lock contention"}}},
			OpenIssues:  []discussioncontract.OpenIssue{{Topic: "cache", Positions: []string{"Redis"}}},
			Disputes:    []discussioncontract.OpenIssue{{Topic: "pool", Positions: []string{"shared"}}},
		},
	}
}

func openMySQLRepository(t *testing.T, cfg contract.MySQLConfig) contract.Repository {
	t.Helper()
	repo, err := run.NewMySQL(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := repo.(io.Closer).Close(); err != nil {
			t.Error(err)
		}
	})
	return repo
}

func assertRun(t *testing.T, repo contract.Repository, want contract.Run) contract.Run {
	t.Helper()
	got, found, err := repo.GetRun(t.Context(), want.ID)
	if err != nil || !found || !reflect.DeepEqual(got, want) {
		t.Fatalf("GetRun = %+v, %t, %v; want %+v", got, found, err, want)
	}
	return got
}

func assertRuns(t *testing.T, repo contract.Repository, taskID string, want []contract.Run) []contract.Run {
	t.Helper()
	got, err := repo.ListRuns(t.Context(), taskID)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("ListRuns = %+v, %v; want %+v", got, err, want)
	}
	return got
}

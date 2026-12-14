// This file exercises task persistence through the public constructors and contract.
package task_test

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"math"
	"os"
	"reflect"
	"sync"
	"testing"
	"time"

	discussioncontract "mainplatform/module/discussion/contract"
	"mainplatform/module/task"
	"mainplatform/module/task/contract"
)

func TestMemoryRepository(t *testing.T) {
	repo := task.NewMemory()
	t.Run("Snapshots", func(t *testing.T) { testSnapshots(t, repo) })
	t.Run("ConcurrentUpserts", func(t *testing.T) { testConcurrentUpserts(t, repo) })
}

func TestMySQLRepository(t *testing.T) {
	dsn := os.Getenv("TASK_MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("set TASK_MYSQL_TEST_DSN to an isolated MySQL database")
	}
	cfg := contract.MySQLConfig{DSN: dsn, MaxOpenConns: 4, MaxIdleConns: 2}
	repo := openMySQLRepository(t, cfg)
	t.Run("Snapshots", func(t *testing.T) { testSnapshots(t, repo) })
	t.Run("ConcurrentUpserts", func(t *testing.T) { testConcurrentUpserts(t, repo) })

	saved := sampleTask(rand.Text())
	saved.CreatedAt = saved.CreatedAt.In(time.FixedZone("UTC+08", 8*60*60))
	saved.UpdatedAt = saved.UpdatedAt.Add(time.Nanosecond)
	if err := repo.SaveTask(t.Context(), saved); err != nil {
		t.Fatal(err)
	}
	invalid := saved
	invalid.Roles = []discussioncontract.RoleConfig{{Temperature: math.NaN()}}
	if err := repo.SaveTask(t.Context(), invalid); err == nil {
		t.Fatal("SaveTask accepted a role that cannot be encoded as JSON")
	}
	if err := repo.(io.Closer).Close(); err != nil {
		t.Fatal(err)
	}
	reopened := openMySQLRepository(t, cfg)
	assertSnapshot(t, reopened, sampleTask(saved.ID))
}

func TestMySQLRepositoryRejectsInvalidConfiguration(t *testing.T) {
	for _, cfg := range []contract.MySQLConfig{
		{},
		{DSN: "not-a-dsn"},
		{DSN: "user@tcp(localhost:3306)/task_test", MaxIdleConns: -1},
	} {
		repo, err := task.NewMySQL(t.Context(), cfg)
		if repo != nil || !errors.Is(err, contract.ErrInvalidConfig) {
			t.Fatalf("NewMySQL = %v, %v, want invalid configuration", repo, err)
		}
	}
}

func testSnapshots(t *testing.T, repo contract.Repository) {
	t.Helper()
	ctx := t.Context()
	id := rand.Text()
	if got, found, err := repo.GetTask(ctx, id); err != nil || found || !reflect.DeepEqual(got, contract.Task{}) {
		t.Fatalf("GetTask for missing task = %+v, %t, %v", got, found, err)
	}

	saved := sampleTask(id)
	if err := repo.SaveTask(ctx, saved); err != nil {
		t.Fatal(err)
	}
	saved.Constraints.Notes[0] = "changed by writer"
	saved.Roles[0].SystemPrompt = "changed by writer"
	saved.Questions[0].Text = "changed by writer"
	saved.Answers["users"] = "changed by writer"

	want := sampleTask(id)
	loaded := assertSnapshot(t, repo, want)
	loaded.Constraints.Notes[0] = "changed by reader"
	loaded.Roles[0].SystemPrompt = "changed by reader"
	loaded.Questions[0].Text = "changed by reader"
	loaded.Answers["users"] = "changed by reader"
	assertSnapshot(t, repo, want)

	updated := contract.Task{
		ID: id, UserID: want.UserID, Requirement: "更新后的需求", Status: contract.StatusFailed, Error: "讨论失败",
		Constraints: discussioncontract.TechConstraints{Notes: []string{}},
		Roles:       []discussioncontract.RoleConfig{}, Questions: []discussioncontract.ClarifyQuestion{},
		Answers: map[string]string{}, CreatedAt: want.CreatedAt, UpdatedAt: want.UpdatedAt.Add(time.Second),
	}
	for range 2 {
		if err := repo.SaveTask(ctx, updated); err != nil {
			t.Fatal(err)
		}
	}
	changedOwner := updated
	changedOwner.UserID = "another-user"
	if err := repo.SaveTask(ctx, changedOwner); err != nil {
		t.Fatal(err)
	}
	assertSnapshot(t, repo, updated)

	other := contract.Task{ID: id + "-other", Status: contract.StatusCreated}
	if err := repo.SaveTask(ctx, other); err != nil {
		t.Fatal(err)
	}
	assertSnapshot(t, repo, other)
	assertSnapshot(t, repo, updated)

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := repo.SaveTask(canceled, want); !errors.Is(err, context.Canceled) {
		t.Fatalf("SaveTask with canceled context = %v", err)
	}
	if _, found, err := repo.GetTask(canceled, id); found || !errors.Is(err, context.Canceled) {
		t.Fatalf("GetTask with canceled context = %t, %v", found, err)
	}
	assertSnapshot(t, repo, updated)
}

func testConcurrentUpserts(t *testing.T, repo contract.Repository) {
	t.Helper()
	id := rand.Text()
	var writers sync.WaitGroup
	for range 12 {
		writers.Go(func() {
			value := rand.Text()
			snapshot := contract.Task{ID: id, Requirement: value, Answers: map[string]string{"value": value}}
			if err := repo.SaveTask(t.Context(), snapshot); err != nil {
				t.Error(err)
				return
			}
			got, found, err := repo.GetTask(t.Context(), id)
			if err != nil || !found || got.Requirement == "" || got.Requirement != got.Answers["value"] {
				t.Errorf("GetTask during concurrent upserts = %+v, %t, %v", got, found, err)
			}
		})
	}
	writers.Wait()
}

func sampleTask(id string) contract.Task {
	return contract.Task{
		ID: id, UserID: "task-owner", Requirement: "设计库存服务 📦", Status: contract.StatusClarifyingAnswered,
		Constraints: discussioncontract.TechConstraints{BackendLanguage: "Go", Database: "MySQL", Notes: []string{"库存不可为负"}},
		Roles:       []discussioncontract.RoleConfig{{Role: "architect", SystemPrompt: "设计接口", Temperature: 0.5, MaxTokens: 400}},
		Questions:   []discussioncontract.ClarifyQuestion{{From: "architect", Category: "范围", Text: "支持多仓库吗？"}},
		Answers:     map[string]string{"users": "支持"},
		CreatedAt:   time.Unix(10, 123456000).UTC(),
		UpdatedAt:   time.Unix(20, 654321000).UTC(),
	}
}

func openMySQLRepository(t *testing.T, cfg contract.MySQLConfig) contract.Repository {
	t.Helper()
	repo, err := task.NewMySQL(t.Context(), cfg)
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

func assertSnapshot(t *testing.T, repo contract.Repository, want contract.Task) contract.Task {
	t.Helper()
	got, found, err := repo.GetTask(t.Context(), want.ID)
	if err != nil || !found || !reflect.DeepEqual(got, want) {
		t.Fatalf("GetTask = %+v, %t, %v; want %+v", got, found, err, want)
	}
	return got
}

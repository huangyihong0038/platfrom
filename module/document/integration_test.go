// This file exercises the public document repositories and publication lifecycle.
package document_test

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"testing"
	"time"

	"mainplatform/module/document"
	"mainplatform/module/document/contract"
)

func TestMemoryRepository(t *testing.T) {
	repo := document.NewMemory()
	exerciseRepository(t, repo)
	exerciseConcurrentPublication(t, repo, repo)
}

func TestMySQLRepository(t *testing.T) {
	dsn := os.Getenv("DOCUMENT_MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("set DOCUMENT_MYSQL_TEST_DSN to an isolated MySQL database")
	}
	cfg := contract.MySQLConfig{DSN: dsn, MaxOpenConns: 4}
	repo := openMySQL(t, cfg)
	want := exerciseRepository(t, repo)
	if err := repo.(io.Closer).Close(); err != nil {
		t.Fatal(err)
	}
	reopened := openMySQL(t, cfg)
	got, found, err := reopened.LatestDocument(t.Context(), want.TaskID)
	if err != nil || !found || got != want {
		t.Fatalf("reopened repository: got %+v, found %t, error %v, want %+v", got, found, err, want)
	}
	exerciseConcurrentPublication(t, reopened, openMySQL(t, cfg))
}

func TestDocumentTransitions(t *testing.T) {
	for _, tc := range []struct {
		state     contract.DocumentStatus
		publish   bool
		supersede bool
	}{
		{state: contract.DocDraft, publish: true, supersede: true},
		{state: contract.DocFinal, supersede: true},
		{state: contract.DocSuperseded},
		{},
	} {
		for _, action := range []struct {
			next    contract.DocumentStatus
			allowed bool
			apply   func(*contract.Document) error
		}{
			{contract.DocFinal, tc.publish, (*contract.Document).Publish},
			{contract.DocSuperseded, tc.supersede, (*contract.Document).Supersede},
		} {
			doc := contract.Document{Status: tc.state}
			err := action.apply(&doc)
			if action.allowed {
				if err != nil || doc.Status != action.next || doc.UpdatedAt.IsZero() {
					t.Fatalf("%s to %s: %+v, %v", tc.state, action.next, doc, err)
				}
			} else if !errors.Is(err, contract.ErrInvalidTransition) || doc.Status != tc.state || !doc.UpdatedAt.IsZero() {
				t.Fatalf("invalid %s to %s: %+v, %v", tc.state, action.next, doc, err)
			}
		}
	}
}

func TestMySQLRepositoryRejectsInvalidConfiguration(t *testing.T) {
	repo, err := document.NewMySQL(t.Context(), contract.MySQLConfig{DSN: "user@tcp(localhost)/"})
	if repo != nil || !errors.Is(err, contract.ErrInvalidConfig) {
		t.Fatalf("missing database: repo %v, error %v", repo, err)
	}
}

func exerciseRepository(t *testing.T, repo contract.Repository) contract.Document {
	t.Helper()
	ctx := t.Context()
	taskID := rand.Text()
	if got, found, err := repo.LatestDocument(ctx, taskID); err != nil || found || got != (contract.Document{}) {
		t.Fatalf("missing document: %+v, %t, %v", got, found, err)
	}

	created := time.Now().UTC().Truncate(time.Microsecond)
	first := contract.Document{
		ID: rand.Text(), TaskID: taskID, Version: 1, Status: contract.DocDraft,
		Title: "产品方案", Markdown: "```mermaid\nflowchart LR\n  用户 --> 应用\n```", CreatedAt: created, UpdatedAt: created,
	}
	saveDocument(t, repo, first)
	retry := first
	retry.ID, retry.Title, retry.CreatedAt = rand.Text(), "产品方案初稿", time.Time{}
	saveDocument(t, repo, retry)
	got, found, err := repo.LatestDocument(ctx, taskID)
	if err != nil || !found || got.ID != first.ID || got.Title != retry.Title || got.Markdown != first.Markdown ||
		got.Format != contract.FormatMarkdown || got.CreatedAt != created {
		t.Fatalf("upsert: %+v, %t, %v", got, found, err)
	}
	first = got
	if err := first.Publish(); err != nil {
		t.Fatal(err)
	}
	saveDocument(t, repo, first)

	second := contract.Document{ID: rand.Text(), TaskID: taskID, Version: 2, Status: contract.DocDraft, Markdown: "# 新版"}
	saveDocument(t, repo, second)
	got, found, err = repo.LatestDocument(ctx, taskID)
	if err != nil || !found || got.Version != second.Version || got.Status != contract.DocDraft {
		t.Fatalf("latest draft: %+v, %t, %v", got, found, err)
	}

	other := contract.Document{ID: rand.Text(), TaskID: rand.Text(), Version: 1, Status: contract.DocDraft}
	saveDocument(t, repo, other)
	conflict := contract.Document{ID: other.ID, TaskID: taskID, Version: 3, Status: contract.DocFinal}
	if err := repo.SaveDocument(ctx, conflict); !errors.Is(err, contract.ErrDocumentConflict) {
		t.Fatalf("conflicting publish: %v", err)
	}
	docs, err := repo.ListDocuments(ctx, taskID)
	if err != nil || len(docs) != 2 || docs[0].Status != contract.DocFinal || docs[1].Status != contract.DocDraft {
		t.Fatalf("versions after failed publication: %+v, %v", docs, err)
	}

	if err := second.Publish(); err != nil {
		t.Fatal(err)
	}
	second.UpdatedAt = second.UpdatedAt.Truncate(time.Microsecond)
	saveDocument(t, repo, second)
	saveDocument(t, repo, second)
	if err := repo.SaveDocument(ctx, first); !errors.Is(err, contract.ErrInvalidTransition) {
		t.Fatalf("stale publish: %v", err)
	}
	docs, err = repo.ListDocuments(ctx, taskID)
	if err != nil || len(docs) != 2 || docs[0].Version != 1 || docs[0].Status != contract.DocSuperseded ||
		docs[0].UpdatedAt != second.UpdatedAt || docs[1].Version != 2 || docs[1].Status != contract.DocFinal ||
		docs[1].Markdown != second.Markdown || !docs[1].CreatedAt.IsZero() {
		t.Fatalf("ordered versions: %+v, %v", docs, err)
	}
	return docs[1]
}

func exerciseConcurrentPublication(t *testing.T, first, second contract.Repository) {
	t.Helper()
	ctx := t.Context()
	taskID := rand.Text()
	var versions []contract.Document
	for version := 1; version <= 8; version++ {
		doc := contract.Document{ID: rand.Text(), TaskID: taskID, Version: version, Status: contract.DocDraft}
		saveDocument(t, first, doc)
		if err := doc.Publish(); err != nil {
			t.Fatal(err)
		}
		versions = append(versions, doc)
	}
	saveDocument(t, first, versions[0])
	writes := make(chan error, len(versions)-1)
	read := make(chan error, 1)
	go func() {
		for range len(versions) {
			docs, err := second.ListDocuments(ctx, taskID)
			if err != nil {
				read <- err
				return
			}
			finals := 0
			for _, doc := range docs {
				if doc.Status == contract.DocFinal {
					finals++
				}
			}
			if finals != 1 {
				read <- fmt.Errorf("observed %d final versions during publication", finals)
				return
			}
		}
		read <- nil
	}()
	for i, doc := range versions[1:] {
		repo := first
		if i%2 == 0 {
			repo = second
		}
		go func() { writes <- repo.SaveDocument(ctx, doc) }()
	}
	for range len(versions) - 1 {
		if err := <-writes; err != nil && !errors.Is(err, contract.ErrInvalidTransition) {
			t.Error(err)
		}
	}
	if err := <-read; err != nil {
		t.Fatal(err)
	}
	latest, found, err := first.LatestDocument(ctx, taskID)
	if err != nil || !found || latest.Version != len(versions) || latest.Status != contract.DocFinal {
		t.Fatalf("publication result: %+v, %t, %v", latest, found, err)
	}
}

func openMySQL(t *testing.T, cfg contract.MySQLConfig) contract.Repository {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	repo, err := document.NewMySQL(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.(io.Closer).Close() })
	return repo
}

func saveDocument(t *testing.T, repo contract.Repository, doc contract.Document) {
	t.Helper()
	if err := repo.SaveDocument(t.Context(), doc); err != nil {
		t.Fatalf("save version %d in %s: %v", doc.Version, doc.Status, err)
	}
}

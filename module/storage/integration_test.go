// These tests exercise the public message repositories and their session wiring.
package storage_test

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"mainplatform/module/redis"
	rediscontract "mainplatform/module/redis/contract"
	"mainplatform/module/session"
	sessioncontract "mainplatform/module/session/contract"
	"mainplatform/module/storage"
	"mainplatform/module/storage/contract"
)

func TestMemoryMessageStorage(t *testing.T) {
	repo := storage.NewMemory().Messages
	t.Run("Repository", func(t *testing.T) { testMessageRepository(t, repo) })
	t.Run("ConcurrentBatches", func(t *testing.T) { testConcurrentBatches(t, repo, repo) })
	t.Run("SessionWithRedis", func(t *testing.T) { testSessionWithRedis(t, repo) })
}

func TestMySQLMessageStorage(t *testing.T) {
	dsn := os.Getenv("STORAGE_MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("set STORAGE_MYSQL_TEST_DSN to an isolated MySQL database")
	}
	cfg := contract.MySQLConfig{DSN: dsn, MaxOpenConns: 4, MaxIdleConns: 2}
	repos := newMySQLRepos(t, cfg)
	t.Run("Repository", func(t *testing.T) { testMessageRepository(t, repos.Messages) })
	t.Run("SessionWithRedis", func(t *testing.T) { testSessionWithRedis(t, repos.Messages) })
	t.Run("Rollback", func(t *testing.T) {
		id := rand.Text()
		batch := []sessioncontract.Message{
			{ID: "valid"},
			{ID: "invalid timestamp", CreatedAt: time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)},
		}
		if err := repos.Messages.Append(t.Context(), id, batch); err == nil {
			t.Fatal("expected batch to fail")
		}
		assertCount(t, repos.Messages, id, 0)
	})

	// Reopen the pool and apply the migrations again before reading the persisted batch.
	id := rand.Text()
	batch := []sessioncontract.Message{{ID: "second"}, {ID: "first"}}
	if err := repos.Messages.Append(t.Context(), id, batch); err != nil {
		t.Fatal(err)
	}
	if err := repos.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := newMySQLRepos(t, cfg)
	for i := range batch {
		batch[i].SessionID = id
	}
	assertHistory(t, reopened.Messages, id, batch)
	t.Run("ConcurrentBatches", func(t *testing.T) {
		testConcurrentBatches(t, reopened.Messages, newMySQLRepos(t, cfg).Messages)
	})
}

func TestMySQLStorageRejectsInvalidConfiguration(t *testing.T) {
	for _, config := range []contract.MySQLConfig{
		{},
		{DSN: "not-a-dsn"},
		{DSN: "user:pass@tcp(localhost:3306)/storage_test", MaxIdleConns: -1},
	} {
		repos, err := storage.NewMySQL(t.Context(), config)
		if repos != nil || !errors.Is(err, contract.ErrInvalidMySQLConfig) {
			t.Fatalf("NewMySQL = %v, %v, want invalid configuration", repos, err)
		}
	}
}

func testMessageRepository(t *testing.T, repo sessioncontract.MessageRepo) {
	id := rand.Text()
	assertHistory(t, repo, id, nil)
	assertCount(t, repo, id, 0)
	ctx := t.Context()
	first := sessioncontract.Message{
		ID: "Message", RunID: "run-1", Phase: "discuss", Role: "assistant", Agent: "architect",
		Content: "消息 🙂", Kind: "opinion", Tokens: 4, CreatedAt: time.Unix(15, 987654321).UTC(),
	}
	second := sessioncontract.Message{ID: "message", SessionID: id, CreatedAt: time.Unix(5, 0).UTC()}
	duplicate := sessioncontract.Message{ID: first.ID, Content: "retry payload"}
	if err := repo.Append(ctx, id, []sessioncontract.Message{first, second, duplicate}); err != nil {
		t.Fatal(err)
	}
	noID := sessioncontract.Message{Content: "legacy"}
	if err := repo.Append(ctx, id, []sessioncontract.Message{noID, duplicate, noID}); err != nil {
		t.Fatal(err)
	}
	first.SessionID, noID.SessionID = id, id
	want := []sessioncontract.Message{first, second, noID, noID}
	got := assertHistory(t, repo, id, want)
	got[0].Content = "changed by reader"
	assertHistory(t, repo, id, want)
	assertCount(t, repo, id, len(want))

	for _, entry := range []struct {
		message sessioncontract.Message
		err     error
	}{
		{sessioncontract.Message{SessionID: "wrong-session"}, sessioncontract.ErrSessionIDMismatch},
		{sessioncontract.Message{ID: strings.Repeat("a", contract.MaxIDBytes+1)}, contract.ErrIDTooLong},
	} {
		err := repo.Append(ctx, id, []sessioncontract.Message{{ID: "should roll back"}, entry.message})
		if !errors.Is(err, entry.err) {
			t.Fatalf("Append with invalid batch = %v, want %v", err, entry.err)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := repo.Append(canceled, id, []sessioncontract.Message{{ID: "canceled"}}); !errors.Is(err, context.Canceled) {
		t.Fatalf("Append with canceled context = %v", err)
	}
	assertHistory(t, repo, id, want)

	otherID := rand.Text()
	duplicate.SessionID = otherID
	if err := repo.Append(ctx, otherID, []sessioncontract.Message{duplicate}); err != nil {
		t.Fatal(err)
	}
	assertHistory(t, repo, otherID, []sessioncontract.Message{duplicate})
	assertCount(t, repo, otherID, 1)
}

func testConcurrentBatches(t *testing.T, first, second sessioncontract.MessageRepo) {
	id := rand.Text()
	const writers = 12
	ctx := t.Context()
	repos := []sessioncontract.MessageRepo{first, second}
	var group sync.WaitGroup
	for i := range writers {
		group.Go(func() {
			repo := repos[i%len(repos)]
			prefix := fmt.Sprintf("batch-%d", i)
			messages := []sessioncontract.Message{{ID: prefix + "-first"}, {ID: prefix + "-second"}}
			if err := repo.Append(ctx, id, messages); err != nil {
				t.Errorf("append %s: %v", prefix, err)
				return
			}
			if count, err := repo.Count(ctx, id); err != nil || count%len(messages) != 0 {
				t.Errorf("Count during concurrent appends = %d, %v", count, err)
			}
		})
	}
	group.Wait()
	got, err := first.List(ctx, id)
	if err != nil || len(got) != writers*2 {
		t.Fatalf("List after concurrent appends = %d messages, %v", len(got), err)
	}
	for i := 0; i < len(got); i += 2 {
		prefix := strings.TrimSuffix(got[i].ID, "-first")
		if got[i].ID != prefix+"-first" || got[i+1].ID != prefix+"-second" {
			t.Fatalf("batch entries at index %d were reordered: %v, %v", i, got[i], got[i+1])
		}
	}
}

func testSessionWithRedis(t *testing.T, repo sessioncontract.MessageRepo) {
	server := miniredis.RunT(t)
	const ttl = time.Minute
	cache, err := redis.NewRedisCache(t.Context(), rediscontract.Config{URL: "redis://" + server.Addr(), TTL: ttl})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cache.Close() })
	store, err := session.NewCachedStore(cache, repo)
	if err != nil {
		t.Fatal(err)
	}
	service, err := session.New(store, sessioncontract.Config{})
	if err != nil {
		t.Fatal(err)
	}
	id := rand.Text()
	batch := []sessioncontract.Message{{ID: "first", Content: "你好"}, {ID: "second", Content: "hello"}}
	for range 2 {
		if err := service.Save(t.Context(), id, batch); err != nil {
			t.Fatal(err)
		}
	}
	want := []sessioncontract.Message{
		{ID: "first", SessionID: id, Content: "你好", Tokens: 2},
		{ID: "second", SessionID: id, Content: "hello", Tokens: 5},
	}
	if got, err := cache.List(t.Context(), id); err != nil || !slices.Equal(got, want) {
		t.Fatalf("cache after Save = %v, %v, want %v", got, err, want)
	}
	server.FastForward(ttl)
	if got, err := cache.List(t.Context(), id); err != nil || got != nil {
		t.Fatalf("expired cache = %v, %v", got, err)
	}
	if got, err := service.Load(t.Context(), id); err != nil || !slices.Equal(got, want) {
		t.Fatalf("Load after expiration = %v, %v, want %v", got, err, want)
	}
	if got, err := cache.List(t.Context(), id); err != nil || !slices.Equal(got, want) {
		t.Fatalf("refilled cache = %v, %v, want %v", got, err, want)
	}
}

func newMySQLRepos(t *testing.T, cfg contract.MySQLConfig) *contract.Repos {
	t.Helper()
	repos, err := storage.NewMySQL(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := repos.Close(); err != nil {
			t.Error(err)
		}
	})
	return repos
}

func assertCount(t *testing.T, repo sessioncontract.MessageRepo, id string, want int) {
	t.Helper()
	if got, err := repo.Count(t.Context(), id); err != nil || got != want {
		t.Fatalf("Count = %d, %v, want %d", got, err, want)
	}
}

func assertHistory(t *testing.T, repo sessioncontract.MessageRepo, id string, want []sessioncontract.Message) []sessioncontract.Message {
	t.Helper()
	got, err := repo.List(t.Context(), id)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("List = %+v, %v, want %+v", got, err, want)
	}
	return got
}

// These tests exercise the public Redis cache and its integration with Session.
package redis_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"mainplatform/module/redis"
	"mainplatform/module/redis/contract"
	"mainplatform/module/session"
	sessioncontract "mainplatform/module/session/contract"
)

func TestRedisCacheReplacesAndDeletesSnapshots(t *testing.T) {
	server := miniredis.RunT(t)
	server.RequireUserAuth("cache-user", "test-secret")
	cache := newCache(t, contract.Config{URL: "redis://cache-user:test-secret@" + server.Addr() + "/2"})
	ctx := t.Context()
	const sessionID = "session-1"
	const key = "mainplatform:session:cache:c2Vzc2lvbi0x"
	assertSnapshot(t, cache, sessionID, nil)

	messages := []sessioncontract.Message{
		{ID: "first", SessionID: sessionID, RunID: "run", Phase: "discuss", Role: "user", Content: "内容", CreatedAt: time.Unix(10, 0).UTC()},
		{ID: "second", SessionID: sessionID, Role: "assistant", Agent: "architect", Kind: "opinion", Tokens: 2},
	}
	if err := cache.Replace(ctx, sessionID, messages); err != nil {
		t.Fatal(err)
	}
	assertSnapshot(t, cache, sessionID, messages)
	payload, err := server.DB(2).Get(key)
	if err != nil {
		t.Fatal(err)
	}
	var persisted []sessioncontract.Message
	if err := json.Unmarshal([]byte(payload), &persisted); err != nil || !slices.Equal(persisted, messages) {
		t.Fatalf("Redis value = %s, unmarshal error = %v", payload, err)
	}
	server.FastForward(8 * 24 * time.Hour)
	assertSnapshot(t, cache, sessionID, messages)

	if err := cache.Replace(ctx, sessionID, messages[1:]); err != nil {
		t.Fatal(err)
	}
	assertSnapshot(t, cache, sessionID, messages[1:])
	if err := cache.Replace(ctx, sessionID, nil); err != nil {
		t.Fatal(err)
	}
	if server.DB(2).Exists(key) {
		t.Fatal("replacing with an empty snapshot should delete the key")
	}
	assertSnapshot(t, cache, sessionID, nil)
}

func TestRedisCacheRefreshesTTLAndExpires(t *testing.T) {
	server := miniredis.RunT(t)
	const ttl = 1500 * time.Millisecond
	const sessionID = "/:??"
	const key = "custom:Lzo_Pw"
	cache := newCache(t, contract.Config{URL: "redis://" + server.Addr(), KeyPrefix: "custom", TTL: ttl})
	messages := []sessioncontract.Message{{ID: "message"}}

	if err := cache.Replace(t.Context(), sessionID, messages); err != nil {
		t.Fatal(err)
	}
	server.FastForward(time.Second)
	assertSnapshot(t, cache, sessionID, messages)
	if got := server.TTL(key); got != 500*time.Millisecond {
		t.Fatalf("TTL after read = %v, want 500ms", got)
	}
	if err := cache.Replace(t.Context(), sessionID, messages); err != nil {
		t.Fatal(err)
	}
	if got := server.TTL(key); got != ttl {
		t.Fatalf("TTL after replacement = %v, want %v", got, ttl)
	}
	server.FastForward(ttl)
	assertSnapshot(t, cache, sessionID, nil)
}

func TestRedisCacheReportsCorruptionAndCommandErrors(t *testing.T) {
	server := miniredis.RunT(t)
	cache := newCache(t, contract.Config{URL: "redis://" + server.Addr()})
	const sessionID = "session-1"
	const key = "mainplatform:session:cache:c2Vzc2lvbi0x"
	if err := server.Set(key, "[]"); err != nil {
		t.Fatal(err)
	}
	assertSnapshot(t, cache, sessionID, nil)
	for _, payload := range []string{"[", "{}", "null", "[1]"} {
		if err := server.Set(key, payload); err != nil {
			t.Fatal(err)
		}
		messages, err := cache.List(t.Context(), sessionID)
		if messages != nil || !errors.Is(err, contract.ErrCorruptSnapshot) {
			t.Errorf("List with value %q = %v, %v", payload, messages, err)
		}
	}

	server.SetError("ERR test server unavailable")
	if _, err := cache.List(t.Context(), sessionID); err == nil {
		t.Error("List should return the Redis command error")
	}
	if err := cache.Replace(t.Context(), sessionID, []sessioncontract.Message{{ID: "message"}}); err == nil {
		t.Error("Replace should return the Redis SET error")
	}
	if err := cache.Replace(t.Context(), sessionID, nil); err == nil {
		t.Error("Replace should return the Redis DEL error")
	}
}

func TestRedisCacheRejectsInvalidConfigAndFailedConnection(t *testing.T) {
	ctx := t.Context()
	cache, err := redis.NewRedisCache(ctx, contract.Config{URL: "redis://user:secret%@"})
	if cache != nil || !errors.Is(err, contract.ErrInvalidURL) {
		t.Fatal("NewRedisCache should return ErrInvalidURL for a malformed URL")
	}
	cache, err = redis.NewRedisCache(ctx, contract.Config{TTL: -time.Second})
	if cache != nil || !errors.Is(err, contract.ErrInvalidTTL) {
		t.Fatalf("NewRedisCache with negative TTL = %v, %v", cache, err)
	}

	server := miniredis.RunT(t)
	server.RequireAuth("password")
	cache, err = redis.NewRedisCache(ctx, contract.Config{URL: "redis://" + server.Addr()})
	if cache != nil || err == nil {
		t.Fatalf("NewRedisCache without required authentication = %v, %v", cache, err)
	}
}

func TestSessionUsesRedisCacheAndRefillsFromRepository(t *testing.T) {
	server := miniredis.RunT(t)
	const ttl = time.Minute
	const sessionID = "session-1"
	const key = "mainplatform:session:cache:c2Vzc2lvbi0x"
	cache := newCache(t, contract.Config{URL: "redis://" + server.Addr(), TTL: ttl})
	repo := &messageRepo{}
	store, err := session.NewCachedStore(cache, repo)
	if err != nil {
		t.Fatal(err)
	}
	service, err := session.New(store, sessioncontract.Config{})
	if err != nil {
		t.Fatal(err)
	}

	ctx := t.Context()
	if err := service.Save(ctx, sessionID, []sessioncontract.Message{{ID: "first", Content: "first"}}); err != nil {
		t.Fatal(err)
	}
	assertSnapshot(t, cache, sessionID, repo.messages)
	assertLoad := func(wantRepoReads int) {
		t.Helper()
		got, err := service.Load(ctx, sessionID)
		if err != nil || !slices.Equal(got, repo.messages) {
			t.Fatalf("Load = %v, %v, want %v", got, err, repo.messages)
		}
		if repo.reads != wantRepoReads {
			t.Fatalf("repository reads = %d, want %d", repo.reads, wantRepoReads)
		}
	}
	assertLoad(1)

	server.FastForward(ttl)
	assertLoad(2)
	assertSnapshot(t, cache, sessionID, repo.messages)

	if err := server.Set(key, "invalid JSON"); err != nil {
		t.Fatal(err)
	}
	assertLoad(3)
	assertSnapshot(t, cache, sessionID, repo.messages)

	server.SetError("ERR test server unavailable")
	if err := service.Save(ctx, sessionID, []sessioncontract.Message{{ID: "second", Content: "second"}}); err != nil {
		t.Fatal(err)
	}
	assertLoad(5)
	server.SetError("")
	assertLoad(6)
	assertSnapshot(t, cache, sessionID, repo.messages)
}

func newCache(t *testing.T, cfg contract.Config) *contract.RedisCache {
	t.Helper()
	cache, err := redis.NewRedisCache(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := cache.Close(); err != nil {
			t.Error(err)
		}
	})
	return cache
}

func assertSnapshot(t *testing.T, cache *contract.RedisCache, sessionID string, want []sessioncontract.Message) {
	t.Helper()
	got, err := cache.List(t.Context(), sessionID)
	if err != nil || (got == nil) != (want == nil) || !slices.Equal(got, want) {
		t.Fatalf("List = %#v, %v, want %#v", got, err, want)
	}
}

type messageRepo struct {
	messages []sessioncontract.Message
	reads    int
}

func (r *messageRepo) Append(_ context.Context, _ string, messages []sessioncontract.Message) error {
	r.messages = append(r.messages, messages...)
	return nil
}

func (r *messageRepo) List(context.Context, string) ([]sessioncontract.Message, error) {
	r.reads++
	return slices.Clone(r.messages), nil
}

func (r *messageRepo) Count(context.Context, string) (int, error) {
	return len(r.messages), nil
}

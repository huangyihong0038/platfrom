// These tests exercise Session through its public contract and injected storage services.
package session_test

import (
	"context"
	"errors"
	"math"
	"slices"
	"testing"
	"time"

	"mainplatform/module/session"
	"mainplatform/module/session/contract"
)

func TestSessionSavesOrderedHistoryAndTrimsWindow(t *testing.T) {
	ctx := t.Context()
	cold := &testRepo{messages: make(map[string][]contract.Message)}
	hot := &testCache{messages: make(map[string][]contract.Message)}
	service := newSession(t, hot, cold, contract.Config{DefaultBudget: 5})
	batch := []contract.Message{
		{ID: "a", RunID: "run-1", Phase: "clarify", Role: "user", Content: "简述", CreatedAt: time.Unix(30, 0)},
		{ID: "b", SessionID: "session-1", RunID: "run-2", Phase: "discuss", Role: "assistant", Agent: "architect", Kind: "opinion", Content: "方案", Tokens: 4, CreatedAt: time.Unix(20, 0)},
		{ID: "c", Role: "assistant", Content: "答🙂a", Tokens: -1, CreatedAt: time.Unix(10, 0)},
	}
	if err := service.Save(ctx, "session-1", batch[:2]); err != nil {
		t.Fatal(err)
	}
	delete(hot.messages, "session-1")
	if err := service.Save(ctx, "session-1", batch[2:]); err != nil {
		t.Fatal(err)
	}
	if batch[0].SessionID != "" || batch[0].Tokens != 0 || batch[2].Tokens != -1 {
		t.Fatalf("Save changed the caller's messages: %+v", batch)
	}

	expected := slices.Clone(batch)
	for i := range expected {
		expected[i].SessionID = "session-1"
	}
	expected[0].Tokens, expected[2].Tokens = 2, 3
	if !slices.Equal(cold.messages["session-1"], expected) {
		t.Fatalf("saved history = %+v, want %+v", cold.messages["session-1"], expected)
	}
	reads := cold.listCalls
	history, err := service.Load(ctx, "session-1")
	if err != nil || !slices.Equal(history, expected) {
		t.Fatalf("Load = %+v, %v, want %+v", history, err, expected)
	}
	if cold.listCalls != reads {
		t.Fatal("a current cache snapshot should avoid fetching all repository messages")
	}
	history[0].Content = "changed by caller"

	for _, tc := range []struct {
		budget int
		start  int
	}{
		{budget: 9, start: 0},
		{budget: 7, start: 1},
		{budget: 5, start: 2},
		{budget: 1, start: 2},
		{budget: 0, start: 2},
		{budget: -1, start: 2},
	} {
		window, err := service.Trim(ctx, "session-1", tc.budget)
		if err != nil || !slices.Equal(window, expected[tc.start:]) {
			t.Errorf("Trim with budget %d = %+v, %v, want %+v", tc.budget, window, err, expected[tc.start:])
		}
	}

	window, err := service.Trim(ctx, "missing", 1)
	if err != nil || len(window) != 0 {
		t.Fatalf("Trim on an empty session = %+v, %v", window, err)
	}
	runIDs := []string{"run-2", "run-1"}
	for _, tc := range []struct {
		ids    []string
		budget int
		want   []contract.Message
	}{
		{runIDs, 6, expected[:2]},
		{runIDs, 0, expected[1:2]},
		{nil, 6, nil},
	} {
		window, err := service.TrimByRunIDs(ctx, "session-1", tc.ids, tc.budget)
		if err != nil || !slices.Equal(window, tc.want) {
			t.Errorf("TrimByRunIDs(%v, %d) = %+v, %v, want %+v", tc.ids, tc.budget, window, err, tc.want)
		}
	}
}

func TestSessionRecoversFromStaleOrUnavailableCache(t *testing.T) {
	ctx := t.Context()
	cold := &testRepo{messages: make(map[string][]contract.Message)}
	hot := &testCache{messages: make(map[string][]contract.Message)}
	service := newSession(t, hot, cold, contract.Config{})
	if err := service.Save(ctx, "session-1", []contract.Message{{ID: "a", Content: "内容"}}); err != nil {
		t.Fatal(err)
	}

	redisErr := errors.New("redis unavailable")
	hot.writeErr = redisErr
	if err := service.Save(ctx, "session-1", []contract.Message{{ID: "b", Content: "新消息"}}); err != nil {
		t.Fatalf("Save after cache failure: %v", err)
	}
	if len(hot.messages["session-1"]) != 1 {
		t.Fatal("test requires a stale cache entry")
	}

	reader := newSession(t, hot, cold, contract.Config{})
	expected := cold.messages["session-1"]
	history, err := reader.Load(ctx, "session-1")
	if err != nil || !slices.Equal(history, expected) {
		t.Fatalf("Load with a stale snapshot = %+v, %v, want %+v", history, err, expected)
	}
	hot.writeErr = nil
	hot.readErr = redisErr
	history, err = reader.Load(ctx, "session-1")
	if err != nil || !slices.Equal(history, expected) || !slices.Equal(hot.messages["session-1"], expected) {
		t.Fatalf("Load with a cache read error = %+v, %v, cache = %+v", history, err, hot.messages["session-1"])
	}

	hot.readErr = nil
	delete(hot.messages, "session-1")
	history, err = reader.Load(ctx, "session-1")
	if err != nil || !slices.Equal(history, expected) || !slices.Equal(hot.messages["session-1"], expected) {
		t.Fatalf("Load after cache eviction = %+v, %v, cache = %+v", history, err, hot.messages["session-1"])
	}

	coldErr := errors.New("storage unavailable")
	cold.writeErr = coldErr
	writes := hot.replaceCalls
	if err := service.Save(ctx, "session-1", []contract.Message{{ID: "c"}}); !errors.Is(err, coldErr) || hot.replaceCalls != writes {
		t.Fatalf("Save with a repository error = %v, cache writes = %d, want %d", err, hot.replaceCalls, writes)
	}
	cold.readErr = coldErr
	if _, err := reader.Load(ctx, "session-1"); !errors.Is(err, coldErr) {
		t.Fatalf("Load without access to the authoritative history = %v", err)
	}
}

func TestSessionAcceptsLegacyTokenCountsAndValidatesInputs(t *testing.T) {
	ctx := t.Context()
	cold := &testRepo{messages: map[string][]contract.Message{
		"session-1": {{Content: "旧🙂", Tokens: -1}, {Content: "long", Tokens: math.MaxInt}},
	}}
	service, err := session.New(cold, contract.Config{})
	if err != nil {
		t.Fatal(err)
	}
	history, err := service.Load(ctx, "session-1")
	if err != nil || len(history) != 2 || history[0].Tokens != 2 || cold.messages["session-1"][0].Tokens != -1 {
		t.Fatalf("Load estimated legacy tokens incorrectly: %+v, %v", history, err)
	}
	window, err := service.Trim(ctx, "session-1", math.MaxInt)
	if err != nil || len(window) != 1 || window[0].Tokens != math.MaxInt {
		t.Fatalf("Trim at the maximum budget = %+v, %v", window, err)
	}
	if err := service.Save(ctx, "other", []contract.Message{{ID: "new"}, {SessionID: "session-1"}}); !errors.Is(err, contract.ErrSessionIDMismatch) {
		t.Fatalf("Save with an unrelated session ID = %v", err)
	}
	if len(cold.messages["other"]) != 0 {
		t.Fatal("Save appended part of a rejected batch")
	}
	if err := service.Save(ctx, " ", nil); !errors.Is(err, contract.ErrEmptySessionID) {
		t.Fatalf("Save with a blank session ID = %v", err)
	}
	if _, err := session.New(cold, contract.Config{DefaultBudget: -1}); !errors.Is(err, contract.ErrInvalidBudget) {
		t.Fatalf("New with an invalid default budget = %v", err)
	}
}

func newSession(t *testing.T, hot contract.Cache, cold contract.MessageRepo, config contract.Config) contract.Session {
	t.Helper()
	store, err := session.NewCachedStore(hot, cold)
	if err != nil {
		t.Fatal(err)
	}
	service, err := session.New(store, config)
	if err != nil {
		t.Fatal(err)
	}
	return service
}

type testRepo struct {
	messages  map[string][]contract.Message
	listCalls int
	readErr   error
	writeErr  error
}

func (r *testRepo) Append(_ context.Context, id string, messages []contract.Message) error {
	if r.writeErr != nil {
		return r.writeErr
	}
	r.messages[id] = append(r.messages[id], messages...)
	return nil
}

func (r *testRepo) List(_ context.Context, id string) ([]contract.Message, error) {
	r.listCalls++
	return r.messages[id], r.readErr
}

func (r *testRepo) Count(_ context.Context, id string) (int, error) {
	return len(r.messages[id]), r.readErr
}

type testCache struct {
	messages     map[string][]contract.Message
	replaceCalls int
	readErr      error
	writeErr     error
}

func (c *testCache) List(_ context.Context, id string) ([]contract.Message, error) {
	return c.messages[id], c.readErr
}

func (c *testCache) Replace(_ context.Context, id string, messages []contract.Message) error {
	c.replaceCalls++
	if c.writeErr != nil {
		return c.writeErr
	}
	c.messages[id] = slices.Clone(messages)
	return nil
}

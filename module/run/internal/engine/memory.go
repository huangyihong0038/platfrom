// This file implements concurrent, in-memory storage for executions.
package engine

import (
	"cmp"
	"context"
	"slices"
	"sync"

	"mainplatform/module/run/internal/engine/model"
)

type MemoryRepository struct {
	mu   sync.RWMutex
	runs map[string]model.Run
}

func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{runs: make(map[string]model.Run)}
}

func (r *MemoryRepository) SaveRun(ctx context.Context, run model.Run) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	r.runs[run.ID] = model.CloneRun(run)
	return nil
}

func (r *MemoryRepository) GetRun(ctx context.Context, runID string) (model.Run, bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return model.Run{}, false, err
	}
	run, found := r.runs[runID]
	return model.CloneRun(run), found, nil
}

func (r *MemoryRepository) ListRuns(ctx context.Context, taskID string) ([]model.Run, error) {
	r.mu.RLock()
	if err := ctx.Err(); err != nil {
		r.mu.RUnlock()
		return nil, err
	}
	var runs []model.Run
	for _, run := range r.runs {
		if run.TaskID == taskID {
			runs = append(runs, run)
		}
	}
	r.mu.RUnlock()

	// Saved snapshots are immutable, so copying and sorting can happen outside the lock.
	for i := range runs {
		runs[i] = model.CloneRun(runs[i])
	}
	slices.SortFunc(runs, func(a, b model.Run) int {
		return cmp.Or(cmp.Compare(a.Round, b.Round), a.StartedAt.Compare(b.StartedAt), cmp.Compare(a.ID, b.ID))
	})
	return runs, nil
}

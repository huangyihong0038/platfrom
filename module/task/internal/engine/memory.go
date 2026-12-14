// This file implements concurrent, in-memory storage for task snapshots.
package engine

import (
	"context"
	"maps"
	"slices"
	"sync"

	"mainplatform/module/task/internal/engine/model"
)

type MemoryRepository struct {
	mu    sync.RWMutex
	tasks map[string]model.Task
}

func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{tasks: make(map[string]model.Task)}
}

func (r *MemoryRepository) SaveTask(ctx context.Context, task model.Task) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if previous, exists := r.tasks[task.ID]; exists {
		task.UserID = previous.UserID
	}
	r.tasks[task.ID] = cloneTask(task)
	return nil
}

func (r *MemoryRepository) GetTask(ctx context.Context, taskID string) (model.Task, bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return model.Task{}, false, err
	}
	task, found := r.tasks[taskID]
	return cloneTask(task), found, nil
}

func cloneTask(task model.Task) model.Task {
	task.Constraints.Notes = slices.Clone(task.Constraints.Notes)
	task.Roles = slices.Clone(task.Roles)
	task.Questions = slices.Clone(task.Questions)
	task.Answers = maps.Clone(task.Answers)
	return task
}

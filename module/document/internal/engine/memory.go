// This file implements concurrent, in-memory storage for versioned documents.
package engine

import (
	"cmp"
	"context"
	"slices"
	"sync"

	"mainplatform/module/document/internal/engine/model"
)

type MemoryRepository struct {
	mu        sync.RWMutex
	documents map[string]model.Document
}

func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{documents: make(map[string]model.Document)}
}

func (r *MemoryRepository) SaveDocument(ctx context.Context, doc model.Document) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateDocument(&doc); err != nil {
		return err
	}
	if existing, found := r.documents[doc.ID]; found &&
		(existing.TaskID != doc.TaskID || existing.Version != doc.Version) {
		return model.ErrDocumentConflict
	}

	var final model.Document
	for _, previous := range r.documents {
		if previous.TaskID != doc.TaskID {
			continue
		}
		if previous.Version == doc.Version {
			if err := updateVersion(&doc, previous); err != nil {
				return err
			}
		}
		if previous.Status == model.DocFinal {
			final = previous
		}
	}
	if doc.Status == model.DocFinal {
		if err := checkPublication(doc.Version, final.Version); err != nil {
			return err
		}
		if final.Version > 0 && final.Version < doc.Version {
			final.Status = model.DocSuperseded
			final.UpdatedAt = doc.UpdatedAt
			r.documents[final.ID] = final
		}
	}
	r.documents[doc.ID] = doc
	return nil
}

func (r *MemoryRepository) LatestDocument(ctx context.Context, taskID string) (model.Document, bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return model.Document{}, false, err
	}
	var latest model.Document
	for _, doc := range r.documents {
		if doc.TaskID == taskID && doc.Version > latest.Version {
			latest = doc
		}
	}
	return latest, latest.Version != 0, nil
}

func (r *MemoryRepository) ListDocuments(ctx context.Context, taskID string) ([]model.Document, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var docs []model.Document
	for _, doc := range r.documents {
		if doc.TaskID == taskID {
			docs = append(docs, doc)
		}
	}
	slices.SortFunc(docs, func(a, b model.Document) int { return cmp.Compare(a.Version, b.Version) })
	return docs, nil
}

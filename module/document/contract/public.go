// Package contract exposes the document aggregate, repository, and configuration.
package contract

import (
	"context"

	"mainplatform/module/document/internal/engine/model"
)

type (
	Document       = model.Document
	DocumentStatus = model.DocumentStatus
	MySQLConfig    = model.MySQLConfig
)

// Repository stores and retrieves versioned task documents.
type Repository interface {
	// SaveDocument upserts by ID and (task ID, version). A repeated version keeps
	// its original ID and creation time. Saving a newer final supersedes the
	// previous final in the same write.
	SaveDocument(ctx context.Context, doc Document) error
	// LatestDocument returns the highest version in any status, or false if absent.
	LatestDocument(ctx context.Context, taskID string) (Document, bool, error)
	// ListDocuments returns all versions in ascending order.
	ListDocuments(ctx context.Context, taskID string) ([]Document, error)
}

const (
	DocDraft       = model.DocDraft
	DocFinal       = model.DocFinal
	DocSuperseded  = model.DocSuperseded
	FormatMarkdown = model.FormatMarkdown
)

var (
	ErrInvalidConfig     = model.ErrInvalidConfig
	ErrInvalidDocument   = model.ErrInvalidDocument
	ErrInvalidTransition = model.ErrInvalidTransition
	ErrDocumentConflict  = model.ErrDocumentConflict
)

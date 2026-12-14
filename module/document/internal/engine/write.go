// This file defines the write rules shared by the document repositories.
package engine

import (
	"fmt"
	"math"
	"strings"

	"mainplatform/module/document/internal/engine/model"
)

func validateDocument(doc *model.Document) error {
	if strings.TrimSpace(doc.ID) == "" || strings.TrimSpace(doc.TaskID) == "" ||
		len(doc.ID) > 1024 || len(doc.TaskID) > 1024 || doc.Version < 1 || doc.Version > math.MaxInt32 {
		return fmt.Errorf("%w: IDs must be nonempty and at most 1024 bytes and version must be a positive INT", model.ErrInvalidDocument)
	}
	switch doc.Status {
	case model.DocDraft, model.DocFinal, model.DocSuperseded:
	default:
		return fmt.Errorf("%w: status %q", model.ErrInvalidDocument, doc.Status)
	}
	if doc.Format == "" {
		doc.Format = model.FormatMarkdown
	}
	if doc.Format != model.FormatMarkdown {
		return fmt.Errorf("%w: format %q", model.ErrInvalidDocument, doc.Format)
	}
	return nil
}

func updateVersion(doc *model.Document, previous model.Document) error {
	if previous.Status != doc.Status && !previous.Status.CanTransitionTo(doc.Status) {
		return fmt.Errorf("%w: version %d from %s to %s", model.ErrInvalidTransition, doc.Version, previous.Status, doc.Status)
	}
	doc.ID = previous.ID
	doc.CreatedAt = previous.CreatedAt
	return nil
}

func checkPublication(version, finalVersion int) error {
	if version < finalVersion {
		return fmt.Errorf("%w: version %d is older than final version %d", model.ErrInvalidTransition, version, finalVersion)
	}
	return nil
}

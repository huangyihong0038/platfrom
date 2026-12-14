// This file defines the document aggregate and its lifecycle operations.
package model

import (
	"fmt"
	"time"
)

const FormatMarkdown = "markdown"

// Document holds the content and metadata of one version of a task's deliverable.
type Document struct {
	ID        string
	TaskID    string
	Title     string
	Markdown  string
	Format    string
	Version   int
	Status    DocumentStatus
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Publish transitions a draft to final.
func (d *Document) Publish() error {
	return d.transition(DocFinal)
}

// Supersede retires a draft or final version.
func (d *Document) Supersede() error {
	return d.transition(DocSuperseded)
}

func (d *Document) transition(next DocumentStatus) error {
	if !d.Status.CanTransitionTo(next) {
		return fmt.Errorf("%w: %s to %s", ErrInvalidTransition, d.Status, next)
	}
	d.Status = next
	d.UpdatedAt = time.Now().UTC()
	return nil
}

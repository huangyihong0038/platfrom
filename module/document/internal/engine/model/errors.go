// This file defines errors shared by the document aggregate and repositories.
package model

import "errors"

var (
	ErrInvalidConfig     = errors.New("invalid MySQL document repository configuration")
	ErrInvalidDocument   = errors.New("invalid document")
	ErrInvalidTransition = errors.New("invalid document status transition")
	ErrDocumentConflict  = errors.New("document ID belongs to a different task or version")
)

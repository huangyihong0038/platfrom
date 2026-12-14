// This file defines the supported document publication states.
package model

// DocumentStatus describes where a version is in the publication lifecycle.
type DocumentStatus string

const (
	DocDraft      DocumentStatus = "draft"
	DocFinal      DocumentStatus = "final"
	DocSuperseded DocumentStatus = "superseded"
)

func (s DocumentStatus) CanTransitionTo(next DocumentStatus) bool {
	switch s {
	case DocDraft:
		return next == DocFinal || next == DocSuperseded
	case DocFinal:
		return next == DocSuperseded
	default:
		return false
	}
}

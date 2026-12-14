// Package contract exposes the document renderer, request, and template types.
package contract

import (
	"mainplatform/module/docgen/internal/engine"
	"mainplatform/module/docgen/internal/engine/model"
)

type (
	Generator = engine.Generator
	Request   = model.Request
	Template  = model.Template
	Section   = model.Section
	Config    = model.Config
)

const (
	SectionOverview    = model.SectionOverview
	SectionRequirement = model.SectionRequirement
	SectionModules     = model.SectionModules
	SectionTech        = model.SectionTech
	SectionDiagram     = model.SectionDiagram
	SectionOpenIssues  = model.SectionOpenIssues
	SectionRounds      = model.SectionRounds
)

var ErrInvalidRequest = model.ErrInvalidRequest

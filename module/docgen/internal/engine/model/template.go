// This file defines document sections and template configuration.
package model

type Section string

const (
	SectionOverview    Section = "overview"
	SectionRequirement Section = "requirement"
	SectionModules     Section = "modules"
	SectionTech        Section = "tech"
	SectionDiagram     Section = "diagram"
	SectionOpenIssues  Section = "open_issues"
	SectionRounds      Section = "rounds"
)

// Template selects and orders document sections. Empty Sections use the default order.
type Template struct {
	Sections       []Section
	IncludeDiagram bool
	IncludeRounds  bool
}

type Config struct {
	DefaultTemplate Template
}

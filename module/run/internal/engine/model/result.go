// This file defines the persisted round conclusion and its snapshot copy.
package model

import (
	"slices"

	discussioncontract "mainplatform/module/discussion/contract"
)

// RunResult holds the part of a round conclusion used for recovery and display.
type RunResult struct {
	Modules     []discussioncontract.ModuleSpec `json:"modules"`
	TechChoices []discussioncontract.TechChoice `json:"tech_choices"`
	OpenIssues  []discussioncontract.OpenIssue  `json:"open_issues"`
	Disputes    []discussioncontract.OpenIssue  `json:"disputes"`
}

func (r RunResult) clone() RunResult {
	r.Modules = slices.Clone(r.Modules)
	for i := range r.Modules {
		r.Modules[i].Interfaces = slices.Clone(r.Modules[i].Interfaces)
		r.Modules[i].DependsOn = slices.Clone(r.Modules[i].DependsOn)
	}
	r.TechChoices = slices.Clone(r.TechChoices)
	for i := range r.TechChoices {
		r.TechChoices[i].Alternatives = slices.Clone(r.TechChoices[i].Alternatives)
		r.TechChoices[i].Risks = slices.Clone(r.TechChoices[i].Risks)
	}
	r.OpenIssues = cloneIssues(r.OpenIssues)
	r.Disputes = cloneIssues(r.Disputes)
	return r
}

func cloneIssues(issues []discussioncontract.OpenIssue) []discussioncontract.OpenIssue {
	cloned := slices.Clone(issues)
	for i := range cloned {
		cloned[i].Positions = slices.Clone(cloned[i].Positions)
	}
	return cloned
}

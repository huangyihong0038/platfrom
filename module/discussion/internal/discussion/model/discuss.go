// This file defines the discussion inputs, controller reply, and structured result.

package model

type DiscussRequest struct {
	Requirement string
	Constraints TechConstraints
	Answers     map[string]string
	Roles       []RoleConfig
}

// RoundRequest contains the requirement and the committed context for one round.
type RoundRequest struct {
	DiscussRequest
	Index    int
	History  []AgentMessage
	Previous RoundConclusion
	// PreviousForResultOnly limits the previous conclusion to structured result carryover.
	PreviousForResultOnly bool
}

type RoundResult struct {
	Round      Round
	Conclusion RoundConclusion
}

type RoundConclusion struct {
	Modules     []ModuleSpec
	TechChoices []TechChoice
	OpenIssues  []OpenIssue
	Disputes    []OpenIssue
	Done        bool
}

type ModuleSpec struct {
	Name           string   `json:"name"`
	Responsibility string   `json:"responsibility"`
	Interfaces     []string `json:"interfaces"`
	DependsOn      []string `json:"depends_on"`
}

type TechChoice struct {
	Topic        string   `json:"topic"`
	Chosen       string   `json:"chosen"`
	Reason       string   `json:"reason"`
	Alternatives []string `json:"alternatives"`
	Risks        []string `json:"risks"`
}

type OpenIssue struct {
	Topic     string   `json:"topic"`
	Positions []string `json:"positions"`
	Reason    string   `json:"reason"`
}

type DiscussResult struct {
	Rounds      []Round
	Modules     []ModuleSpec
	TechChoices []TechChoice
	OpenIssues  []OpenIssue
	RoundsUsed  int
}

type ControllerReply struct {
	Summary     string       `json:"summary"`
	Disputes    []OpenIssue  `json:"disputes"`
	Modules     []ModuleSpec `json:"modules"`
	TechChoices []TechChoice `json:"tech_choices"`
	OpenIssues  []OpenIssue  `json:"open_issues"`
}

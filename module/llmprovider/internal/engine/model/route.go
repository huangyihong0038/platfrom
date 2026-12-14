// This file defines the roles, capabilities, and route bindings used by the routing engine.

package model

type AgentRole string

const (
	RoleAnalyst    AgentRole = "analyst"
	RoleArchitect  AgentRole = "architect"
	RoleReviewer   AgentRole = "reviewer"
	RoleController AgentRole = "controller"
)

type RouteHint struct {
	NeedLongContext bool
	PreferCheap     bool
	NeedReasoning   bool
}

type Route struct {
	Provider     string
	Model        string
	Capabilities CapabilitySet
	CostTier     string
}

type CapabilitySet struct {
	LongContext bool
	Reasoning   bool
}

type ModelConfig struct {
	Model string
}

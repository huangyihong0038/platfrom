// Package contract is the public type and error entry point for discussions.
package contract

import (
	"mainplatform/module/discussion/internal/discussion"
	"mainplatform/module/discussion/internal/discussion/model"
)

type (
	Discussion = discussion.Discussion
	ChatEngine = discussion.ChatEngine
)

type (
	Config          = model.Config
	RoleConfig      = model.RoleConfig
	TechConstraints = model.TechConstraints
	ClarifyRequest  = model.ClarifyRequest
	ClarifyQuestion = model.ClarifyQuestion
	ClarifyResult   = model.ClarifyResult
	DiscussRequest  = model.DiscussRequest
	AgentMessage    = model.AgentMessage
	Round           = model.Round
	RoundRequest    = model.RoundRequest
	RoundResult     = model.RoundResult
	RoundConclusion = model.RoundConclusion
	ModuleSpec      = model.ModuleSpec
	TechChoice      = model.TechChoice
	OpenIssue       = model.OpenIssue
	DiscussResult   = model.DiscussResult
)

var (
	ErrNoRoles       = model.ErrNoRoles
	ErrInvalidConfig = model.ErrInvalidConfig
	ErrParseFailed   = model.ErrParseFailed
)

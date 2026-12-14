// This file defines the JSON requests accepted by the gateway.
package model

import (
	discussioncontract "mainplatform/module/discussion/contract"
	llmcontract "mainplatform/module/llmprovider/contract"
	orchestratorcontract "mainplatform/module/orchestrator/contract"
)

type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type CreateTaskRequest struct {
	Requirement string                             `json:"requirement"`
	Constraints discussioncontract.TechConstraints `json:"constraints"`
	Roles       []RoleConfig                       `json:"roles"`
}

type RoleConfig struct {
	Role         llmcontract.AgentRole `json:"role"`
	SystemPrompt string                `json:"system_prompt"`
	Temperature  float64               `json:"temperature"`
	MaxTokens    int                   `json:"max_tokens"`
}

func (r CreateTaskRequest) OrchestratorRequest() orchestratorcontract.CreateTaskRequest {
	req := orchestratorcontract.CreateTaskRequest{Requirement: r.Requirement, Constraints: r.Constraints}
	for _, role := range r.Roles {
		req.Roles = append(req.Roles, discussioncontract.RoleConfig(role))
	}
	return req
}

type SubmitAnswersRequest struct {
	Answers map[string]string `json:"answers"`
}

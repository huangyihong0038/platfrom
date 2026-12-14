// This file defines the clarification inputs, questions, and phase result.

package model

import llmcontract "mainplatform/module/llmprovider/contract"

type ClarifyRequest struct {
	Requirement string
	Constraints TechConstraints
	Roles       []RoleConfig
}

type TechConstraints struct {
	BackendLanguage string   `json:"backend_language,omitempty"`
	Database        string   `json:"database,omitempty"`
	Notes           []string `json:"notes,omitempty"`
}

type ClarifyQuestion struct {
	From     llmcontract.AgentRole `json:"from"`
	Category string                `json:"category"`
	Text     string                `json:"text"`
}

type ClarifyResult struct {
	Questions []ClarifyQuestion
	Merged    []ClarifyQuestion
	Usage     llmcontract.Usage
}

type QuestionReply struct {
	Questions []ClarifyQuestion `json:"questions"`
}

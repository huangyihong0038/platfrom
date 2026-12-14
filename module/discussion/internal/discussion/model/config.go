// Package model defines the data used to configure and run agent discussions.
//
// This file defines the orchestrator defaults and per-role chat settings.
package model

import llmcontract "mainplatform/module/llmprovider/contract"

type Config struct {
	Roles       []RoleConfig
	MaxRounds   int
	Concurrency int
}

type RoleConfig struct {
	Role         llmcontract.AgentRole
	SystemPrompt string
	Temperature  float64
	MaxTokens    int
}

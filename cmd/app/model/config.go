// Package model holds the configuration used by the process entry point.
package model

import (
	authcontract "mainplatform/module/auth/contract"
	discussioncontract "mainplatform/module/discussion/contract"
	gatewaycontract "mainplatform/module/gateway/contract"
	llmcontract "mainplatform/module/llmprovider/contract"
	rediscontract "mainplatform/module/redis/contract"
	registrationcontract "mainplatform/module/registration/contract"
	sessioncontract "mainplatform/module/session/contract"
	storagecontract "mainplatform/module/storage/contract"
)

type Config struct {
	Gateway      gatewaycontract.Config
	MySQL        storagecontract.MySQLConfig
	Redis        rediscontract.Config
	Session      sessioncontract.Config
	JWT          authcontract.Config
	Login        authcontract.LoginConfig
	Registration registrationcontract.Config
	LLM          []llmcontract.ProviderConfig
	Routes       map[llmcontract.AgentRole]llmcontract.Route
	Discussion   discussioncontract.Config
}

type DiscussionRole struct {
	Role         llmcontract.AgentRole `json:"role"`
	SystemPrompt string                `json:"system_prompt"`
	Temperature  float64               `json:"temperature"`
	MaxTokens    int                   `json:"max_tokens"`
}

// This file defines the inputs and generation options accepted by chat engines.

package model

type ChatRequest struct {
	Role        AgentRole
	Messages    []Message
	System      string
	MaxTokens   int
	Temperature float64
	Hints       RouteHint
}

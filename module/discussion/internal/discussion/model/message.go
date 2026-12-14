// This file defines the messages and token usage recorded for each round.

package model

import llmcontract "mainplatform/module/llmprovider/contract"

type AgentMessage struct {
	Role    llmcontract.AgentRole `json:"role"`
	Round   int                   `json:"round"`
	Kind    string                `json:"kind"`
	Content string                `json:"content"`
	Tokens  int                   `json:"-"`
}

type Round struct {
	Index    int
	Messages []AgentMessage
	Usage    llmcontract.Usage
}

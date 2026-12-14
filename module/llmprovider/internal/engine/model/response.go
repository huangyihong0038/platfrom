// This file defines the upstream completion response and its choices.

package model

type CompletionResponse struct {
	Model   string             `json:"model"`
	Usage   Usage              `json:"usage"`
	Choices []CompletionChoice `json:"choices"`
}

type CompletionChoice struct {
	Message      Message `json:"message"`
	FinishReason string  `json:"finish_reason"`
}

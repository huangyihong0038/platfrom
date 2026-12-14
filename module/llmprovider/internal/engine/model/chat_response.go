// This file defines the chat result returned by engines, including model metadata.

package model

type ChatResponse struct {
	Content      string
	Model        string
	Provider     string
	Usage        Usage
	FinishReason string
}

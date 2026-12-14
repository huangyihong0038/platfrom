// This file defines public snapshots and projects orchestration results onto the HTTP contract.
package model

import (
	"slices"
	"time"

	discussioncontract "mainplatform/module/discussion/contract"
	documentcontract "mainplatform/module/document/contract"
	runcontract "mainplatform/module/run/contract"
	sessioncontract "mainplatform/module/session/contract"
	taskcontract "mainplatform/module/task/contract"
)

type TaskResponse struct {
	ID          string                               `json:"id"`
	Requirement string                               `json:"requirement"`
	Status      taskcontract.TaskStatus              `json:"status"`
	Questions   []discussioncontract.ClarifyQuestion `json:"questions"`
	Answers     map[string]string                    `json:"answers"`
	Error       string                               `json:"error"`
	CreatedAt   time.Time                            `json:"created_at"`
	UpdatedAt   time.Time                            `json:"updated_at"`
}

func NewTaskResponse(task *taskcontract.Task) TaskResponse {
	response := TaskResponse{
		ID: task.ID, Requirement: task.Requirement, Status: task.Status,
		Questions: task.Questions, Answers: task.Answers, CreatedAt: task.CreatedAt, UpdatedAt: task.UpdatedAt,
	}
	if response.Questions == nil {
		response.Questions = []discussioncontract.ClarifyQuestion{}
	}
	if response.Answers == nil {
		response.Answers = map[string]string{}
	}
	if task.Error != "" {
		response.Error = "task execution failed"
	}
	return response
}

type MessageResponse struct {
	ID        string    `json:"id"`
	RunID     string    `json:"run_id"`
	Phase     string    `json:"phase"`
	Role      string    `json:"role"`
	Agent     string    `json:"agent"`
	Kind      string    `json:"kind"`
	Content   string    `json:"content"`
	Tokens    int       `json:"tokens"`
	CreatedAt time.Time `json:"created_at"`
}

type MessagesResponse struct {
	Messages   []MessageResponse `json:"messages"`
	NextCursor string            `json:"next_cursor"`
}

func NewMessagesResponse(messages []sessioncontract.Message, since string) MessagesResponse {
	response := MessagesResponse{}
	if since != "" {
		if i := slices.IndexFunc(messages, func(message sessioncontract.Message) bool { return message.ID == since }); i >= 0 {
			messages = messages[i+1:]
			response.NextCursor = since
		}
	}
	response.Messages = make([]MessageResponse, 0, len(messages))
	for _, message := range messages {
		response.Messages = append(response.Messages, MessageResponse{
			ID: message.ID, RunID: message.RunID, Phase: message.Phase, Role: message.Role,
			Agent: message.Agent, Kind: message.Kind, Content: message.Content, Tokens: message.Tokens,
			CreatedAt: message.CreatedAt,
		})
		if message.ID != "" {
			response.NextCursor = message.ID
		}
	}
	return response
}

type RunResponse struct {
	ID           string                `json:"id"`
	Phase        runcontract.RunPhase  `json:"phase"`
	Round        int                   `json:"round"`
	Rounds       int                   `json:"rounds"`
	Status       runcontract.RunStatus `json:"status"`
	ErrorCode    string                `json:"error_code"`
	ErrorMessage string                `json:"error_message"`
	StartedAt    time.Time             `json:"started_at"`
	FinishedAt   *time.Time            `json:"finished_at"`
}

type RunsResponse struct {
	Runs []RunResponse `json:"runs"`
}

func NewRunsResponse(runs []runcontract.Run) RunsResponse {
	response := RunsResponse{Runs: make([]RunResponse, 0, len(runs))}
	for _, run := range runs {
		response.Runs = append(response.Runs, RunResponse{
			ID: run.ID, Phase: run.Phase, Round: run.Round, Rounds: run.Rounds, Status: run.Status,
			ErrorCode: run.ErrorCode, ErrorMessage: runErrorMessage(run),
			StartedAt: run.StartedAt, FinishedAt: run.FinishedAt,
		})
	}
	return response
}

func runErrorMessage(run runcontract.Run) string {
	switch run.ErrorCode {
	case runcontract.ErrorCodeContextOverflow:
		return "model context limit exceeded"
	case runcontract.ErrorCodeProviderTimeout:
		return "model request timed out"
	case runcontract.ErrorCodeParseFailed:
		return "model response could not be read"
	case "":
		if run.ErrorMessage == "" {
			return ""
		}
	}
	return "run execution failed"
}

type DocumentResponse struct {
	ID       string                          `json:"id"`
	TaskID   string                          `json:"task_id"`
	Title    string                          `json:"title"`
	Markdown string                          `json:"markdown"`
	Format   string                          `json:"format"`
	Version  int                             `json:"version"`
	Status   documentcontract.DocumentStatus `json:"status"`
}

func NewDocumentResponse(doc *documentcontract.Document) DocumentResponse {
	return DocumentResponse{
		ID: doc.ID, TaskID: doc.TaskID, Title: doc.Title, Markdown: doc.Markdown,
		Format: doc.Format, Version: doc.Version, Status: doc.Status,
	}
}

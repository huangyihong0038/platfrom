// Package contract exposes the task orchestration interfaces, requests, and errors.
package contract

import (
	docgencontract "mainplatform/module/docgen/contract"
	documentcontract "mainplatform/module/document/contract"
	"mainplatform/module/orchestrator/internal/engine/model"
	"mainplatform/module/orchestrator/internal/orchestrator"
)

type (
	Orchestrator         = orchestrator.Orchestrator
	Dependencies         = orchestrator.Dependencies
	DocumentRepository   = documentcontract.Repository
	DocumentGenerator    = orchestrator.DocumentGenerator
	Document             = documentcontract.Document
	DocumentStatus       = documentcontract.DocumentStatus
	CreateTaskRequest    = model.CreateTaskRequest
	SubmitAnswersRequest = model.SubmitAnswersRequest
	GenerateRequest      = docgencontract.Request
)

const (
	DocDraft      = documentcontract.DocDraft
	DocFinal      = documentcontract.DocFinal
	DocSuperseded = documentcontract.DocSuperseded
)

var (
	ErrTaskNotFound     = model.ErrTaskNotFound
	ErrEmptyTaskID      = model.ErrEmptyTaskID
	ErrInvalidState     = model.ErrInvalidState
	ErrEmptyRequirement = model.ErrEmptyRequirement
	ErrDocumentNotFound = model.ErrDocumentNotFound
	ErrInvalidConfig    = model.ErrInvalidConfig
)

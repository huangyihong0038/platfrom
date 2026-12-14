// This file defines the inputs for task creation and clarification.
package model

import (
	discussioncontract "mainplatform/module/discussion/contract"
)

type CreateTaskRequest struct {
	UserID      string
	Requirement string
	Constraints discussioncontract.TechConstraints
	Roles       []discussioncontract.RoleConfig
}

type SubmitAnswersRequest struct {
	TaskID  string
	Answers map[string]string
}

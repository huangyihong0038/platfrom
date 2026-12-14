// This file defines the task and discussion snapshot used for rendering.
package model

import (
	discussioncontract "mainplatform/module/discussion/contract"
	taskcontract "mainplatform/module/task/contract"
)

// Request provides the content and optional template for a rendered document.
type Request struct {
	Task       taskcontract.Task
	Discussion discussioncontract.DiscussResult
	Template   *Template
}

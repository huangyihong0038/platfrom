// Package orchestrator coordinates task transitions, discussion rounds, and document publication.
package orchestrator

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	discussioncontract "mainplatform/module/discussion/contract"
	docgencontract "mainplatform/module/docgen/contract"
	documentcontract "mainplatform/module/document/contract"
	llmcontract "mainplatform/module/llmprovider/contract"
	"mainplatform/module/orchestrator/internal/engine/model"
	runcontract "mainplatform/module/run/contract"
	sessioncontract "mainplatform/module/session/contract"
	taskcontract "mainplatform/module/task/contract"
)

// Orchestrator is the task workflow and query interface used by the application.
type Orchestrator interface {
	CreateTask(ctx context.Context, req model.CreateTaskRequest) (*taskcontract.Task, error)
	SubmitAnswers(ctx context.Context, req model.SubmitAnswersRequest) (*taskcontract.Task, error)
	Advance(ctx context.Context, taskID string) (*taskcontract.Task, error)
	// PrepareAdvance reserves the task and returns its snapshot and a function that must be run once to release it.
	PrepareAdvance(ctx context.Context, taskID string) (*taskcontract.Task, func(context.Context) (*taskcontract.Task, error), error)
	GetTask(ctx context.Context, taskID string) (*taskcontract.Task, error)
	GetMessages(ctx context.Context, taskID string) ([]sessioncontract.Message, error)
	GetDocument(ctx context.Context, taskID string) (*documentcontract.Document, error)
	ListRuns(ctx context.Context, taskID string) ([]runcontract.Run, error)
}

// DocumentGenerator renders the discussion results for a task.
type DocumentGenerator interface {
	Generate(ctx context.Context, req docgencontract.Request) (*documentcontract.Document, error)
}

type Dependencies struct {
	Discussion discussioncontract.Discussion
	Session    sessioncontract.Session
	Tasks      taskcontract.Repository
	Runs       runcontract.Repository
	Documents  documentcontract.Repository
	Generator  DocumentGenerator
}

type Coordinator struct {
	deps   Dependencies
	mu     sync.Mutex
	active map[string]struct{}
}

var _ Orchestrator = (*Coordinator)(nil)

func New(deps Dependencies) (*Coordinator, error) {
	if deps.Discussion == nil || deps.Session == nil || deps.Tasks == nil || deps.Runs == nil ||
		deps.Documents == nil || deps.Generator == nil {
		return nil, model.ErrInvalidConfig
	}
	return &Coordinator{deps: deps, active: make(map[string]struct{})}, nil
}

func (c *Coordinator) CreateTask(ctx context.Context, req model.CreateTaskRequest) (*taskcontract.Task, error) {
	if strings.TrimSpace(req.Requirement) == "" {
		return nil, model.ErrEmptyRequirement
	}
	now := time.Now().UTC()
	task := taskcontract.Task{
		ID: rand.Text(), UserID: req.UserID, Requirement: req.Requirement, Constraints: req.Constraints,
		Roles: slices.Clone(req.Roles), Status: taskcontract.StatusCreated, CreatedAt: now, UpdatedAt: now,
	}
	task.Constraints.Notes = slices.Clone(req.Constraints.Notes)
	release, err := c.beginTask(task.ID)
	if err != nil {
		return nil, err
	}
	defer release()
	if err := c.deps.Tasks.SaveTask(ctx, task); err != nil {
		return nil, fmt.Errorf("create task: %w", err)
	}

	a, err := c.clarify(ctx, &task)
	if err != nil {
    	return &task, err   // 保留 ID 和 failed 状态
	}
	return a, nil
}

func (c *Coordinator) SubmitAnswers(ctx context.Context, req model.SubmitAnswersRequest) (*taskcontract.Task, error) {
	release, err := c.beginTask(req.TaskID)
	if err != nil {
		return nil, err
	}
	defer release()
	task, err := c.GetTask(ctx, req.TaskID)
	if err != nil {
		return nil, err
	}
	if task.Status != taskcontract.StatusClarifying {
		return nil, fmt.Errorf("submit answers in %s: %w", task.Status, model.ErrInvalidState)
	}
	// A persisted clarifying state confirms that the question batch was committed.
	runs, err := c.deps.Runs.ListRuns(ctx, task.ID)
	if err != nil {
		return nil, fmt.Errorf("list clarification runs: %w", err)
	}
	for _, run := range runs {
		if run.Phase == runcontract.PhaseClarify && run.Status == runcontract.RunRunning {
			if err := c.completeRun(ctx, run, discussioncontract.RoundConclusion{}); err != nil {
				return nil, err
			}
		}
	}
	task.Answers = maps.Clone(req.Answers)
	if err := c.transition(ctx, task, taskcontract.StatusClarifyingAnswered); err != nil {
		return nil, err
	}
	if messages := answerMessages(task, nil); len(messages) > 0 {
		if err := c.deps.Session.Save(ctx, task.ID, messages); err != nil {
			return nil, c.fail(ctx, task, nil, fmt.Errorf("save clarification answers: %w", err))
		}
	}
	return task, nil
}

func (c *Coordinator) Advance(ctx context.Context, taskID string) (*taskcontract.Task, error) {
	_, execute, err := c.PrepareAdvance(ctx, taskID)
	if err != nil {
		return nil, err
	}
	return execute(ctx)
}

func (c *Coordinator) PrepareAdvance(ctx context.Context, taskID string) (*taskcontract.Task, func(context.Context) (*taskcontract.Task, error), error) {
	release, err := c.beginTask(taskID)
	if err != nil {
		return nil, nil, err
	}
	task, err := c.GetTask(ctx, taskID)
	if err != nil {
		release()
		return nil, nil, err
	}
	switch task.Status {
	case taskcontract.StatusCreated, taskcontract.StatusClarifyingAnswered, taskcontract.StatusDiscussing, taskcontract.StatusSummarizing:
	default:
		release()
		return nil, nil, fmt.Errorf("advance task in %s: %w", task.Status, model.ErrInvalidState)
	}

	snapshot := *task
	snapshot.Constraints.Notes = slices.Clone(task.Constraints.Notes)
	snapshot.Roles = slices.Clone(task.Roles)
	snapshot.Questions = slices.Clone(task.Questions)
	snapshot.Answers = maps.Clone(task.Answers)
	var started atomic.Bool
	return &snapshot, func(workCtx context.Context) (*taskcontract.Task, error) {
		if !started.CompareAndSwap(false, true) {
			return nil, model.ErrInvalidState
		}
		defer release()
		if err := workCtx.Err(); err != nil {
			return nil, err
		}
		return c.advance(workCtx, task)
	}, nil
}

func (c *Coordinator) advance(ctx context.Context, task *taskcontract.Task) (*taskcontract.Task, error) {
	taskID := task.ID
	var result *discussioncontract.DiscussResult
	var err error
	switch task.Status {
	case taskcontract.StatusCreated:
		if _, err := c.recoverRuns(ctx, taskID, runcontract.PhaseClarify); err != nil {
			return nil, err
		}
		return c.clarify(ctx, task)
	case taskcontract.StatusClarifyingAnswered:
		if err := c.recoverAnswers(ctx, task); err != nil {
			return nil, err
		}
		if err := c.transition(ctx, task, taskcontract.StatusDiscussing); err != nil {
			return nil, err
		}
		fallthrough
	case taskcontract.StatusDiscussing:
		result, err = c.discuss(ctx, task)
		if err != nil {
			return nil, err
		}
		if err := c.transition(ctx, task, taskcontract.StatusSummarizing); err != nil {
			return nil, err
		}
		fallthrough
	case taskcontract.StatusSummarizing:
		if err := c.ensureFinalDocument(ctx, task, result); err != nil {
			return nil, err
		}
		if err := c.transition(ctx, task, taskcontract.StatusDone); err != nil {
			return nil, err
		}
		return task, nil
	default:
		return nil, fmt.Errorf("advance task in %s: %w", task.Status, model.ErrInvalidState)
	}
}

func (c *Coordinator) GetTask(ctx context.Context, taskID string) (*taskcontract.Task, error) {
	if strings.TrimSpace(taskID) == "" {
		return nil, model.ErrEmptyTaskID
	}
	task, found, err := c.deps.Tasks.GetTask(ctx, taskID)
	if err != nil {
		return nil, fmt.Errorf("load task: %w", err)
	}
	if !found {
		return nil, model.ErrTaskNotFound
	}
	return &task, nil
}

func (c *Coordinator) GetMessages(ctx context.Context, taskID string) ([]sessioncontract.Message, error) {
	if _, err := c.GetTask(ctx, taskID); err != nil {
		return nil, err
	}
	return c.deps.Session.Load(ctx, taskID)
}

func (c *Coordinator) GetDocument(ctx context.Context, taskID string) (*documentcontract.Document, error) {
	task, err := c.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if task.Status != taskcontract.StatusDone {
		return nil, fmt.Errorf("get document in %s: %w", task.Status, model.ErrInvalidState)
	}
	doc, found, err := c.deps.Documents.LatestDocument(ctx, taskID)
	if err != nil {
		return nil, fmt.Errorf("load latest document: %w", err)
	}
	if !found {
		return nil, model.ErrDocumentNotFound
	}
	if doc.Status == documentcontract.DocFinal {
		return &doc, nil
	}
	docs, err := c.deps.Documents.ListDocuments(ctx, taskID)
	if err != nil {
		return nil, fmt.Errorf("list documents: %w", err)
	}
	var latest *documentcontract.Document
	for _, candidate := range docs {
		if candidate.Status == documentcontract.DocFinal && (latest == nil || candidate.Version > latest.Version) {
			latest = &candidate
		}
	}
	if latest == nil {
		return nil, model.ErrDocumentNotFound
	}
	return latest, nil
}

func (c *Coordinator) ListRuns(ctx context.Context, taskID string) ([]runcontract.Run, error) {
	if _, err := c.GetTask(ctx, taskID); err != nil {
		return nil, err
	}
	return c.deps.Runs.ListRuns(ctx, taskID)
}

func (c *Coordinator) beginTask(taskID string) (func(), error) {
	if strings.TrimSpace(taskID) == "" {
		return nil, model.ErrEmptyTaskID
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, busy := c.active[taskID]; busy {
		return nil, fmt.Errorf("task %s already has an operation in progress: %w", taskID, model.ErrInvalidState)
	}
	c.active[taskID] = struct{}{}
	return func() {
		c.mu.Lock()
		delete(c.active, taskID)
		c.mu.Unlock()
	}, nil
}

func (c *Coordinator) clarify(ctx context.Context, task *taskcontract.Task) (*taskcontract.Task, error) {
	run, err := c.startRun(ctx, task.ID, runcontract.PhaseClarify, 0)
	if err != nil {
		return nil, c.fail(ctx, task, &run, err)
	}
	result, err := c.deps.Discussion.Clarify(ctx, discussioncontract.ClarifyRequest{
		Requirement: task.Requirement, Constraints: task.Constraints, Roles: task.Roles,
	})
	if err != nil {
		return nil, c.fail(ctx, task, &run, fmt.Errorf("clarify task: %w", err))
	}
	if result == nil {
		return nil, c.fail(ctx, task, &run, errors.New("clarification returned no result"))
	}
	task.Questions = result.Merged
	if task.Questions == nil {
		task.Questions = result.Questions
	}
	messages := make([]sessioncontract.Message, 0, len(task.Questions))
	for i, question := range task.Questions {
		messages = append(messages, runMessage(run, i, string(question.From), "question", question.Text, 0))
	}
	if len(messages) > 0 {
		if err := c.deps.Session.Save(ctx, task.ID, messages); err != nil {
			return nil, c.fail(ctx, task, &run, fmt.Errorf("save clarification questions: %w", err))
		}
	}
	if err := c.transition(ctx, task, taskcontract.StatusClarifying); err != nil {
		return nil, c.fail(ctx, task, &run, err)
	}
	if err := c.completeRun(ctx, run, discussioncontract.RoundConclusion{}); err != nil {
		return nil, c.fail(ctx, task, &run, err)
	}
	return task, nil
}

func (c *Coordinator) recoverAnswers(ctx context.Context, task *taskcontract.Task) error {
	if len(task.Answers) == 0 {
		return nil
	}
	history, err := c.deps.Session.Load(ctx, task.ID)
	if err != nil {
		return fmt.Errorf("load clarification history: %w", err)
	}
	if missing := answerMessages(task, history); len(missing) > 0 {
		if err := c.deps.Session.Save(ctx, task.ID, missing); err != nil {
			return fmt.Errorf("recover clarification answers: %w", err)
		}
	}
	return nil
}

func (c *Coordinator) discuss(ctx context.Context, task *taskcontract.Task) (*discussioncontract.DiscussResult, error) {
	runs, err := c.recoverRuns(ctx, task.ID, runcontract.PhaseDiscuss)
	if err != nil {
		return nil, err
	}
	result := &discussioncontract.DiscussResult{}
	req := discussioncontract.RoundRequest{
		DiscussRequest: discussioncontract.DiscussRequest{
			Requirement: task.Requirement, Constraints: task.Constraints, Answers: task.Answers, Roles: task.Roles,
		},
		Index: 1, PreviousForResultOnly: true,
	}
	completed := make(map[string]int)
	for _, run := range runs {
		if run.Phase != runcontract.PhaseDiscuss || run.Status != runcontract.RunCompleted || run.Round != req.Index {
			continue
		}
		completed[run.ID] = run.Round
		result.Rounds = append(result.Rounds, discussioncontract.Round{Index: run.Round})
		req.Previous = discussioncontract.RoundConclusion{
			Modules: run.Result.Modules, TechChoices: run.Result.TechChoices,
			OpenIssues: run.Result.OpenIssues, Disputes: run.Result.Disputes, Done: run.Rounds == run.Round,
		}
		req.Index++
		if req.Previous.Done {
			break
		}
	}
	if len(completed) > 0 {
		messages, err := c.deps.Session.Load(ctx, task.ID)
		if err != nil {
			return nil, fmt.Errorf("load completed discussion rounds: %w", err)
		}
		for _, message := range messages {
			if round := completed[message.RunID]; round > 0 {
				result.Rounds[round-1].Messages = append(result.Rounds[round-1].Messages, agentMessage(message, round))
			}
		}
	}
	for task.Status == taskcontract.StatusDiscussing && !req.Previous.Done {
		if len(completed) > 0 {
			messages, err := c.deps.Session.TrimByRunIDs(ctx, task.ID, slices.Collect(maps.Keys(completed)), 0)
			if err != nil {
				return nil, fmt.Errorf("load discussion context: %w", err)
			}
			req.History = nil
			for _, message := range messages {
				req.History = append(req.History, agentMessage(message, completed[message.RunID]))
			}
		}
		step, runID, err := c.discussRound(ctx, task, req)
		if err != nil {
			return nil, err
		}
		completed[runID] = req.Index
		result.Rounds = append(result.Rounds, step.Round)
		req.Previous = step.Conclusion
		req.Index++
	}
	if len(result.Rounds) == 0 {
		return nil, errors.New("no completed discussion rounds for document generation")
	}
	result.Modules = req.Previous.Modules
	result.TechChoices = req.Previous.TechChoices
	result.OpenIssues = req.Previous.OpenIssues
	result.RoundsUsed = len(result.Rounds)
	return result, nil
}

func (c *Coordinator) discussRound(ctx context.Context, task *taskcontract.Task, req discussioncontract.RoundRequest) (*discussioncontract.RoundResult, string, error) {
	run, err := c.startRun(ctx, task.ID, runcontract.PhaseDiscuss, req.Index)
	if err != nil {
		return nil, "", c.fail(ctx, task, &run, err)
	}
	step, err := c.deps.Discussion.DiscussRound(ctx, req)
	if err != nil {
		return nil, "", c.fail(ctx, task, &run, fmt.Errorf("discuss round %d: %w", req.Index, err))
	}
	if step == nil {
		return nil, "", c.fail(ctx, task, &run, fmt.Errorf("discussion round %d returned no result", req.Index))
	}
	step.Round.Index = req.Index
	messages := make([]sessioncontract.Message, 0, len(step.Round.Messages))
	for i, message := range step.Round.Messages {
		messages = append(messages, runMessage(run, i, string(message.Role), message.Kind, message.Content, message.Tokens))
	}
	if len(messages) > 0 {
		if err := c.deps.Session.Save(ctx, task.ID, messages); err != nil {
			return nil, "", c.fail(ctx, task, &run, fmt.Errorf("save discussion messages for round %d: %w", req.Index, err))
		}
	}
	if err := c.completeRun(ctx, run, step.Conclusion); err != nil {
		// The write may have committed. Advance will resume from the stored run status.
		return nil, "", err
	}
	return step, run.ID, nil
}

func (c *Coordinator) ensureFinalDocument(ctx context.Context, task *taskcontract.Task, result *discussioncontract.DiscussResult) error {
	doc, found, err := c.deps.Documents.LatestDocument(ctx, task.ID)
	if err != nil {
		return fmt.Errorf("load document for publication: %w", err)
	}
	if found && doc.Status == documentcontract.DocFinal {
		// Publication survived the interruption. Only the task's done transition remains.
		return nil
	}
	if !found || doc.Status == documentcontract.DocSuperseded {
		if result == nil {
			result, err = c.discuss(ctx, task)
			if err != nil {
				return err
			}
		}
		generated, err := c.deps.Generator.Generate(ctx, docgencontract.Request{Task: *task, Discussion: *result})
		if err != nil {
			return c.fail(ctx, task, nil, fmt.Errorf("generate document: %w", err))
		}
		if generated == nil {
			return c.fail(ctx, task, nil, errors.New("document generation returned no result"))
		}
		now := time.Now().UTC()
		id := generated.ID
		if id == "" || id == doc.ID {
			id = rand.Text()
		}
		doc = documentcontract.Document{
			ID: id, TaskID: task.ID, Title: generated.Title, Markdown: generated.Markdown,
			Format: documentcontract.FormatMarkdown, Version: doc.Version + 1,
			Status: documentcontract.DocDraft, CreatedAt: now, UpdatedAt: now,
		}
		if err := c.deps.Documents.SaveDocument(ctx, doc); err != nil {
			return fmt.Errorf("save document draft: %w", err)
		}
	}
	if err := doc.Publish(); err != nil {
		return fmt.Errorf("publish document: %w: %w", model.ErrInvalidState, err)
	}
	// The repository supersedes the previous final and commits the new one together.
	if err := c.deps.Documents.SaveDocument(ctx, doc); err != nil {
		return fmt.Errorf("publish final document: %w", err)
	}
	return nil
}

func (c *Coordinator) recoverRuns(ctx context.Context, taskID string, phase runcontract.RunPhase) ([]runcontract.Run, error) {
	runs, err := c.deps.Runs.ListRuns(ctx, taskID)
	if err != nil {
		return nil, fmt.Errorf("load execution records: %w", err)
	}
	for i := range runs {
		run := &runs[i]
		if run.Phase == phase && run.Status == runcontract.RunRunning {
			if err := run.Transit(runcontract.RunInterrupted); err != nil {
				return nil, err
			}
			if err := c.deps.Runs.SaveRun(ctx, *run); err != nil {
				return nil, fmt.Errorf("mark run %s interrupted: %w", run.ID, err)
			}
		}
	}
	return runs, nil
}

func (c *Coordinator) startRun(ctx context.Context, taskID string, phase runcontract.RunPhase, round int) (runcontract.Run, error) {
	run := runcontract.Run{ID: rand.Text(), TaskID: taskID, Phase: phase, Round: round, Status: runcontract.RunQueued}
	if err := run.Transit(runcontract.RunRunning); err != nil {
		return run, err
	}
	if err := c.deps.Runs.SaveRun(ctx, run); err != nil {
		return run, fmt.Errorf("start %s run for round %d: %w", phase, round, err)
	}
	return run, nil
}

func (c *Coordinator) completeRun(ctx context.Context, run runcontract.Run, conclusion discussioncontract.RoundConclusion) error {
	run.Complete(conclusion)
	if conclusion.Done {
		// The terminal round records the phase's total round count for recovery.
		run.Rounds = run.Round
	}
	if err := c.deps.Runs.SaveRun(ctx, run); err != nil {
		return fmt.Errorf("complete %s run for round %d: %w", run.Phase, run.Round, err)
	}
	return nil
}

func (c *Coordinator) transition(ctx context.Context, task *taskcontract.Task, next taskcontract.TaskStatus) error {
	snapshot := *task
	if err := snapshot.Transit(next); err != nil {
		return fmt.Errorf("transition task from %s to %s: %w", task.Status, next, errors.Join(model.ErrInvalidState, err))
	}
	if err := c.deps.Tasks.SaveTask(ctx, snapshot); err != nil {
		return fmt.Errorf("save task in %s: %w", next, err)
	}
	*task = snapshot
	return nil
}

func (c *Coordinator) fail(ctx context.Context, task *taskcontract.Task, run *runcontract.Run, cause error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if run != nil {
		run.Fail(errorCode(cause), cause.Error())
		if err := c.deps.Runs.SaveRun(ctx, *run); err != nil {
			cause = errors.Join(cause, fmt.Errorf("save failed run: %w", err))
		}
	}
	task.Error = cause.Error()
	if err := c.transition(ctx, task, taskcontract.StatusFailed); err != nil {
		cause = errors.Join(cause, err)
	}
	return cause
}

func errorCode(err error) string {
	var timeout interface{ Timeout() bool }
	switch {
	case errors.Is(err, llmcontract.ErrContextOverflow):
		return runcontract.ErrorCodeContextOverflow
	case errors.Is(err, discussioncontract.ErrParseFailed):
		return runcontract.ErrorCodeParseFailed
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &timeout) && timeout.Timeout():
		return runcontract.ErrorCodeProviderTimeout
	default:
		return "execution_failed"
	}
}

func answerMessages(task *taskcontract.Task, existing []sessioncontract.Message) []sessioncontract.Message {
	seen := make(map[string]struct{}, len(existing))
	for _, message := range existing {
		seen[message.ID] = struct{}{}
	}
	messages := make([]sessioncontract.Message, 0, len(task.Answers))
	for _, question := range slices.Sorted(maps.Keys(task.Answers)) {
		id := fmt.Sprintf("answer:%x", sha256.Sum256([]byte(question)))
		if _, found := seen[id]; !found {
			messages = append(messages, sessioncontract.Message{
				ID: id, SessionID: task.ID, Phase: string(runcontract.PhaseClarify),
				Role: "user", Kind: "answer", Content: task.Answers[question], CreatedAt: task.UpdatedAt,
			})
		}
	}
	return messages
}

func runMessage(run runcontract.Run, index int, agent, kind, content string, tokens int) sessioncontract.Message {
	return sessioncontract.Message{
		ID: fmt.Sprintf("%s:%d", run.ID, index), SessionID: run.TaskID, RunID: run.ID,
		Phase: string(run.Phase), Role: "assistant", Agent: agent, Kind: kind,
		Content: content, Tokens: tokens, CreatedAt: time.Now().UTC(),
	}
}

func agentMessage(message sessioncontract.Message, round int) discussioncontract.AgentMessage {
	return discussioncontract.AgentMessage{
		Role: llmcontract.AgentRole(message.Agent), Round: round,
		Kind: message.Kind, Content: message.Content, Tokens: message.Tokens,
	}
}

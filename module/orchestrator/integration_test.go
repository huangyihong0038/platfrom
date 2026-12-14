// This file exercises orchestration through public contracts and in-memory repositories.
package orchestrator_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"mainplatform/module/discussion"
	discussioncontract "mainplatform/module/discussion/contract"
	"mainplatform/module/docgen"
	docgencontract "mainplatform/module/docgen/contract"
	"mainplatform/module/document"
	documentcontract "mainplatform/module/document/contract"
	llmcontract "mainplatform/module/llmprovider/contract"
	"mainplatform/module/orchestrator"
	"mainplatform/module/orchestrator/contract"
	"mainplatform/module/run"
	runcontract "mainplatform/module/run/contract"
	"mainplatform/module/session"
	sessioncontract "mainplatform/module/session/contract"
	"mainplatform/module/storage"
	"mainplatform/module/task"
	taskcontract "mainplatform/module/task/contract"
)

func TestTaskWorkflow(t *testing.T) {
	ctx := context.Background()
	deps := newDependencies(t)
	docs := deps.Documents.(*documentStore)
	var coordinator contract.Orchestrator
	deps.Discussion = scenario{
		clarify: func(_ context.Context, req discussioncontract.ClarifyRequest) (*discussioncontract.ClarifyResult, error) {
			if req.Requirement != "任务平台" || req.Constraints.Database != "MySQL" || len(req.Roles) != 1 {
				t.Fatalf("unexpected clarification request: %+v", req)
			}
			return &discussioncontract.ClarifyResult{Merged: []discussioncontract.ClarifyQuestion{
				{From: llmcontract.RoleAnalyst, Category: "user", Text: "谁在使用？"},
			}}, nil
		},
		round: func(_ context.Context, req discussioncontract.RoundRequest) (*discussioncontract.RoundResult, error) {
			if req.Answers["谁在使用？"] != "运营团队" {
				t.Fatalf("missing task answers: %+v", req)
			}
			if req.Index == 2 && (len(req.History) != 1 || req.History[0].Content != "第一轮意见" ||
				len(req.Previous.Modules) != 1 || !req.PreviousForResultOnly) {
				t.Fatalf("unexpected context in round 2: %+v", req)
			}
			content := "第一轮意见"
			if req.Index == 2 {
				content = "第二轮意见"
			}
			return &discussioncontract.RoundResult{
				Round: discussioncontract.Round{Messages: []discussioncontract.AgentMessage{
					{Role: llmcontract.RoleArchitect, Kind: "opinion", Content: content, Tokens: 5},
				}},
				Conclusion: discussioncontract.RoundConclusion{
					Done: req.Index == 2, Modules: []discussioncontract.ModuleSpec{{Name: "会话"}},
				},
			}, nil
		},
	}
	renderer := docgen.New(docgencontract.Config{})
	deps.Generator = generatorFunc(func(ctx context.Context, req contract.GenerateRequest) (*contract.Document, error) {
		state, err := coordinator.GetTask(ctx, req.Task.ID)
		if err != nil || state.Status != taskcontract.StatusSummarizing || req.Discussion.RoundsUsed != 2 {
			t.Fatalf("unexpected generator input: %+v, task: %+v, error: %v", req, state, err)
		}
		if _, err := coordinator.Advance(ctx, req.Task.ID); !errors.Is(err, contract.ErrInvalidState) {
			t.Fatalf("a second advancement started during generation: %v", err)
		}
		return renderer.Generate(ctx, req)
	})
	coordinator = newCoordinator(t, deps)
	if _, err := coordinator.CreateTask(ctx, contract.CreateTaskRequest{Requirement: "\n "}); !errors.Is(err, contract.ErrEmptyRequirement) {
		t.Fatalf("blank requirement: %v", err)
	}
	if _, err := coordinator.Advance(ctx, "unknown"); !errors.Is(err, contract.ErrTaskNotFound) {
		t.Fatalf("missing task: %v", err)
	}
	created, err := coordinator.CreateTask(ctx, contract.CreateTaskRequest{
		Requirement: "任务平台", Constraints: discussioncontract.TechConstraints{Database: "MySQL"},
		Roles: []discussioncontract.RoleConfig{{Role: llmcontract.RoleAnalyst}},
	})
	if err != nil || created.Status != taskcontract.StatusClarifying || len(created.Questions) != 1 {
		t.Fatalf("create: %+v, %v", created, err)
	}
	if _, err := coordinator.GetDocument(ctx, created.ID); !errors.Is(err, contract.ErrInvalidState) {
		t.Fatalf("early document: %v", err)
	}
	answered, err := coordinator.SubmitAnswers(ctx, contract.SubmitAnswersRequest{
		TaskID: created.ID, Answers: map[string]string{"谁在使用？": "运营团队"},
	})
	if err != nil || answered.Status != taskcontract.StatusClarifyingAnswered {
		t.Fatalf("submit: %+v, %v", answered, err)
	}
	finished, err := coordinator.Advance(ctx, created.ID)
	if err != nil || finished.Status != taskcontract.StatusDone {
		t.Fatalf("advance: %+v, %v", finished, err)
	}
	doc, err := coordinator.GetDocument(ctx, created.ID)
	if err != nil || doc.Title != "产品设计文档" || !strings.Contains(doc.Markdown, "| 谁在使用？ | 运营团队 |") ||
		!strings.Contains(doc.Markdown, "| 会话 |") || doc.TaskID != created.ID || doc.Version != 1 ||
		doc.Format != documentcontract.FormatMarkdown || doc.Status != contract.DocFinal ||
		len(docs.writes) != 2 || docs.writes[0].Status != contract.DocDraft || docs.writes[0].ID != doc.ID {
		t.Fatalf("document: %+v, writes: %+v, error: %v", doc, docs.writes, err)
	}
	runs, err := coordinator.ListRuns(ctx, created.ID)
	if err != nil || len(runs) != 3 || runs[0].Phase != runcontract.PhaseClarify || runs[0].Status != runcontract.RunCompleted ||
		runs[1].Round != 1 || runs[1].Status != runcontract.RunCompleted || runs[2].Round != 2 ||
		runs[2].Rounds != 2 || runs[2].Status != runcontract.RunCompleted || len(runs[2].Result.Modules) != 1 {
		t.Fatalf("runs: %+v, %v", runs, err)
	}
	messages, err := coordinator.GetMessages(ctx, created.ID)
	if err != nil || len(messages) != 4 || messages[0].RunID != runs[0].ID || messages[0].Content != "谁在使用？" ||
		messages[1].Role != "user" || messages[1].Content != "运营团队" || messages[2].RunID != runs[1].ID ||
		messages[3].RunID != runs[2].ID || messages[3].Tokens != 5 {
		t.Fatalf("messages: %+v, %v", messages, err)
	}
}

func TestDiscussionFailureRecordsRoundAndTask(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	deps := newDependencies(t)
	deps.Discussion = scenario{round: func(_ context.Context, req discussioncontract.RoundRequest) (*discussioncontract.RoundResult, error) {
		if req.Index == 1 {
			return &discussioncontract.RoundResult{}, nil
		}
		cancel()
		return nil, llmcontract.ErrContextOverflow
	}}
	if err := deps.Tasks.SaveTask(ctx, taskcontract.Task{ID: "failed", Status: taskcontract.StatusClarifyingAnswered}); err != nil {
		t.Fatal(err)
	}
	coordinator := newCoordinator(t, deps)
	if _, err := coordinator.Advance(ctx, "failed"); !errors.Is(err, llmcontract.ErrContextOverflow) {
		t.Fatalf("advance error: %v", err)
	}
	failed, err := coordinator.GetTask(context.Background(), "failed")
	if err != nil || failed.Status != taskcontract.StatusFailed || !strings.Contains(failed.Error, "round 2") {
		t.Fatalf("failed task: %+v, %v", failed, err)
	}
	runs, err := coordinator.ListRuns(context.Background(), "failed")
	if err != nil || len(runs) != 2 || runs[0].Status != runcontract.RunCompleted || runs[1].Status != runcontract.RunFailed ||
		runs[1].Round != 2 || runs[1].ErrorCode != runcontract.ErrorCodeContextOverflow || runs[1].FinishedAt == nil {
		t.Fatalf("failed runs: %+v, %v", runs, err)
	}
	if _, err := coordinator.Advance(context.Background(), "failed"); !errors.Is(err, contract.ErrInvalidState) {
		t.Fatalf("failed task advancement: %v", err)
	}
}

func TestAdvanceRecoversDiscussionAndPublication(t *testing.T) {
	ctx := context.Background()
	deps := newDependencies(t)
	docs := deps.Documents.(*documentStore)
	writeFailure := errors.New("publication interrupted")
	docs.failFinal = writeFailure
	chatCalls := 0
	deps.Discussion = newDiscussion(t, chatFunc(func(_ context.Context, req llmcontract.ChatRequest) (*llmcontract.ChatResponse, error) {
		chatCalls++
		prompt := req.Messages[0].Content
		if !strings.Contains(prompt, "committed message") || strings.Contains(prompt, "unfinished message") || strings.Contains(prompt, "stored conclusion") {
			t.Fatalf("unexpected recovered prompt: %s", prompt)
		}
		if req.Role == llmcontract.RoleController {
			return &llmcontract.ChatResponse{Content: `{"summary":"done","disputes":[]}`}, nil
		}
		return &llmcontract.ChatResponse{Content: "new message"}, nil
	}))
	generated := 0
	deps.Generator = generatorFunc(func(_ context.Context, req contract.GenerateRequest) (*contract.Document, error) {
		generated++
		if req.Discussion.RoundsUsed != 2 || len(req.Discussion.Rounds[0].Messages) != 1 ||
			req.Discussion.Rounds[0].Messages[0].Content != "committed message" ||
			len(req.Discussion.Modules) != 1 || req.Discussion.Modules[0].Name != "stored conclusion" {
			t.Fatalf("unexpected recovered discussion: %+v", req.Discussion)
		}
		return &contract.Document{Markdown: "# Recovered"}, nil
	})
	const taskID = "resume"
	if err := deps.Tasks.SaveTask(ctx, taskcontract.Task{ID: taskID, Status: taskcontract.StatusDiscussing}); err != nil {
		t.Fatal(err)
	}
	for _, run := range []runcontract.Run{
		{ID: "completed", TaskID: taskID, Phase: runcontract.PhaseDiscuss, Round: 1, Status: runcontract.RunCompleted,
			Result: runcontract.RunResult{Modules: []discussioncontract.ModuleSpec{{Name: "stored conclusion"}}}},
		{ID: "interrupted", TaskID: taskID, Phase: runcontract.PhaseDiscuss, Round: 2, Status: runcontract.RunRunning},
	} {
		if err := deps.Runs.SaveRun(ctx, run); err != nil {
			t.Fatal(err)
		}
	}
	if err := deps.Session.Save(ctx, taskID, []sessioncontract.Message{
		{RunID: "completed", Role: "assistant", Agent: "analyst", Content: "committed message"},
		{RunID: "interrupted", Role: "assistant", Agent: "analyst", Content: "unfinished message", Tokens: sessioncontract.DefaultBudget},
	}); err != nil {
		t.Fatal(err)
	}
	coordinator := newCoordinator(t, deps)
	if _, err := coordinator.Advance(ctx, taskID); !errors.Is(err, writeFailure) {
		t.Fatalf("publication error: %v", err)
	}
	interrupted, found, err := deps.Runs.GetRun(ctx, "interrupted")
	if err != nil || !found || interrupted.Status != runcontract.RunInterrupted || interrupted.FinishedAt == nil {
		t.Fatalf("interrupted run: %+v, found: %t, error: %v", interrupted, found, err)
	}
	docs.failFinal = nil
	finished, err := newCoordinator(t, deps).Advance(ctx, taskID)
	if err != nil || finished.Status != taskcontract.StatusDone || chatCalls != 4 || generated != 1 ||
		len(docs.writes) != 2 || docs.writes[0].ID != docs.writes[1].ID {
		t.Fatalf("resume: %+v, error: %v, chat calls: %d, renders: %d, writes: %+v", finished, err, chatCalls, generated, docs.writes)
	}
}

func TestAdvanceAfterDiscussionCompletionWriteError(t *testing.T) {
	for _, tc := range []struct {
		name       string
		committed  bool
		wantStatus runcontract.RunStatus
		wantCalls  int
	}{
		{"write failed", false, runcontract.RunInterrupted, 2},
		{"acknowledgement lost", true, runcontract.RunCompleted, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			deps := newDependencies(t)
			writeErr := errors.New("discussion completion write error")
			repo := &completionWriteFault{Repository: deps.Runs, committed: tc.committed, err: writeErr}
			deps.Runs = repo
			calls := 0
			deps.Discussion = scenario{round: func(_ context.Context, req discussioncontract.RoundRequest) (*discussioncontract.RoundResult, error) {
				calls++
				if req.Index != 1 || len(req.History) != 0 {
					t.Fatalf("unexpected round after recovery: %+v", req)
				}
				return &discussioncontract.RoundResult{
					Round:      discussioncontract.Round{Messages: []discussioncontract.AgentMessage{{Content: "first round"}}},
					Conclusion: discussioncontract.RoundConclusion{Done: true},
				}, nil
			}}
			deps.Generator = generatorFunc(func(context.Context, contract.GenerateRequest) (*contract.Document, error) {
				return &contract.Document{Markdown: "# Done"}, nil
			})
			const taskID = "recover-completion"
			if err := deps.Tasks.SaveTask(ctx, taskcontract.Task{ID: taskID, Status: taskcontract.StatusDiscussing}); err != nil {
				t.Fatal(err)
			}
			coordinator := newCoordinator(t, deps)
			if _, err := coordinator.Advance(ctx, taskID); !errors.Is(err, writeErr) {
				t.Fatalf("completion write error: %v", err)
			}
			pending, err := coordinator.GetTask(ctx, taskID)
			if err != nil || pending.Status != taskcontract.StatusDiscussing {
				t.Fatalf("task after completion write error: %+v, %v", pending, err)
			}
			messages, err := coordinator.GetMessages(ctx, taskID)
			if err != nil || len(messages) != 1 {
				t.Fatalf("messages saved before completion: %+v, %v", messages, err)
			}
			finished, err := newCoordinator(t, deps).Advance(ctx, taskID)
			if err != nil || finished.Status != taskcontract.StatusDone || calls != tc.wantCalls {
				t.Fatalf("recovered task: %+v, calls: %d, error: %v", finished, calls, err)
			}
			original, found, err := repo.GetRun(ctx, messages[0].RunID)
			if err != nil || !found || original.Status != tc.wantStatus {
				t.Fatalf("original run: %+v, found: %t, error: %v", original, found, err)
			}
		})
	}
}

// completionWriteFault injects one error before or after the completion write commits.
type completionWriteFault struct {
	runcontract.Repository
	committed bool
	err       error
}

func (r *completionWriteFault) SaveRun(ctx context.Context, run runcontract.Run) error {
	if r.err == nil || run.Status != runcontract.RunCompleted {
		return r.Repository.SaveRun(ctx, run)
	}
	err := r.err
	r.err = nil
	if r.committed {
		if saveErr := r.Repository.SaveRun(ctx, run); saveErr != nil {
			return saveErr
		}
	}
	return err
}

func TestAdvancePublishesAfterRecoveringTheFinalRound(t *testing.T) {
	ctx := context.Background()
	deps := newDependencies(t)
	deps.Discussion = scenario{round: func(context.Context, discussioncontract.RoundRequest) (*discussioncontract.RoundResult, error) {
		t.Fatal("the completed final round was replayed")
		return nil, nil
	}}
	deps.Generator = generatorFunc(func(_ context.Context, req contract.GenerateRequest) (*contract.Document, error) {
		if req.Discussion.RoundsUsed != 1 || len(req.Discussion.OpenIssues) != 1 {
			t.Fatalf("missing final round result: %+v", req.Discussion)
		}
		return &contract.Document{Markdown: "# Final"}, nil
	})
	const taskID = "converged"
	if err := deps.Tasks.SaveTask(ctx, taskcontract.Task{ID: taskID, Status: taskcontract.StatusDiscussing}); err != nil {
		t.Fatal(err)
	}
	if err := deps.Runs.SaveRun(ctx, runcontract.Run{
		ID: "last-round", TaskID: taskID, Phase: runcontract.PhaseDiscuss, Round: 1, Rounds: 1, Status: runcontract.RunCompleted,
		Result: runcontract.RunResult{OpenIssues: []discussioncontract.OpenIssue{{Topic: "deferred requirement"}}},
	}); err != nil {
		t.Fatal(err)
	}
	finished, err := newCoordinator(t, deps).Advance(ctx, taskID)
	if err != nil || finished.Status != taskcontract.StatusDone {
		t.Fatalf("publish after completed discussion: %+v, %v", finished, err)
	}
}

func TestAdvanceRepairsTaskAfterFinalDocumentWasSaved(t *testing.T) {
	ctx := t.Context()
	const taskID = "published-before-done"
	deps := newDependencies(t)
	deps.Discussion = scenario{round: func(context.Context, discussioncontract.RoundRequest) (*discussioncontract.RoundResult, error) {
		t.Fatal("summarizing task replayed a discussion round")
		return nil, nil
	}}
	renders := 0
	deps.Generator = generatorFunc(func(_ context.Context, req contract.GenerateRequest) (*contract.Document, error) {
		renders++
		if req.Discussion.RoundsUsed != 1 || len(req.Discussion.Modules) != 1 || req.Discussion.Modules[0].Name != "session" {
			t.Fatalf("missing saved discussion result: %+v", req.Discussion)
		}
		return &contract.Document{Title: "Session", Markdown: "# Session"}, nil
	})
	if err := deps.Tasks.SaveTask(ctx, taskcontract.Task{ID: taskID, Status: taskcontract.StatusSummarizing}); err != nil {
		t.Fatal(err)
	}
	if err := deps.Runs.SaveRun(ctx, runcontract.Run{
		ID: "final-round", TaskID: taskID, Phase: runcontract.PhaseDiscuss, Round: 1, Rounds: 1,
		Status: runcontract.RunCompleted, Result: runcontract.RunResult{Modules: []discussioncontract.ModuleSpec{{Name: "session"}}},
	}); err != nil {
		t.Fatal(err)
	}
	docs := deps.Documents.(*documentStore)
	if err := docs.SaveDocument(ctx, documentcontract.Document{
		ID: "previous", TaskID: taskID, Version: 1, Status: documentcontract.DocSuperseded,
	}); err != nil {
		t.Fatal(err)
	}
	writeErr := errors.New("done write interrupted")
	tasks := deps.Tasks
	deps.Tasks = doneWriteFault{Repository: tasks, err: writeErr}
	coordinator := newCoordinator(t, deps)
	if _, err := coordinator.Advance(ctx, taskID); !errors.Is(err, writeErr) {
		t.Fatalf("expected done write error, got %v", err)
	}
	pending, err := coordinator.GetTask(ctx, taskID)
	if err != nil || pending.Status != taskcontract.StatusSummarizing {
		t.Fatalf("task after failed done write: %+v, %v", pending, err)
	}
	published, found, err := docs.LatestDocument(ctx, taskID)
	if err != nil || !found || published.Status != contract.DocFinal || published.Version != 2 ||
		published.Markdown != "# Session" {
		t.Fatalf("document after failed done write: %+v, found: %t, error: %v", published, found, err)
	}

	deps.Tasks = tasks
	restarted := newCoordinator(t, deps)
	finished, err := restarted.Advance(ctx, taskID)
	if err != nil || finished.Status != taskcontract.StatusDone {
		t.Fatalf("task after recovery: %+v, %v", finished, err)
	}
	doc, err := restarted.GetDocument(ctx, taskID)
	if err != nil || *doc != published || renders != 1 || len(docs.writes) != 3 {
		t.Fatalf("recovered document: %+v, renders: %d, writes: %d, error: %v", doc, renders, len(docs.writes), err)
	}
}

func TestAdvanceReplacesPreviousFinalWithSavedDraft(t *testing.T) {
	ctx := t.Context()
	const taskID = "replace-final"
	deps := newDependencies(t)
	deps.Discussion = scenario{}
	docs := deps.Documents.(*documentStore)
	if err := deps.Tasks.SaveTask(ctx, taskcontract.Task{ID: taskID, Status: taskcontract.StatusDone}); err != nil {
		t.Fatal(err)
	}
	first := documentcontract.Document{
		ID: "first", TaskID: taskID, Markdown: "# 初版", Version: 1, Status: documentcontract.DocFinal,
	}
	draft := documentcontract.Document{
		ID: "second", TaskID: taskID, Markdown: "# 新版", Version: 2, Status: documentcontract.DocDraft,
	}
	for _, doc := range []documentcontract.Document{first, draft} {
		if err := docs.SaveDocument(ctx, doc); err != nil {
			t.Fatal(err)
		}
	}
	coordinator := newCoordinator(t, deps)
	if doc, err := coordinator.GetDocument(ctx, taskID); err != nil || doc.ID != first.ID {
		t.Fatalf("latest final while a newer draft exists: %+v, %v", doc, err)
	}

	if err := deps.Tasks.SaveTask(ctx, taskcontract.Task{ID: taskID, Status: taskcontract.StatusSummarizing}); err != nil {
		t.Fatal(err)
	}
	writeErr := errors.New("publication interrupted")
	docs.failFinal = writeErr
	if _, err := coordinator.Advance(ctx, taskID); !errors.Is(err, writeErr) {
		t.Fatalf("publish: %v", err)
	}
	history, err := docs.ListDocuments(ctx, taskID)
	if err != nil || len(history) != 2 || history[0].Status != documentcontract.DocFinal ||
		history[1].Status != documentcontract.DocDraft {
		t.Fatalf("versions after failed publication: %+v, %v", history, err)
	}
	docs.failFinal = nil
	restarted := newCoordinator(t, deps)
	task, err := restarted.Advance(ctx, taskID)
	if err != nil || task.Status != taskcontract.StatusDone {
		t.Fatalf("advance after restart: %+v, %v", task, err)
	}
	doc, err := restarted.GetDocument(ctx, taskID)
	if err != nil || doc.ID != draft.ID || doc.Markdown != draft.Markdown {
		t.Fatalf("published draft: %+v, %v", doc, err)
	}
	history, err = docs.ListDocuments(ctx, taskID)
	if err != nil || len(history) != 2 || history[0].Status != documentcontract.DocSuperseded ||
		history[1].Status != documentcontract.DocFinal {
		t.Fatalf("published versions: %+v, %v", history, err)
	}
}

type doneWriteFault struct {
	taskcontract.Repository
	err error
}

func (r doneWriteFault) SaveTask(ctx context.Context, task taskcontract.Task) error {
	if task.Status == taskcontract.StatusDone {
		return r.err
	}
	return r.Repository.SaveTask(ctx, task)
}

func newDependencies(t *testing.T) contract.Dependencies {
	t.Helper()
	history, err := session.New(storage.NewMemory().Messages, sessioncontract.Config{})
	if err != nil {
		t.Fatal(err)
	}
	return contract.Dependencies{
		Session: history, Tasks: task.NewMemory(), Runs: run.NewMemory(),
		Documents: &documentStore{Repository: document.NewMemory()},
		Generator: generatorFunc(func(context.Context, contract.GenerateRequest) (*contract.Document, error) {
			t.Fatal("unexpected document generation")
			return nil, nil
		}),
	}
}

func newCoordinator(t *testing.T, deps contract.Dependencies) contract.Orchestrator {
	t.Helper()
	coordinator, err := orchestrator.New(deps)
	if err != nil {
		t.Fatal(err)
	}
	return coordinator
}

type scenario struct {
	clarify func(context.Context, discussioncontract.ClarifyRequest) (*discussioncontract.ClarifyResult, error)
	round   func(context.Context, discussioncontract.RoundRequest) (*discussioncontract.RoundResult, error)
}

func (s scenario) Clarify(ctx context.Context, req discussioncontract.ClarifyRequest) (*discussioncontract.ClarifyResult, error) {
	return s.clarify(ctx, req)
}

func (s scenario) Discuss(context.Context, discussioncontract.DiscussRequest) (*discussioncontract.DiscussResult, error) {
	return nil, errors.New("the coordinator must persist each discussion round")
}

func (s scenario) DiscussRound(ctx context.Context, req discussioncontract.RoundRequest) (*discussioncontract.RoundResult, error) {
	return s.round(ctx, req)
}

type documentStore struct {
	documentcontract.Repository
	writes    []contract.Document
	failFinal error
}

func (s *documentStore) SaveDocument(ctx context.Context, doc contract.Document) error {
	if doc.Status == contract.DocFinal && s.failFinal != nil {
		return s.failFinal
	}
	if err := s.Repository.SaveDocument(ctx, doc); err != nil {
		return err
	}
	s.writes = append(s.writes, doc)
	return nil
}

type generatorFunc func(context.Context, contract.GenerateRequest) (*contract.Document, error)

func (f generatorFunc) Generate(ctx context.Context, req contract.GenerateRequest) (*contract.Document, error) {
	return f(ctx, req)
}

type chatFunc func(context.Context, llmcontract.ChatRequest) (*llmcontract.ChatResponse, error)

func (f chatFunc) Chat(ctx context.Context, req llmcontract.ChatRequest) (*llmcontract.ChatResponse, error) {
	return f(ctx, req)
}

func newDiscussion(t *testing.T, chat discussioncontract.ChatEngine) discussioncontract.Discussion {
	t.Helper()
	discussion, err := discussion.New(chat, discussioncontract.Config{
		Roles: []discussioncontract.RoleConfig{{Role: llmcontract.RoleAnalyst}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return discussion
}

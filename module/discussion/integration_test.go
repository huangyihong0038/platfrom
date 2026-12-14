// This file verifies discussion phases through the public API and a scripted chat engine.

package discussion_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mainplatform/module/discussion"
	"mainplatform/module/discussion/contract"
	llmcontract "mainplatform/module/llmprovider/contract"
)

type chatFunc func(context.Context, llmcontract.ChatRequest) (*llmcontract.ChatResponse, error)

func (f chatFunc) Chat(ctx context.Context, req llmcontract.ChatRequest) (*llmcontract.ChatResponse, error) {
	return f(ctx, req)
}

func TestClarifyParallelAndOrdered(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var started atomic.Int32
	var finished atomic.Int32
	allStarted := make(chan struct{})
	engine := chatFunc(func(ctx context.Context, req llmcontract.ChatRequest) (*llmcontract.ChatResponse, error) {
		if req.Role == llmcontract.RoleController {
			if finished.Load() != 2 || !strings.Contains(req.Messages[0].Content, "目标用户") {
				t.Error("the controller must receive the completed question lists")
			}
			return reply(`{"questions":[{"category":"tech","text":"数据库是什么"},{"from":"analyst","category":"user","text":"目标用户是谁"},{"category":"user","text":"目标用户是谁"}]}`), nil
		}
		if started.Add(1) == 2 {
			close(allStarted)
		}
		select {
		case <-allStarted:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		finished.Add(1)
		if req.Role == llmcontract.RoleAnalyst {
			return reply(`[{"category":"user","text":"目标用户是谁"}]`), nil
		}
		return reply(`{"questions":[{"category":"tech","text":"数据库是什么"}]}`), nil
	})
	orchestrator := newDiscussion(t, engine, contract.Config{
		Roles: []contract.RoleConfig{{Role: llmcontract.RoleAnalyst}, {Role: llmcontract.RoleArchitect}},
	})
	result, err := orchestrator.Clarify(ctx, contract.ClarifyRequest{Requirement: "做一个管理系统"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Questions) != 2 || result.Questions[0].From != llmcontract.RoleAnalyst ||
		len(result.Merged) != 2 || result.Merged[0].Category != "user" || result.Usage.TotalTokens != 9 {
		t.Fatalf("unexpected clarification result: %+v", result)
	}
}

func TestDiscussConvergesOnVerdict(t *testing.T) {
	var calls []llmcontract.AgentRole
	engine := chatFunc(func(_ context.Context, req llmcontract.ChatRequest) (*llmcontract.ChatResponse, error) {
		calls = append(calls, req.Role)
		switch len(calls) {
		case 1:
			return reply("分析师意见"), nil
		case 2:
			if !strings.Contains(req.Messages[0].Content, "分析师意见") {
				t.Error("the next role must receive earlier turns")
			}
		case 4:
			return reply(`{"summary":"仍有选型争议","disputes":[{"topic":"数据库","positions":["PostgreSQL","MySQL"]}],"modules":[{"name":"会话"}]}`), nil
		case 8:
			if !strings.Contains(req.Messages[0].Content, "数据库") {
				t.Error("the verdict must receive the stated dispute")
			}
			return reply(`{"summary":"确定选型","disputes":[],"tech_choices":[{"topic":"数据库","chosen":"MySQL"}]}`), nil
		}
		return reply("论据"), nil
	})
	orchestrator := newDiscussion(t, engine, contract.Config{})
	result, err := orchestrator.Discuss(context.Background(), contract.DiscussRequest{
		Requirement: "会话管理", Roles: []contract.RoleConfig{{Role: llmcontract.RoleAnalyst}},
	})
	if err != nil {
		t.Fatal(err)
	}
	order := []llmcontract.AgentRole{
		llmcontract.RoleAnalyst, llmcontract.RoleArchitect, llmcontract.RoleReviewer, llmcontract.RoleController,
		llmcontract.RoleAnalyst, llmcontract.RoleArchitect, llmcontract.RoleReviewer, llmcontract.RoleController,
	}
	if !slices.Equal(calls, order) || result.RoundsUsed != 1 || result.Rounds[0].Usage.TotalTokens != 24 ||
		len(result.Modules) != 1 || len(result.TechChoices) != 1 || len(result.OpenIssues) != 0 {
		t.Fatalf("unexpected discussion result: %+v, calls: %v", result, calls)
	}
}

func TestDiscussKeepsOpenIssueAtDefaultLimit(t *testing.T) {
	engine := chatFunc(func(_ context.Context, req llmcontract.ChatRequest) (*llmcontract.ChatResponse, error) {
		if req.Role == llmcontract.RoleController {
			return reply(`{"summary":"还需证据","disputes":[{"topic":"吞吐量","reason":"缺少压测数据"}]}`), nil
		}
		return reply("待核实"), nil
	})
	orchestrator := newDiscussion(t, engine, contract.Config{Roles: []contract.RoleConfig{{Role: llmcontract.RoleReviewer}}})
	result, err := orchestrator.Discuss(context.Background(), contract.DiscussRequest{Requirement: "任务平台"})
	if err != nil {
		t.Fatal(err)
	}
	if result.RoundsUsed != 3 || len(result.OpenIssues) != 1 || !strings.HasPrefix(result.OpenIssues[0].Reason, "待定") {
		t.Fatalf("unexpected pending result: %+v", result)
	}
}

func TestClarifyRetriesInvalidOutputAndPreservesEngineErrors(t *testing.T) {
	config := contract.Config{Roles: []contract.RoleConfig{{Role: llmcontract.RoleAnalyst}}}
	t.Run("invalid output", func(t *testing.T) {
		attempts := 0
		engine := chatFunc(func(_ context.Context, _ llmcontract.ChatRequest) (*llmcontract.ChatResponse, error) {
			attempts++
			return reply("invalid JSON"), nil
		})
		_, err := newDiscussion(t, engine, config).Clarify(context.Background(), contract.ClarifyRequest{})
		if !errors.Is(err, contract.ErrParseFailed) || attempts != 2 {
			t.Fatalf("error = %v, attempts = %d", err, attempts)
		}
	})
	t.Run("context overflow", func(t *testing.T) {
		engine := chatFunc(func(context.Context, llmcontract.ChatRequest) (*llmcontract.ChatResponse, error) {
			return nil, llmcontract.ErrContextOverflow
		})
		_, err := newDiscussion(t, engine, config).Clarify(context.Background(), contract.ClarifyRequest{})
		if !errors.Is(err, llmcontract.ErrContextOverflow) {
			t.Fatalf("error = %v", err)
		}
	})
}

func newDiscussion(t *testing.T, engine contract.ChatEngine, cfg contract.Config) contract.Discussion {
	t.Helper()
	orchestrator, err := discussion.New(engine, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return orchestrator
}

func reply(content string) *llmcontract.ChatResponse {
	return &llmcontract.ChatResponse{Content: content, Usage: llmcontract.Usage{PromptTokens: 2, CompletionTokens: 1, TotalTokens: 3}}
}

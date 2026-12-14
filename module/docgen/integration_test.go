// This file verifies rendering through the public DocGen API.
package docgen_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	discussioncontract "mainplatform/module/discussion/contract"
	"mainplatform/module/docgen"
	"mainplatform/module/docgen/contract"
	documentcontract "mainplatform/module/document/contract"
	taskcontract "mainplatform/module/task/contract"
)

func TestDefaultDocument(t *testing.T) {
	const gateway = "接入 \"API\""
	req := contract.Request{
		Task: taskcontract.Task{
			ID:          "task_1",
			Requirement: "为研发团队生成方案。\n```text\n示例\n```",
			Constraints: discussioncontract.TechConstraints{
				BackendLanguage: "Go", Database: "MySQL", Notes: []string{"只读"},
			},
			Answers:   map[string]string{"用户": "研发团队", "场景": "方案评审"},
			UpdatedAt: time.Date(2026, 12, 6, 8, 0, 0, 0, time.FixedZone("UTC+8", 8*60*60)),
		},
		Discussion: discussioncontract.DiscussResult{
			RoundsUsed: 2,
			Modules: []discussioncontract.ModuleSpec{
				{Name: gateway, Responsibility: "提交 | 查询\r\n保留顺序", Interfaces: []string{"CreateTask", "ListTasks"},
					DependsOn: []string{"编排", "编排", gateway, "外部"}},
				{Name: "编排", Responsibility: "推进任务"},
				{Name: "Task_Store", Responsibility: "存储任务"},
			},
			TechChoices: []discussioncontract.TechChoice{
				{Topic: "数据库", Chosen: "MySQL", Reason: "事务写入", Alternatives: []string{"PostgreSQL"}, Risks: []string{"连接池配置"}},
			},
			OpenIssues: []discussioncontract.OpenIssue{
				{Topic: "归档", Positions: []string{"保留历史", "定期清理"}, Reason: "保留期限待确认"},
			},
		},
	}
	var renderer contract.Generator = docgen.New(contract.Config{})
	doc, err := renderer.Generate(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/default.md")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Markdown != strings.ReplaceAll(string(want), "\r\n", "\n") {
		t.Fatalf("default.md mismatch:\n%s", doc.Markdown)
	}
	if *doc != (documentcontract.Document{Title: "产品设计文档", Markdown: doc.Markdown, Format: documentcontract.FormatMarkdown}) {
		t.Fatalf("unexpected rendering metadata: %+v", doc)
	}
	again, err := renderer.Generate(t.Context(), req)
	if err != nil || *again != *doc {
		t.Fatalf("rendering changed with the same input: %v", err)
	}
}

func TestTemplateAndMissingInputs(t *testing.T) {
	defaultSections := []contract.Section{contract.SectionTech, contract.SectionModules}
	renderer := docgen.New(contract.Config{DefaultTemplate: contract.Template{Sections: defaultSections}})
	defaultSections[0] = contract.SectionOverview
	req := contract.Request{Task: taskcontract.Task{ID: "task"}}
	doc, err := renderer.Generate(t.Context(), req)
	const want = "# 产品设计文档\n\n## 1. 技术选型\n\n无\n\n## 2. 模块拆分\n\n无\n"
	if err != nil || doc.Markdown != want {
		t.Fatalf("configured default: %+v, %v", doc, err)
	}

	req.Template = &contract.Template{
		Sections:      []contract.Section{contract.SectionRounds, contract.SectionDiagram, contract.SectionOpenIssues},
		IncludeRounds: true,
	}
	req.Discussion.Rounds = []discussioncontract.Round{
		{Index: 3, Messages: []discussioncontract.AgentMessage{
			{Kind: "opinion", Content: "分开实现"},
			{Kind: "verdict", Content: "已收敛"},
		}},
		{Index: 4, Messages: []discussioncontract.AgentMessage{{Content: "补充结论"}}},
	}
	doc, err = renderer.Generate(t.Context(), req)
	if err != nil || !strings.Contains(doc.Markdown, "## 1. 讨论轮次摘要\n\n### 第 3 轮\n\n- 已收敛\n") ||
		!strings.Contains(doc.Markdown, "### 第 4 轮\n\n- 补充结论\n\n## 2. 待定项\n\n无\n") ||
		strings.Contains(doc.Markdown, "架构图") || strings.Contains(doc.Markdown, "分开实现") {
		t.Fatalf("template override: %+v, %v", doc, err)
	}
}

func TestDiagramWithoutKnownDependencies(t *testing.T) {
	req := contract.Request{
		Task: taskcontract.Task{ID: "task"},
		Discussion: discussioncontract.DiscussResult{
			Modules: []discussioncontract.ModuleSpec{
				{Name: "接入", DependsOn: []string{"接入", "外部"}},
				{Name: "存储"},
			},
		},
		Template: &contract.Template{Sections: []contract.Section{contract.SectionDiagram}, IncludeDiagram: true},
	}
	renderer := docgen.New(contract.Config{})
	doc, err := renderer.Generate(t.Context(), req)
	if err != nil || doc.Markdown != "# 产品设计文档\n\n## 1. 架构图\n\n- 接入\n- 存储\n" {
		t.Fatalf("architecture fallback: %+v, %v", doc, err)
	}
	req.Discussion.Modules = nil
	doc, err = renderer.Generate(t.Context(), req)
	if err != nil || doc.Markdown != "# 产品设计文档\n\n## 1. 架构图\n\n无\n" {
		t.Fatalf("empty architecture: %+v, %v", doc, err)
	}
}

func TestGenerateValidation(t *testing.T) {
	renderer := docgen.New(contract.Config{})
	for _, tc := range []struct {
		name     string
		taskID   string
		sections []contract.Section
	}{
		{name: "missing task ID", taskID: " "},
		{name: "unknown section", taskID: "task", sections: []contract.Section{"unknown"}},
		{name: "repeated section", taskID: "task", sections: []contract.Section{contract.SectionTech, contract.SectionTech}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := renderer.Generate(t.Context(), contract.Request{
				Task: taskcontract.Task{ID: tc.taskID}, Template: &contract.Template{Sections: tc.sections},
			})
			if doc != nil || !errors.Is(err, contract.ErrInvalidRequest) {
				t.Fatalf("invalid request: %+v, %v", doc, err)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	doc, err := renderer.Generate(ctx, contract.Request{Task: taskcontract.Task{ID: "task"}})
	if doc != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled request: %+v, %v", doc, err)
	}
}

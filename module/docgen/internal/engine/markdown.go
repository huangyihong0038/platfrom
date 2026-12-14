// This file renders Markdown sections, tables, lists, and code fences.
package engine

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	discussioncontract "mainplatform/module/discussion/contract"
	"mainplatform/module/docgen/internal/engine/model"
)

var sections = map[model.Section]struct {
	title  string
	render func(*strings.Builder, model.Request)
}{
	model.SectionOverview:    {"概述", renderOverview},
	model.SectionRequirement: {"产品诉求与技术约束", renderRequirement},
	model.SectionModules:     {"模块拆分", renderModules},
	model.SectionTech:        {"技术选型", renderTechChoices},
	model.SectionDiagram:     {"架构图", renderDiagram},
	model.SectionOpenIssues:  {"待定项", renderOpenIssues},
	model.SectionRounds:      {"讨论轮次摘要", renderRounds},
}

var lineBreaks = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ")

var markdownEscapes = strings.NewReplacer(
	"\\", "\\\\", "|", "\\|", "`", "\\`", "*", "\\*", "_", "\\_", "~", "\\~",
	"[", "\\[", "]", "\\]", "#", "\\#", "&", "&amp;", "<", "&lt;", ">", "&gt;",
)

func renderOverview(out *strings.Builder, req model.Request) {
	rounds := req.Discussion.RoundsUsed
	if rounds <= 0 {
		rounds = len(req.Discussion.Rounds)
	}
	timestamp := req.Task.UpdatedAt
	if timestamp.IsZero() {
		timestamp = req.Task.CreatedAt
	}
	generatedAt := "无"
	if !timestamp.IsZero() {
		generatedAt = timestamp.UTC().Format(time.RFC3339)
	}
	fmt.Fprintf(out, "> 任务：%s ｜ 轮次：%d ｜ 生成时间：%s\n\n", inlineText(req.Task.ID), rounds, generatedAt)
	fmt.Fprintf(out, "共 %d 个模块、%d 项技术选型、%d 个待定项。\n",
		len(req.Discussion.Modules), len(req.Discussion.TechChoices), len(req.Discussion.OpenIssues))
}

func renderRequirement(out *strings.Builder, req model.Request) {
	out.WriteString("### 产品诉求\n\n")
	requirement := strings.TrimSpace(req.Task.Requirement)
	if strings.ContainsAny(requirement, "\r\n") {
		writeCodeBlock(out, "", requirement)
	} else {
		fmt.Fprintf(out, "诉求：%s\n", inlineText(requirement))
	}

	out.WriteString("\n### 技术约束\n\n")
	constraints := req.Task.Constraints
	var entries []string
	if strings.TrimSpace(constraints.BackendLanguage) != "" {
		entries = append(entries, "后端语言："+constraints.BackendLanguage)
	}
	if strings.TrimSpace(constraints.Database) != "" {
		entries = append(entries, "数据库："+constraints.Database)
	}
	writeList(out, append(entries, constraints.Notes...))

	if len(req.Task.Answers) > 0 {
		out.WriteString("\n### 澄清回答\n\n")
		questions := slices.Sorted(maps.Keys(req.Task.Answers))
		writeTable(out, []string{"问题", "回答"}, questions, func(question string) []string {
			return []string{question, req.Task.Answers[question]}
		})
	}
}

func renderModules(out *strings.Builder, req model.Request) {
	writeTable(out, []string{"模块", "职责", "接口", "依赖"}, req.Discussion.Modules, func(module discussioncontract.ModuleSpec) []string {
		return []string{module.Name, module.Responsibility, joinList(module.Interfaces), joinList(module.DependsOn)}
	})
}

func renderTechChoices(out *strings.Builder, req model.Request) {
	writeTable(out, []string{"议题", "决策", "理由", "备选", "风险"}, req.Discussion.TechChoices, func(choice discussioncontract.TechChoice) []string {
		return []string{choice.Topic, choice.Chosen, choice.Reason, joinList(choice.Alternatives), joinList(choice.Risks)}
	})
}

func renderOpenIssues(out *strings.Builder, req model.Request) {
	writeTable(out, []string{"议题", "各方观点", "待定原因"}, req.Discussion.OpenIssues, func(issue discussioncontract.OpenIssue) []string {
		return []string{issue.Topic, joinList(issue.Positions), issue.Reason}
	})
}

func renderRounds(out *strings.Builder, req model.Request) {
	if len(req.Discussion.Rounds) == 0 {
		out.WriteString("无\n")
		return
	}
	for i, round := range req.Discussion.Rounds {
		if i > 0 {
			out.WriteByte('\n')
		}
		index := round.Index
		if index <= 0 {
			index = i + 1
		}
		fmt.Fprintf(out, "### 第 %d 轮\n\n", index)
		var messages, verdicts []string
		for _, message := range round.Messages {
			content := strings.TrimSpace(message.Content)
			if content == "" {
				continue
			}
			if message.Role != "" {
				content = string(message.Role) + "：" + content
			}
			messages = append(messages, content)
			if message.Kind == "verdict" {
				verdicts = append(verdicts, content)
			}
		}
		if len(verdicts) == 0 {
			verdicts = messages
		}
		writeList(out, verdicts)
	}
}

func writeTable[T any](out *strings.Builder, headers []string, rows []T, cells func(T) []string) {
	if len(rows) == 0 {
		out.WriteString("无\n")
		return
	}
	fmt.Fprintf(out, "| %s |\n|%s\n", strings.Join(headers, " | "), strings.Repeat(" --- |", len(headers)))
	for _, row := range rows {
		out.WriteByte('|')
		for _, cell := range cells(row) {
			fmt.Fprintf(out, " %s |", inlineText(cell))
		}
		out.WriteByte('\n')
	}
}

func writeList(out *strings.Builder, items []string) {
	wroteItem := false
	for _, item := range items {
		if strings.TrimSpace(item) != "" {
			fmt.Fprintf(out, "- %s\n", inlineText(item))
			wroteItem = true
		}
	}
	if !wroteItem {
		out.WriteString("无\n")
	}
}

func joinList(items []string) string {
	var values []string
	for _, item := range items {
		if text := strings.TrimSpace(item); text != "" {
			values = append(values, text)
		}
	}
	return strings.Join(values, "、")
}

func inlineText(value string) string {
	value = strings.TrimSpace(lineBreaks.Replace(value))
	if value == "" {
		return "无"
	}
	return markdownEscapes.Replace(value)
}

func writeCodeBlock(out *strings.Builder, language, content string) {
	longest, run := 0, 0
	for _, char := range content {
		if char == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", max(3, longest+1))
	fmt.Fprintf(out, "%s%s\n%s\n%s\n", fence, language, content, fence)
}

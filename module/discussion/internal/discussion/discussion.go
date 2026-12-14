// Package discussion runs the clarification and discussion phases through an injected chat engine.
package discussion

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"

	"mainplatform/module/discussion/internal/discussion/model"
	llmcontract "mainplatform/module/llmprovider/contract"
)

type Discussion interface {
	Clarify(ctx context.Context, req model.ClarifyRequest) (*model.ClarifyResult, error)
	Discuss(ctx context.Context, req model.DiscussRequest) (*model.DiscussResult, error)
	DiscussRound(ctx context.Context, req model.RoundRequest) (*model.RoundResult, error)
}

type ChatEngine interface {
	Chat(ctx context.Context, req llmcontract.ChatRequest) (*llmcontract.ChatResponse, error)
}

type Orchestrator struct {
	chat ChatEngine
	cfg  model.Config
}

var _ Discussion = (*Orchestrator)(nil)

func New(chat ChatEngine, cfg model.Config) (*Orchestrator, error) {
	if chat == nil || cfg.MaxRounds < 0 || cfg.Concurrency < 0 {
		return nil, fmt.Errorf("%w: a chat engine and nonnegative limits are required", model.ErrInvalidConfig)
	}
	if err := validateRoles(cfg.Roles); err != nil {
		return nil, err
	}
	if cfg.MaxRounds == 0 {
		cfg.MaxRounds = 3
	}
	if cfg.Concurrency == 0 {
		cfg.Concurrency = len(cfg.Roles)
	}
	cfg.Roles = slices.Clone(cfg.Roles)
	return &Orchestrator{chat: chat, cfg: cfg}, nil
}

const questionFormat = `输出 JSON 对象 {"questions":[{"from":"角色","category":"user|tech|market|constraint","text":"问题"}]}。没有问题时返回空数组。`

func (o *Orchestrator) Clarify(ctx context.Context, req model.ClarifyRequest) (*model.ClarifyResult, error) {
	roles, err := o.roles(req.Roles)
	if err != nil {
		return nil, err
	}
	input := taskInput(req.Requirement, req.Constraints, nil)
	result, err := o.collectQuestions(ctx, roles, input)
	if err != nil {
		return nil, err
	}

	controller := o.roleConfig(roles, llmcontract.RoleController)
	instruction := "去重并合并同义问题，保留实际来源，按用户、约束、技术、市场顺序排列。只整理已有问题。" + questionFormat
	merged, usage, err := o.questions(ctx, controller, instruction, input+"\n待汇总的问题："+jsonText(result.Questions))
	if err != nil {
		return nil, err
	}
	addUsage(&result.Usage, usage)
	result.Merged = orderedQuestions(merged)
	return result, nil
}

func (o *Orchestrator) collectQuestions(ctx context.Context, roles []model.RoleConfig, input string) (*model.ClarifyResult, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	limit := o.cfg.Concurrency
	if limit == 0 {
		limit = len(roles)
	}
	slots := make(chan struct{}, min(limit, len(roles)))
	results := make([]model.ClarifyResult, len(roles))
	var group sync.WaitGroup
	var failed sync.Once
	var firstErr error
	for index, role := range roles {
		group.Add(1)
		go func(index int, role model.RoleConfig) {
			defer group.Done()
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-ctx.Done():
				return
			}
			instruction := "从当前角色视角提出必须向用户澄清的问题。遇到关键歧义先问，避免猜测、给方案或做决定。" + questionFormat
			questions, usage, err := o.questions(ctx, role, instruction, input)
			if err != nil {
				failed.Do(func() {
					firstErr = err
					cancel()
				})
				return
			}
			for i := range questions {
				questions[i].From = role.Role
			}
			results[index] = model.ClarifyResult{Questions: questions, Usage: usage}
		}(index, role)
	}
	group.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result := &model.ClarifyResult{Questions: []model.ClarifyQuestion{}}
	for _, reply := range results {
		result.Questions = append(result.Questions, reply.Questions...)
		addUsage(&result.Usage, reply.Usage)
	}
	return result, nil
}

const controllerFormat = `输出完整的当前结论，只输出 JSON 对象，不要输出解释文字。JSON 对象包含 summary 字符串以及 disputes、modules、tech_choices、open_issues 四个数组，无内容时使用空数组。disputes 和 open_issues 的元素字段为 topic(string)、positions(字符串数组)、reason(string)。modules 的元素字段为 name(string)、responsibility(string)、interfaces(字符串数组)、depends_on(字符串数组)。tech_choices 的元素字段为 topic(string)、chosen(string)、reason(string)、alternatives(字符串数组)、risks(字符串数组)。disputes 只列仍需各方给论据的争议，open_issues 记录其他待验证或待补充事项。`

func (o *Orchestrator) Discuss(ctx context.Context, req model.DiscussRequest) (*model.DiscussResult, error) {
	result := &model.DiscussResult{}
	roundReq := model.RoundRequest{DiscussRequest: req, Index: 1}
	for {
		step, err := o.DiscussRound(ctx, roundReq)
		if err != nil {
			return nil, err
		}
		result.Rounds = append(result.Rounds, step.Round)
		if step.Conclusion.Done {
			result.Modules = step.Conclusion.Modules
			result.TechChoices = step.Conclusion.TechChoices
			result.OpenIssues = step.Conclusion.OpenIssues
			result.RoundsUsed = len(result.Rounds)
			return result, nil
		}
		roundReq.Previous = step.Conclusion
		roundReq.History = append(roundReq.History, step.Round.Messages...)
		roundReq.Index++
	}
}

// DiscussRound executes one round using the provided history and preceding conclusion.
func (o *Orchestrator) DiscussRound(ctx context.Context, req model.RoundRequest) (*model.RoundResult, error) {
	roles, err := o.roles(req.Roles)
	if err != nil {
		return nil, err
	}
	if req.Index < 1 {
		return nil, fmt.Errorf("%w: discussion round index must be positive", model.ErrInvalidConfig)
	}
	input := taskInput(req.Requirement, req.Constraints, req.Answers)
	controller := o.roleConfig(roles, llmcontract.RoleController)
	result := model.RoundResult{Round: model.Round{Index: req.Index}, Conclusion: req.Previous}
	conclusion := &result.Conclusion
	roundBase := input
	var previousDisputes []model.OpenIssue
	if !req.PreviousForResultOnly {
		roundBase = conclusionInput(input, *conclusion)
		previousDisputes = conclusion.Disputes
	}

	kind := "opinion"
	if req.Index > 1 {
		kind = "rebuttal"
	}
	if err := o.turns(ctx, roles, roundBase, req.History, previousDisputes, kind, &result.Round); err != nil {
		return nil, err
	}

	controllerInstruction := "汇总本轮意见，列出仍有分歧的事项。"

	if kind == "rebuttal" {
		controllerInstruction = "针对上一轮争议逐项裁决，保留已经达成一致的方案，仅列出仍未解决的争议。"
	}
	summary, err := o.conclude(ctx, controller, controllerInstruction+controllerFormat, roundInput(roundBase, req.History, result.Round.Messages), &result.Round)
	if err != nil {
		return nil, err
	}
	applyConclusion(conclusion, summary)
	if len(conclusion.Disputes) > 0 {
		result.Round.Messages = append(result.Round.Messages, model.AgentMessage{
			Role: controller.Role, Round: req.Index, Kind: "open_issue", Content: jsonText(conclusion.Disputes),
		})
	}
	conclusion.Done = len(conclusion.Disputes) == 0 || req.Index >= o.cfg.MaxRounds
	if conclusion.Done {
		conclusion.OpenIssues = markUnresolved(conclusion.OpenIssues, conclusion.Disputes)
	}
	return &result, nil
}

func markUnresolved(issues, disputes []model.OpenIssue) []model.OpenIssue {
	issues = slices.Clone(issues)
	for _, issue := range disputes {
		issue.Reason = strings.TrimSpace("待定 " + issue.Reason)
		index := slices.IndexFunc(issues, func(existing model.OpenIssue) bool {
			return strings.EqualFold(strings.TrimSpace(existing.Topic), strings.TrimSpace(issue.Topic))
		})
		if index == -1 {
			issues = append(issues, issue)
		} else {
			issues[index] = issue
		}
	}
	return issues
}

func (o *Orchestrator) turns(ctx context.Context, roles []model.RoleConfig, input string, history []model.AgentMessage, disputes []model.OpenIssue, kind string, round *model.Round) error {
	rolesInOrder := [...]llmcontract.AgentRole{llmcontract.RoleAnalyst, llmcontract.RoleArchitect, llmcontract.RoleReviewer}
	instructions := [...]string{
		"拆解功能、用户场景和优先级。",
		"提出解耦的模块划分、接口和技术选型。",
		"检查风险、反例和缺漏，并指出需要补充的证据。",
	}
	if kind == "rebuttal" {
		instructions = [...]string{
			"仅针对上一轮未解决的争议，从业务需求和用户场景角度提供论据。",
			"仅针对上一轮未解决的争议，从架构设计和技术可行性角度提供论据。",
			"仅针对上一轮未解决的争议，验证各方论据，指出风险和反例。",
		}
	}
	if len(disputes) > 0 {
		input += "\n待讨论的争议：" + jsonText(disputes)
	}
	for index, role := range rolesInOrder {
		instruction := instructions[index]

		response, err := o.call(ctx, o.roleConfig(roles, role), instruction, roundInput(input, history, round.Messages))
		if err != nil {
			return err
		}
		addUsage(&round.Usage, response.Usage)
		round.Messages = append(round.Messages, model.AgentMessage{
			Role: role, Round: round.Index, Kind: kind, Content: response.Content, Tokens: response.Usage.CompletionTokens,
		})
	}
	return nil
}

func (o *Orchestrator) conclude(ctx context.Context, role model.RoleConfig, instruction, input string, round *model.Round) (model.ControllerReply, error) {
	var result model.ControllerReply
	usage, err := o.structured(ctx, role, instruction, input, func(body string) error {
		reply, err := decodeControllerReply(body)
		if err != nil {
			return err
		}
		if reply.Disputes == nil {
			return fmt.Errorf("disputes must be an array")
		}
		// 校验争议主题
		for i, issue := range reply.Disputes {
			if strings.TrimSpace(issue.Topic) == "" {
				return fmt.Errorf("disputes[%d].topic is required", i)
			}
		}

		// 校验模块名称
		for i, module := range reply.Modules {
			if strings.TrimSpace(module.Name) == "" {
				return fmt.Errorf("modules[%d].name is required", i)
			}
		}

		// 校验技术选型主题
		for i, choice := range reply.TechChoices {
			if strings.TrimSpace(choice.Topic) == "" {
				return fmt.Errorf("tech_choices[%d].topic is required", i)
			}
		}
		for _, issue := range reply.OpenIssues {
			if strings.TrimSpace(issue.Topic) == "" {
				return fmt.Errorf("a dispute topic is required")
			}
		}
		result = reply
		return nil
	})
	if err != nil {
		return result, err
	}
	addUsage(&round.Usage, usage)
	round.Messages = append(round.Messages, model.AgentMessage{
		Role: role.Role, Round: round.Index, Kind: "verdict", Content: result.Summary, Tokens: usage.CompletionTokens,
	})
	return result, nil
}

func (o *Orchestrator) questions(ctx context.Context, role model.RoleConfig, instruction, input string) ([]model.ClarifyQuestion, llmcontract.Usage, error) {
	var questions []model.ClarifyQuestion
	usage, err := o.structured(ctx, role, instruction, input, func(body string) error {
		var reply model.QuestionReply
		if strings.HasPrefix(body, "[") {
			if err := json.Unmarshal([]byte(body), &reply.Questions); err != nil {
				return err
			}
		} else if err := json.Unmarshal([]byte(body), &reply); err != nil {
			return err
		}
		if reply.Questions == nil {
			return fmt.Errorf("questions must be an array")
		}
		for i := range reply.Questions {
			question := &reply.Questions[i]
			question.Text = strings.TrimSpace(question.Text)
			question.Category = strings.ToLower(strings.TrimSpace(question.Category))
			if question.Text == "" || categoryRank(question.Category) == 4 {
				return fmt.Errorf("a question requires text and a known category")
			}
			if !knownRole(question.From) {
				question.From = role.Role
			}
		}
		questions = reply.Questions
		return nil
	})
	return questions, usage, err
}

func (o *Orchestrator) structured(ctx context.Context, role model.RoleConfig, instruction, input string, parse func(string) error) (llmcontract.Usage, error) {
	var usage llmcontract.Usage
	var parseErr error
	for attempt := 0; attempt < 2; attempt++ {
		response, err := o.call(ctx, role, instruction, input)
		if err != nil {
			return usage, err
		}
		addUsage(&usage, response.Usage)
		parseErr = parse(jsonBody(response.Content))
		if parseErr == nil {
			return usage, nil
		}
		instruction += "\n上次回复格式有误。请严格按要求返回 JSON。"
	}
	return usage, fmt.Errorf("%w for %s: %v", model.ErrParseFailed, role.Role, parseErr)
}

func (o *Orchestrator) call(ctx context.Context, role model.RoleConfig, instruction, input string) (*llmcontract.ChatResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	system := instruction
	if role.SystemPrompt != "" {
		system = role.SystemPrompt + "\n" + instruction
	}
	response, err := o.chat.Chat(ctx, llmcontract.ChatRequest{
		Role: role.Role, System: system,
		Messages:  []llmcontract.Message{{Role: "user", Content: input}},
		MaxTokens: role.MaxTokens, Temperature: role.Temperature,
	})
	if err != nil {
		return nil, fmt.Errorf("%s chat: %w", role.Role, err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if response == nil {
		return nil, fmt.Errorf("%w for %s: empty chat response", model.ErrParseFailed, role.Role)
	}
	return response, nil
}

func (o *Orchestrator) roles(overrides []model.RoleConfig) ([]model.RoleConfig, error) {
	if len(overrides) == 0 {
		overrides = o.cfg.Roles
	}
	if len(overrides) == 0 {
		return nil, model.ErrNoRoles
	}
	if err := validateRoles(overrides); err != nil {
		return nil, err
	}
	return overrides, nil
}

func (o *Orchestrator) roleConfig(roles []model.RoleConfig, role llmcontract.AgentRole) model.RoleConfig {
	for _, candidates := range [][]model.RoleConfig{roles, o.cfg.Roles} {
		for _, cfg := range candidates {
			if cfg.Role == role {
				return cfg
			}
		}
	}
	return model.RoleConfig{Role: role}
}

func validateRoles(roles []model.RoleConfig) error {
	seen := make(map[llmcontract.AgentRole]struct{}, len(roles))
	for _, cfg := range roles {
		if !knownRole(cfg.Role) || cfg.MaxTokens < 0 || math.IsNaN(cfg.Temperature) || math.IsInf(cfg.Temperature, 0) {
			return fmt.Errorf("%w: invalid role settings for %q", model.ErrInvalidConfig, cfg.Role)
		}
		if _, exists := seen[cfg.Role]; exists {
			return fmt.Errorf("%w: duplicate role %q", model.ErrInvalidConfig, cfg.Role)
		}
		seen[cfg.Role] = struct{}{}
	}
	return nil
}

func knownRole(role llmcontract.AgentRole) bool {
	switch role {
	case llmcontract.RoleAnalyst, llmcontract.RoleArchitect, llmcontract.RoleReviewer, llmcontract.RoleController:
		return true
	}
	return false
}

func orderedQuestions(questions []model.ClarifyQuestion) []model.ClarifyQuestion {
	slices.SortStableFunc(questions, func(a, b model.ClarifyQuestion) int {
		return categoryRank(a.Category) - categoryRank(b.Category)
	})
	merged := make([]model.ClarifyQuestion, 0, len(questions))
	seen := make(map[string]struct{}, len(questions))
	for _, question := range questions {
		key := strings.ToLower(strings.Join(strings.Fields(question.Text), " "))
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		merged = append(merged, question)
	}
	return merged
}

func categoryRank(category string) int {
	switch category {
	case "user":
		return 0
	case "constraint":
		return 1
	case "tech":
		return 2
	case "market":
		return 3
	default:
		return 4
	}
}

func applyConclusion(result *model.RoundConclusion, reply model.ControllerReply) {
	result.Disputes = reply.Disputes

	result.Modules = mergeByKey(
		result.Modules,
		reply.Modules,
		func(m model.ModuleSpec) string {
			return m.Name
		},
	)

	result.TechChoices = mergeByKey(
		result.TechChoices,
		reply.TechChoices,
		func(t model.TechChoice) string {
			return t.Topic
		},
	)

	result.OpenIssues = mergeByKey(
		result.OpenIssues,
		reply.OpenIssues,
		func(i model.OpenIssue) string {
			return i.Topic
		},
	)
}

func mergeByKey[T any](existing, incoming []T, key func(T) string) []T {
	result := slices.Clone(existing)

	indexes := make(map[string]int, len(result))

	for i, item := range result {
		k := strings.ToLower(strings.TrimSpace(key(item)))
		indexes[k] = i
	}

	for _, item := range incoming {
		k := strings.ToLower(strings.TrimSpace(key(item)))

		if k == "" {
			continue
		}

		if index, ok := indexes[k]; ok {
			result[index] = item
		} else {
			indexes[k] = len(result)
			result = append(result, item)
		}
	}

	return result
}

func addUsage(total *llmcontract.Usage, usage llmcontract.Usage) {
	total.PromptTokens += usage.PromptTokens
	total.CompletionTokens += usage.CompletionTokens
	if usage.TotalTokens == 0 {
		usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	}
	total.TotalTokens += usage.TotalTokens
}

func taskInput(requirement string, constraints model.TechConstraints, answers map[string]string) string {
	return "用户诉求：" + requirement + "\n技术约束：" + jsonText(constraints) + "\n澄清回答：" + jsonText(answers)
}

func roundInput(input string, history, messages []model.AgentMessage) string {
	return input + "\n前序轮次：" + jsonText(history) + "\n本轮发言：" + jsonText(messages)
}

func conclusionInput(input string, result model.RoundConclusion) string {
	return input + "\n已有模块：" + jsonText(result.Modules) +
		"\n已有技术选型：" + jsonText(result.TechChoices) + "\n已有待定项：" + jsonText(result.OpenIssues)
}

func jsonText(value any) string {
	// Context values are composed of strings, integers, arrays and maps.
	data, _ := json.Marshal(value)
	return string(data)
}

func jsonBody(content string) string {
	body := strings.TrimSpace(content)
	if strings.HasPrefix(body, "```") && strings.HasSuffix(body, "```") {
		if _, inner, ok := strings.Cut(body, "\n"); ok {
			return strings.TrimSpace(strings.TrimSuffix(inner, "```"))
		}
	}
	return body
}

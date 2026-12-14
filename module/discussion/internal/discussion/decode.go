// This file decodes discussion model output leniently when the model returns a scalar for a string-array field.

package discussion

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"mainplatform/module/discussion/internal/discussion/model"
)

// stringList accepts either a JSON string or an array of strings.
type stringList []string

func (l *stringList) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*l = nil
		return nil
	}
	if trimmed[0] == '"' {
		var value string
		if err := json.Unmarshal(trimmed, &value); err != nil {
			return err
		}
		*l = stringList{value}
		return nil
	}
	if trimmed[0] != '[' {
		return fmt.Errorf("expected string or string array, got %s", string(trimmed))
	}
	var items []json.RawMessage
	if err := json.Unmarshal(trimmed, &items); err != nil {
		return err
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		item = bytes.TrimSpace(item)
		var value string
		if err := json.Unmarshal(item, &value); err != nil {
			return fmt.Errorf("expected string array element: %w", err)
		}
		values = append(values, value)
	}
	*l = stringList(values)
	return nil
}

type lenientModule struct {
	Name           string     `json:"name"`
	Responsibility string     `json:"responsibility"`
	Interfaces     stringList `json:"interfaces"`
	DependsOn      stringList `json:"depends_on"`
}

type lenientTechChoice struct {
	Topic        string     `json:"topic"`
	Chosen       string     `json:"chosen"`
	Reason       string     `json:"reason"`
	Alternatives stringList `json:"alternatives"`
	Risks        stringList `json:"risks"`
}

type lenientIssue struct {
	Topic     string     `json:"topic"`
	Positions stringList `json:"positions"`
	Reason    string     `json:"reason"`
}

type lenientControllerReply struct {
	Summary     string              `json:"summary"`
	Disputes    []lenientIssue      `json:"disputes"`
	Modules     []lenientModule     `json:"modules"`
	TechChoices []lenientTechChoice `json:"tech_choices"`
	OpenIssues  []lenientIssue      `json:"open_issues"`
}

func (l lenientControllerReply) convert() model.ControllerReply {
	return model.ControllerReply{
		Summary:     l.Summary,
		Disputes:    convertIssues(l.Disputes),
		Modules:     convertModules(l.Modules),
		TechChoices: convertTechChoices(l.TechChoices),
		OpenIssues:  convertIssues(l.OpenIssues),
	}
}

func convertModules(modules []lenientModule) []model.ModuleSpec {
	if modules == nil {
		return nil
	}
	converted := make([]model.ModuleSpec, len(modules))
	for i, module := range modules {
		converted[i] = model.ModuleSpec{
			Name:           module.Name,
			Responsibility: module.Responsibility,
			Interfaces:     []string(module.Interfaces),
			DependsOn:      []string(module.DependsOn),
		}
	}
	return converted
}

func convertTechChoices(choices []lenientTechChoice) []model.TechChoice {
	if choices == nil {
		return nil
	}
	converted := make([]model.TechChoice, len(choices))
	for i, choice := range choices {
		converted[i] = model.TechChoice{
			Topic:        choice.Topic,
			Chosen:       choice.Chosen,
			Reason:       choice.Reason,
			Alternatives: []string(choice.Alternatives),
			Risks:        []string(choice.Risks),
		}
	}
	return converted
}

func convertIssues(issues []lenientIssue) []model.OpenIssue {
	if issues == nil {
		return nil
	}
	converted := make([]model.OpenIssue, len(issues))
	for i, issue := range issues {
		converted[i] = model.OpenIssue{
			Topic:     issue.Topic,
			Positions: []string(issue.Positions),
			Reason:    issue.Reason,
		}
	}
	return converted
}

// decodeControllerReply parses a controller reply strictly first and falls back to lenient decoding
// only when the failure is a JSON type mismatch.
func decodeControllerReply(body string) (model.ControllerReply, error) {
	var strict model.ControllerReply
	err := json.Unmarshal([]byte(body), &strict)
	if err == nil {
		return strict, nil
	}
	var typeErr *json.UnmarshalTypeError
	if !errors.As(err, &typeErr) {
		return model.ControllerReply{}, err
	}
	var loose lenientControllerReply
	if lenientErr := json.Unmarshal([]byte(body), &loose); lenientErr != nil {
		return model.ControllerReply{}, lenientErr
	}
	slog.Warn("coerced controller reply field types",
		"field", typeErr.Field, "want", typeErr.Type.String(), "got", typeErr.Value)
	return loose.convert(), nil
}

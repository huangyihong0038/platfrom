// This file implements the renderer and applies the selected section template.
package engine

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"mainplatform/module/docgen/internal/engine/model"
	documentcontract "mainplatform/module/document/contract"
)

const documentTitle = "产品设计文档"

// Generator renders the content of a product design document.
type Generator interface {
	Generate(ctx context.Context, req model.Request) (*documentcontract.Document, error)
}

type Renderer struct {
	defaultTemplate model.Template
}

var _ Generator = (*Renderer)(nil)

func New(cfg model.Config) *Renderer {
	tmpl := cfg.DefaultTemplate
	if len(tmpl.Sections) == 0 && !tmpl.IncludeDiagram && !tmpl.IncludeRounds {
		tmpl.IncludeDiagram = true
	}
	tmpl.Sections = slices.Clone(tmpl.Sections)
	return &Renderer{defaultTemplate: tmpl}
}

func (r *Renderer) Generate(ctx context.Context, req model.Request) (*documentcontract.Document, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Task.ID) == "" {
		return nil, fmt.Errorf("%w: task ID is required", model.ErrInvalidRequest)
	}
	tmpl := r.defaultTemplate
	if req.Template != nil {
		tmpl = *req.Template
	}
	if len(tmpl.Sections) == 0 {
		tmpl.Sections = []model.Section{
			model.SectionOverview, model.SectionRequirement, model.SectionModules,
			model.SectionTech, model.SectionDiagram, model.SectionOpenIssues,
		}
		if tmpl.IncludeRounds {
			tmpl.Sections = append(tmpl.Sections, model.SectionRounds)
		}
	}

	var markdown strings.Builder
	fmt.Fprintf(&markdown, "# %s\n", documentTitle)
	seen := make(map[model.Section]bool, len(tmpl.Sections))
	number := 0
	for _, section := range tmpl.Sections {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		part, known := sections[section]
		if !known || seen[section] {
			return nil, fmt.Errorf("%w: unknown or repeated section %q", model.ErrInvalidRequest, section)
		}
		seen[section] = true
		if (section == model.SectionDiagram && !tmpl.IncludeDiagram) ||
			(section == model.SectionRounds && !tmpl.IncludeRounds) {
			continue
		}
		number++
		fmt.Fprintf(&markdown, "\n## %d. %s\n\n", number, part.title)
		part.render(&markdown, req)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &documentcontract.Document{
		Title: documentTitle, Markdown: markdown.String(), Format: documentcontract.FormatMarkdown,
	}, nil
}

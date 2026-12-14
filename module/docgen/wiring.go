// Package docgen assembles the Markdown and Mermaid document renderer.
package docgen

import (
	"mainplatform/module/docgen/contract"
	"mainplatform/module/docgen/internal/engine"
)

type Generator = engine.Renderer

// New constructs a renderer with the supplied default template.
func New(cfg contract.Config) *Generator {
	return engine.New(cfg)
}

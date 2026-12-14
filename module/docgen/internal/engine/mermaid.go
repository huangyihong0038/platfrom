// This file builds Mermaid flowcharts from known module dependencies.
package engine

import (
	"fmt"
	"strings"

	"mainplatform/module/docgen/internal/engine/model"
)

var mermaidEscapes = strings.NewReplacer(
	"#", "#35;", "&", "#38;", "\"", "#quot;", "`", "#96;", "<", "#60;", ">", "#62;",
	"%", "#37;", "\\", "#92;",
)

func renderDiagram(out *strings.Builder, req model.Request) {
	modules := req.Discussion.Modules
	ids := make(map[string]int, len(modules))
	names := make([]string, 0, len(modules))
	for _, module := range modules {
		name := strings.TrimSpace(module.Name)
		if _, exists := ids[name]; name != "" && !exists {
			ids[name] = len(names)
			names = append(names, name)
		}
	}

	type edge struct{ from, to int }
	var edges []edge
	seen := make(map[edge]bool)
	for _, module := range modules {
		from, exists := ids[strings.TrimSpace(module.Name)]
		if !exists {
			continue
		}
		for _, dependency := range module.DependsOn {
			to, known := ids[strings.TrimSpace(dependency)]
			link := edge{from: from, to: to}
			if known && from != to && !seen[link] {
				seen[link] = true
				edges = append(edges, link)
			}
		}
	}
	if len(edges) == 0 {
		writeList(out, names)
		return
	}

	var diagram strings.Builder
	diagram.WriteString("flowchart LR")
	for id, name := range names {
		label := mermaidEscapes.Replace(lineBreaks.Replace(name))
		fmt.Fprintf(&diagram, "\n  m%d[\"%s\"]", id, label)
	}
	for _, link := range edges {
		fmt.Fprintf(&diagram, "\n  m%d --> m%d", link.from, link.to)
	}
	writeCodeBlock(out, "mermaid", diagram.String())
}

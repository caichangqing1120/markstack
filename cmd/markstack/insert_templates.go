package main

import (
	"strings"

	"github.com/vivaui/viva/gfx"

	"markstack/internal/icons"
	mdcommand "markstack/internal/markdownedit/command"
)

var slashIcons = map[string]gfx.Icon{
	"table":       icons.Table,
	"code":        icons.SquareCode,
	"quote":       icons.Quote,
	"task":        icons.ListTodo,
	"rule":        icons.SeparatorHorizontal,
	"image":       icons.Image,
	"h1":          icons.Heading1,
	"h2":          icons.Heading2,
	"h3":          icons.Heading3,
	"math":        icons.Sigma,
	"callout":     icons.Info,
	"footnote":    icons.Pilcrow,
	"frontmatter": icons.FileText,
	"bullet":      icons.List,
	"ordered":     icons.ListOrdered,
	"toc":         icons.OutlineList,
}

var diagramCommandIDs = map[formatCommand]string{
	cmdFlowchart:    "mermaid-flowchart",
	cmdSequence:     "mermaid-sequence",
	cmdStateDiagram: "mermaid-state",
	cmdClassDiagram: "mermaid-class",
	cmdERDiagram:    "mermaid-er",
	cmdPieChart:     "mermaid-pie",
}

func slashIconForCommand(command int) gfx.Icon {
	if command == slashCommandAI {
		return icons.Sparkles
	}
	id := mdcommand.SlashAt(command).ID
	if strings.HasPrefix(id, "mermaid-") {
		return icons.Workflow
	}
	if icon, ok := slashIcons[id]; ok {
		return icon
	}
	return icons.Pilcrow
}

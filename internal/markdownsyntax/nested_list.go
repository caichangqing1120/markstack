package markdownsyntax

import (
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Wrap the registered list parser in place. A second list opener would
// consume the one-shot handoff between Goldmark's list and item parsers.
type nestedListOption struct{}

func (nestedListOption) SetParserOption(c *parser.Config) {
	for i, p := range c.BlockParsers {
		if p.Value == parser.NewListParser() {
			c.BlockParsers[i].Value = NewListParser()
		}
	}
}

// NewListParser shares the same continuation rules with the editor's
// compatibility parser for compact empty children.
func NewListParser() parser.BlockParser {
	return nestedListParser{parser.NewListParser()}
}

type nestedListParser struct{ parser.BlockParser }

func (p nestedListParser) Continue(node ast.Node, r text.Reader, pc parser.Context) parser.State {
	state := p.BlockParser.Continue(node, r, pc)
	if state != parser.Close {
		return state
	}
	// Goldmark 1.8 shares the empty-item/blank-line flag across all open
	// lists. A blank after a nested empty item must not close its non-empty
	// ancestors when the next marker is still inside their content column.
	// The empty item itself and dedents keep Goldmark's normal close rules.
	item, ok := node.LastChild().(*ast.ListItem)
	if !ok || item.ChildCount() == 0 {
		return state
	}
	leaf, ok := pc.LastOpenedBlock().Node.(*ast.ListItem)
	if !ok || leaf.ChildCount() != 0 {
		return state
	}
	line, _ := r.PeekLine()
	indent, pos := util.IndentWidth(line, r.LineOffset())
	if indent < item.Offset || !nestedMarkerColumn(pc, item, leaf, indent) {
		return state
	}
	// Ask the same grammar about the candidate without consuming the real
	// input or changing its context. A spaced thematic break wins over a list.
	probe, context := text.NewReader(line[pos:]), parser.NewContext()
	if rule, _ := parser.NewThematicBreakParser().Open(item, probe, context); rule != nil {
		return state
	}
	if list, _ := p.BlockParser.Open(item, probe, context); list != nil {
		return parser.Continue | parser.HasChildren
	}
	return state
}

// Markers can start up to three spaces inside an open item. A deeper
// indentation must reach another open list level, or it is indented code.
func nestedMarkerColumn(pc parser.Context, owner, leaf *ast.ListItem, indent int) bool {
	inside := false
	for _, open := range pc.OpenedBlocks() {
		if open.Node == owner {
			inside = true
		}
		if !inside {
			continue
		}
		if open.Node == leaf {
			break
		}
		switch n := open.Node.(type) {
		case *ast.ListItem:
			indent -= n.Offset
			if indent < 4 {
				return indent >= 0
			}
		case *ast.List:
		default:
			return false
		}
	}
	return false
}

package markdownedit

import (
	"bytes"

	"github.com/yuin/goldmark/ast"
	gmparser "github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"markstack/internal/markdownsyntax"
)

// Earlier canvas builds could leave a sole, indented empty child immediately
// after its parent's text. Goldmark treats "-" as a Setext underline and other
// empty markers as a continuation. The canvas already displays a separate row.
// Recognize only that exact child position, without rewriting the source on open.
type emptyChildParser struct{ gmparser.BlockParser }

func emptyChildOption() gmparser.Option {
	return gmparser.WithBlockParsers(util.Prioritized(emptyChildParser{markdownsyntax.NewListParser()}, 90))
}

func (emptyChildParser) Open(parent ast.Node, r text.Reader, pc gmparser.Context) (ast.Node, gmparser.State) {
	line, seg := r.PeekLine()
	token := bytes.TrimRight(line, " \t\r\n")
	switch string(token) {
	case "-", "+", "*", "1.", "1)":
	default:
		return nil, gmparser.NoChildren
	}
	item, ok := parent.(*ast.ListItem)
	if !ok {
		return nil, gmparser.NoChildren
	}
	para, ok := pc.LastOpenedBlock().Node.(*ast.Paragraph)
	if !ok || para.Parent() != item || para.Lines().Len() != 1 || item.FirstChild() != para {
		return nil, gmparser.NoChildren
	}
	source := r.Source()
	m, ok := listMarkerAt(source, item.Pos())
	if !ok || m.Content != para.Lines().At(0).Start || seg.Padding != 0 {
		return nil, gmparser.NoChildren
	}
	start := nextLine(source, m.Line)
	if seg.Start != start+(m.Content-m.Line) || seg.Start > len(source) || len(bytes.Trim(source[start:seg.Start], " ")) != 0 {
		return nil, gmparser.NoChildren
	}
	list := ast.NewList(token[len(token)-1])
	if len(token) == 2 {
		list.Start = 1
	}
	// Goldmark's item scanner expects whitespace or LF after the token.
	// A bare marker followed by CRLF has no separating space.
	if bytes.Equal(line[len(token):], []byte("\r\n")) {
		child := ast.NewListItem(len(token) + 1)
		child.SetPos(seg.Start)
		list.AppendChild(list, child)
		return list, gmparser.NoChildren
	}
	return list, gmparser.HasChildren
}

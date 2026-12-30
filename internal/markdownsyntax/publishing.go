package markdownsyntax

import (
	"bytes"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Keep Goldmark's own delimiter stack, matching, nesting and source offsets.
// Its default punctuation rule treats 中**「 as a closer and 」**文 as an
// opener. Correct just those boundaries, before matching consumes the run.
func parseCJKDelimiter(p parser.InlineParser, parent ast.Node, reader text.Reader, ctx parser.Context) ast.Node {
	before := reader.PrecendingCharacter()
	line, _ := reader.PeekLine()
	node := p.Parse(parent, reader, ctx)
	d, ok := node.(*parser.Delimiter)
	if !ok || d.OriginalLength >= len(line) {
		return node
	}
	after, _ := utf8.DecodeRune(line[d.OriginalLength:])
	// Preserve valid matches such as **加粗**， and ，**加粗**.
	// The same run can be a closer for a preceding opener.
	if !d.CanOpen && (unicode.IsLetter(before) || unicode.IsDigit(before)) && isCJKPunctuation(after) && !unicode.In(after, unicode.Pe, unicode.Pf) {
		d.CanOpen = true
	}
	if !d.CanClose && isCJKPunctuation(before) && (unicode.IsLetter(after) || unicode.IsDigit(after)) && !unicode.In(before, unicode.Ps, unicode.Pi) {
		d.CanClose = true
	}
	return node
}

func isCJKPunctuation(r rune) bool {
	return r >= utf8.RuneSelf && unicode.IsPunct(r) &&
		(util.IsSpaceDiscardingUnicodeRune(r) || strings.ContainsRune("‘’“”…—", r))
}

// A lone <br> otherwise starts a type-7 raw HTML block that can swallow
// every following line up to the next blank line. Give only a bare break
// to the ordinary paragraph parser so inline protections still apply.
type breakParagraph struct{ parser.BlockParser }

func (breakParagraph) Trigger() []byte { return []byte{'<'} }

func (p breakParagraph) Open(parent ast.Node, r text.Reader, pc parser.Context) (ast.Node, parser.State) {
	line, _ := r.PeekLine()
	tag := bytes.Trim(line, " \t\r\n")
	if len(tag) < 4 || len(tag) > 6 || InlineBreakWidth(string(tag)) != len(tag) {
		return nil, parser.NoChildren
	}
	return p.BlockParser.Open(parent, r, pc)
}

// InlineBreak is an attribute-free, parser-proven line break. Keeping the
// original tag's full range lets editing treat it as one visible character.
type InlineBreak struct {
	ast.BaseInline
	Range text.Segment
}

var kindInlineBreak = ast.NewNodeKind("MarkStackInlineBreak")

func (*InlineBreak) Kind() ast.NodeKind              { return kindInlineBreak }
func (n *InlineBreak) Dump(source []byte, level int) { ast.DumpHelper(n, source, level, nil, nil) }

// InlineBreakWidth recognizes only the three spellings accepted by the editor.
func InlineBreakWidth(raw string) int {
	switch {
	case strings.HasPrefix(raw, "<br>"):
		return 4
	case strings.HasPrefix(raw, "<br/>"):
		return 5
	case strings.HasPrefix(raw, "<br />"):
		return 6
	}
	return 0
}

func renderInlineBreak(w util.BufWriter, _ []byte, _ ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		_, err := w.WriteString("<br>")
		return ast.WalkSkipChildren, err
	}
	return ast.WalkContinue, nil
}

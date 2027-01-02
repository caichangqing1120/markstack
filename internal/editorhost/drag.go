package editorhost

import (
	"bytes"
	"strings"

	"markstack/internal/editorcore"
	"markstack/internal/editorhost/protocol"
	"markstack/internal/markdownedit"
)

// A range starts inside the first block's text. Its heading, list or quote
// prefix stays outside the patch unless the entire range is being deleted.
func (b Buffer) replaceSelection(c Change) (Edit, error) {
	src := []byte(b.Source)
	projection := markdownedit.ParseProjection(src)
	blocks := projection.Blocks
	if c.Index < 0 || c.Last <= c.Index || c.Last >= len(blocks) {
		return Edit{}, ErrInvalidRange
	}
	first, last := blocks[c.Index], blocks[c.Last]
	if last.End-first.Start > MaxInput {
		return Edit{}, ErrInvalidRange
	}
	// Embedded objects must remain outside a plain-text selection, even if
	// the front end sent a stale or malformed range.
	for _, in := range projection.Inlines {
		if in.Span.Start >= last.End {
			break
		}
		if in.Span.End > first.Start && (in.Kind == "image" || in.Kind == "math") {
			return Edit{}, ErrInvalidRange
		}
	}
	for i := c.Index; i <= c.Last; i++ {
		v := blocks[i]
		if !simpleSelectionBlock(src, v) {
			return Edit{}, ErrInvalidRange
		}
		if i > c.Index {
			// Only parser-owned prefixes are consumed between two text runs.
			end, start := blocks[i-1].End, selectionLine(src, v.Start)
			if end >= start || len(bytes.Trim(src[end:start], " \r\n\t")) != 0 {
				return Edit{}, ErrInvalidRange
			}
		}
	}
	if c.Last+1 < len(blocks) && blocks[c.Last+1].List != nil && blocks[c.Last+1].List.Depth > 0 {
		// Joining the parent to a previous block would move unselected children.
		return Edit{}, ErrInvalidRange
	}

	left, firstText, err := selectionEdge(src, first, c.Start, false)
	if err != nil {
		return Edit{}, ErrInvalidRange
	}
	right, lastText, err := selectionEdge(src, last, c.End, true)
	if err != nil {
		return Edit{}, ErrInvalidRange
	}
	expected := firstText[:c.Start] + editorcore.NormalizeMarkdownNewlines(c.Text, "\n") + lastText[c.End:]
	from, to := left.Offset, right.Offset
	if expected == "" {
		from = selectionLine(src, first.Start)
	}
	if from < 0 || to > last.End || to <= from || to-from > MaxInput || len(expected) > MaxInput {
		return Edit{}, ErrInvalidRange
	}
	text := left.Retain + editorcore.NormalizeMarkdownNewlines(c.Text, b.Newline()) + right.Retain
	out := b.Source[:from] + text + b.Source[to:]
	if len(out) > MaxSnapshot {
		return Edit{}, ErrTooLarge
	}

	after := markdownedit.Parse([]byte(out))
	removed := c.Last - c.Index
	if expected == "" {
		removed++
	}
	if len(after) != len(blocks)-removed {
		return Edit{}, ErrInvalidRange
	}
	// Reparse both neighbors. In Markdown, joining lines can turn a later
	// numbered list or quote into a continuation without changing its bytes.
	for _, j := range []int{c.Index - 1, c.Last + 1} {
		if j < 0 || j >= len(blocks) {
			continue
		}
		k := j
		if j > c.Last {
			k -= removed
		}
		a, z := blocks[j], after[k]
		if a.Kind != z.Kind || a.Visible != z.Visible || a.Task != z.Task || a.Checked != z.Checked {
			return Edit{}, ErrInvalidRange
		}
	}
	if expected == "" {
		return b.diff([]byte(out))
	}
	joined := after[c.Index]
	if joined.Kind != first.Kind || joined.Task != first.Task || joined.Checked != first.Checked || !simpleSelectionBlock([]byte(out), joined) {
		return Edit{}, ErrInvalidRange
	}
	visible := joined.Visible
	if inner, ok := containerBody([]byte(out), joined); ok {
		visible = inner.Visible
	}
	if visible != expected {
		return Edit{}, ErrInvalidRange
	}
	e, err := b.diff([]byte(out))
	if err == nil {
		e.Focus = &protocol.Focus{Index: c.Index, Caret: len(expected) - len(lastText[c.End:])}
	}
	return e, err
}

func selectionLine(src []byte, at int) int {
	start := bytes.LastIndexByte(src[:at], '\n') + 1
	if start == 0 && bytes.HasPrefix(src, []byte("\ufeff")) {
		return len("\ufeff")
	}
	return start
}

func simpleSelectionBlock(src []byte, b markdownedit.Block) bool {
	if b.HasRawInlineHTML || b.Comment || b.End <= b.Start || b.End-b.Start > MaxInput || bytes.ContainsAny(src[b.Start:b.End], "\r\n") {
		return false
	}
	if !b.Editable {
		if _, ok := containerBody(src, b); !ok {
			return false
		}
	}
	line := selectionLine(src, b.Start)
	if line > b.Start {
		return false
	}
	prefix := strings.Trim(string(src[line:b.Start]), " \t")
	switch b.Kind {
	case markdownedit.Paragraph:
		return prefix == ""
	case markdownedit.Heading:
		return len(prefix) > 0 && len(prefix) <= 6 && strings.Trim(prefix, "#") == ""
	case markdownedit.ListItem:
		return b.List != nil && b.List.Depth == 0 && !b.List.HasOtherBlocks
	case markdownedit.Quote:
		return prefix == ">"
	}
	return false
}

// Use the same inline edge repair as the desktop editor. A styled container
// body is a separate parser projection whose offsets are relative to its start.
func selectionEdge(src []byte, b markdownedit.Block, pos int, end bool) (markdownedit.CrossBlockEdge, string, error) {
	if inner, ok := containerBody(src, b); ok {
		edge, err := markdownedit.CrossBlockEdgeAt(src[b.Start:b.End], inner, pos, end)
		edge.Offset += b.Start
		return edge, inner.Visible, err
	}
	edge, err := markdownedit.CrossBlockEdgeAt(src, b, pos, end)
	return edge, b.Visible, err
}

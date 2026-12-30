package editorhost

import (
	"strings"

	"markstack/internal/editing"
	"markstack/internal/editorcore"
	"markstack/internal/editorhost/protocol"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
)

// rewrite handles structural input only after the visible-text editor declines
// it. Derive the changed range from this revision, never from client offsets.
func (b Buffer) rewrite(block markdownedit.Block, c Change) (Edit, error) {
	if !block.Editable || block.Kind == markdownedit.FencedCode {
		return Edit{}, markdownedit.ErrReadOnlyBlock
	}
	nl := b.Newline()
	continuation := nl
	if block.Kind == markdownedit.Quote {
		continuation += "> "
	}
	suffix := strings.Repeat(continuation, c.Trailing)
	if !strings.HasPrefix(b.Source[block.End:], suffix) {
		return Edit{}, ErrInvalidRange
	}
	end := block.End + len(suffix)
	if c.Trailing > 0 && end < len(b.Source) && b.Source[end] != '\r' && b.Source[end] != '\n' {
		return Edit{}, ErrInvalidRange
	}
	if c.Text == "" && block.Kind == markdownedit.Paragraph {
		start, stop := paragraphRange(b.Source, block.Start, end)
		return b.writeText(c, start, stop, "")
	}

	old := block.Visible + strings.Repeat("\n", c.Trailing)
	delta := command.Diff([]byte(old), []byte(editorcore.NormalizeMarkdownNewlines(c.Text, "\n")))
	if len(delta) == 0 {
		return b.diff([]byte(b.Source))
	}
	d := delta[0]
	// Hidden markup must not be overwritten by a visible-text patch.
	// A zero-width insertion at a block edge is outside its inline markers.
	raw := b.Source[block.Start:end]
	var from, to int
	plain := strings.ReplaceAll(raw, "\r\n", "\n") == old
	if plain {
		from = block.Start + sourceOffset(raw, d.Start)
		to = block.Start + sourceOffset(raw, d.End)
	} else if d.Start == d.End && d.Start >= len(block.Visible) {
		from = block.End + (d.Start-len(block.Visible))*len(continuation)
		to = from
	} else {
		from, to = block.CaretSourceOffset(d.Start), block.CaretSourceOffset(d.End)
		a, z, err := markdownedit.VisibleRangeAtSource([]byte(b.Source), block, from, to)
		if err != nil || a != d.Start || z != d.End || !strings.Contains(d.Text, "\n") {
			return Edit{}, markdownedit.ErrReadOnlyBlock
		}
	}
	container := block.Kind == markdownedit.ListItem || block.Kind == markdownedit.Quote
	if container && strings.HasPrefix(d.Text, "\n") || !plain && d.Text == "\n" && d.Start < len(block.Visible) {
		r := command.Split([]byte(b.Source), editing.TextSelection(from, to), nl)
		if r.Err != nil {
			return Edit{}, r.Err
		}
		if len(d.Text) > 1 {
			at := r.Sel.Head
			value := editorcore.NormalizeMarkdownNewlines(d.Text[1:], nl)
			next, err := r.Snapshot.ReparseAffected(at, at, value, false, markdownedit.Span{Start: min(block.Start, at), End: at})
			if err != nil {
				return Edit{}, err
			}
			return b.focusEdit(c, next, at+len(value))
		}
		return b.focusEdit(c, r.Snapshot, r.Sel.Head)
	}
	return b.writeText(c, from, to, editorcore.NormalizeMarkdownNewlines(d.Text, nl))
}

// Delete one separator with the paragraph. At EOF keep the preceding
// line's own separator when the document has a final newline.
func paragraphRange(src string, start, end int) (int, int) {
	stop := end
	for range 2 {
		if strings.HasPrefix(src[stop:], "\r\n") {
			stop += 2
		} else if strings.HasPrefix(src[stop:], "\n") {
			stop++
		} else {
			break
		}
	}
	if stop == len(src) {
		for range 2 {
			before := strings.TrimSuffix(src[:start], "\n")
			if len(before) == start {
				break
			}
			before = strings.TrimSuffix(before, "\r")
			if end < stop && !strings.HasSuffix(before, "\n") {
				break
			}
			start = len(before)
		}
	}
	return start, stop
}

// sourceOffset maps an LF field position back into its byte-identical
// source except for CRLF, including documents with mixed separators.
func sourceOffset(raw string, at int) int {
	for i := 0; i < at; i++ {
		if raw[i] == '\r' && i+1 < len(raw) && raw[i+1] == '\n' {
			at++
			i++
		}
	}
	return at
}

func (b Buffer) writeText(c Change, from, to int, value string) (Edit, error) {
	snap := markdownedit.ParseSnapshot([]byte(b.Source))
	affected := markdownedit.Span{Start: from, End: to}
	if c.Index < len(snap.Blocks) {
		owner := snap.Blocks[c.Index]
		affected.Start = min(affected.Start, owner.Start)
		affected.End = max(affected.End, owner.End)
		// An empty item's content starts beyond the parser's last text
		// span. Include its marker so the parent list can grow by one line.
		if owner.List != nil && owner.Start == owner.End {
			affected.Start = min(affected.Start, owner.List.Line)
		}
	}
	next, err := snap.ReparseAffected(from, to, value, false, affected)
	if err != nil {
		return Edit{}, err
	}
	return b.focusEdit(c, next, from+len(value))
}

func (b Buffer) focusEdit(c Change, next *markdownedit.Snapshot, at int) (Edit, error) {
	e, err := b.diff(next.Source)
	if err != nil {
		return Edit{}, err
	}
	f := &protocol.Focus{}
	e.Focus = f
	if len(next.Blocks) == 0 {
		if strings.Trim(c.Text, "\n") == "" {
			f.Trailing = len(c.Text)
			f.Caret = f.Trailing
		}
		return e, nil
	}
	loc := markdownedit.NewLocator(next.Source)
	i := loc.BlockAt(at)
	if c.Text == "" {
		i = min(c.Index, len(next.Blocks)-1)
	}
	if i < 0 || i >= len(next.Blocks) {
		return Edit{}, ErrInvalidRange
	}
	row := displayBlock(next.Blocks[i])
	f.Index = i
	if c.Text != "" {
		f.Caret = min(len(row.Text), loc.SourceToVisible(i, at))
		if c.End == len(c.Text) && c.Start == c.End {
			f.Caret = len(row.Text)
		}
		if at > row.End && strings.HasSuffix(c.Text, "\n") {
			tail := e.Next[row.End:at]
			n := strings.Count(tail, "\n")
			continuation := b.Newline()
			if row.Kind == markdownedit.Quote {
				continuation += "> "
			}
			if n > 0 && tail == strings.Repeat(continuation, n) && len(row.Text)+n <= MaxInput {
				f.Trailing = n
				f.Caret = len(row.Text) + n
			}
		}
	}
	return e, nil
}

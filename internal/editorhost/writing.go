package editorhost

import (
	"regexp"
	"strconv"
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
	if block.Kind == markdownedit.ListItem && c.Trailing == 0 && strings.Contains(d.Text, "\n") {
		if block.Visible == "" && block.List != nil && listMarker.MatchString(d.Text) {
			// Pasting a whole list into a blank item already supplies its marker.
			d.Text = strings.TrimPrefix(d.Text, b.Source[block.List.Line:block.Start])
		}
		return b.listInput(c, from, to, d.Text)
	}
	container := block.Kind == markdownedit.Quote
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

// While a previous change is in flight, the native field can accumulate
// characters on both sides of Return. Split only after the first line has
// been applied so the command sees the actual item, including an empty one.
func (b Buffer) listInput(c Change, from, to int, text string) (Edit, error) {
	nl := b.Newline()
	src := []byte(b.Source)
	sel := editing.TextSelection(from, to)
	first, rest, _ := strings.Cut(text, "\n")
	// Pasted Markdown already includes its own list markers.
	if listMarker.MatchString(rest) {
		return b.writeText(c, from, to, editorcore.NormalizeMarkdownNewlines(text, nl))
	}
	if first != "" {
		r := command.InsertText(src, sel, first, nl)
		if r.Err != nil {
			return Edit{}, r.Err
		}
		src, sel = r.Snapshot.Source, r.Sel
	}
	return b.splitList(c, src, sel, rest)
}

func (b Buffer) splitList(c Change, src []byte, sel editing.Selection, rest string) (Edit, error) {
	nl := b.Newline()
	r := command.Split(src, sel, nl)
	for r.Err == nil && rest != "" {
		item, ok := splitItem(r.Snapshot, r.Sel.Head)
		if !ok {
			// Return on the outermost empty item has exited the list.
			r = command.InsertTextIn(r.Snapshot, r.Sel, rest, nl)
			break
		}
		if strings.HasPrefix(rest, "\n") && item.Visible == "" {
			r = command.Split(r.Snapshot.Source, r.Sel, nl)
			rest = rest[1:]
			continue
		}
		// Paste all the siblings as one edit. Re-parsing a whole document
		// for each line would make a large paste quadratic.
		// A blank line in a nested item outdents one level. Batch the
		// preceding siblings, then let Split handle the empty item.
		run, tail, exit := strings.Cut(rest, "\n\n")
		if exit && item.List.Depth > 0 {
			run += "\n"
		} else {
			run, exit = rest, false
		}
		body, err := listLines(r.Snapshot.Source, item, run, nl)
		if err != nil {
			return Edit{}, err
		}
		r = command.InsertTextIn(r.Snapshot, r.Sel, body, nl)
		if !exit || r.Err != nil {
			break
		}
		rest = "\n" + tail
	}
	if r.Err != nil {
		return Edit{}, r.Err
	}
	return b.focusEdit(c, r.Snapshot, r.Sel.Head)
}

var listMarker = regexp.MustCompile(`^[ \t]*(?:[-*+]|[0-9]{1,9}[.)])(?:[ \t]|$)`)

func splitItem(snapshot *markdownedit.Snapshot, at int) (markdownedit.Block, bool) {
	for _, item := range snapshot.Blocks {
		if item.List != nil && item.Start == at {
			return item, true
		}
	}
	return markdownedit.Block{}, false
}

func listLines(src []byte, item markdownedit.Block, text, nl string) (string, error) {
	if !strings.Contains(text, "\n") {
		return text, nil
	}
	m := item.List
	marker := string(src[m.Line:item.Start])
	number := m.Ordinal
	var out strings.Builder
	for {
		line, tail, more := strings.Cut(text, "\n")
		out.WriteString(line)
		if !more {
			return out.String(), nil
		}
		out.WriteString(nl)
		if tail != "" && (tail[0] == '\n' || listMarker.MatchString(tail)) {
			out.WriteString(tail)
			return out.String(), nil
		}
		if number >= 0 {
			number++
			if number > 999999999 {
				number = 1
			}
			delimiter := strings.TrimRight(string(src[m.Start:m.Content]), " \t")
			marker = string(src[m.Line:m.Start]) + strconv.Itoa(number) + delimiter[len(delimiter)-1:] + " " + string(src[m.Content:item.Start])
		}
		if out.Len()+len(marker) > MaxSnapshot {
			return "", ErrTooLarge
		}
		out.WriteString(marker)
		text = tail
	}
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
	// One field update can contain the end of the paragraph, the first
	// item and Return. Resolve the item by its source line, as the original
	// paragraph and the new list have different block indices.
	canStartList := len(snap.Blocks) == 0 || c.Index < len(snap.Blocks) && snap.Blocks[c.Index].Kind == markdownedit.Paragraph
	if canStartList && strings.Contains(value, "\n") {
		if cut, rest, ok := firstListBreak(b.Source[:from], value); ok {
			base, err := snap.ReparseAffected(from, to, value[:cut], false, affected)
			at := from + cut
			if err == nil {
				for _, item := range base.Blocks {
					if item.End == at && item.List != nil && item.Editable && item.Visible != "" {
						return b.splitList(c, base.Source, editing.TextSelection(at, at), rest)
					}
				}
			}
		}
	}
	next, err := snap.ReparseAffected(from, to, value, false, affected)
	if err != nil {
		return Edit{}, err
	}
	return b.focusEdit(c, next, from+len(value))
}

// firstListBreak looks only at new line breaks. The first changed line
// may start in the unchanged prefix. Keep the source offset in bytes even
// for CRLF, and let the existing list writer handle the remaining lines.
func firstListBreak(prefix, value string) (int, string, bool) {
	for start := 0; start < len(value); {
		line, rest, found := strings.Cut(value[start:], "\n")
		if !found {
			break
		}
		end := start + len(line)
		line = strings.TrimSuffix(line, "\r")
		if start == 0 {
			line = strings.TrimPrefix(prefix[strings.LastIndexByte(prefix, '\n')+1:], "\ufeff") + line
		}
		if listMarker.MatchString(line) {
			if listMarker.MatchString(rest) {
				break
			}
			return len(strings.TrimSuffix(value[:end], "\r")), editorcore.NormalizeMarkdownNewlines(rest, "\n"), true
		}
		start = end + 1
	}
	return 0, "", false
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
			// Exiting the only list item can consume Return without adding a newline.
			f.Trailing = strings.Count(e.Next[:at], "\n")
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

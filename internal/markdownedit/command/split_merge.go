package command

import (
	"bytes"
	"errors"
	"strings"
	"unicode/utf8"

	"markstack/internal/editing"
	"markstack/internal/markdownedit"
)

func Split(src []byte, sel Selection, newline string) Result {
	next, pos, err := prepare(src, sel, newline)
	if err != nil {
		return failure(sel, err)
	}
	at := pos.Head
	locator := markdownedit.NewLocator(next)
	var listPrefix string
	if i := locator.BlockAt(at); i >= 0 {
		b := locator.Blocks[i]
		if b.Kind == markdownedit.ListItem && b.Visible == "" && b.List != nil {
			if b.List.Depth > 0 && sel.Anchor == sel.Head {
				return Indent(src, sel, -1, newline)
			}
			patch, err := markdownedit.ExitEmptyList(next, b)
			if err != nil {
				return failure(sel, err)
			}
			caret := patch.Start + len(patch.Text)
			return finish(markdownedit.ParseSnapshot(src), sel, replacement(next, patch.Start, patch.End, patch.Text), editing.TextSelection(caret, caret), false)
		}
		if b.List != nil && b.Editable && at >= b.Start {
			listPrefix = nextListPrefix(next, b)
			if at == lineEnd(next, at) && i+1 < len(locator.Blocks) && locator.Blocks[i+1].List != nil && locator.Blocks[i+1].List.Parent == b.List.Line {
				for _, desc := range locator.Blocks[i+1:] {
					if desc.List == nil || desc.List.Depth <= b.List.Depth {
						break
					}
					if !desc.Editable {
						return failure(sel, markdownedit.ErrReadOnlyBlock)
					}
					at = lineEnd(next, desc.End)
				}
				text := newline + listPrefix
				caret := at + len(text)
				return finish(markdownedit.ParseSnapshot(src), sel, replacement(next, at, at, text), editing.TextSelection(caret, caret), false)
			}
		}
		if b.Kind == markdownedit.FencedCode && b.Code.Editable && at >= b.Code.Start && at <= b.Code.End {
			out := replacement(next, at, at, newline)
			return finish(markdownedit.ParseSnapshot(src), sel, out, editing.TextSelection(at+len(newline), at+len(newline)), false)
		}
	}
	for _, block := range locator.Blocks {
		for _, in := range block.Inlines {
			if in.MarkerOpen.End > in.MarkerOpen.Start && in.MarkerClose.End > in.MarkerClose.Start {
				if at == in.Content.Start {
					at = in.MarkerOpen.Start
				}
				if at == in.Content.End {
					at = in.MarkerClose.End
				}
			}
		}
	}
	start, end := lineStart(next, at), lineEnd(next, at)
	if prefix := headingPrefix(string(next[start:end])); prefix != "" && at == start+len(prefix) {
		at = start
	}
	if fence, ok := FenceTrigger(string(next[start:end])); ok && at == end {
		value := fence + newline + newline + closingFence(fence)
		caret := start + len(fence) + len(newline)
		return finish(markdownedit.ParseSnapshot(src), sel, replacement(next, start, end, value), editing.TextSelection(caret, caret), false)
	}
	// Split the content, then attach alignment/closing hashes to the left
	// heading before creating the following paragraph.
	for _, block := range locator.Blocks {
		if tail, ok := centeredTail(next, block); ok && at > tail.line && at >= tail.body && at <= tail.start {
			close, open := inlineEdges(next, at)
			value := close + string(next[tail.start:tail.end]) + newline + newline + open + string(next[at:tail.start])
			caret := at + len(close) + tail.end - tail.start + 2*len(newline) + len(open)
			next = replacement(next, at, tail.end, value)
			return finish(markdownedit.ParseSnapshot(src), sel, next, editing.TextSelection(caret, caret), false)
		}
	}
	prefix := containerPrefix(next, at, true)
	if listPrefix != "" {
		prefix = listPrefix
	}
	if prefix != "" {
		old := containerPrefix(next, at, false)
		if string(next[start:end]) == old || strings.TrimSpace(string(next[start:end])) == strings.TrimSpace(old) {
			value := ""
			if start > 0 {
				value = newline
			}
			next = replacement(next, start, end, value)
			at = start + len(value)
			return finish(markdownedit.ParseSnapshot(src), sel, next, editing.TextSelection(at, at), false)
		}
		trim := len(next[at:end]) - len(bytes.TrimLeft(next[at:end], " \t"))
		value := newline + prefix
		next = replacement(next, at, at+trim, value)
		at += len(value)
	} else {
		// At an empty gap a second Enter advances one blank line. At the beginning
		// of a block Enter creates a paragraph above and keeps the caret there.
		value := newline + newline
		if start == end {
			value = newline
		}
		caret := at + len(value)
		if at == start && start < end {
			caret = at
		}
		close, open := inlineEdges(next, at)
		value = close + value + open
		next = replacement(next, at, at, value)
		at = caret + len(close)
	}
	result := finish(markdownedit.ParseSnapshot(src), sel, next, editing.TextSelection(at, at), false)
	if result.Err == nil && strings.Contains(prefix, ">") && at <= len(next) && lineEnd(next, at) == at {
		result.Slot = &Slot{Kind: markdownedit.Quote, Start: at, End: at, Insert: newline + prefix}
	}
	return result
}
func inlineEdges(src []byte, at int) (string, string) {
	l := markdownedit.NewLocator(src)
	close, open := "", ""
	for _, b := range l.Blocks {
		for _, in := range b.Inlines {
			if at > in.Content.Start && at < in.Content.End && in.MarkerOpen.End > in.MarkerOpen.Start && in.MarkerClose.End > in.MarkerClose.Start {
				close = string(src[in.MarkerClose.Start:in.MarkerClose.End]) + close
				open += string(src[in.MarkerOpen.Start:in.MarkerOpen.End])
			}
		}
	}
	return close, open
}
func MergeBackward(src []byte, sel Selection, newline string) Result {
	return MergeBackwardIn(src, sel, newline, nil)
}

// MergeBackwardIn reuses a matching snapshot for an empty list boundary.
func MergeBackwardIn(src []byte, sel Selection, newline string, snapshot *markdownedit.Snapshot) Result {
	if err := valid(src, sel, newline); err != nil {
		return failure(sel, err)
	}
	if sel.Anchor != sel.Head || sel.Card >= 0 {
		return DeleteRange(src, sel, newline)
	}
	at := sel.Head
	if at == 0 {
		return Result{Sel: sel}
	}
	if r, ok := removeEmptyListItem(src, sel, snapshot); ok {
		return r
	}
	l := markdownedit.NewLocator(src)
	i := l.BlockAt(at)
	if i >= 0 {
		b := l.Blocks[i]
		if r, ok := deleteEmptyItem(src, sel, l.Blocks, i, nil); ok {
			return r
		}
		content := l.VisibleToSource(i, 0)
		if b.List != nil && at == content && !b.Task {
			return Indent(src, sel, -1, newline)
		}
		if at == content && i > 0 {
			prev := l.Blocks[i-1]
			a := prev.End
			for a > 0 && (src[a-1] == '\n' || src[a-1] == '\r') {
				a--
			}
			if a <= at {
				_, previousCentered := centeredTail(src, prev)
				_, currentCentered := centeredTail(src, b)
				if previousCentered || currentCentered {
					next, caret := deleteBytes(src, a, b.Start)
					return finish(markdownedit.ParseSnapshot(src), sel, next, editing.TextSelection(caret, caret), false)
				}
				next := replacement(src, a, at, "")
				return finish(markdownedit.ParseSnapshot(src), sel, next, editing.TextSelection(a, a), false)
			}
		}
		if at == content && b.Kind != markdownedit.Paragraph {
			return SetBlockKind(src, sel, markdownedit.Paragraph, 0, newline)
		}
	}
	a := at
	if at >= len(newline) && string(src[at-len(newline):at]) == newline {
		a = at - len(newline)
	} else {
		a = previousCluster(src, at)
	}
	return DeleteRange(src, editing.TextSelection(a, at), newline)
}
func previousCluster(src []byte, at int) int {
	// Selection.Validate uses the shared grapheme implementation. Find the last
	// valid boundary so emoji/combining sequences are deleted as a whole.
	p := at
	for p > 0 {
		_, n := utf8.DecodeLastRune(src[:p])
		p -= n
		if editing.TextSelection(p, p).Validate(string(src)) == nil {
			return p
		}
	}
	return 0
}
func nextCluster(src []byte, at int) int {
	p := at
	for p < len(src) {
		_, n := utf8.DecodeRune(src[p:])
		p += n
		if editing.TextSelection(p, p).Validate(string(src)) == nil {
			return p
		}
	}
	return len(src)
}

// MergeForward mirrors MergeBackward for TextDeleteForward at a block's end
// or before a grapheme cluster/newline.
func MergeForward(src []byte, sel Selection, newline string) Result {
	return MergeForwardIn(src, sel, newline, nil)
}

// MergeForwardIn reuses a matching snapshot for an empty list boundary.
func MergeForwardIn(src []byte, sel Selection, newline string, snapshot *markdownedit.Snapshot) Result {
	if err := valid(src, sel, newline); err != nil {
		return failure(sel, err)
	}
	if sel.Anchor != sel.Head || sel.Card >= 0 {
		return DeleteRange(src, sel, newline)
	}
	at := sel.Head
	if r, ok := removeEmptyListItem(src, sel, snapshot); ok {
		return r
	}
	l := markdownedit.NewLocator(src)
	i := l.BlockAt(at)
	if i >= 0 {
		b := l.Blocks[i]
		if r, ok := deleteEmptyItem(src, sel, l.Blocks, i, nil); ok {
			return r
		}
		if at >= len(src) {
			return Result{Sel: sel}
		}
		contentEnd := l.VisibleToSourceUpstream(i, len(b.Visible))
		if tail, ok := centeredTail(src, b); ok {
			contentEnd = tail.start
		}
		if at == contentEnd && i+1 < len(l.Blocks) {
			nextBlock := l.Blocks[i+1]
			if !nextBlock.Editable || nextBlock.IsCard() {
				return Result{Sel: sel}
			}
			nextContent := l.VisibleToSource(i+1, 0)
			if nextContent > at {
				_, prevCentered := centeredTail(src, b)
				_, nextCentered := centeredTail(src, nextBlock)
				if prevCentered || nextCentered {
					next, caret := deleteBytes(src, at, nextContent)
					return finish(markdownedit.ParseSnapshot(src), sel, next, editing.TextSelection(caret, caret), false)
				}
				mergeFrom := l.Spans[i].End
				for mergeFrom > at && (src[mergeFrom-1] == '\n' || src[mergeFrom-1] == '\r') {
					mergeFrom--
				}
				if mergeFrom < at {
					mergeFrom = at
				}
				next := replacement(src, mergeFrom, nextContent, "")
				caret := mergeFrom
				if mergeFrom > at {
					caret = at
				}
				return finish(markdownedit.ParseSnapshot(src), sel, next, editing.TextSelection(caret, caret), false)
			}
		}
	}
	b := at
	if strings.HasPrefix(string(src[at:]), newline) {
		b = at + len(newline)
	} else {
		b = nextCluster(src, at)
	}
	return DeleteRange(src, editing.TextSelection(at, b), newline)
}
func Indent(src []byte, sel Selection, dir int, newline string) Result {
	if err := valid(src, sel, newline); err != nil {
		return failure(sel, err)
	}
	if dir != 1 && dir != -1 {
		return failure(sel, errors.New("invalid indent direction"))
	}
	l := markdownedit.NewLocator(src)
	i := l.BlockAt(sel.Head)
	if i < 0 {
		return Result{Sel: sel}
	}
	block := l.Blocks[i]
	a, b := sel.Range()
	if block.List != nil && (a == b || a >= block.Start && b <= block.End) {
		if dir < 0 && block.List.Depth == 0 {
			return exitListItem(src, sel, block, newline)
		}
		if dir > 0 && block.Editable && block.List.Previous < 0 {
			// A first child cannot be indented under itself. A previous
			// sibling with a different delimiter may still be eligible.
			first := true
			for j := i - 1; j >= 0; j-- {
				m := l.Blocks[j].List
				if m == nil || m.Depth < block.List.Depth {
					break
				}
				if m.Parent == block.List.Parent {
					first = false
					break
				}
			}
			if first {
				return Result{Sel: sel}
			}
		}
		p, target, err := markdownedit.PatchListIndent(src, block, dir < 0)
		if err != nil {
			return failure(sel, err)
		}
		// The marker can change width. Anchor both ends to the relocated body.
		anchor := target + max(0, sel.Anchor-block.Start)
		head := target + max(0, sel.Head-block.Start)
		return finish(markdownedit.ParseSnapshot(src), sel, replacement(src, p.Start, p.End, p.Text), editing.TextSelection(anchor, head), false)
	}
	start := lineStart(src, a)
	end := lineEnd(src, b)
	var value strings.Builder
	deltaA, deltaB := 0, 0
	for at := start; at <= end && at < len(src); {
		stop := lineEnd(src, at)
		line := string(src[at:stop])
		change := 2
		if dir > 0 {
			for _, b := range l.Blocks {
				if tail, ok := centeredTail(src, b); ok && tail.line == at {
					change = min(2, max(0, 3-(len(line)-len(strings.TrimLeft(line, " ")))))
					break
				}
			}
			line = strings.Repeat(" ", change) + line
		} else {
			n := min(2, len(line)-len(strings.TrimLeft(line, " ")))
			line = line[n:]
			change = -n
		}
		if at <= a {
			deltaA += change
		}
		if at <= b {
			deltaB += change
		}
		value.WriteString(line)
		if stop >= end {
			break
		}
		value.WriteString(newline)
		at = stop + len(newline)
	}
	next := replacement(src, start, end, value.String())
	out := editing.TextSelection(a+deltaA, b+deltaB)
	if sel.Anchor > sel.Head {
		out.Anchor, out.Head = out.Head, out.Anchor
	}
	return finish(markdownedit.ParseSnapshot(src), sel, next, out, false)
}
func SetBlockKind(src []byte, sel Selection, k Kind, level int, newline string) Result {
	if err := valid(src, sel, newline); err != nil {
		return failure(sel, err)
	}
	prefix := ""
	switch k {
	case markdownedit.Paragraph:
	case markdownedit.Heading:
		if level < 1 || level > 6 {
			return failure(sel, errors.New("invalid heading level"))
		}
		prefix = strings.Repeat("#", level) + " "
	case markdownedit.Quote:
		prefix = "> "
	case markdownedit.ListItem:
		prefix = "- "
		if level == 1 {
			prefix = "1. "
		}
		if level == 2 {
			prefix = "- [ ] "
		}
	default:
		return failure(sel, errors.New("unsupported block kind"))
	}
	sel = centeredSelection(src, sel)
	a, b := sel.Range()
	start, end := lineStart(src, a), lineEnd(src, b)
	locator := markdownedit.NewLocator(src)
	var value strings.Builder
	deltaA, deltaB := 0, 0
	for at := start; at <= end; {
		stop := lineEnd(src, at)
		line := string(src[at:stop])
		old := headingPrefix(line)
		if old == "" {
			old = containerPrefix(src, at, false)
		}
		indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		insert := prefix
		if k == markdownedit.ListItem {
			insert = indent + prefix
		}
		removedFrom, removedTo := 0, 0
		if k != markdownedit.Heading {
			for _, block := range locator.Blocks {
				if tail, ok := centeredTail(src, block); ok && tail.line == at {
					line = line[:tail.start-at]
					removedFrom, removedTo = tail.start, tail.end
					break
				}
			}
		}
		line = insert + strings.TrimPrefix(line, old)
		change := len(insert) - len(old)
		if removedTo > removedFrom {
			if a >= removedTo {
				deltaA -= removedTo - removedFrom
			}
			if b >= removedTo {
				deltaB -= removedTo - removedFrom
			}
		}
		if at <= a {
			deltaA += change
		}
		if at <= b {
			deltaB += change
		}
		value.WriteString(line)
		if stop >= end {
			break
		}
		value.WriteString(newline)
		at = stop + len(newline)
	}
	next := replacement(src, start, end, value.String())
	out := editing.TextSelection(max(start, a+deltaA), max(start, b+deltaB))
	if sel.Anchor > sel.Head {
		out.Anchor, out.Head = out.Head, out.Anchor
	}
	return finish(markdownedit.ParseSnapshot(src), sel, next, out, false)
}

// Replacing text wholly inside one inline run preserves that run's markers.
// Cutting an empty range or spanning markers uses the structural repair path.
func inlineTextReplacement(src []byte, sel Selection) bool {
	a, b := sel.Range()
	if sel.Card >= 0 || sel.IsGap() || a == b || sel.Validate(string(src)) != nil {
		return false
	}
	if centeredSelection(src, sel) != sel {
		return false
	}
	contained := false
	for _, in := range markdownedit.ParseInlines(src) {
		if in.Content.Start <= a && b <= in.Content.End {
			contained = true
		}
		for _, marker := range []markdownedit.Span{in.MarkerOpen, in.MarkerClose} {
			if marker.End > marker.Start && a < marker.End && marker.Start < b {
				return false
			}
		}
	}
	return contained
}

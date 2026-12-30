// Package command turns source-coordinate Markdown edits into atomic patches.
// It has no UI, document, clipboard or history state. Newline is always explicit.

package command

import (
	"bytes"
	"errors"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"markstack/internal/editing"
	"markstack/internal/markdownedit"
)

type Patch = markdownedit.SourcePatch
type Selection = editing.Selection
type Kind = markdownedit.Kind

type Result struct {
	Patches           []Patch
	SourceEdits       []editing.SourceSliceEdit
	Sel               Selection
	Err               error
	Snapshot          *markdownedit.Snapshot
	Slot              *Slot
	UndoSlot          bool
	RemovedListMarker bool // An emptied row is not a new paragraph created by Enter.
}

func normalize(s, nl string) string {
	s = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u0085", "\n", "\u2028", "\n", "\u2029", "\n").Replace(s)
	return strings.ReplaceAll(s, "\n", nl)
}
func valid(src []byte, sel Selection, nl string) error {
	if nl != "\n" && nl != "\r\n" {
		return errors.New("invalid newline")
	}
	return sel.Validate(string(src))
}
func failure(sel Selection, err error) Result { return Result{Sel: sel, Err: err} }
func replacement(src []byte, a, b int, s string) []byte {
	v := make([]byte, 0, len(src)+len(s)-(b-a))
	v = append(v, src[:a]...)
	v = append(v, s...)
	return append(v, src[b:]...)
}

// Diff creates a single minimal patch on the original source, at UTF-8/CRLF
// boundaries. Composed deletion and insertion are committed as one Undo unit.
func Diff(before, after []byte) []Patch {
	a := 0
	for a < len(before) && a < len(after) && before[a] == after[a] {
		a++
	}
	for a > 0 && ((!boundary(before, a)) || !boundary(after, a)) {
		a--
	}
	b, c := len(before), len(after)
	for b > a && c > a && before[b-1] == after[c-1] {
		b--
		c--
	}
	for b < len(before) && c < len(after) && (!boundary(before, b) || !boundary(after, c)) {
		b++
		c++
	}
	if a == b && a == c {
		return nil
	}
	return []Patch{{Start: a, End: b, Text: string(after[a:c])}}
}
func boundary(s []byte, p int) bool {
	return p >= 0 && p <= len(s) && (p == len(s) || utf8.RuneStart(s[p])) && !(p > 0 && p < len(s) && s[p-1] == '\r' && s[p] == '\n')
}
func Apply(src []byte, patches []Patch) []byte {
	out := append([]byte(nil), src...)
	for i := len(patches) - 1; i >= 0; i-- {
		p := patches[i]
		out = replacement(out, p.Start, p.End, p.Text)
	}
	return out
}
func finish(snapshot *markdownedit.Snapshot, original Selection, next []byte, sel Selection, ordinary bool) Result {
	patches := Diff(snapshot.Source, next)
	if len(patches) == 0 {
		return Result{Sel: sel, Snapshot: snapshot}
	}
	return finishPatch(snapshot, original, next, patches[0], sel, ordinary, nil)
}

func finishPatch(snapshot *markdownedit.Snapshot, original Selection, next []byte, p Patch, sel Selection, ordinary bool, buffer *markdownedit.TypingBuffer) Result {
	patches := []Patch{p}
	affected := markdownedit.Span{Start: min(original.Anchor, original.Head, p.Start), End: max(original.Anchor, original.Head, p.End)}
	// Goldmark omits an empty trailing quote line from the old root span.
	// Inserting its first character extends that same quote, so include its
	// proven owner in the validation scope rather than treating it as distant.
	line := lineStart(snapshot.Source, p.Start)
	prefix := string(snapshot.Source[line:p.Start])
	if strings.TrimSpace(prefix) == ">" {
		for _, top := range snapshot.Skeleton {
			if top.Kind == "Blockquote" && top.Span.End == line {
				affected.Start = min(affected.Start, top.Span.Start)
			}
		}
	}
	var parsed *markdownedit.Snapshot
	var err error
	if ordinary && buffer != nil {
		parsed, err = buffer.Reparse(snapshot, p.Start, p.End, p.Text, affected)
	} else {
		parsed, err = snapshot.ReparseAffected(p.Start, p.End, p.Text, ordinary, affected)
	}
	if err != nil {
		return failure(original, err)
	}
	var selErr error
	if ordinary {
		selErr = sel.ValidateKnownUTF8Bytes(parsed.Source)
	} else {
		validateBuf := next
		if validateBuf == nil {
			validateBuf = parsed.Source
		}
		selErr = sel.Validate(string(validateBuf))
	}
	if selErr != nil {
		return failure(original, selErr)
	}
	return Result{Patches: patches, Sel: sel, Snapshot: parsed}
}
func prepare(src []byte, sel Selection, nl string) ([]byte, Selection, error) {
	if err := valid(src, sel, nl); err != nil {
		return nil, sel, err
	}
	sel = centeredSelection(src, sel)
	if sel.Anchor == sel.Head && sel.Card < 0 {
		return src, sel, nil
	}
	// Selection normalization is shared by input, paste and Enter.
	a, b := sel.Range()
	if sel.Card >= 0 {
		l := markdownedit.NewLocator(src)
		i := l.BlockAt(sel.Card)
		if i < 0 || l.Spans[i].Start != sel.Card {
			return nil, sel, errors.New("invalid card")
		}
		a, b = l.Spans[i].Start, l.Spans[i].End
		for _, top := range markdownedit.ParseSnapshot(src).Skeleton {
			if top.Span.Start == sel.Card {
				a, b = top.Span.Start, top.Span.End
				break
			}
		}
	}
	next, at := deleteBytes(src, a, b)
	return next, editing.TextSelection(at, at), nil
}
func deleteBytes(src []byte, a, b int) ([]byte, int) {
	if a == b {
		return bytes.Clone(src), a
	}
	prefix, suffix := "", ""
	l := markdownedit.NewLocator(src)
	var spans []markdownedit.InlineSpan
	for _, block := range l.Blocks {
		spans = append(spans, block.Inlines...)
	}
	// Only repair actual parser-proven paired markers adjacent to the selection;
	// never interpret marker-looking text in code, HTML or another block.
	sort.SliceStable(spans, func(i, j int) bool { return spans[i].Span.Start < spans[j].Span.Start })
	for _, in := range spans {
		if in.MarkerOpen.End <= in.MarkerOpen.Start || in.MarkerClose.End <= in.MarkerClose.Start {
			continue
		}
		if a <= in.Content.Start && b >= in.Content.End {
			a = min(a, in.MarkerOpen.Start)
			b = max(b, in.MarkerClose.End)
			continue
		}
		if a > in.Content.Start && a < in.Content.End && b >= in.MarkerClose.End {
			prefix = string(src[in.MarkerClose.Start:in.MarkerClose.End]) + prefix
		}
		if a <= in.MarkerOpen.Start && b > in.Content.Start && b < in.Content.End {
			suffix += string(src[in.MarkerOpen.Start:in.MarkerOpen.End])
		}
	}
	next := replacement(src, a, b, prefix+suffix)
	next = repairHeadingDeletion(src, next, l, a, b, len(prefix+suffix))
	return next, a + len(prefix)
}

func DeleteRange(src []byte, sel Selection, newline string) Result {
	if err := valid(src, sel, newline); err != nil {
		return failure(sel, err)
	}
	next, collapsed, err := prepare(src, sel, newline)
	if err != nil {
		return failure(sel, err)
	}
	return finish(markdownedit.ParseSnapshot(src), sel, next, collapsed, false)
}
func InsertText(src []byte, sel Selection, s, newline string) Result {
	return InsertTextIn(markdownedit.ParseSnapshot(src), sel, s, newline)
}
func InsertTextIn(snapshot *markdownedit.Snapshot, sel Selection, s, newline string) Result {
	return InsertTextBuffered(snapshot, sel, s, newline, nil)
}

// InsertTextBuffered is for a single editor consuming successive results.
// Use InsertTextIn when the returned snapshots must stay valid indefinitely.
func InsertTextBuffered(snapshot *markdownedit.Snapshot, sel Selection, s, newline string, buffer *markdownedit.TypingBuffer) Result {
	src := snapshot.Source
	const syntaxChars = "\r\n\u0085\u2028\u2029`~|#>*_-+=![]\\&<$"
	if (newline == "\n" || newline == "\r\n") && !strings.ContainsAny(s, syntaxChars) && sel.Card < 0 && !sel.IsGap() && utf8.ValidString(s) {
		a, b := sel.Range()
		if a >= 0 && b <= len(src) && !bytes.ContainsAny(src[a:b], syntaxChars) &&
			sel.ValidateKnownUTF8Bytes(src) == nil && snapshot.LocalBlockFastPath(a, b) {
			value := normalize(s, newline)
			return finishPatch(snapshot, sel, nil, Patch{Start: a, End: b, Text: value}, editing.TextSelection(a+len(value), a+len(value)), true, buffer)
		}
	}
	if err := valid(src, sel, newline); err != nil {
		return failure(sel, err)
	}
	if !utf8.ValidString(s) {
		return failure(sel, errors.New("invalid UTF-8 input"))
	}
	if strings.ContainsAny(s, "\r\n\u0085\u2028\u2029") {
		working, pos, err := prepare(src, sel, newline)
		if err != nil {
			return failure(sel, err)
		}
		for _, block := range markdownedit.Parse(working) {
			if tail, ok := centeredTail(working, block); ok && pos.Head >= tail.body && pos.Head <= tail.start {
				return InsertMarkdown(src, sel, s, newline)
			}
		}
	}
	if !strings.ContainsAny(s, "\r\n\u0085\u2028\u2029") && s != "" && inlineTextReplacement(src, sel) {
		a, b := sel.Range()
		value := normalize(s, newline)
		return finishPatch(snapshot, sel, replacement(src, a, b, value), Patch{Start: a, End: b, Text: value}, editing.TextSelection(a+len(value), a+len(value)), false, nil)
	}
	next, pos, err := prepare(src, sel, newline)
	if err != nil {
		return failure(sel, err)
	}
	s = normalize(s, newline)
	cardSuffix := 0
	if sel.Card >= 0 && s != "" && pos.Head < len(next) && bytes.HasPrefix(next[pos.Head:], []byte(newline)) && !bytes.HasPrefix(next[pos.Head:], []byte(newline+newline)) {
		s += newline
		cardSuffix = len(newline)
	}
	if pos.IsGap() {
		s = gapText(next, pos, s, newline)
	}
	at := pos.Head
	next = replacement(next, at, at, s)
	at += len(s) - cardSuffix
	if pos.Gap == editing.GapBeforeBlock && pos.Head < len(next)-len(s) {
		at -= 2 * len(newline)
	}
	return finish(snapshot, sel, next, editing.TextSelection(at, at), !strings.ContainsAny(s, "\r\n"))
}
func gapText(src []byte, sel Selection, s, nl string) string {
	if sel.Gap == editing.GapAfterBlock && sel.Head > 0 && !bytes.HasSuffix(src[:sel.Head], []byte(nl+nl)) {
		s = nl + nl + s
	}
	if sel.Gap == editing.GapBeforeBlock && sel.Head < len(src) {
		s += nl + nl
	}
	return s
}

func InsertMarkdown(src []byte, sel Selection, md, newline string) Result {
	if err := valid(src, sel, newline); err != nil {
		return failure(sel, err)
	}
	if !utf8.ValidString(md) {
		return failure(sel, errors.New("invalid UTF-8 clipboard"))
	}
	if !strings.ContainsAny(md, "\r\n\u0085\u2028\u2029") && md != "" && inlineTextReplacement(src, sel) {
		a, b := sel.Range()
		value := normalize(md, newline)
		return finish(markdownedit.ParseSnapshot(src), sel, replacement(src, a, b, value), editing.TextSelection(a+len(value), a+len(value)), false)
	}
	next, pos, err := prepare(src, sel, newline)
	if err != nil {
		return failure(sel, err)
	}
	md = closePastedFences(normalize(md, newline), newline)
	at := pos.Head
	inlineClose, inlineOpen := "", ""
	if strings.Contains(md, newline) {
		inlines := markdownedit.ParseInlines(next)
		// At a style edge, place whole paragraphs outside that style. Inside
		// a label/run, preserve the two original halves with paired markers.
		for pass := 0; pass < len(inlines); pass++ {
			changed := false
			for _, in := range inlines {
				if in.MarkerClose.End <= in.MarkerClose.Start {
					continue
				}
				if at == in.Content.Start {
					at = in.MarkerOpen.Start
					changed = true
				} else if at == in.Content.End {
					at = in.MarkerClose.End
					changed = true
				}
			}
			if !changed {
				break
			}
		}
		for _, in := range inlines {
			if in.Content.Start < at && at < in.Content.End && in.MarkerClose.End > in.MarkerClose.Start {
				inlineClose = string(next[in.MarkerClose.Start:in.MarkerClose.End]) + inlineClose
				inlineOpen += string(next[in.MarkerOpen.Start:in.MarkerOpen.End])
			}
		}
	}
	suffixLength := 0
	l := markdownedit.NewLocator(next)
	i := l.BlockAt(at)
	if i >= 0 && at >= l.Spans[i].Start && at <= l.Spans[i].End && !pos.IsGap() {
		block := l.Blocks[i]
		if block.Kind == markdownedit.FencedCode && block.Code.Editable && at >= block.Code.Start && at <= block.Code.End {
			return finish(markdownedit.ParseSnapshot(src), sel, replacement(next, at, at, md), editing.TextSelection(at+len(md), at+len(md)), false)
		}
		if block.Kind == markdownedit.Table {
			for _, cell := range block.Cells {
				if at >= cell.Start && at <= cell.End {
					md = strings.ReplaceAll(strings.ReplaceAll(md, "|", "\\|"), newline, "<br>")
					return finish(markdownedit.ParseSnapshot(src), sel, replacement(next, at, at, md), editing.TextSelection(at+len(md), at+len(md)), false)
				}
			}
		}
		if strings.Contains(md, newline) {
			prefix := containerPrefix(next, at, false)
			if prefix != "" {
				md = strings.ReplaceAll(md, newline, newline+prefix)
			} else {
				// Preserve the original heading on both halves of a multi-block paste.
				line := lineStart(next, at)
				heading := headingPrefix(string(next[line:at]))
				left, right := at > l.Spans[i].Start, at < block.End
				leftTail := ""
				if tail, ok := centeredTail(next, block); ok && left && at <= tail.start {
					leftTail = string(next[tail.start:tail.end])
					next = replacement(next, tail.start, tail.end, "")
					right = at < tail.start
				}
				if left {
					md = inlineClose + leftTail + newline + newline + md
				}
				if right {
					suffix := newline + newline + heading + inlineOpen
					md += suffix
					suffixLength = len(suffix)
				}
			}
		} else if at == l.Spans[i].Start && at < block.End && startsBlock(md) {
			md += newline + newline
			suffixLength = 2 * len(newline)
		}
	}
	if pos.IsGap() {
		md = gapText(next, pos, md, newline)
		if pos.Gap == editing.GapBeforeBlock && pos.Head < len(next) {
			suffixLength += 2 * len(newline)
		}
	}
	at += len(md) - suffixLength
	return finish(markdownedit.ParseSnapshot(src), sel, replacement(next, pos.Head, pos.Head, md), editing.TextSelection(at, at), false)
}
func startsBlock(s string) bool {
	return strings.HasPrefix(s, "# ") || strings.HasPrefix(s, "## ") || strings.HasPrefix(s, "- ") || strings.HasPrefix(s, "> ") || strings.HasPrefix(s, "```")
}
func lineStart(src []byte, at int) int {
	p := bytes.LastIndexByte(src[:at], '\n') + 1
	if p == 0 && bytes.HasPrefix(src, []byte("\xef\xbb\xbf")) {
		p = 3
	}
	return p
}
func lineEnd(src []byte, at int) int {
	if n := bytes.IndexByte(src[at:], '\n'); n >= 0 {
		at += n
		if at > 0 && src[at-1] == '\r' {
			at--
		}
		return at
	}
	return len(src)
}
func headingPrefix(s string) string {
	indent := len(s) - len(strings.TrimLeft(s, " "))
	if indent > 3 {
		return ""
	}
	n := indent
	for n < len(s) && s[n] == '#' {
		n++
	}
	if n > indent && n-indent <= 6 && n < len(s) && (s[n] == ' ' || s[n] == '\t') {
		return s[:n+1]
	}
	return ""
}
func containerPrefix(src []byte, at int, increment bool) string {
	s := string(src[lineStart(src, at):lineEnd(src, at)])
	prefix := ""
	for {
		spaces := len(s) - len(strings.TrimLeft(s, " \t"))
		prefix += s[:spaces]
		s = s[spaces:]
		if strings.HasPrefix(s, "> ") {
			prefix += "> "
			s = s[2:]
			continue
		}
		break
	}
	if len(s) >= 2 && strings.ContainsRune("-*+", rune(s[0])) && s[1] == ' ' {
		prefix += s[:2]
		s = s[2:]
	} else {
		n := 0
		for n < len(s) && s[n] >= '0' && s[n] <= '9' {
			n++
		}
		if n > 0 && n+1 < len(s) && (s[n] == '.' || s[n] == ')') && s[n+1] == ' ' {
			number, _ := strconv.Atoi(s[:n])
			if increment {
				prefix += strconv.Itoa(number+1) + s[n:n+2]
			} else {
				prefix += s[:n+2]
			}
			s = s[n+2:]
		}
	}
	if strings.HasPrefix(s, "[ ] ") || strings.HasPrefix(s, "[x] ") || strings.HasPrefix(s, "[X] ") {
		prefix += "[ ] "
	}
	return prefix
}

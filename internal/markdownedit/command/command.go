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
	Patches     []Patch
	SourceEdits []editing.SourceSliceEdit
	Sel         Selection
	Err         error
	Snapshot    *markdownedit.Snapshot
	Slot        *Slot
	UndoSlot    bool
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

func Split(src []byte, sel Selection, newline string) Result {
	next, pos, err := prepare(src, sel, newline)
	if err != nil {
		return failure(sel, err)
	}
	at := pos.Head
	locator := markdownedit.NewLocator(next)
	if i := locator.BlockAt(at); i >= 0 {
		b := locator.Blocks[i]
		if b.Kind == markdownedit.ListItem && b.Visible == "" && b.List != nil {
			patch, err := markdownedit.ExitEmptyList(next, b)
			if err != nil {
				return failure(sel, err)
			}
			caret := patch.Start + len(patch.Text)
			return finish(markdownedit.ParseSnapshot(src), sel, replacement(next, patch.Start, patch.End, patch.Text), editing.TextSelection(caret, caret), false)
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
	l := markdownedit.NewLocator(src)
	i := l.BlockAt(at)
	if i >= 0 {
		b := l.Blocks[i]
		content := l.VisibleToSource(i, 0)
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
	if err := valid(src, sel, newline); err != nil {
		return failure(sel, err)
	}
	if sel.Anchor != sel.Head || sel.Card >= 0 {
		return DeleteRange(src, sel, newline)
	}
	at := sel.Head
	if at >= len(src) {
		return Result{Sel: sel}
	}
	l := markdownedit.NewLocator(src)
	i := l.BlockAt(at)
	if i >= 0 {
		b := l.Blocks[i]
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

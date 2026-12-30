package command

import (
	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"strconv"
	"strings"
	"unicode/utf8"
)

func nextListPrefix(src []byte, b markdownedit.Block) string {
	m := b.List
	token := strings.TrimRight(string(src[m.Start:m.Content]), " \t")
	if m.Ordinal >= 0 {
		n := m.Ordinal + 1
		if n > 999999999 {
			n = 1
		}
		token = strconv.Itoa(n) + token[len(token)-1:]
	}
	prefix := string(src[m.Line:m.Start]) + token + " "
	if b.Task {
		prefix += "[ ] "
	}
	return prefix
}

func exitListItem(src []byte, sel Selection, b markdownedit.Block, nl string) Result {
	patch, body, err := markdownedit.PatchListExit(src, b, nl)
	if err != nil {
		return failure(sel, err)
	}
	shift := func(n int) int { return body + max(0, n-b.List.Content) }
	target := editing.TextSelection(shift(sel.Anchor), shift(sel.Head))
	r := finish(markdownedit.ParseSnapshot(src), sel, replacement(src, patch.Start, patch.End, patch.Text), target, false)
	r.RemovedListMarker = b.Visible == "" && r.Err == nil && len(r.Patches) != 0
	return r
}

// ListBreak inserts a Markdown hard break, keeping the continuation at the
// item's body column. The original caret is expressed in source bytes.
func ListBreak(src []byte, sel Selection, newline string) Result {
	if err := valid(src, sel, newline); err != nil {
		return failure(sel, err)
	}
	a, b := sel.Range()
	locator := markdownedit.NewLocator(src)
	index := locator.BlockAt(a)
	if index < 0 {
		return failure(sel, markdownedit.ErrReadOnlyBlock)
	}
	item := locator.Blocks[index]
	m := item.List
	if m == nil || !item.Editable || a < item.Start || b > item.End {
		return failure(sel, markdownedit.ErrReadOnlyBlock)
	}
	text := "  " + newline + strings.Repeat(" ", m.Content-m.Line)
	caret := a + len(text)
	return finish(markdownedit.ParseSnapshot(src), sel, replacement(src, a, b, text), editing.TextSelection(caret, caret), false)
}

// A trailing hard break has no text node until the first character is
// committed. Only bridge that empty slot if it parses back into its item.
func ContinueListBreak(source string, at int, value, nl string) (Result, bool) {
	if at < 0 || at > len(source) || value == "" || source[at:] != "" && !strings.HasPrefix(source[at:], nl) {
		return Result{}, false
	}
	line := strings.LastIndexByte(source[:at], '\n') + 1
	if at == line || strings.Trim(source[line:at], " ") != "" || !strings.HasSuffix(source[:line], "  "+nl) {
		return Result{}, false
	}
	if (nl != "\n" && nl != "\r\n") || !utf8.ValidString(value) || strings.ContainsAny(value, "\r\n") {
		return Result{}, false
	}
	src := []byte(source)
	before := editing.TextSelection(at, at)
	if valid(src, before, nl) != nil {
		return Result{}, false
	}
	snapshot := markdownedit.ParseSnapshot(src)
	// A blank continuation has no AST text yet. Anchor the validation
	// window to the preceding item only when its last physical line and
	// body column both match the continuation. Unrelated roots stay guarded.
	end := line - len(nl)
	for i, b := range snapshot.Blocks {
		m := b.List
		if m == nil || !b.Editable || m.Content-m.Line != at-line || b.End > end || b.End < m.Content || strings.Trim(source[b.End:end], " ") != "" {
			continue
		}
		next, err := snapshot.ReparseAffected(at, at, value, false, markdownedit.Span{Start: b.End, End: at})
		if err != nil || len(next.Blocks) != len(snapshot.Blocks) {
			return Result{}, false
		}
		item := next.Blocks[i]
		caret := editing.TextSelection(at+len(value), at+len(value))
		if item.List == nil || !item.Editable || item.List.Line != m.Line || item.List.Parent != m.Parent || item.List.Depth != m.Depth || item.End < caret.Head || !strings.HasSuffix(item.Visible, "\n"+value) || caret.ValidateKnownUTF8Bytes(next.Source) != nil {
			return Result{}, false
		}
		return Result{Snapshot: next, Sel: caret, Patches: []Patch{{Start: at, End: at, Text: value}}}, true
	}
	return Result{}, false
}

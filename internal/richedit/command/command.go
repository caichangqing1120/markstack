// Package command builds lossless HTML source patches. It owns no UI or history.
package command

import (
	"bytes"
	"html"
	"strings"
	"unicode/utf8"

	"markstack/internal/editing"
	"markstack/internal/richedit"
)

type Patch struct {
	Start, End int
	Text       string
}
type Result struct {
	Patches []Patch
	Sel     editing.Selection
	Err     error
}

func fail(err error) Result { return Result{Err: err} }
func Apply(src []byte, patches []Patch) []byte {
	out := append([]byte(nil), src...)
	for i := len(patches) - 1; i >= 0; i-- {
		p := patches[i]
		out = append(append(append([]byte(nil), out[:p.Start]...), p.Text...), out[p.End:]...)
	}
	return out
}
func Diff(a, b []byte) []Patch {
	start := 0
	for start < len(a) && start < len(b) && a[start] == b[start] {
		start++
	}
	boundary := func(v []byte, p int) bool {
		return (p == len(v) || utf8.RuneStart(v[p])) && !(p > 0 && p < len(v) && v[p-1] == '\r' && v[p] == '\n')
	}
	for start > 0 && (!boundary(a, start) || !boundary(b, start)) {
		start--
	}
	x, y := len(a), len(b)
	for x > start && y > start && a[x-1] == b[y-1] {
		x--
		y--
	}
	for x < len(a) && y < len(b) && (!boundary(a, x) || !boundary(b, y)) {
		x++
		y++
	}
	if start == x && start == y {
		return nil
	}
	return []Patch{{start, x, string(b[start:y])}}
}
func finish(src, next []byte, index, offset int, nl string) Result {
	if nl != "\n" && nl != "\r\n" {
		return fail(richedit.ErrReadOnlyLeaf)
	}
	doc := richedit.Parse(next)
	if index < 0 || index >= len(doc.Blocks) {
		return fail(richedit.ErrReadOnlyLeaf)
	}
	return finishBlock(src, next, doc.Blocks[index], offset, nl)
}

// Reuse a candidate parsed for validation; do not parse the same document
// again solely to translate the final caret.
func finishBlock(src, next []byte, block richedit.Block, offset int, nl string) Result {
	if nl != "\n" && nl != "\r\n" {
		return fail(richedit.ErrReadOnlyLeaf)
	}
	at, err := richedit.SourceOffset(next, block, offset)
	if err != nil {
		return fail(err)
	}
	sel := editing.TextSelection(at, at)
	if e := sel.Validate(string(next)); e != nil {
		return fail(e)
	}
	return Result{Patches: Diff(src, next), Sel: sel}
}
func normalized(s, nl string) string {
	return strings.ReplaceAll(strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u0085", "\n", "\u2028", "\n", "\u2029", "\n").Replace(s), "\n", nl)
}
func splice(src []byte, a, b int, value string) []byte {
	return append(append(append([]byte(nil), src[:a]...), value...), src[b:]...)
}
func blockAt(src []byte, index int) (richedit.Block, error) {
	d := richedit.Parse(src)
	if index < 0 || index >= len(d.Blocks) || d.Blocks[index].ReadOnly {
		return richedit.Block{}, richedit.ErrReadOnlyLeaf
	}
	return d.Blocks[index], nil
}

// ReplaceBlockRange changes decoded text across any number of text leaves.
func ReplaceBlockRange(src []byte, index, start, end int, value, nl string) Result {
	b, err := blockAt(src, index)
	if err != nil {
		return fail(err)
	}
	if start < 0 || end < start || end > len(b.Visible) || !utf8.ValidString(b.Visible[:start]) || !utf8.ValidString(b.Visible[:end]) || !utf8.ValidString(value) || strings.ContainsAny(value, "\x00\r\n") {
		return fail(richedit.ErrReadOnlyLeaf)
	}
	if b.Visible[start:end] == value {
		return finishBlock(src, src, b, start+len(value), nl)
	}
	var patches []Patch
	at := 0
	inserted := false
	for _, l := range b.Leaves {
		tail := at + len(l.Visible)
		if (end > at && start < tail) || (start == end && start >= at && start <= tail && !inserted) {
			isBreak := l.Visible == "\n" && strings.HasPrefix(strings.ToLower(string(src[l.Start:l.End])), "<br")
			if (!l.Editable && !isBreak) || l.ImageSource != "" {
				return fail(richedit.ErrReadOnlyLeaf)
			}
			a, z := max(0, start-at), min(len(l.Visible), end-at)
			raw := string(src[l.Start:l.End])
			x, ok := richedit.RawOffsetAtVisible(raw, l.Visible, a)
			y, ok2 := richedit.RawOffsetAtVisible(raw, l.Visible, z)
			if isBreak && a == 0 && z == 1 {
				x, y, ok, ok2 = 0, len(raw), true, true
			}
			if l.Visible == "" && strings.HasPrefix(strings.ToLower(raw), "<br") {
				x, y, ok, ok2 = 0, len(raw), true, true
			}
			if !ok || !ok2 {
				return fail(richedit.ErrReadOnlyLeaf)
			}
			text := ""
			if !inserted {
				text = html.EscapeString(value)
				inserted = true
			}
			patches = append(patches, Patch{l.Start + x, l.Start + y, text})
		}
		at = tail
	}
	if !inserted {
		if start != 0 || len(b.Leaves) != 0 || b.OpenEnd != b.CloseStart {
			return fail(richedit.ErrReadOnlyLeaf)
		}
		patches = []Patch{{b.OpenEnd, b.OpenEnd, html.EscapeString(value)}}
	}
	next := Apply(src, patches)
	candidate, e := blockAt(next, index)
	if e != nil {
		return fail(e)
	}
	cleaned := cleanBlockBodies(src, next, b, candidate)
	if !bytes.Equal(cleaned, next) {
		next = cleaned
		candidate, e = blockAt(next, index)
	}
	if e != nil || candidate.Visible != b.Visible[:start]+value+b.Visible[end:] {
		return fail(richedit.ErrReadOnlyLeaf)
	}
	return finishBlock(src, next, candidate, start+len(value), nl)
}

// DeleteRange merges editable sibling blocks and preserves their balanced
// prefix/suffix HTML. Container boundaries and comments are never eaten.
func DeleteRange(src []byte, first, start, last, end int, nl string) Result {
	if first == last {
		return ReplaceBlockRange(src, first, start, end, "", nl)
	}
	d := richedit.Parse(src)
	if first < 0 || last <= first || last >= len(d.Blocks) {
		return fail(richedit.ErrReadOnlyLeaf)
	}
	a, b := d.Blocks[first], d.Blocks[last]
	for i := first; i <= last; i++ {
		v := d.Blocks[i]
		if v.ReadOnly || v.Kind == richedit.TableCell || v.Kind == richedit.Code || v.Kind == richedit.Image || v.Kind == richedit.Unknown {
			return fail(richedit.ErrReadOnlyLeaf)
		}
		if v.Kind == richedit.ListItem && a.Kind != richedit.ListItem {
			return fail(richedit.ErrReadOnlyLeaf)
		}
		if i > first && (d.Blocks[i-1].End > v.Start || strings.TrimSpace(string(src[d.Blocks[i-1].End:v.Start])) != "") {
			return fail(richedit.ErrReadOnlyLeaf)
		}
	}
	left, _, err := richedit.InlineParts(src, a, start)
	if err != nil {
		return fail(err)
	}
	_, right, err := richedit.InlineParts(src, b, end)
	if err != nil {
		return fail(err)
	}
	inner := string(left) + string(right)
	if inner == "" {
		inner = "<br>"
	}
	next := splice(src, a.OpenEnd, b.End, inner+string(src[a.CloseStart:a.End]))
	next = cleanChangedBlock(src, next, first)
	return finish(src, next, first, start, nl)
}

func InsertHTMLMultiline(src []byte, first, start, last, end int, value, nl string) Result {
	if nl != "\n" && nl != "\r\n" || !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
		return fail(richedit.ErrReadOnlyLeaf)
	}
	original := src
	del := DeleteRange(src, first, start, last, end, nl)
	if del.Err != nil {
		return del
	}
	src = Apply(src, del.Patches)
	b, err := blockAt(src, first)
	if err != nil {
		return fail(err)
	}
	lines := strings.Split(normalized(value, "\n"), "\n")
	if len(lines) == 1 {
		r := ReplaceBlockRange(src, first, start, start, value, nl)
		if r.Err != nil {
			return r
		}
		r.Patches = Diff(original, Apply(src, r.Patches))
		return r
	}
	if b.Kind == richedit.TableCell {
		at, e := richedit.SourceOffset(src, b, start)
		if e != nil {
			return fail(e)
		}
		escaped := make([]string, len(lines))
		for i, l := range lines {
			escaped[i] = html.EscapeString(l)
		}
		tail := at
		if b.Visible == "" && len(b.Leaves) == 1 {
			at, tail = b.Leaves[0].Start, b.Leaves[0].End
		}
		next := splice(src, at, tail, strings.Join(escaped, "<br>"))
		return finish(original, next, first, start+len(strings.Join(lines, "\n")), nl)
	}
	if b.Kind != richedit.Paragraph && b.Kind != richedit.Heading && b.Kind != richedit.ListItem && b.Kind != richedit.Quote {
		return fail(richedit.ErrReadOnlyLeaf)
	}
	left, right, e := richedit.InlineParts(src, b, start)
	if e != nil {
		return fail(e)
	}
	tag := "p"
	close := string(src[b.CloseStart:b.End])
	open := string(src[b.Start:b.OpenEnd])
	if b.Kind == richedit.ListItem {
		tag = "li"
	}
	if b.Kind == richedit.Quote {
		tag = "blockquote"
	}
	var out strings.Builder
	out.WriteString(open)
	out.Write(left)
	out.WriteString(html.EscapeString(lines[0]))
	out.WriteString(close)
	for i := 1; i < len(lines); i++ {
		out.WriteString(nl)
		out.WriteString("<" + tag + ">")
		out.WriteString(html.EscapeString(lines[i]))
		if i == len(lines)-1 {
			out.Write(right)
		}
		out.WriteString("</" + tag + ">")
	}
	next := splice(src, b.Start, b.End, out.String())
	return finish(original, next, first+len(lines)-1, len(lines[len(lines)-1]), nl)
}
func Split(src []byte, first, start, last, end int, nl string) Result {
	// Existing splitter preserves the active inline style on both sides.
	del := DeleteRange(src, first, start, last, end, nl)
	if del.Err != nil {
		return del
	}
	next := Apply(src, del.Patches)
	b, e := blockAt(next, first)
	if e != nil {
		return fail(e)
	}
	var split []byte
	switch b.Kind {
	case richedit.Paragraph:
		split, e = richedit.SplitParagraph(next, b, start, nl)
	case richedit.ListItem:
		split, e = richedit.SplitListItem(next, b, start, nl)
	default:
		return InsertHTMLMultiline(src, first, start, last, end, "\n", nl)
	}
	if e != nil {
		return fail(e)
	}
	return finish(src, split, first+1, 0, nl)
}
func MergeBackward(src []byte, index int, nl string) Result {
	d := richedit.Parse(src)
	if index <= 0 || index >= len(d.Blocks) {
		return fail(richedit.ErrReadOnlyLeaf)
	}
	right := d.Blocks[index]
	tag := "p"
	if right.Kind == richedit.ListItem {
		tag = "li"
	}
	if !strings.EqualFold(string(src[right.Start:right.OpenEnd]), "<"+tag+">") {
		return fail(richedit.ErrReadOnlyLeaf)
	}
	// Keep the established coalescing behavior where it is provably safe.
	var next []byte
	var e error
	if d.Blocks[index].Kind == richedit.ListItem {
		next, e = richedit.MergeListItems(src, d, index-1, index)
	} else {
		next, e = richedit.MergeParagraphs(src, d, index-1, index)
	}
	if e == nil {
		return finish(src, next, index-1, len(d.Blocks[index-1].Visible), nl)
	}
	return DeleteRange(src, index-1, len(d.Blocks[index-1].Visible), index, 0, nl)
}
func InsertTableRow(src []byte, index int, nl string) Result {
	next, cell, e := richedit.InsertTableRow(src, richedit.Parse(src), index, nl)
	if e != nil {
		return fail(e)
	}
	return finish(src, next, cell, 0, nl)
}

// Preserve source bytes outside the changed block, including pre-existing
// empty tags. Only wrappers made empty by this command are removed.
func cleanChangedBlock(before, after []byte, index int) []byte {
	old, oe := blockAt(before, index)
	b, e := blockAt(after, index)
	if e != nil || oe != nil {
		return after
	}
	return cleanBlockBodies(before, after, old, b)
}
func cleanBlockBodies(before, after []byte, old, b richedit.Block) []byte {
	body := after[b.OpenEnd:b.CloseStart]
	body = removeEmpty(body, before[old.OpenEnd:old.CloseStart])
	if bytes.Equal(body, after[b.OpenEnd:b.CloseStart]) {
		return after
	}
	return splice(after, b.OpenEnd, b.CloseStart, string(body))
}

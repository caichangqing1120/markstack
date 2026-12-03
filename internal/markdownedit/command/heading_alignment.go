package command

import (
	"bytes"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownsyntax"
)

// A heading's alignment and optional closing hashes belong to the block, never
// to an inline run. Keep their original spelling when that heading survives.
type headingTail struct{ line, body, start, end int }

func centeredTail(src []byte, b markdownedit.Block) (headingTail, bool) {
	if b.Kind != markdownedit.Heading {
		return headingTail{}, false
	}
	line := lineStart(src, b.Start)
	end := lineEnd(src, b.Start)
	marker, _, ok := markdownsyntax.CenterHeadingMarkerRange(src, line, end)
	if !ok || marker < b.End {
		return headingTail{}, false
	}
	return headingTail{line, b.Start, b.End, end}, true
}
func centeredSelection(src []byte, sel Selection) Selection {
	if sel.IsGap() || sel.Card >= 0 || !bytes.Contains(src, []byte(markdownsyntax.CenterHeadingMarker)) {
		return sel
	}
	for _, b := range markdownedit.Parse(src) {
		tail, ok := centeredTail(src, b)
		if !ok {
			continue
		}
		if sel.Anchor > tail.start && sel.Anchor <= tail.end {
			sel.Anchor = tail.start
		}
		if sel.Head > tail.start && sel.Head <= tail.end {
			sel.Head = tail.start
		}
	}
	return sel
}

// Repair metadata outside the deleted range as well: removing a heading prefix
// removes its suffix, while joining into a surviving heading moves its suffix
// behind the joined content. Offsets are on the original source throughout.
func repairHeadingDeletion(src, next []byte, l *markdownedit.Locator, a, b, inserted int) []byte {
	var edits []Patch
	keep := ""
	for _, block := range l.Blocks {
		tail, ok := centeredTail(src, block)
		if !ok {
			continue
		}
		if a >= tail.body && a <= tail.start && b > tail.end {
			keep = string(src[tail.start:tail.end])
		} else if a <= tail.line && b > tail.line && b < tail.end {
			from := max(b, tail.start)
			edits = append(edits, Patch{Start: from - (b - a) + inserted, End: tail.end - (b - a) + inserted})
		}
	}
	next = Apply(next, edits)
	if keep != "" {
		end := lineEnd(next, a+inserted)
		next = replacement(next, end, end, keep)
	}
	return next
}

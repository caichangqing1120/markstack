package command

import (
	"bytes"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"markstack/internal/editing"
	"markstack/internal/markdownedit"
)

func changeInline(src []byte, sel Selection, target inlineStyle, set bool, color *inlineColorChange, nl string) Result {
	if err := valid(src, sel, nl); err != nil {
		return failure(sel, err)
	}
	a, b := sel.Range()
	if !bytes.ContainsAny(src[a:b], "\r\n") {
		return changeInlineSingle(src, sel, target, set, color, nl)
	}
	if sel.Card >= 0 || sel.IsGap() {
		return failure(sel, ErrInlineBoundary)
	}
	locator := markdownedit.NewLocator(src)
	var chunks []Selection
	for i, block := range locator.Blocks {
		if a >= block.End || b <= block.Start {
			continue
		}
		if block.HasRawInlineHTML || block.IsCard() || block.Kind != markdownedit.Paragraph && block.Kind != markdownedit.Heading && block.Kind != markdownedit.ListItem && block.Kind != markdownedit.Quote {
			return failure(sel, ErrInlineBoundary)
		}
		lo, hi := locator.SourceToVisible(i, max(a, block.Start)), locator.SourceToVisible(i, min(b, block.End))
		for start := 0; start < len(block.Visible); {
			end := len(block.Visible)
			if n := strings.IndexByte(block.Visible[start:], '\n'); n >= 0 {
				end = start + n
			}
			left, right := max(lo, start), min(hi, end)
			if left < right {
				x := max(a, locator.VisibleToSource(i, left))
				y := min(b, locator.VisibleToSourceUpstream(i, right))
				if x < y {
					chunks = append(chunks, editing.TextSelection(x, y))
				}
			}
			start = end + 1
		}
	}
	if len(chunks) == 0 {
		return Result{Sel: sel}
	}
	inlines := markdownedit.ParseInlines(src)
	allStyled := true
	if !set {
		for _, chunk := range chunks {
			allStyled = allStyled && inlineRangeHasStyle(src, chunk, target.kind, inlines)
		}
	}
	var patches []Patch
	first, last, shift := -1, -1, 0
	for _, chunk := range chunks {
		// Applying a mixed global selection adds the style to unstyled text;
		// a block already carrying it must not toggle off independently.
		result := Result{Sel: chunk}
		if set || allStyled || !inlineRangeHasStyle(src, chunk, target.kind, inlines) {
			result = changeInlineSingle(src, chunk, target, set || !allStyled, color, nl)
		}
		if result.Err != nil {
			return failure(sel, result.Err)
		}
		for _, patch := range result.Patches {
			// An inline crossing a soft line cannot be patched independently.
			// Refuse the whole command before any source transaction is applied.
			if bytes.ContainsAny(src[patch.Start:patch.End], "\r\n") || strings.ContainsAny(patch.Text, "\r\n") {
				return failure(sel, ErrInlineBoundary)
			}
			patches = append(patches, patch)
		}
		x, y := result.Sel.Range()
		if first < 0 {
			first = x + shift
		}
		last = y + shift
		for _, patch := range result.Patches {
			shift += len(patch.Text) - (patch.End - patch.Start)
		}
	}
	sort.Slice(patches, func(i, j int) bool { return patches[i].Start < patches[j].Start })
	for i := 1; i < len(patches); i++ {
		if patches[i-1].End > patches[i].Start {
			return failure(sel, ErrInlineBoundary)
		}
	}
	next := Apply(src, patches)
	resultSel := editing.TextSelection(first, last)
	resultSel.Affinity = sel.Affinity
	if sel.Anchor > sel.Head {
		resultSel.Anchor, resultSel.Head = resultSel.Head, resultSel.Anchor
	}
	if resultSel.Validate(string(next)) != nil {
		return failure(sel, ErrInlineBoundary)
	}
	candidate := markdownedit.NewLocator(next)
	if len(locator.Blocks) != len(candidate.Blocks) {
		return failure(sel, ErrInlineBoundary)
	}
	for i, block := range locator.Blocks {
		if block.Kind != candidate.Blocks[i].Kind || block.Visible != candidate.Blocks[i].Visible {
			return failure(sel, ErrInlineBoundary)
		}
	}
	return Result{Patches: patches, Sel: resultSel, Snapshot: markdownedit.ParseSnapshot(next)}
}

func inlineRangeHasStyle(src []byte, sel Selection, kind string, inlines []markdownedit.InlineSpan) bool {
	a, b := sel.Range()
	for x := a; x < b; {
		r, width := utf8.DecodeRune(src[x:b])
		y := x + width
		marker, styled := false, false
		for _, in := range inlines {
			marker = marker || x >= in.MarkerOpen.Start && y <= in.MarkerOpen.End || x >= in.MarkerClose.Start && y <= in.MarkerClose.End
			styled = styled || in.Kind == kind && x >= in.Content.Start && y <= in.Content.End
		}
		if !marker && !unicode.IsSpace(r) && !styled {
			return false
		}
		x = y
	}
	return true
}

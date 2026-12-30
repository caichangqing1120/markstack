package main

import (
	"github.com/vivaui/viva/gfx"

	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
)

// Restore a proven prose range as a visible multi-block selection. It retains
// the source range for formatting without weakening the existing deletion and
// clipboard boundary checks for encoded or nested styled text.
func restoreRenderedTextSelection(state *model, sel editing.Selection) bool {
	current := state.session.Current()
	if current == nil || sel.Card >= 0 || sel.IsGap() || sel.Validate(current.Text()) != nil {
		return false
	}
	a, b := sel.Range()
	if a == b {
		return false
	}
	locator := markdownedit.NewLocator([]byte(current.Text()))
	blocks := markdownedit.Parse([]byte(current.Text()))
	mapping := markdownview.Mapping(&state.parsed, blocks)
	first, last, firstOffset, lastOffset := -1, -1, 0, 0
	for row, mapped := range mapping {
		if mapped < 0 {
			continue
		}
		block := blocks[mapped]
		if block.End <= a || block.Start >= b {
			continue
		}
		if block.IsCard() || block.HasRawInlineHTML || block.Kind != markdownedit.Paragraph && block.Kind != markdownedit.Heading && block.Kind != markdownedit.Quote && block.Kind != markdownedit.ListItem {
			return false
		}
		index := locator.BlockAt(block.Start)
		if index < 0 || locator.Blocks[index].Visible != markdownview.Plain(&state.parsed, row) || last >= 0 && row != last+1 {
			return false
		}
		x, y := locator.SourceToVisible(index, max(a, block.Start)), locator.SourceToVisible(index, min(b, block.End))
		if x == y {
			continue
		}
		if first < 0 {
			first, firstOffset = row, x
		}
		last, lastOffset = row, y
	}
	if first < 0 || first == last {
		return false
	}
	selection := renderedSelection{active: true, documentID: current.ID, source: current.Text(), first: first, last: last,
		firstOffset: firstOffset, lastOffset: lastOffset, anchorIndex: first, anchorOffset: firstOffset, extentIndex: last}
	if sel.Anchor > sel.Head {
		selection.anchorIndex, selection.anchorOffset, selection.extentIndex = last, lastOffset, first
	}
	selection.refresh(&state.parsed, blocks, mapping)
	selection.sourceSelection = sel
	state.rich, state.table, state.codeBlock, state.selection = renderedEditor{}, tableEditor{}, codeBlockEditor{}, selection
	state.focusRequest = renderedSelectionID
	state.sourceLocation = nil
	state.invalidator.Invalidate()
	return true
}

// A selection can extend far beyond the viewport. Only use measured
// on-screen endpoints. A clipped first line places actions below the last.
func renderedFormatSelectionAnchor(state *model, canvas *gfx.Canvas) (gfx.Rect, float32, float32, bool) {
	sel, clip := state.selection, state.previewRect
	caret := func(index, off int) (gfx.Rect, bool) {
		if index < 0 || index >= len(state.preview.blocks) {
			return gfx.Rect{}, false
		}
		b := &state.preview.blocks[index]
		if b.folded || b.lazyPending || b.previewBlockContent == nil {
			return gfx.Rect{}, false
		}
		y := clip.Y + previewTopInset - state.previewScroll + b.top
		if y >= clip.Y+clip.Height || y+b.height <= clip.Y {
			return gfx.Rect{}, false
		}
		var r gfx.Rect
		var ok bool
		if len(b.technical) > 0 {
			r, ok = b.technicalCaret(canvas, off, false), true
		} else {
			r, ok = b.view.CaretAt(off)
		}
		return r, ok && contains(clip, gfx.Point{X: r.X, Y: r.Y})
	}
	first, start := caret(sel.first, sel.firstOffset)
	last, end := caret(sel.last, sel.lastOffset)
	if !start && !end {
		return gfx.Rect{}, 0, 0, false
	}
	if !start {
		return last, clip.Y, last.Y + last.Height, true
	}
	bottom := clip.Y + clip.Height
	if end {
		bottom = last.Y + last.Height
	}
	return first, first.Y, bottom, true
}

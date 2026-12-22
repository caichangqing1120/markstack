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

func renderedFormatSelectionAnchor(state *model, canvas *gfx.Canvas) (gfx.Rect, bool) {
	selection := state.selection
	if !selection.active || selection.first < 0 || selection.first >= len(state.preview.blocks) || selection.last >= len(state.preview.blocks) {
		return gfx.Rect{}, false
	}
	first, ok := state.preview.blocks[selection.first].view.CaretAt(selection.firstOffset)
	last, lastOK := state.preview.blocks[selection.last].view.CaretAt(selection.lastOffset)
	if !ok || !lastOK {
		return gfx.Rect{}, false
	}
	if !contains(state.previewRect, gfx.Point{X: first.X, Y: first.Y}) {
		first = last
	}
	return first, contains(state.previewRect, gfx.Point{X: first.X, Y: first.Y})
}

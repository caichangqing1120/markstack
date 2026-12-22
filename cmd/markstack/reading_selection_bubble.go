package main

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/editing"
	"markstack/internal/icons"
	"markstack/internal/markdownedit"
)

var readingBubbleButtons = controlTree.Sub(page, controlTree.Name("reading-selection-bubble"))

func readingBubbleVisible(state *model) bool {
	return readingSelectionValid(&state.reading, state.mode, state.session.Current()) && !state.reading.Selection.Empty() && !state.reading.Dragging &&
		!hasBlockingOverlay(state) && !state.find.open && !state.chrome.linkOpen && state.pendingCompositionFocus().IsZero()
}

func runReadingBubbleAction(state *model, action int) gfx.EventResult {
	if !readingBubbleVisible(state) {
		return gfx.EventResult{}
	}
	if action == 0 {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: readModeID, ClipboardText: state.preview.readingSelectedText(&state.reading, &state.parsed)}
	}
	current := state.session.Current()
	if current.ReadOnly() {
		return gfx.EventResult{Handled: true}
	}
	highlight := readingHighlight(&state.reading)
	locator := markdownedit.NewLocator([]byte(current.Text()))
	first := locator.BlockAt(state.parsed.Blocks[highlight.first].Start)
	last := locator.BlockAt(state.parsed.Blocks[highlight.last].Start)
	if first < 0 || last < first {
		return gfx.EventResult{Handled: true}
	}
	a, b := locator.Spans[first].Start, locator.Spans[last].End
	prose := true
	for index := first; index <= last; index++ {
		block := locator.Blocks[index]
		if block.IsCard() || block.HasRawInlineHTML || block.Kind != markdownedit.Paragraph && block.Kind != markdownedit.Heading && block.Kind != markdownedit.Quote && block.Kind != markdownedit.ListItem {
			prose = false
		}
	}
	if prose {
		a = locator.VisibleToSource(first, highlight.firstOffset)
		b = locator.VisibleToSourceUpstream(last, highlight.lastOffset)
	}
	sel := editing.TextSelection(a, b)
	anchor, focus := state.reading.Selection.Anchor, state.reading.Selection.Focus
	if anchor.Surface > focus.Surface || anchor.Surface == focus.Surface && anchor.Offset > focus.Offset {
		sel.Anchor, sel.Head = sel.Head, sel.Anchor
	}
	state.cmdReg().setViewMode(renderedMode)
	state.parseEditableMarkdown(current.Text())
	if prose && (restoreRenderedTextSelection(state, sel) || state.restoreMarkdownCommandCaret(sel)) {
		state.invalidator.Invalidate()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	state.revealSourceLocation(a, b, state.local("已定位所选内容原文", "Located the selected source"))
	state.invalidator.Invalidate()
	return gfx.EventResult{Handled: true, Repaint: true, Focus: blockDrawerInputID}
}

func onReadingBubbleKey(state *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
	index, control := event.Target.In(readingBubbleButtons)
	if !control || !readingBubbleVisible(state) || event.Release || event.Key != gfx.KeyEnter && event.Key != gfx.KeySpace {
		return gfx.EventResult{}, false
	}
	return runReadingBubbleAction(state, index), true
}

func paintReadingSelectionBubble(state *model, canvas *gfx.Canvas, palette colors) {
	if !readingBubbleVisible(state) || state.preview.readingSelectedText(&state.reading, &state.parsed) == "" {
		return
	}
	highlight := readingHighlight(&state.reading)
	if highlight.first < 0 || highlight.last >= len(state.preview.blocks) {
		return
	}
	clip := state.previewRect
	first, last := state.preview.blocks[highlight.first], state.preview.blocks[highlight.last]
	top := clip.Y + previewTopInset - state.previewScroll + first.top
	bottom := clip.Y + previewTopInset - state.previewScroll + last.top + last.height
	const width, height = float32(194), selectionBubbleHeight
	if clip.Width < width+8 {
		return
	}
	y := top - height - 6
	coveringHeading := false
	if highlight.first > 0 {
		previous := state.preview.blocks[highlight.first-1]
		previousBottom := clip.Y + previewTopInset - state.previewScroll + previous.top + previous.height
		coveringHeading = previous.kind == markdown.Heading && y < previousBottom
	}
	if y < clip.Y+2 || coveringHeading {
		y = bottom + 6
	}
	if y+height > clip.Y+clip.Height {
		return
	}
	x := clip.X + (clip.Width-width)/2
	box := ui.Rect{X: x, Y: y, Width: width, Height: height}
	canvas.PushLayer(layerSelectionToolbar)
	defer canvas.PopLayer()
	paintSelectionCapsuleSurface(canvas, palette, box)
	paintStyledButton(canvas, readingBubbleButtons.At(0), state.local("复制", "Copy"), "", icons.Copy, ui.Rect{X: x + 5, Y: y + 5, Width: 74, Height: 28}, btnGhost, false, false, palette, func() {
		result := runReadingBubbleAction(state, 0)
		if result.Handled {
			if err := vivaapp.SetClipboardText(result.ClipboardText); err != nil {
				state.message = err.Error()
			}
		}
	})
	canvas.Fill(ui.Rect{X: x + 84, Y: y + 10, Width: 1, Height: 18}, palette.border)
	paintStyledButton(canvas, readingBubbleButtons.At(1), state.local("进入编辑", "Edit"), "", icons.Pencil, ui.Rect{X: x + 90, Y: y + 5, Width: 99, Height: 28}, btnGhost, false, state.session.Current().ReadOnly(), palette, func() { runReadingBubbleAction(state, 1) })
}

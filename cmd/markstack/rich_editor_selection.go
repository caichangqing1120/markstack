package main

import (
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/markdownedit"
)

func (rich *renderedEditor) OffsetAt(point ui.Point) (int, bool) {
	rich.linkContinuePending = false
	rich.linkContinueSourceEnd = 0
	offset, ok := rich.offsetAt(point)
	if ok {
		visibleEnd := len(strings.TrimRight(rich.block.Visible, " "))
		if rich.mixed && visibleEnd < len(rich.block.Visible) && offset == visibleEnd {
			offset = len(rich.block.Visible)
		}
		if _, composing := rich.input.Composition(); !composing {
			primaryPoint := rich.placeCaret && point.X == rich.clickX && point.Y == rich.clickY ||
				point.X == rich.dragAnchorX && point.Y == rich.dragAnchorY && (rich.dragAnchorX != 0 || rich.dragAnchorY != 0)
			rich.linkOutside = primaryPoint && rich.outsideStandaloneLink(point, offset)
		}
		rich.caretByte, rich.caretUpstream, rich.caretFromPointer = offset, rich.upstreamAt(point, offset), true
	}
	return offset, ok
}

func (rich *renderedEditor) outsideStandaloneLink(point ui.Point, offset int) bool {
	if !rich.block.StandaloneLink() || rich.input == nil || rich.wrapCanvas == nil || len(rich.inlineSpans) != 1 ||
		rich.input.String() != rich.block.Visible || offset != len(rich.block.Visible) {
		return false
	}
	selection := rich.input.Selection()
	if selection.Start != selection.End {
		return false
	}
	caret, ok := rich.caretBoundsAt(offset, false)
	textEnd := rich.wrapX + rich.wrapCanvas.TextWidthStyle(rich.inlineSpans[0].Text, renderedSpanStyle(rich.inlineSpans[0], rich.wrapSize))
	return ok && point.Y >= caret.Y && point.Y < caret.Y+caret.Height &&
		point.X > max(caret.X, textEnd)+2 && point.X <= caret.X+rich.wrapSize*2
}

func (rich *renderedEditor) SelectionContains(point gfx.Point, startByte, endByte int) bool {
	if rich.input == nil || rich.wrapCanvas == nil || startByte < 0 || endByte > len(rich.input.String()) || startByte >= endByte {
		return false
	}
	if rich.mixed {
		return rich.mixedSelectionContains(point, startByte, endByte)
	}
	value := rich.input.String()
	for rowIndex, row := range rich.wrapRows {
		if row.Start < 0 || row.End > len(value) || row.Start > row.End {
			return false
		}
		if endByte <= row.Start || startByte >= row.End {
			continue
		}
		for _, span := range rich.wrapCanvas.TextSelection(nil, value[row.Start:row.End], rich.wrapSize, rich.wrapWeight,
			max(startByte, row.Start)-row.Start, min(endByte, row.End)-row.Start) {
			bounds := gfx.Rect{
				X: rich.wrapX + span.X, Y: rich.wrapY + float32(rowIndex)*rich.wrapLineHeight,
				Width: span.Width, Height: min(rich.wrapLineHeight, rich.wrapSize*1.4),
			}
			if contains(bounds, point) {
				return true
			}
		}
	}
	return false
}

func (rich *renderedEditor) mixedSelectionContains(point gfx.Point, startByte, endByte int) bool {
	if rich.preview == nil || rich.index < 0 || rich.index >= len(rich.preview.blocks) {
		return false
	}
	block := &rich.preview.blocks[rich.index]
	if block.technicalEditable {
		for _, run := range block.technical {
			if run.scene.Width > 0 {
				continue
			}
			from := max(0, startByte-run.start)
			to := min(len(run.text), endByte-run.start)
			if from >= to {
				continue
			}
			for _, span := range rich.wrapCanvas.TextSelectionStyle(nil, run.text, run.style, from, to) {
				bounds := gfx.Rect{
					X:     block.technicalOrigin.X + run.bounds.X + span.X,
					Y:     block.technicalOrigin.Y + run.rowTop,
					Width: span.Width, Height: run.rowHeight,
				}
				if contains(bounds, point) {
					return true
				}
			}
		}
		return false
	}
	if !rich.selectionPainted || block.view.TextLen() != len(rich.input.String()) {
		return false
	}
	color := gfx.Color{Red: 0.31, Green: 0.67, Blue: 0.19, Alpha: 1}
	canvas := &rich.preview.markedCanvas
	canvas.Reset()
	rich.preview.markedMeasure.canvas = rich.wrapCanvas
	canvas.SetTextEngine(&rich.preview.markedMeasure)
	block.view.Paint(canvas, components.MarkdownPaint{
		X: rich.selectionPaintX, Y: rich.selectionPaintY,
		Look:      components.MarkdownLook{Selection: color},
		Selection: base.TextRange{Anchor: startByte, Focus: endByte},
	})
	for _, rectangle := range canvas.Rectangles() {
		if rectangle.Color == color && contains(rectangle.Bounds, point) {
			return true
		}
	}
	return false
}

func (rich *renderedEditor) offsetAt(point ui.Point) (int, bool) {
	if rich.mixed && rich.preview != nil && rich.index >= 0 && rich.index < len(rich.preview.blocks) {
		block := &rich.preview.blocks[rich.index]
		if block.technicalEditable && rich.wrapCanvas != nil {
			return block.technicalOffsetAt(rich.wrapCanvas, point), true
		}
		if offset, ok := block.view.OffsetAt(point); ok {
			return offset, true
		}
	}
	if rich.mixed && !rich.wrapped && rich.wrapCanvas != nil {
		position := point.X - rich.wrapX
		offset := 0
		for _, span := range rich.inlineSpans {
			style := renderedSpanStyle(span, rich.wrapSize)
			width := rich.wrapCanvas.TextWidthStyle(span.Text, style)
			if position <= width {
				return offset + rich.wrapCanvas.TextOffsetAtStyle(span.Text, style, position), true
			}
			position -= width
			offset += len(span.Text)
		}
		return offset, true
	}
	if rich.wrapCanvas == nil || len(rich.wrapRows) == 0 {
		return 0, false
	}
	rowIndex := max(0, min(int((point.Y-rich.wrapY)/rich.wrapLineHeight), len(rich.wrapRows)-1))
	row := rich.wrapRows[rowIndex]
	value := rich.input.String()
	return row.Start + rich.wrapCanvas.TextOffsetAt(value[row.Start:row.End], rich.wrapSize, rich.wrapWeight, point.X-rich.wrapX), true
}

func (rich *renderedEditor) CaretBounds() (ui.Rect, bool) {
	if rich.input == nil {
		return ui.Rect{}, false
	}
	offset := byteOffsetOfRune(rich.input.String(), rich.input.Caret())
	return rich.caretBoundsAt(offset, rich.caretUpstream && rich.caretByte == offset)
}

func (rich *renderedEditor) caretBoundsAt(offset int, upstream bool) (ui.Rect, bool) {
	height := rich.wrapSize * 1.4
	if rich.wrapLineHeight > 0 {
		height = min(height, rich.wrapLineHeight)
	}
	if rich.mixed && rich.preview != nil && rich.index >= 0 && rich.index < len(rich.preview.blocks) {
		block := &rich.preview.blocks[rich.index]
		if block.technicalEditable && rich.wrapCanvas != nil {
			return block.technicalCaret(rich.wrapCanvas, offset, upstream), true
		}
		if upstream {
			if caret, ok := rich.preview.CaretAtUpstream(rich.wrapCanvas, rich.index, rich.input.String(), offset); ok {
				return caret, true
			}
		}
		if caret, ok := block.view.CaretAt(offset); ok {
			return caret, true
		}
	}
	if rich.mixed && !rich.wrapped && rich.wrapCanvas != nil {
		caret := offset
		x := rich.wrapX
		for _, span := range rich.inlineSpans {
			end := min(caret, len(span.Text))
			x += rich.wrapCanvas.TextWidthStyle(span.Text[:end], renderedSpanStyle(span, rich.wrapSize))
			caret -= end
		}
		return ui.Rect{X: x, Y: rich.wrapY, Width: 1, Height: height}, true
	}
	if rich.wrapCanvas == nil {
		return ui.Rect{}, false
	}
	if len(rich.wrapRows) == 0 {
		return ui.Rect{X: rich.wrapX, Y: rich.wrapY, Width: 1, Height: height}, true
	}
	value := rich.input.String()
	index := rich.caretRow(offset, upstream)
	row := rich.wrapRows[index]
	position := min(offset, row.End)
	x := rich.wrapX + rich.wrapCanvas.TextCaret(value[row.Start:row.End], rich.wrapSize, rich.wrapWeight, position-row.Start)
	return ui.Rect{X: x, Y: rich.wrapY + float32(index)*rich.wrapLineHeight, Width: 1, Height: height}, true
}

func (rich *renderedEditor) caretRow(offset int, upstream bool) int {
	for index := len(rich.wrapRows) - 1; index >= 0; index-- {
		row := rich.wrapRows[index]
		if offset < row.Start || upstream && index > 0 && offset == row.Start && rich.wrapRows[index-1].End == offset {
			continue
		}
		return index
	}
	return 0
}

func (rich *renderedEditor) upstreamAt(point ui.Point, offset int) bool {
	value := rich.input.String()
	if offset <= 0 || offset > len(value) {
		return false
	}
	caret, ok := rich.caretBoundsAt(offset, false)
	previous, previousOK := rich.caretBoundsAt(gfx.GraphemeStart(value, offset-1), false)
	return ok && previousOK && caret.Y > previous.Y && point.Y < caret.Y
}

type renderedSelection struct {
	sourceSelection markdownedit.Selection
	locator         *markdownedit.Locator
	projection      []markdownedit.Span
	active          bool
	editable        bool
	documentID      int
	source          string
	start, end      int
	prefix          string
	suffix          string
	visible         string
	first, last     int
	anchorIndex     int
	anchorOffset    int
	anchorVirtual   *renderedVirtualState
	firstOffset     int
	lastOffset      int
	placeExtent     bool
	clickX          float32
	clickY          float32
	extentIndex     int
	history         renderedHistory
	historyPosition int
}

func (state *model) selectRendered(index int) gfx.EventResult {
	current := state.session.Current()
	if !state.rich.active || index < 0 || index >= len(state.parsed.Blocks) || current == nil {
		return gfx.EventResult{}
	}
	if _, composing := state.rich.input.Composition(); composing {
		return gfx.EventResult{Handled: true}
	}
	blocks := markdownedit.Parse([]byte(current.Text()))
	mapping := renderedMapping(&state.parsed, blocks)
	first, last := min(index, state.rich.index), max(index, state.rich.index)
	anchor := byteOffsetOfRune(state.rich.input.String(), state.rich.input.Caret())
	selection := renderedSelection{sourceSelection: markdownedit.Selection{Affinity: markdownedit.AffinityFromUpstream(state.rich.caretUpstream), Card: -1}, active: true, documentID: current.ID, source: current.Text(), first: first, last: last, anchorIndex: state.rich.index, anchorOffset: anchor, extentIndex: index}
	if state.virtualParagraphNeedsPlaceholder() && state.rich.block.Kind == markdownedit.Paragraph {
		selection.anchorVirtual = state.rich.virtualState()
	}
	if state.rich.documentID == current.ID && state.rich.source == current.Text() {
		// The input editor is about to be discarded. Sample its native units
		// through the same identity-checked handoff as source or tab changes so
		// the selection carries the groups instead of losing them.
		selection.history, selection.historyPosition = state.renderedHistorySnapshot(current)
	}
	if selection.anchorVirtual != nil {
		selection.setVirtualExtent(index, &state.parsed)
	} else if index > state.rich.index {
		selection.firstOffset, selection.lastOffset = anchor, len(renderedPlain(&state.parsed, last))
	} else {
		selection.firstOffset, selection.lastOffset = 0, anchor
	}
	selection.refresh(&state.parsed, blocks, mapping)
	state.selection = selection
	state.rich = renderedEditor{}
	return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedSelectionID}
}

func (state *model) selectRenderedAt(index int, x, y float32) gfx.EventResult {
	result := state.selectRendered(index)
	if state.selection.active {
		state.selection.placeExtent = true
		state.selection.clickX = x
		state.selection.clickY = y
		state.selection.extentIndex = index
	}
	return result
}

func (state *model) renderedRowAt(y float32) int {
	base := state.previewRect.Y + previewTopInset - state.previewScroll
	for index, block := range state.preview.blocks {
		top := base + block.top
		if y >= top && y < top+block.height {
			return index
		}
	}
	return -1
}

func (state *model) extendRenderedSelection(index int) gfx.EventResult {
	selection := &state.selection
	if index < 0 || index >= len(state.parsed.Blocks) {
		return gfx.EventResult{Handled: true}
	}
	if index == selection.anchorIndex && selection.anchorVirtual == nil {
		return state.collapseRenderedSelection()
	}
	current := state.session.Current()
	blocks := markdownedit.Parse([]byte(current.Text()))
	mapping := renderedMapping(&state.parsed, blocks)
	if selection.anchorVirtual != nil {
		selection.setVirtualExtent(index, &state.parsed)
	} else {
		first, last := min(selection.anchorIndex, index), max(selection.anchorIndex, index)
		selection.first, selection.last, selection.extentIndex = first, last, index
		if selection.anchorIndex == first {
			selection.firstOffset, selection.lastOffset = selection.anchorOffset, len(renderedPlain(&state.parsed, last))
		} else {
			selection.firstOffset, selection.lastOffset = 0, selection.anchorOffset
		}
	}
	selection.refresh(&state.parsed, blocks, mapping)
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (state *model) collapseRenderedSelection() gfx.EventResult {
	selection := state.selection
	current := state.session.Current()
	if !selection.active || current == nil || current.ID != selection.documentID || current.Text() != selection.source {
		return gfx.EventResult{Handled: true}
	}
	if selection.anchorVirtual != nil {
		if state.restoreRenderedStructureView(selection.anchorIndex, 0, selection.anchorVirtual) {
			state.selection = renderedSelection{}
			state.rich.renderedHistory, state.rich.sourceHistoryOffset = selection.history, selection.historyPosition
			state.rich.trimHistory(current)
			return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
		}
		return gfx.EventResult{Handled: true}
	}
	if selection.anchorIndex < 0 || selection.anchorIndex >= len(state.parsed.Blocks) {
		return gfx.EventResult{Handled: true}
	}
	result := state.activateRendered(selection.anchorIndex)
	if state.rich.active {
		visible := state.rich.input.String()
		if selection.anchorOffset >= 0 && selection.anchorOffset <= len(visible) && utf8.ValidString(visible[:selection.anchorOffset]) {
			state.rich.input.MoveTo(utf8.RuneCountInString(visible[:selection.anchorOffset]), false)
		}
		state.rich.renderedHistory = selection.history
		state.rich.sourceHistoryOffset = selection.historyPosition
		state.rich.trimHistory(current)
	} else {
		state.selection = renderedSelection{}
	}
	return result
}

func renderedVisibleOffset(document *markdown.Document, index, offset int) bool {
	if index < 0 || index >= len(document.Blocks) || offset < 0 {
		return false
	}
	visible := renderedPlain(document, index)
	return offset <= len(visible) && utf8.ValidString(visible[:offset])
}

func (selection *renderedSelection) setVirtualExtent(index int, document *markdown.Document) {
	selection.first, selection.last, selection.extentIndex = min(index, selection.anchorIndex), max(index, selection.anchorIndex-1), index
	selection.firstOffset, selection.lastOffset = 0, len(renderedPlain(document, selection.last))
}

func (selection *renderedSelection) refresh(document *markdown.Document, blocks []markdownedit.Block, mapping []int) {
	locator := markdownedit.NewLocator([]byte(selection.source))
	selection.locator = locator
	selection.projection = make([]markdownedit.Span, len(document.Blocks))
	for i, r := range document.Blocks {
		selection.projection[i] = markdownedit.Span{Start: r.Start, End: r.End}
	}

	point := func(index, offset int, upstream bool) int {
		if index < 0 || index >= len(document.Blocks) {
			return 0
		}
		r := document.Blocks[index]
		b := locator.BlockAt(r.Start)
		if b >= 0 {
			if upstream {
				return locator.VisibleToSourceUpstream(b, offset)
			}
			return locator.VisibleToSource(b, offset)
		}
		return r.Start
	}
	from := point(selection.first, selection.firstOffset, false)
	to := point(selection.last, selection.lastOffset, true)
	up := selection.sourceSelection.Affinity
	if selection.anchorIndex <= selection.extentIndex {
		selection.sourceSelection = markdownedit.Selection{Anchor: from, Head: to, Affinity: up, Card: -1}
	} else {
		selection.sourceSelection = markdownedit.Selection{Anchor: to, Head: from, Affinity: up, Card: -1}
	}

	if selection.anchorVirtual != nil {
		selection.sourceSelection.Anchor = selection.anchorVirtual.start
	}

	if selection.first < 0 || selection.last < selection.first || selection.last >= len(document.Blocks) {
		selection.start, selection.end, selection.prefix, selection.suffix, selection.visible, selection.editable = 0, 0, "", "", "", false
		return
	}
	hiddenEdge := !renderedVisibleOffset(document, selection.first, selection.firstOffset) ||
		!renderedVisibleOffset(document, selection.last, selection.lastOffset) ||
		selection.anchorVirtual == nil && !renderedVisibleOffset(document, selection.anchorIndex, selection.anchorOffset)
	if hiddenEdge {
		selection.start, selection.end, selection.prefix, selection.suffix, selection.editable = 0, 0, "", "", false
	} else {
		selection.start, selection.end, selection.prefix, selection.suffix, selection.editable = renderedSelectionSourceRange([]byte(selection.source), blocks, mapping, selection.first, selection.last, selection.firstOffset, selection.lastOffset)
	}
	if anchor := selection.anchorVirtual; anchor != nil && selection.editable {
		if selection.extentIndex >= selection.anchorIndex {
			if anchor.start < 0 || anchor.start > selection.start || strings.Trim(selection.source[anchor.start:selection.start], " \t\r\n") != "" {
				selection.editable = false
			} else {
				selection.start, selection.prefix = anchor.start, ""
			}
		} else if anchor.start < selection.end || anchor.start > len(selection.source) || strings.Trim(selection.source[selection.end:anchor.start], " \t\r\n") != "" {
			selection.editable = false
		} else {
			selection.end, selection.suffix = anchor.start, ""
		}
	}
	var visible strings.Builder
	if selection.anchorVirtual != nil && selection.extentIndex >= selection.anchorIndex {
		visible.WriteByte('\n')
	}
	for row := selection.first; row <= selection.last; row++ {
		if row > selection.first {
			visible.WriteByte('\n')
		}
		value := renderedPlain(document, row)
		start, end := 0, len(value)
		if row == selection.first {
			start = selection.firstOffset
		}
		if row == selection.last {
			end = selection.lastOffset
		}
		start, end = min(max(start, 0), len(value)), min(max(end, 0), len(value))
		if end < start {
			end = start
		}
		visible.WriteString(value[start:end])
	}
	if selection.anchorVirtual != nil && selection.extentIndex < selection.anchorIndex {
		visible.WriteByte('\n')
	}
	selection.visible = visible.String()
}

func (state *model) finishRenderedSelection(selection renderedSelection, inserted string) gfx.EventResult {
	state.selection = renderedSelection{}
	current := state.session.Current()
	if current == nil || !renderedVisibleOffset(&state.parsed, selection.first, selection.firstOffset) ||
		!renderedVisibleOffset(&state.parsed, selection.last, selection.lastOffset) ||
		selection.anchorVirtual == nil && !renderedVisibleOffset(&state.parsed, selection.anchorIndex, selection.anchorOffset) {
		state.message = "选区无法安全定位；请核对文档并手动切源码模式处理"
		state.focusRequest = renderedModeID
		return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedModeID}
	}
	if !strings.ContainsAny(inserted, "\r\n") {
		beforeCaret := 0
		if selection.anchorVirtual == nil {
			anchor := renderedPlain(&state.parsed, selection.anchorIndex)
			beforeCaret = utf8.RuneCountInString(anchor[:selection.anchorOffset])
		}
		first := renderedPlain(&state.parsed, selection.first)
		visiblePrefix := first[:selection.firstOffset] + inserted
		position := selection.start + len(selection.prefix) + len(inserted)
		source := current.Text()
		state.parseEditableMarkdown(source)
		if inserted == "" && selection.prefix == "" && selection.suffix == "" && len(state.parsed.Blocks) == 0 && strings.Trim(source, "\r\n") == "" && position >= 0 && position <= len(source) {
			state.rich = renderedEditor{
				active: true, virtual: true, documentID: current.ID, source: source,
				input: text.NewEditor(""), block: markdownedit.Block{Kind: markdownedit.Paragraph},
				virtualStart: position, virtualEnd: len(source), virtualSuffix: source[position:],
			}
			state.rememberRenderedStructure(selection.history, selection.historyPosition, selection.source, selection.anchorIndex, beforeCaret, selection.anchorVirtual)
			return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
		}
		if inserted == "" && selection.prefix == "" && selection.suffix == "" && selection.anchorVirtual != nil {
			index := 0
			for _, block := range state.parsed.Blocks {
				if block.Start < position {
					index++
				}
			}
			state.rich = renderedEditor{
				documentID: current.ID, source: source,
				emptyTarget: &renderedEmptyTarget{index: index, start: position, end: position},
			}
			state.restoreRenderedEmptyTarget(current)
			if state.rich.active {
				state.rememberRenderedStructure(selection.history, selection.historyPosition, selection.source, selection.anchorIndex, beforeCaret, selection.anchorVirtual)
				return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
			}
		}
		blocks := markdownedit.Parse([]byte(source))
		for index, sourceIndex := range renderedMapping(&state.parsed, blocks) {
			if sourceIndex < 0 {
				continue
			}
			block := blocks[sourceIndex]
			if position < block.Start || position > block.End || !strings.HasPrefix(block.Visible, visiblePrefix) {
				continue
			}
			result := state.activateRendered(index)
			if state.rich.active {
				caret := utf8.RuneCountInString(visiblePrefix)
				state.rich.input.MoveTo(caret, false)
				state.rememberRenderedStructure(selection.history, selection.historyPosition, selection.source, selection.anchorIndex, beforeCaret, selection.anchorVirtual)
				return result
			}
		}
	}
	state.specialHistorySourceFallback()
	return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedModeID}
}

func renderedSelectionSourceRange(source []byte, blocks []markdownedit.Block, mapping []int, first, last, firstOffset, lastOffset int) (int, int, string, string, bool) {
	if first < 0 || last >= len(mapping) || mapping[first] < 0 {
		return 0, 0, "", "", false
	}
	for row := first; row <= last; row++ {
		index := mapping[row]
		if index < 0 || index != mapping[first]+row-first || blocks[index].IsCard() {
			return 0, 0, "", "", false
		}
	}
	start, startErr := markdownedit.CrossBlockEdgeAt(source, blocks[mapping[first]], firstOffset, false)
	end, endErr := markdownedit.CrossBlockEdgeAt(source, blocks[mapping[last]], lastOffset, true)
	if startErr != nil || endErr != nil || start.Offset > end.Offset {
		return 0, 0, "", "", false
	}
	selection := markdownedit.TextSelection(start.Offset, end.Offset)
	from, to := selection.Range()
	return from, to, start.Retain, end.Retain, true
}

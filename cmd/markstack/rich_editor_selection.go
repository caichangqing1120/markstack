package main

import (
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
)

func (rich *renderedEditor) OffsetAt(point ui.Point) (int, bool) {
	rich.linkTail.continuePending = false
	rich.linkTail.continueSourceEnd = 0
	offset, ok := rich.offsetAt(point)
	if ok && (rich.input == nil || offset < 0 || offset > len(rich.input.String())) {
		return 0, false
	}
	if ok {
		visibleEnd := len(strings.TrimRight(rich.block.Visible, " "))
		if rich.wrapCache.mixed && visibleEnd < len(rich.block.Visible) && offset == visibleEnd {
			offset = len(rich.block.Visible)
		}
		if _, composing := rich.input.Composition(); !composing {
			rich.caretState.inlineExit = 0
			rich.caretState.exitByEnd = false
			primaryPoint := rich.placeCaret && point.X == rich.clickX && point.Y == rich.clickY ||
				point.X == rich.caretState.dragAnchorX && point.Y == rich.caretState.dragAnchorY && (rich.caretState.dragAnchorX != 0 || rich.caretState.dragAnchorY != 0)
			rich.linkTail.outside = primaryPoint && rich.outsideStandaloneLink(point, offset)
			// Activating a row enters its style. Once editing, clicking
			// anywhere past the last glyph leaves that style.
			if !rich.placeCaret && offset == len(rich.block.Visible) {
				if caret, ok := rich.caretBoundsAt(offset, false); ok && point.X > caret.X+2 && point.Y >= caret.Y && point.Y < caret.Y+caret.Height {
					leaveTrailingFormat(rich, offset)
				}
			}
		}
		rich.caretByte, rich.caretState.upstream, rich.caretState.fromPointer = offset, rich.upstreamAt(point, offset), true
	}
	return offset, ok
}

func (rich *renderedEditor) outsideStandaloneLink(point ui.Point, offset int) bool {
	if !rich.block.StandaloneLink() || rich.input == nil || rich.wrapCanvas == nil || len(rich.wrapCache.inlineSpans) != 1 ||
		rich.input.String() != rich.block.Visible || offset != len(rich.block.Visible) {
		return false
	}
	selection := rich.input.Selection()
	if selection.Start != selection.End {
		return false
	}
	caret, ok := rich.caretBoundsAt(offset, false)
	textEnd := rich.wrapCache.x + rich.wrapCanvas.TextWidthStyle(rich.wrapCache.inlineSpans[0].Text, renderedSpanStyle(rich.wrapCache.inlineSpans[0], rich.wrapSize, rich.face))
	return ok && point.Y >= caret.Y && point.Y < caret.Y+caret.Height &&
		point.X > max(caret.X, textEnd)+2 && point.X <= caret.X+rich.wrapSize*2
}

func (rich *renderedEditor) SelectionContains(point gfx.Point, startByte, endByte int) bool {
	if rich.input == nil || rich.wrapCanvas == nil || startByte < 0 || endByte > len(rich.input.String()) || startByte >= endByte {
		return false
	}
	if rich.markers != nil {
		v := rich.markers
		a, b := v.ViewAt(startByte, false), v.ViewAt(endByte, true)
		for _, run := range v.layout.technical {
			from, to := max(a, run.start)-run.start, min(b, run.start+len(run.text))-run.start
			if from >= to {
				continue
			}
			for _, span := range rich.wrapCanvas.TextSelectionStyle(nil, run.text, run.style, from, to) {
				if contains(gfx.Rect{X: v.layout.technicalOrigin.X + run.bounds.X + span.X, Y: v.layout.technicalOrigin.Y + run.rowTop, Width: span.Width, Height: run.rowHeight}, point) {
					return true
				}
			}
		}
		return false
	}
	if rich.wrapCache.mixed {
		return rich.mixedSelectionContains(point, startByte, endByte)
	}
	value := rich.input.String()
	for rowIndex, row := range rich.wrapCache.rows {
		if row.Start < 0 || row.End > len(value) || row.Start > row.End {
			return false
		}
		if endByte <= row.Start || startByte >= row.End {
			continue
		}
		for _, span := range rich.wrapCanvas.TextSelectionStyle(nil, value[row.Start:row.End], rich.wrapTextStyle(),
			max(startByte, row.Start)-row.Start, min(endByte, row.End)-row.Start) {
			bounds := gfx.Rect{
				X: rich.wrapCache.x + rich.rowOffset(rowIndex) + span.X, Y: rich.wrapCache.y + float32(rowIndex)*rich.wrapCache.lineHeight,
				Width: span.Width, Height: min(rich.wrapCache.lineHeight, rich.wrapSize*1.4),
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
	if !rich.wrapCache.selectionPainted || block.view.TextLen() != len(rich.input.String()) {
		return false
	}
	color := gfx.Color{Red: 0.31, Green: 0.67, Blue: 0.19, Alpha: 1}
	canvas := &rich.preview.reuse.markedCanvas
	canvas.Reset()
	rich.preview.reuse.markedMeasure.Canvas = rich.wrapCanvas
	canvas.SetTextEngine(&rich.preview.reuse.markedMeasure)
	block.view.Paint(canvas, components.MarkdownPaint{
		X: rich.wrapCache.selectionPaintX, Y: rich.wrapCache.selectionPaintY,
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
	if rich.markers != nil {
		return rich.markerOffset(point)
	}
	if rich.wrapCache.mixed && rich.preview != nil && rich.index >= 0 && rich.index < len(rich.preview.blocks) {
		block := &rich.preview.blocks[rich.index]
		if block.technicalEditable && rich.wrapCanvas != nil {
			return block.technicalOffsetAt(rich.wrapCanvas, point), true
		}
		if offset, ok := block.view.OffsetAt(point); ok {
			return offset, true
		}
	}
	if rich.wrapCache.mixed && !rich.wrapped && rich.wrapCanvas != nil {
		position := point.X - rich.wrapCache.x
		offset := 0
		for _, span := range rich.wrapCache.inlineSpans {
			style := renderedSpanStyle(span, rich.wrapSize, rich.face)
			width := rich.wrapCanvas.TextWidthStyle(span.Text, style)
			if position <= width {
				return offset + rich.wrapCanvas.TextOffsetAtStyle(span.Text, style, position), true
			}
			position -= width
			offset += len(span.Text)
		}
		return offset, true
	}
	if rich.wrapCanvas == nil || len(rich.wrapCache.rows) == 0 {
		return 0, false
	}
	rowIndex := max(0, min(int((point.Y-rich.wrapCache.y)/rich.wrapCache.lineHeight), len(rich.wrapCache.rows)-1))
	row := rich.wrapCache.rows[rowIndex]
	value := rich.input.String()
	return row.Start + rich.wrapCanvas.TextOffsetAtStyle(value[row.Start:row.End], rich.wrapTextStyle(), point.X-rich.wrapCache.x-rich.rowOffset(rowIndex)), true
}

func (rich *renderedEditor) CaretBounds() (ui.Rect, bool) {
	if rich.input == nil {
		return ui.Rect{}, false
	}
	offset := byteOffsetOfRune(rich.input.String(), rich.input.Caret())
	return rich.caretBoundsAt(offset, rich.caretState.upstream && rich.caretByte == offset)
}

func (rich *renderedEditor) caretBoundsAt(offset int, upstream bool) (ui.Rect, bool) {
	if rich.markers != nil {
		return rich.markerCaret(offset, upstream)
	}
	height := rich.wrapSize * 1.4
	if rich.wrapCache.lineHeight > 0 {
		height = min(height, rich.wrapCache.lineHeight)
	}
	if rich.wrapCache.mixed && rich.preview != nil && rich.index >= 0 && rich.index < len(rich.preview.blocks) {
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
	if rich.wrapCache.mixed && !rich.wrapped && rich.wrapCanvas != nil {
		caret := offset
		x := rich.wrapCache.x
		for _, span := range rich.wrapCache.inlineSpans {
			end := min(caret, len(span.Text))
			x += rich.wrapCanvas.TextWidthStyle(span.Text[:end], renderedSpanStyle(span, rich.wrapSize, rich.face))
			caret -= end
		}
		return ui.Rect{X: x, Y: rich.wrapCache.y, Width: 1, Height: height}, true
	}
	if rich.wrapCanvas == nil {
		return ui.Rect{}, false
	}
	if len(rich.wrapCache.rows) == 0 {
		return ui.Rect{X: rich.wrapCache.x, Y: rich.wrapCache.y, Width: 1, Height: height}, true
	}
	value := rich.input.String()
	index := rich.caretRow(offset, upstream)
	row := rich.wrapCache.rows[index]
	if row.Start < 0 || row.End > len(value) || row.Start > row.End {
		return ui.Rect{}, false
	}
	position := min(offset, row.End)
	x := rich.wrapCache.x + rich.rowOffset(index) + rich.wrapCanvas.TextCaretStyle(value[row.Start:row.End], rich.wrapTextStyle(), position-row.Start)
	return ui.Rect{X: x, Y: rich.wrapCache.y + float32(index)*rich.wrapCache.lineHeight, Width: 1, Height: height}, true
}

func (rich *renderedEditor) caretRow(offset int, upstream bool) int {
	for index := len(rich.wrapCache.rows) - 1; index >= 0; index-- {
		row := rich.wrapCache.rows[index]
		if offset < row.Start || upstream && index > 0 && offset == row.Start && rich.wrapCache.rows[index-1].End == offset {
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
	tableText       *tableTextSelection
	tableDrag       *tableSelectionDrag
	drag            *renderedTextDrag
	wholeDocument   bool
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
	anchorVirtual   *markdownview.VirtualBlock
	firstOffset     int
	lastOffset      int
	placeExtent     bool
	clickX          float32
	clickY          float32
	extentIndex     int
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
	mapping := markdownview.Mapping(&state.parsed, blocks)
	first, last := min(index, state.rich.index), max(index, state.rich.index)
	anchor := byteOffsetOfRune(state.rich.input.String(), state.rich.input.Caret())
	selection := renderedSelection{sourceSelection: markdownedit.Selection{Affinity: markdownedit.AffinityFromUpstream(state.rich.caretState.upstream), Card: -1}, active: true, documentID: current.ID, source: current.Text(), first: first, last: last, anchorIndex: state.rich.index, anchorOffset: anchor, extentIndex: index}
	if state.rich.needsPlaceholder(&state.parsed) && state.rich.block.Kind == markdownedit.Paragraph {
		selection.anchorVirtual = state.rich.virtualState()
	}
	if selection.anchorVirtual != nil {
		selection.setVirtualExtent(index, &state.parsed)
	} else if index > state.rich.index {
		selection.firstOffset, selection.lastOffset = anchor, len(markdownview.Plain(&state.parsed, last))
	} else {
		selection.firstOffset, selection.lastOffset = 0, anchor
	}
	selection.refresh(&state.parsed, blocks, mapping)
	if !(activeSurfaceController{state: state}).ActivateExclusive(surfaceSelection) {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	state.selection = selection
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

func (view *previewView) rowAt(y, base float32) int {
	for index, block := range view.blocks {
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
	mapping := markdownview.Mapping(&state.parsed, blocks)
	if selection.anchorVirtual != nil {
		selection.setVirtualExtent(index, &state.parsed)
	} else {
		first, last := min(selection.anchorIndex, index), max(selection.anchorIndex, index)
		selection.first, selection.last, selection.extentIndex = first, last, index
		if selection.anchorIndex == first {
			selection.firstOffset, selection.lastOffset = selection.anchorOffset, len(markdownview.Plain(&state.parsed, last))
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
	} else {
		state.selection = renderedSelection{}
	}
	return result
}

func (selection *renderedSelection) setVirtualExtent(index int, document *markdown.Document) {
	selection.first, selection.last, selection.extentIndex = min(index, selection.anchorIndex), max(index, selection.anchorIndex-1), index
	selection.firstOffset, selection.lastOffset = 0, len(markdownview.Plain(document, selection.last))
}

func (selection *renderedSelection) refresh(document *markdown.Document, blocks []markdownedit.Block, mapping []int) {
	if selection.locator == nil || selection.drag == nil {
		selection.locator = markdownedit.NewLocator([]byte(selection.source))
		selection.projection = markdownview.SelectionSpans(document, selection.locator)
	}
	if selection.refreshTableText(document, blocks, mapping) {
		return
	}
	selection.tableText = nil

	r := markdownview.SelectionRange{
		First: selection.first, Last: selection.last, From: selection.firstOffset, To: selection.lastOffset,
		Anchor: selection.anchorIndex, AnchorOffset: selection.anchorOffset, Extent: selection.extentIndex, Virtual: selection.anchorVirtual,
	}
	result := r.Project(document, selection.locator, selection.projection, selection.source, blocks, mapping)
	result.Selection.Affinity = selection.sourceSelection.Affinity
	selection.sourceSelection = result.Selection
	selection.start, selection.end, selection.prefix, selection.suffix = result.Start, result.End, result.Prefix, result.Suffix
	selection.visible, selection.editable = result.Visible, result.Editable
}

// renderedTextPoint uses the same geometry for the initial press and every drag
// endpoint, including blank markers and wrapped, styled list bodies.
func (s *model) renderedTextPoint(row int, p gfx.Point) (int, bool) {
	if row < 0 || row >= len(s.preview.blocks) || row >= len(s.parsed.Blocks) {
		return 0, false
	}
	block := &s.preview.blocks[row]
	if block.folded || block.lazyPending {
		return 0, false
	}
	if s.rich.active && row == s.rich.index && s.rich.input != nil && !s.rich.virtualBlock.literal {
		if v, ok := s.rich.offsetAt(p); ok {
			return v, true
		}
	}
	if len(block.technical) > 0 && s.preview.reuse.readingCanvas != nil {
		return block.technicalOffsetAt(s.preview.reuse.readingCanvas, p), true
	}
	if v, ok := block.view.OffsetAt(p); ok {
		return v, true
	}
	if markdownview.Plain(&s.parsed, row) == "" {
		return 0, true
	}
	if pt, ok := s.readingSelectionPoint(p); ok && pt.Surface == row {
		return pt.Offset, true
	}
	return 0, false
}

func (s *model) onRenderedTextDrag(e gfx.PointerEvent) gfx.EventResult {
	drag := s.selection.drag
	if drag == nil && e.Kind != gfx.PointerDown {
		return gfx.EventResult{}
	}
	doc := s.session.Current()
	if s.mode != renderedMode || doc == nil || s.session.Pending() != nil || s.preview.source != doc.Text() ||
		!s.pendingCompositionFocus().IsZero() || !s.chrome.formatMenu.trigger.IsZero() || s.rich.revealState.live != nil || s.rich.revealState.active != nil {
		s.selection.drag = nil
		return gfx.EventResult{}
	}
	p := gfx.Point{X: e.X, Y: e.Y}
	if e.Kind == gfx.PointerDown {
		if e.Button != gfx.PointerButtonPrimary || e.Modifiers != 0 || !contains(s.previewRect, p) {
			return gfx.EventResult{}
		}
		index, marker := e.Target.In(listMarkerButtons)
		if !marker {
			var ok bool
			index, ok = e.Target.In(renderedRows)
			if e.Target == richInputID && s.rich.active {
				index, ok = s.rich.index, true
			}
			if !ok {
				return gfx.EventResult{}
			}
		}
		if _, ok := s.preview.lists.Item(index); !ok {
			if marker || s.rich.virtual || index < 0 || index >= len(s.preview.mapping) {
				return gfx.EventResult{}
			}
			bi := s.preview.mapping[index]
			if bi < 0 || bi >= len(s.preview.sourceBlocks) {
				return gfx.EventResult{}
			}
			b := s.preview.sourceBlocks[bi]
			if !b.Editable || b.IsCard() || (b.Kind != markdownedit.Heading && b.Kind != markdownedit.Paragraph && b.Kind != markdownedit.Quote) {
				return gfx.EventResult{}
			}
		}
		offset, ok := s.renderedTextPoint(index, p)
		if ok || marker {
			s.selection.drag = &renderedTextDrag{documentID: doc.ID, source: doc.Text(), index: index, offset: offset, x: e.X, y: e.Y, marker: marker}
			if marker {
				s.selection.drag.first, s.selection.drag.last = s.preview.lists.RowBounds(index)
			}
		}
		return gfx.EventResult{}
	}
	if drag == nil || (e.Kind != gfx.PointerMove && e.Kind != gfx.PointerUp) {
		return gfx.EventResult{}
	}
	if drag.documentID != doc.ID || drag.source != doc.Text() {
		s.selection.drag = nil
		return gfx.EventResult{}
	}
	base := s.previewRect.Y + previewTopInset - s.previewScroll
	index := s.preview.firstVisible(e.Y - base)
	if index >= len(s.preview.blocks) {
		index = len(s.preview.blocks) - 1
	}
	if index < 0 {
		return gfx.EventResult{}
	}
	if index > 0 && e.Y < base+s.preview.blocks[index].top {
		prev := s.preview.blocks[index-1]
		if e.Y-base-prev.top-prev.height < s.preview.blocks[index].top+base-e.Y {
			index--
		}
	}
	if drag.marker {
		index = min(max(index, drag.first), drag.last)
	}
	if !drag.extended && (index == drag.index || (e.X-drag.x)*(e.X-drag.x)+(e.Y-drag.y)*(e.Y-drag.y) < 16) {
		return gfx.EventResult{}
	}
	offset, ok := s.renderedTextPoint(index, p)
	if !ok && !drag.marker {
		return gfx.EventResult{Handled: drag.extended}
	}
	if !drag.extended {
		if !(activeSurfaceController{state: s}).ActivateExclusive(surfaceSelection) || doc.Text() != drag.source {
			return gfx.EventResult{Handled: true, Focus: s.focusRequest}
		}
		drag.extended = true
		s.selection = renderedSelection{active: true, drag: drag, documentID: doc.ID, source: drag.source, anchorIndex: drag.index}
	}
	if e.Kind == gfx.PointerUp && index == drag.index && (drag.marker || offset == drag.offset) {
		return s.collapseRenderedSelection()
	}
	sel := &s.selection
	sel.first, sel.last, sel.extentIndex = min(index, drag.index), max(index, drag.index), index
	sel.firstOffset, sel.lastOffset = drag.offset, offset
	if index < drag.index || index == drag.index && offset < drag.offset {
		sel.firstOffset, sel.lastOffset = offset, drag.offset
	}
	if drag.marker {
		sel.firstOffset, sel.lastOffset = 0, len(markdownview.Plain(&s.parsed, sel.last))
	}
	sel.anchorOffset = sel.firstOffset
	if index < drag.index {
		sel.anchorOffset = sel.lastOffset
	}
	sel.refresh(&s.parsed, s.preview.sourceBlocks, s.preview.mapping)
	return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedSelectionID}
}

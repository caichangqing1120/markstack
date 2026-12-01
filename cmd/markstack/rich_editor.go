package main

import (
	"crypto/sha256"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownsyntax"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

type renderedEditor struct {
	active                bool
	virtual               bool
	virtualLiteral        bool
	virtualStart          int
	virtualEnd            int
	virtualSuffix         string
	virtualInsert         string
	virtualDepth          int
	emptyTarget           *renderedEmptyTarget
	virtualBeforeSelect   text.Range
	virtualEdit           bool
	index                 int
	sourceIndex           int
	documentID            int
	source                string
	block                 markdownedit.Block
	input                 *text.Editor
	textInput             app.TextInput
	rect                  ui.Rect
	clickX                float32
	clickY                float32
	placeCaret            bool
	dragAnchor            int
	dragAnchorX           float32
	dragAnchorY           float32
	placeDragAnchor       bool
	appliedEdits          int
	undoneEdits           int
	sourceHistoryOffset   int
	wrapped               bool
	mixed                 bool
	inlineSpans           []markdown.Span
	wrapRows              []gfx.TextRow
	wrapOffsets           []float32
	wrapCanvas            *gfx.Canvas
	wrapX                 float32
	wrapY                 float32
	wrapSize              float32
	wrapWeight            float32
	wrapLineHeight        float32
	wrapWidth             float32
	wrapGoalX             float32
	wrapGoalCaret         int
	wrapGoalActive        bool
	selectionPaintX       float32
	selectionPaintY       float32
	selectionPainted      bool
	caretByte             int
	caretUpstream         bool
	caretFromPointer      bool
	linkOutside           bool
	linkContinuePending   bool
	linkContinueCaret     int
	linkContinueSourceEnd int
	preview               *previewView
	pendingCross          bool
	crossStart            int
	crossEnd              int
	crossSelection        text.Range
	crossInputChange      bool
	compositionStart      text.Range
	compositionEdit       bool
	renderedHistory
}

type renderedCrossEdit struct {
	beforeSourceHash, afterSourceHash       [32]byte
	beforeVisibleHash, afterVisibleHash     [32]byte
	beforeSelect, afterSelect               text.Range
	beforeLinkOutside, afterLinkOutside     bool
	afterLinkContinuation                   bool
	beforeLinkSourceEnd, afterLinkSourceEnd int
	beforeVirtual, afterVirtual             *renderedVirtualState
	inputChanged                            bool
	virtualText                             bool
	index                                   int
	position                                int
	// group is the number of virtual-text edits one native Undo or Redo
	// moved together. The text editor coalesces typing into one unit, so
	// replaying the rendered history must restore that same unit as one step.
	group int
	// unrecovered marks the newest retained edit of a sampled native virtual
	// unit whose oldest edits were already dropped by the history bound. The
	// unit cannot be replayed as a whole, so its cursor must refuse it instead
	// of applying a shorter prefix.
	unrecovered bool
}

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

func (rich *renderedEditor) replaceVisible(value string) ([]byte, error) {
	if rich.linkOutside {
		if rich.linkContinueSourceEnd > 0 {
			return markdownedit.ReplaceAfterLinkAt([]byte(rich.source), rich.block, value,
				byteOffsetOfRune(rich.block.Visible, rich.linkContinueCaret), rich.linkContinueSourceEnd)
		}
		return markdownedit.ReplaceAfterStandaloneLink([]byte(rich.source), rich.block, value)
	}
	return markdownedit.Replace([]byte(rich.source), rich.block, value)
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
				X: rich.wrapX + rich.rowOffset(rowIndex) + span.X, Y: rich.wrapY + float32(rowIndex)*rich.wrapLineHeight,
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
	return row.Start + rich.wrapCanvas.TextOffsetAt(value[row.Start:row.End], rich.wrapSize, rich.wrapWeight, point.X-rich.wrapX-rich.rowOffset(rowIndex)), true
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
	x := rich.wrapX + rich.rowOffset(index) + rich.wrapCanvas.TextCaret(value[row.Start:row.End], rich.wrapSize, rich.wrapWeight, position-row.Start)
	return ui.Rect{X: x, Y: rich.wrapY + float32(index)*rich.wrapLineHeight, Width: 1, Height: height}, true
}

func (rich *renderedEditor) rowOffset(index int) float32 {
	if index >= 0 && index < len(rich.wrapOffsets) {
		return rich.wrapOffsets[index]
	}
	return 0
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

func (rich *renderedEditor) paintTextRows(canvas *gfx.Canvas, bounds ui.Rect, ink, selectionColor ui.Color) {
	value := rich.input.String()
	selection := rich.input.Selection()
	start, end := byteOffsetOfRune(value, selection.Start), byteOffsetOfRune(value, selection.End)
	markedStart, markedEnd := 0, 0
	if marked, composing := rich.input.Composition(); composing {
		markedStart, markedEnd = byteOffsetOfRune(value, marked.Start), byteOffsetOfRune(value, marked.End)
	}
	selectionColor.Alpha = 0.25
	for rowIndex, line := range rich.wrapRows {
		shift := rich.rowOffset(rowIndex)
		lineBounds := ui.Rect{X: bounds.X + shift, Y: bounds.Y + float32(rowIndex)*rich.wrapLineHeight, Width: bounds.Width - shift, Height: rich.wrapLineHeight}
		if end > line.Start && start < line.End {
			for _, span := range canvas.TextSelection(nil, value[line.Start:line.End], rich.wrapSize, rich.wrapWeight, max(start, line.Start)-line.Start, min(end, line.End)-line.Start) {
				canvas.Fill(ui.Rect{X: lineBounds.X + span.X, Y: lineBounds.Y, Width: span.Width, Height: min(rich.wrapLineHeight, rich.wrapSize*1.4)}, selectionColor)
			}
		}
		canvas.Label(value[line.Start:line.End], lineBounds, gfx.TextStyle{Size: rich.wrapSize, Weight: rich.wrapWeight, Color: ink})
		if markedStart < line.End && markedEnd > line.Start {
			for _, span := range canvas.TextSelection(nil, value[line.Start:line.End], rich.wrapSize, rich.wrapWeight, max(markedStart, line.Start)-line.Start, min(markedEnd, line.End)-line.Start) {
				canvas.Fill(ui.Rect{X: lineBounds.X + span.X, Y: lineBounds.Y + rich.wrapLineHeight - 2, Width: span.Width, Height: 1}, ink)
			}
		}
	}
	if canvas.Focused() == richInputID {
		if caret, ok := rich.CaretBounds(); ok {
			canvas.Fill(caret, ink)
		}
	}
}

func renderedSpanStyle(span markdown.Span, size float32) gfx.TextStyle {
	style := gfx.TextStyle{Size: size, Weight: gfx.WeightRegular, Italic: span.Style&markdown.Italic != 0}
	if span.Style&markdown.Bold != 0 {
		style.Weight = gfx.WeightSemibold
	}
	return style
}

func (rich *renderedEditor) moveVisualEdge(event gfx.KeyEvent) bool {
	if rich.input == nil || event.Modifiers&^(gfx.ModifierShift|gfx.ModifierMeta) != 0 {
		return false
	}
	if _, composing := rich.input.Composition(); composing {
		return false
	}
	ending := false
	switch event.Key {
	case gfx.KeyHome:
	case gfx.KeyEnd:
		ending = true
	case gfx.KeyLeft, gfx.KeyRight:
		if event.Modifiers&gfx.ModifierMeta == 0 {
			return false
		}
		ending = event.Key == gfx.KeyRight
	default:
		return false
	}
	value := rich.input.String()
	offset := 0
	upstream := false
	if rich.mixed && rich.preview != nil && rich.index >= 0 && rich.index < len(rich.preview.blocks) {
		caret, ok := rich.CaretBounds()
		if !ok {
			return false
		}
		position := rich.rect.X
		if ending {
			position += rich.rect.Width
		}
		point := ui.Point{X: position, Y: caret.Y + caret.Height/2}
		offset, ok = rich.offsetAt(point)
		if !ok {
			return false
		}
		upstream = rich.upstreamAt(point, offset)
	} else {
		caret := byteOffsetOfRune(value, rich.input.Caret())
		if len(rich.wrapRows) > 0 {
			index := rich.caretRow(caret, rich.caretUpstream && rich.caretByte == caret)
			row := rich.wrapRows[index]
			offset = row.Start
			if ending {
				offset = row.End
				upstream = index+1 < len(rich.wrapRows) && rich.wrapRows[index+1].Start == offset
			}
		}
	}
	rich.input.MoveTo(utf8.RuneCountInString(value[:offset]), event.Modifiers&gfx.ModifierShift != 0)
	rich.caretByte, rich.caretUpstream, rich.caretFromPointer = offset, upstream, false
	rich.linkOutside = false
	rich.wrapGoalActive = false
	return true
}

func (rich *renderedEditor) moveVisualRow(key gfx.Key, extend bool) bool {
	if key != gfx.KeyUp && key != gfx.KeyDown {
		return false
	}
	value := rich.input.String()
	caret := byteOffsetOfRune(value, rich.input.Caret())
	if rich.mixed && rich.preview != nil && rich.index >= 0 && rich.index < len(rich.preview.blocks) {
		current, ok := rich.CaretBounds()
		if !ok {
			return false
		}
		goal := current.X
		if rich.wrapGoalActive && rich.wrapGoalCaret == caret {
			goal = rich.wrapGoalX
		}
		direction := float32(-1)
		if key == gfx.KeyDown {
			direction = 1
		}
		point := ui.Point{X: goal, Y: current.Y + direction*current.Height + current.Height/2}
		offset, ok := rich.offsetAt(point)
		if !ok {
			return false
		}
		upstream := rich.upstreamAt(point, offset)
		next, ok := rich.caretBoundsAt(offset, upstream)
		if !ok || next.Y == current.Y {
			rich.wrapGoalActive = false
			return false
		}
		rich.input.MoveTo(utf8.RuneCountInString(value[:offset]), extend)
		rich.caretByte, rich.caretUpstream, rich.caretFromPointer = offset, upstream, false
		rich.linkOutside = false
		rich.wrapGoalX, rich.wrapGoalCaret, rich.wrapGoalActive = goal, offset, true
		return true
	}
	if !rich.wrapped || rich.wrapCanvas == nil {
		return false
	}
	rowIndex := rich.caretRow(caret, rich.caretUpstream && rich.caretByte == caret)
	target := rowIndex - 1
	if key == gfx.KeyDown {
		target = rowIndex + 1
	}
	if target < 0 || target >= len(rich.wrapRows) {
		rich.wrapGoalActive = false
		return false
	}
	current, ok := rich.CaretBounds()
	if !ok {
		return false
	}
	goal := current.X - rich.wrapX
	if rich.wrapGoalActive && rich.wrapGoalCaret == caret {
		goal = rich.wrapGoalX
	}
	next := rich.wrapRows[target]
	offset := next.Start + rich.wrapCanvas.TextOffsetAt(value[next.Start:next.End], rich.wrapSize, rich.wrapWeight, goal-rich.rowOffset(target))
	rich.input.MoveTo(utf8.RuneCountInString(value[:offset]), extend)
	upstream := target+1 < len(rich.wrapRows) && rich.wrapRows[target+1].Start == offset && offset == next.End
	rich.caretByte, rich.caretUpstream, rich.caretFromPointer = offset, upstream, false
	rich.linkOutside = false
	rich.wrapGoalX, rich.wrapGoalCaret, rich.wrapGoalActive = goal, offset, true
	return true
}

type renderedSelection struct {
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

// pendingCompositionFocus names the native editor that owns uncommitted
// composition text, so a block or mode switch can keep the marked text and its
// focus instead of clearing the editor that holds it.
func (state *model) pendingCompositionFocus() gfx.ID {
	if state.rich.active && state.rich.input != nil && state.richComposing() {
		return richInputID
	}
	if state.codeBlock.active && state.codeBlockComposing() {
		return codeInputID
	}
	if state.codeBlock.languageInput != nil {
		if _, composing := state.codeBlock.languageInput.Composition(); composing {
			return codeLanguageInputID
		}
	}
	if state.table.active && state.table.input != nil && state.tableComposing() {
		return tableInputID
	}
	if state.html.active && state.html.input != nil && state.htmlComposing() {
		return htmlInputID
	}
	if current := state.session.Current(); current != nil && current.Composing() {
		return sourceID
	}
	return gfx.ID{}
}

func (state *model) activateRendered(index int) gfx.EventResult {
	current := state.session.Current()
	if current == nil || index < 0 || index >= len(state.parsed.Blocks) {
		return gfx.EventResult{}
	}
	if focus := state.pendingCompositionFocus(); focus != (gfx.ID{}) {
		return gfx.EventResult{Handled: true, Focus: focus}
	}
	if state.parsed.Blocks[index].Kind == markdown.Code {
		return state.activateCodeBlock(index)
	}
	if !state.flushCardDraft() {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
	}
	state.codeBlock = codeBlockEditor{}
	state.table = tableEditor{}
	state.headingMenuOpen = false
	state.linkOpen = false
	blocks := markdownedit.Parse([]byte(current.Text()))
	mapping := renderedMapping(&state.parsed, blocks)
	if mapping[index] < 0 {
		if kind := state.parsed.Blocks[index].Kind; kind == markdown.Rule {
			state.deactivateRenderedView(current)
			state.rich.emptyTarget = nil
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		state.deactivateRenderedView(current)
		state.rich.emptyTarget = nil
		state.message = "此块无法在排版模式编辑，请手动切换源码模式"
		state.focusRequest = renderedModeID
		return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedModeID}
	}
	block := blocks[mapping[index]]
	history, position := state.renderedHistorySnapshot(current)
	state.selection = renderedSelection{}
	state.rich = renderedEditor{
		active: true, index: index, sourceIndex: mapping[index], documentID: current.ID, source: current.Text(),
		block: block, input: text.NewEditor(block.Visible),
		renderedHistory: history, sourceHistoryOffset: position,
	}
	state.rich.trimHistory(current)
	state.rich.input.MoveTo(utf8.RuneCountInString(block.Visible), false)
	return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
}

func (state *model) openVirtualParagraph(index, position int) bool {
	current := state.session.Current()
	history, offset := state.renderedHistorySnapshot(current)
	target := &renderedVirtualState{kind: markdownedit.Paragraph, start: position, end: position}
	if !state.restoreRenderedStructureView(index, 0, target) {
		return false
	}
	state.rich.renderedHistory, state.rich.sourceHistoryOffset = history, offset
	state.rich.trimHistory(current)
	state.historyReveal = true
	return true
}

func (state *model) activateDocumentEnd() gfx.EventResult {
	current := state.session.Current()
	if current == nil || state.mode != renderedMode || current.Kind != workspace.MarkdownKind || current.ReadOnly() {
		return gfx.EventResult{}
	}
	if !state.prepareDocumentNavigation() {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	if state.mode != renderedMode {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	source := current.Text()
	state.parseEditableMarkdown(source)
	count := len(state.parsed.Blocks)
	if count == 0 && state.openVirtualParagraph(0, len(source)) {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
	}
	if count > 0 {
		last := count - 1
		blocks := markdownedit.Parse([]byte(source))
		if index := renderedMapping(&state.parsed, blocks)[last]; index >= 0 {
			block := blocks[index]
			if block.Kind == markdownedit.Paragraph && block.Editable && !block.IsCard() {
				state.historyReveal = true
				return state.activateRendered(last)
			}
		}
	}
	return state.openParagraphAfter(state.formatContext(), len(strings.TrimRight(source, "\r\n")), count)
}

func (state *model) activeMixedSpan() bool {
	rich := &state.rich
	if !rich.active || rich.virtual || rich.input == nil || rich.index < 0 || rich.index >= len(state.parsed.Blocks) || rich.index >= len(state.preview.blocks) {
		return false
	}
	if _, composing := rich.input.Composition(); composing && renderedPlain(&state.parsed, rich.index) != rich.input.String() {
		return false
	}
	if state.preview.blocks[rich.index].technicalEditable {
		return true
	}
	spans := state.parsed.Spans(&state.parsed.Blocks[rich.index])
	return len(spans) > 1 || len(spans) == 1 && (spans[0].Style != 0 || spans[0].Link != "")
}

func (state *model) projectRenderedComposition() {
	rich := &state.rich
	current := state.session.Current()
	if state.mode != renderedMode || !rich.active || rich.virtual || rich.input == nil || current == nil ||
		rich.documentID != current.ID || rich.source != current.Text() || rich.index < 0 || rich.index >= len(state.parsed.Blocks) {
		return
	}
	marked, composing := rich.input.Composition()
	plain := renderedPlain(&state.parsed, rich.index)
	if !composing || plain != rich.block.Visible && plain != strings.TrimRight(rich.block.Visible, " ") {
		return
	}
	value := rich.input.String()
	start, end := byteOffsetOfRune(value, marked.Start), byteOffsetOfRune(value, marked.End)
	prefix, suffix := value[:start], value[end:]
	original := rich.block.Visible
	if len(prefix)+len(suffix) > len(original) || !strings.HasPrefix(original, prefix) || !strings.HasSuffix(original, suffix) {
		return
	}
	from, to := len(prefix), len(original)-len(suffix)
	if !markdownedit.EditableRange(rich.block, from, to) {
		state.projectCrossStyleComposition(from, to, value[start:end])
		return
	}
	spans := state.parsed.Spans(&state.parsed.Blocks[rich.index])
	offset := 0
	for index := range spans {
		span := &spans[index]
		if from >= offset && to <= offset+len(span.Text) {
			span.Text = span.Text[:from-offset] + value[start:end] + span.Text[to-offset:]
			return
		}
		offset += len(span.Text)
	}
	if from >= len(plain) && len(plain) < len(original) {
		state.projectCrossStyleComposition(from, to, value[start:end])
	}
}

func (state *model) projectCrossStyleComposition(from, to int, marked string) {
	rich := &state.rich
	var next []byte
	var err error
	plain := renderedPlain(&state.parsed, rich.index)
	if from >= len(plain) && len(plain) < len(rich.block.Visible) && strings.TrimRight(rich.block.Visible, " ") == plain {
		next, err = markdownedit.Replace([]byte(rich.source), rich.block, rich.input.String())
	} else {
		next, err = markdownedit.ReplaceSelection([]byte(rich.source), rich.block, from, to, marked)
	}
	if err != nil {
		return
	}
	projected := &state.compositionPreview
	projected.Parse(string(next))
	if len(projected.Blocks) != len(state.parsed.Blocks) || renderedPlain(projected, rich.index) != rich.input.String() {
		return
	}
	for index := range projected.Blocks {
		before, after := &state.parsed.Blocks[index], &projected.Blocks[index]
		if before.Kind != after.Kind || before.Level != after.Level || before.Quote != after.Quote ||
			before.Number != after.Number || before.Columns != after.Columns || before.Info != after.Info || before.Text != after.Text {
			return
		}
		if index != rich.index {
			original, spans := state.parsed.Spans(before), projected.Spans(after)
			if len(original) != len(spans) {
				return
			}
			copy(spans, original)
		}
		after.Start, after.End = before.Start, before.End
	}
	state.parsed, state.compositionPreview = state.compositionPreview, state.parsed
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
	selection := renderedSelection{active: true, documentID: current.ID, source: current.Text(), first: first, last: last, anchorIndex: state.rich.index, anchorOffset: anchor, extentIndex: index}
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

func renderedPlain(document *markdown.Document, index int) string {
	block := &document.Blocks[index]
	if block.Kind == markdown.Code || markdownCard(block) {
		return block.Text
	}
	var visible strings.Builder
	if block.Kind == markdown.Table {
		for cellIndex, cell := range document.Cells(block) {
			if cellIndex > 0 {
				if cellIndex%block.Columns == 0 {
					visible.WriteByte('\n')
				} else {
					visible.WriteByte('\t')
				}
			}
			for _, span := range document.CellSpans(cell) {
				visible.WriteString(span.Text)
			}
		}
		return visible.String()
	}
	for _, span := range document.Spans(block) {
		visible.WriteString(span.Text)
	}
	return visible.String()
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

func renderedTasks(document *markdown.Document, blocks []markdownedit.Block, visit func(int, markdownedit.Block)) {
	index := 0
	for _, block := range blocks {
		if block.List == nil || !block.Task {
			continue
		}
		for index < len(document.Blocks) && document.Blocks[index].Start < block.List.Line {
			index++
		}
		if index < len(document.Blocks) && document.Blocks[index].Start == block.List.Line && document.Blocks[index].Kind == markdown.Item {
			visit(index, block)
		}
	}
}

func normalizeRenderedTasks(document *markdown.Document, blocks []markdownedit.Block) {
	renderedTasks(document, blocks, func(index int, block markdownedit.Block) {
		spans := document.Spans(&document.Blocks[index])
		if len(spans) > 0 && len(spans[0].Text) >= 3 && spans[0].Text[0] == '[' && spans[0].Text[2] == ']' && strings.ContainsRune(" xX", rune(spans[0].Text[1])) {
			spans[0].Text = strings.TrimLeft(spans[0].Text[3:], " \t")
		}
	})
}

func renderedMapping(document *markdown.Document, blocks []markdownedit.Block) []int {
	mapping := make([]int, len(document.Blocks))
	cursor := 0
	for index := range mapping {
		mapping[index] = -1
		for sourceIndex := cursor; sourceIndex < len(blocks); sourceIndex++ {
			if blocks[sourceIndex].Editable && blocks[sourceIndex].Start > document.Blocks[index].End {
				break
			}
			cursor = sourceIndex + 1
			if blocks[sourceIndex].Editable && renderedMatches(document, index, blocks[sourceIndex]) {
				mapping[index] = sourceIndex
				break
			}
		}
	}
	return mapping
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
	return start.Offset, end.Offset, start.Retain, end.Retain, true
}

func renderedMatches(document *markdown.Document, index int, block markdownedit.Block) bool {
	rendered := &document.Blocks[index]
	plain := strings.TrimRight(block.Visible, " ")
	if block.Start < rendered.Start || block.End > rendered.End && block.End-len(block.Visible)+len(plain) > rendered.End {
		return false
	}
	switch block.Kind {
	case markdownedit.FrontMatter:
		return rendered.Info == metadataCardInfo && rendered.Text == block.Visible
	case markdownedit.Callout:
		return strings.HasPrefix(rendered.Info, calloutCardInfo) && rendered.Text == block.Visible
	case markdownedit.Heading:
		if rendered.Kind != markdown.Heading {
			return false
		}
	case markdownedit.Paragraph, markdownedit.Quote:
		if rendered.Kind != markdown.Paragraph || (block.Kind == markdownedit.Quote) != (rendered.Quote > 0) {
			return false
		}
	case markdownedit.ListItem:
		if rendered.Kind != markdown.Item {
			return false
		}
	default:
		return false
	}
	var visible strings.Builder
	for _, span := range document.Spans(rendered) {
		visible.WriteString(span.Text)
	}
	return visible.String() == block.Visible || visible.String() == plain
}

func (state *model) syncRendered(current *session.Document) {
	rich := &state.rich
	if !rich.active || rich.documentID != current.ID || rich.input == nil {
		return
	}
	if current.Text() != rich.source {
		state.rich = renderedEditor{}
		return
	}
	if _, composing := rich.input.Composition(); composing || rich.input.String() == rich.block.Visible && !rich.pendingCross {
		return
	}
	replacement := rich.input.String()
	if rich.virtualLiteral {
		state.syncM2Literal(min(rich.input.Caret(), utf8.RuneCountInString(rich.block.Visible)))
		return
	}
	if rich.virtual {
		next, err := virtualBlockSource(rich, replacement)
		if err != nil {
			state.refuseRenderedInput(rich.block.Visible, replacement)
			return
		}
		before := rich.source
		if err := applyRenderedSource(current, before, rich.block, string(next)); err != nil {
			state.message = err.Error()
			return
		}
		if current.Text() != string(next) {
			state.message = "无法同步新段落；原文未改变"
			return
		}
		if before == current.Text() {
			rich.pendingCross = false
			return
		}
		if rich.virtualEdit {
			rich.pendingCross, rich.crossInputChange = true, true
			rich.crossSelection = rich.virtualBeforeSelect
			rich.rememberCrossHistory(before, current.Text(), rich.block.Visible, replacement, true)
		}
		rich.virtualEdit = false
		rich.virtualEnd = rich.virtualStart + len(replacement) + len(rich.virtualSuffix)
		rich.appliedEdits++
		rich.undoneEdits = 0
		rich.source = current.Text()
		if before != rich.source {
			rich.crossRedo, rich.structureRedo = nil, nil
		}
		rich.refreshVirtualBlock()
		rich.trimHistory(current)
		state.message = ""
		return
	}
	previous := rich.block
	var next []byte
	var err error
	if rich.linkOutside {
		next, err = rich.replaceVisible(replacement)
	} else if rich.pendingCross {
		end := len(replacement) - (len(previous.Visible) - rich.crossEnd)
		if end < rich.crossStart || !strings.HasPrefix(replacement, previous.Visible[:rich.crossStart]) || !strings.HasSuffix(replacement, previous.Visible[rich.crossEnd:]) {
			err = markdownedit.ErrReadOnlyBlock
		} else {
			next, err = markdownedit.ReplaceSelection([]byte(rich.source), previous, rich.crossStart, rich.crossEnd, replacement[rich.crossStart:end])
		}
	} else {
		next, err = markdownedit.Replace([]byte(rich.source), previous, replacement)
	}
	if err != nil {
		rich.pendingCross = false
		rich.linkOutside = false
		rich.linkContinueSourceEnd = 0
		if previous.IsCard() {
			state.message = state.local("无效卡片草稿，尚未保存（Esc 放弃）", "Invalid card draft, not saved (Esc to discard)")
			return
		}
		state.refuseRenderedInput(previous.Visible, replacement)
		return
	}
	beforeSource := rich.source
	if err := applyRenderedSource(current, rich.source, previous, string(next)); err != nil {
		state.message = err.Error()
		return
	}
	if beforeSource != current.Text() {
		rich.structureRedo = nil
	}
	if rich.linkOutside {
		caret := utf8.RuneCountInString(previous.Visible)
		if rich.linkContinueSourceEnd > 0 {
			caret = rich.linkContinueCaret
		}
		rich.pendingCross, rich.crossInputChange = true, true
		rich.crossSelection = text.Range{Start: caret, End: caret}
	}
	rich.rememberCrossHistory(beforeSource, current.Text(), previous.Visible, replacement, false)
	rich.linkOutside = false
	rich.linkContinueSourceEnd = 0
	rich.crossRedo = rich.crossRedo[:0]
	rich.appliedEdits++
	rich.undoneEdits = 0
	rich.trimHistory(current)
	rich.source = current.Text()
	blocks := markdownedit.Parse([]byte(rich.source))
	if rich.sourceIndex >= len(blocks) || blocks[rich.sourceIndex].Visible != replacement || !blocks[rich.sourceIndex].Editable {
		state.rich = renderedEditor{}
		return
	}
	rich.block = blocks[rich.sourceIndex]
	state.message = ""
}

func (state *model) refuseRenderedInput(previous, replacement string) {
	rich := &state.rich
	oldRunes, newRunes := []rune(previous), []rune(replacement)
	start := 0
	for start < len(oldRunes) && start < len(newRunes) && oldRunes[start] == newRunes[start] {
		start++
	}
	oldEnd, newEnd := len(oldRunes), len(newRunes)
	for oldEnd > start && newEnd > start && oldRunes[oldEnd-1] == newRunes[newEnd-1] {
		oldEnd--
		newEnd--
	}
	caret := rich.input.Caret()
	if caret >= newEnd {
		caret += oldEnd - newEnd
	} else if caret > start {
		caret = start
	}
	rich.input = text.NewEditor(previous)
	rich.input.MoveTo(caret, false)
	rich.appliedEdits, rich.undoneEdits = 0, 0
	rich.pendingCross = false
	state.message = "此处无法安全排版编辑；原文未改，请手动切源码模式处理"
	if start == 0 && oldEnd == 0 && newEnd > 0 && strings.TrimSpace(string(newRunes[:newEnd])) == "" {
		switch {
		case rich.block.Kind == markdownedit.Heading:
			state.message = state.local("标题开头的空白无法安全映射；原文未改，请切源码模式修改", "Leading heading whitespace cannot be mapped safely; source unchanged. Edit in Source mode.")
		case rich.block.Kind == markdownedit.ListItem && rich.block.Task:
			state.message = state.local("任务开头的空白无法安全映射；原文未改，请切源码模式修改", "Leading task whitespace cannot be mapped safely; source unchanged. Edit in Source mode.")
		}
	}
	state.focusRequest = richInputID
	state.invalidator.Invalidate()
}

func applyRenderedSource(current *session.Document, before string, block markdownedit.Block, after string) error {
	current.Editor.BreakUndoGroup()
	defer current.Editor.BreakUndoGroup()
	start := 0
	for start < len(before) && start < len(after) {
		original, originalSize := utf8.DecodeRuneInString(before[start:])
		replacement, replacementSize := utf8.DecodeRuneInString(after[start:])
		if original != replacement || originalSize != replacementSize {
			break
		}
		start += originalSize
	}
	endBefore, endAfter := len(before), len(after)
	for endBefore > start && endAfter > start {
		original, originalSize := utf8.DecodeLastRuneInString(before[:endBefore])
		replacement, replacementSize := utf8.DecodeLastRuneInString(after[:endAfter])
		if original != replacement || originalSize != replacementSize {
			break
		}
		endBefore -= originalSize
		endAfter -= replacementSize
	}
	if start == endBefore && start == endAfter {
		return nil
	}
	return current.EditRange(start, endBefore, after[start:endAfter])
}

func (state *model) deleteRenderedHeading(event app.TextEvent) bool {
	rich := &state.rich
	current := state.session.Current()
	if event.Kind != app.TextCommandEvent || rich.virtual || rich.block.Kind != markdownedit.Heading ||
		current == nil || current.ID != rich.documentID || current.Text() != rich.source || current.ReadOnly() {
		return false
	}
	if _, composing := rich.input.Composition(); composing {
		return false
	}
	selection := rich.input.Selection()
	all := selection.Start == 0 && selection.End == rich.input.RuneCount()
	atStart := selection.Start == 0 && selection.End == 0 && event.Command == app.TextDeleteBackward
	if !all && !atStart {
		return false
	}
	context := state.formatContext()
	start := formatLineStart(context.source, rich.block.Start)
	end := formatLineEnd(context.source, start)
	indent, prefix, body := splitFormatPrefix(context.source[start:end])
	if formatHeadingLevel(prefix) == 0 {
		return false
	}
	if all {
		body = ""
	} else {
		markerStart, markerEnd, centered := markdownsyntax.CenterHeadingMarkerRange([]byte(context.source), start, end)
		bodyStart := start + len(indent) + len(prefix)
		if centered && markerStart >= bodyStart {
			body = body[:markerStart-bodyStart] + body[markerEnd-bodyStart:]
		}
		body = atxClosing.ReplaceAllString(body, "")
	}
	state.commitFormat(context, start, end, body, start, start, markdownedit.Paragraph, -1)
	return current.Text() != context.source
}

func (state *model) onRenderedTextEvent(event app.TextEvent) (app.TextState, error) {
	rich := &state.rich
	if rich.input == nil {
		return app.TextState{}, nil
	}
	if result, handled := state.pasteRenderedStandaloneMarkdown(event); handled {
		return result, nil
	}
	if event.Kind == app.TextPaste && strings.ContainsAny(event.Text, "\r\n\u0085\u2028\u2029") {
		state.message = state.local("多行内容无法安全粘贴到此排版块；原文未改，请手动切换源码模式", "Cannot safely paste multiple lines into this rendered block; source unchanged. Edit in source mode.")
		state.invalidator.Invalidate()
		result := app.TextStateOf(rich.input)
		result.Redraw = true
		return result, nil
	}
	if result, handled := state.pasteRenderedInlineMarkdown(event); handled {
		return result, nil
	}
	if _, composing := rich.input.Composition(); !composing && state.slashTextEvent(event) {
		state.invalidator.Invalidate()
		return state.m2TextResult(), nil
	}
	if state.slash.documentID != 0 && event.Kind == app.TextCommandEvent && event.Command == app.TextInsertNewline {
		if result := state.onSlashKey(gfx.KeyEvent{Key: gfx.KeyEnter, Target: richInputID}); result.Handled {
			state.focusRequest = result.Focus
			return state.m2TextResult(), nil
		}
	}
	if current := state.session.Current(); current != nil && rich.active && rich.documentID == current.ID && rich.source == current.Text() && !rich.pendingCross && rich.input.String() != rich.block.Visible {
		if _, composing := rich.input.Composition(); !composing {
			var err error
			if rich.virtual {
				_, err = virtualBlockSource(rich, rich.input.String())
			} else {
				_, err = rich.replaceVisible(rich.input.String())
			}
			if err == nil {
				state.syncRendered(current)
				rich = &state.rich
			}
		}
	}
	if event.Kind == app.TextCommandEvent && event.Command == app.TextInsertNewline {
		if _, composing := rich.input.Composition(); !composing {
			if result := state.enterM2Marker(); result.Handled {
				state.focusRequest = result.Focus
				state.invalidator.Invalidate()
				return state.m2TextResult(), nil
			}
			if result := state.insertRenderedNewline(); result.Handled {
				state.focusRequest = result.Focus
				state.invalidator.Invalidate()
				return state.m2TextResult(), nil
			}
		}
	}
	if event.Kind == app.TextCancelComposition {
		// The input method cancelled: CancelComposition restores the text and
		// selection the marked string replaced, so this is not an edit and must
		// leave no composition-only state behind.
		event.Apply(rich.input)
		rich.compositionEdit = false
		rich.compositionStart = text.Range{}
		rich.pendingCross = false
		rich.virtualEdit = false
		state.invalidator.Invalidate()
		return app.TextStateOf(rich.input), nil
	}
	if rich.linkContinuePending {
		selection := rich.input.Selection()
		if event.Kind == app.TextSetSelection && (event.Selection.Start != selection.Start || event.Selection.End != selection.End) {
			rich.linkContinuePending = false
			rich.linkContinueSourceEnd = 0
		} else if (event.Kind == app.TextInsert || event.Kind == app.TextPaste || event.Kind == app.TextSetMarked && event.Text != "") && !event.HasReplacement {
			if current := state.session.Current(); current != nil && max(selection.Start, selection.End) == rich.linkContinueCaret && rich.source == current.Text() {
				rich.input.MoveTo(rich.linkContinueCaret, false)
				rich.linkOutside = rich.linkContinueSourceEnd > 0 || rich.block.StandaloneLink() && rich.linkContinueCaret == rich.input.RuneCount()
			}
			rich.linkContinuePending = false
		}
	}
	value := rich.input.String()
	if rich.linkOutside {
		boundary := utf8.RuneCountInString(rich.block.Visible)
		if rich.linkContinueSourceEnd > 0 {
			boundary = rich.linkContinueCaret
		}
		switch event.Kind {
		case app.TextSetSelection:
			if _, composing := rich.input.Composition(); !composing &&
				(!rich.caretFromPointer || event.Selection.Start != boundary || event.Selection.End != boundary) {
				rich.linkOutside = false
				rich.linkContinueSourceEnd = 0
			}
		case app.TextInsert, app.TextPaste:
			if _, composing := rich.input.Composition(); !composing {
				selection := rich.input.Selection()
				start, end := selection.Start, selection.End
				if event.HasReplacement {
					start, end = event.Replacement.Start, event.Replacement.End
				}
				if start != boundary || end != boundary {
					rich.linkOutside = false
					rich.linkContinueSourceEnd = 0
				}
			}
		case app.TextCommandEvent:
			rich.linkOutside = false
			rich.linkContinueSourceEnd = 0
		}
	}
	if event.Kind != app.TextSetSelection || !rich.caretFromPointer || rich.caretByte < 0 || rich.caretByte > len(value) ||
		event.Selection.End != utf8.RuneCountInString(value[:rich.caretByte]) {
		rich.caretUpstream = false
	}
	rich.caretFromPointer, rich.wrapGoalActive = false, false
	if event.Kind == app.TextPasteNoText {
		current := state.session.Current()
		if current == nil || !rich.active || rich.virtual || rich.source != current.Text() || rich.block.Kind != markdownedit.Paragraph ||
			rich.block.Start < 0 || rich.block.End > len(rich.source) || rich.source[rich.block.Start:rich.block.End] != rich.block.Visible {
			state.message = "此排版位置无法安全粘贴图片；请切源码模式"
			return app.TextStateOf(rich.input), nil
		}
		selection := rich.input.Selection()
		if selection.Start != selection.End {
			state.message = "请将光标定位到单个文字位置再粘贴图片"
			return app.TextStateOf(rich.input), nil
		}
		position := rich.block.Start + byteOffsetOfRune(rich.input.String(), selection.Start)
		if err := state.pasteMarkdownClipboardImage(current, position, position); err != nil {
			state.message = err.Error()
			return app.TextStateOf(rich.input), nil
		}
		result := app.TextStateOf(rich.input)
		result.Redraw = true
		if state.imageHost.paste != nil {
			state.invalidator.Invalidate()
			return result, nil
		}
		state.deactivateRenderedView(current)
		state.parseEditableMarkdown(current.Text())
		state.focusRequest = renderedModeID
		state.invalidator.Invalidate()
		return app.TextState{Redraw: true}, nil
	}
	if event.Kind == app.TextCommandEvent && event.Command == app.TextDeleteBackward {
		if state.deleteRenderedHeading(event) {
			state.invalidator.Invalidate()
			return state.m2TextResult(), nil
		}
		if result := state.removeVirtualParagraph(); result.Handled {
			state.focusRequest = result.Focus
			state.invalidator.Invalidate()
			next := renderedHistoryInputState(state.rich.input)
			next.Redraw = true
			return next, nil
		}
		if result := state.mergeRenderedParagraph(); result.Handled {
			state.focusRequest = result.Focus
			state.invalidator.Invalidate()
			next := renderedHistoryInputState(state.rich.input)
			next.Redraw = true
			return next, nil
		}
	}
	if event.Kind == app.TextCommandEvent && event.Command == app.TextDeleteForward && state.deleteRenderedHeading(event) {
		state.invalidator.Invalidate()
		return state.m2TextResult(), nil
	}
	marked, composing := rich.input.Composition()
	if rich.virtual && !composing && (event.Kind != app.TextCommandEvent || event.Command != app.TextUndo && event.Command != app.TextRedo) {
		rich.virtualBeforeSelect = rich.input.Selection()
		if rich.input.Caret() == rich.virtualBeforeSelect.Start {
			rich.virtualBeforeSelect.Start, rich.virtualBeforeSelect.End = rich.virtualBeforeSelect.End, rich.virtualBeforeSelect.Start
		}
		if event.HasReplacement {
			rich.virtualBeforeSelect = text.Range{Start: event.Replacement.Start, End: event.Replacement.End}
		}
		rich.virtualEdit = true
	}
	if composing {
		if event.HasReplacement && event.Replacement.Start == marked.Start && event.Replacement.End == marked.End &&
			(event.Kind == app.TextSetMarked || event.Kind == app.TextInsert || event.Kind == app.TextPaste) {
			event.HasReplacement = false
		}
		if event.Kind == app.TextPaste {
			event.Kind = app.TextInsert
		}
	}
	if event.Kind == app.TextSetMarked && !composing {
		rich.compositionStart = rich.input.Selection()
		if event.HasReplacement {
			rich.compositionStart = text.Range{Start: event.Replacement.Start, End: event.Replacement.End}
		}
		rich.compositionEdit = false
	}
	if event.Kind == app.TextCommandEvent && event.Command == app.TextUndo && composing {
		if rich.compositionEdit {
			event.Apply(rich.input)
		} else {
			rich.input.SetSelection(rich.compositionStart)
		}
		rich.pendingCross = false
		rich.virtualEdit = false
		return app.TextStateOf(rich.input), nil
	}
	if event.Kind == app.TextCommandEvent && !composing && (event.Command == app.TextUndo || event.Command == app.TextRedo) {
		state.historyReveal = true
		current := state.session.Current()
		if current == nil || current.ID != rich.documentID {
			return app.TextStateOf(rich.input), nil
		}
		stack := rich.crossUndo
		hasInputHistory := rich.input.CanUndo()
		if event.Command == app.TextRedo {
			stack = rich.crossRedo
			hasInputHistory = rich.input.CanRedo()
		}
		if len(stack) > 0 && (!stack[len(stack)-1].inputChanged || !hasInputHistory) {
			if result, handled := state.stepCrossHistory(event.Command == app.TextUndo, false); handled {
				return result, nil
			}
		}
	}
	if !rich.virtual && (event.Kind == app.TextInsert || event.Kind == app.TextPaste) && strings.HasPrefix(event.Text, " ") {
		switch rich.block.Kind {
		case markdownedit.Heading, markdownedit.Paragraph, markdownedit.Quote, markdownedit.ListItem:
			start := rich.input.Selection().Start
			if event.HasReplacement {
				start = event.Replacement.Start
			}
			value := rich.input.String()
			if start >= 0 && start <= rich.input.RuneCount() && strings.Trim(value[:byteOffsetOfRune(value, start)], " \u00a0") == "" {
				leading := len(event.Text) - len(strings.TrimLeft(event.Text, " "))
				event.Text = strings.Repeat("\u00a0", leading) + event.Text[leading:]
			}
		}
	}
	if !rich.virtual && !composing && (event.Kind == app.TextInsert || event.Kind == app.TextPaste || event.Kind == app.TextSetMarked || event.Kind == app.TextCommandEvent && (event.Command == app.TextDeleteBackward || event.Command == app.TextDeleteForward)) {
		selection := rich.input.Selection()
		start, end := selection.Start, selection.End
		if event.HasReplacement {
			start, end = event.Replacement.Start, event.Replacement.End
		}
		value := rich.input.String()
		startByte, endByte := byteOffsetOfRune(value, start), byteOffsetOfRune(value, end)
		crossEdit := !markdownedit.EditableRange(rich.block, startByte, endByte)
		if !crossEdit && startByte < endByte && event.Text == "" &&
			(event.Kind == app.TextPaste || event.Kind == app.TextCommandEvent) {
			_, err := markdownedit.RemoveInlineToken([]byte(rich.source), rich.block, startByte, endByte)
			crossEdit = err == nil
		}
		if crossEdit {
			replacement := event.Text
			if event.Kind == app.TextCommandEvent {
				replacement = ""
			}
			if _, err := markdownedit.ReplaceSelection([]byte(rich.source), rich.block, startByte, endByte, replacement); err != nil {
				state.message = "跨格式选区无法安全替换；原文未改，请切源码模式处理"
				state.invalidator.Invalidate()
				result := app.TextStateOf(rich.input)
				result.Redraw = true
				return result, nil
			}
			rich.input.BreakUndoGroup()
			rich.pendingCross = true
			rich.crossStart, rich.crossEnd = startByte, endByte
			rich.crossSelection = text.Range{Start: start, End: end}
			caret := rich.input.Caret()
			if event.HasReplacement {
				caret = event.Replacement.End
			}
			if caret == start {
				rich.crossSelection.Start, rich.crossSelection.End = rich.crossSelection.End, rich.crossSelection.Start
			}
			rich.crossInputChange = false
		}
	}
	previous := rich.input.String()
	beforeSelection := rich.input.Selection()
	if rich.input.Caret() == beforeSelection.Start {
		beforeSelection.Start, beforeSelection.End = beforeSelection.End, beforeSelection.Start
	}
	if event.HasReplacement {
		beforeSelection = text.Range{Start: event.Replacement.Start, End: event.Replacement.End}
	}
	if composing {
		beforeSelection = rich.compositionStart
	}
	hadInputHistory := false
	if event.Kind == app.TextCommandEvent {
		switch event.Command {
		case app.TextUndo:
			hadInputHistory = rich.input.CanUndo()
		case app.TextRedo:
			hadInputHistory = rich.input.CanRedo()
		}
	}
	event.Apply(rich.input)
	if previous != rich.input.String() {
		if rich.pendingCross {
			rich.crossInputChange = true
		}
		if composing || event.Kind == app.TextSetMarked {
			rich.compositionEdit = true
		}
	}
	if event.Kind != app.TextCommandEvent || event.Command != app.TextUndo && event.Command != app.TextRedo {
		if event.Kind == app.TextInsert && !composing && previous == "" && rich.input.String() == "/" {
			state.startSlashMenu(false)
		}
		if _, pending := rich.input.Composition(); !pending && (previous != rich.input.String() || composing && rich.block.Visible != rich.input.String()) {
			if event.Kind == app.TextInsert && !composing && state.updateM2Typing(beforeSelection.End) {
				return state.m2TextResult(), nil
			}
			if composing && rich.block.Kind == markdownedit.Paragraph && (m2Marker.MatchString(rich.input.String()) || m2SpaceKind(rich.input.String()) != "") {
				if start, end, ok := state.m2ParagraphRange(); ok && state.stageM2Literal(start, end, rich.input.String(), beforeSelection.End, markdownedit.Paragraph) {
					return state.m2TextResult(), nil
				}
			}
			if state.syncM2Literal(beforeSelection.End) {
				return state.m2TextResult(), nil
			}
		}
		if previous != "" && rich.input.String() == "" {
			if _, pending := rich.input.Composition(); !pending && state.finishRenderedEmptyParagraph(beforeSelection) {
				return renderedHistoryInputState(state.rich.input), nil
			}
		}
		return app.TextStateOf(rich.input), nil
	}
	undo := event.Command == app.TextUndo
	if result, handled := state.stepCrossHistory(undo, hadInputHistory); handled {
		return result, nil
	}
	if previous == rich.input.String() {
		return state.stepSourceHistory(event.Command, hadInputHistory), nil
	}
	limit := rich.appliedEdits
	if !undo {
		limit = rich.undoneEdits
	}
	var next []byte
	var err error
	if rich.virtual {
		next, err = virtualBlockSource(rich, rich.input.String())
	} else {
		next, err = markdownedit.Replace([]byte(rich.source), rich.block, rich.input.String())
	}
	if err != nil {
		state.restoreRenderedHistory(undo, 0)
		return app.TextStateOf(rich.input), nil
	}
	current := state.session.Current()
	want := string(next)
	steps := 0
	for current.Text() != want && steps < limit {
		var changed bool
		if undo {
			changed = current.Editor.Undo()
		} else {
			changed = current.Editor.Redo()
		}
		if !changed {
			break
		}
		steps++
	}
	if current.Text() != want {
		state.restoreRenderedHistory(undo, steps)
		state.message = "无法同步撤销历史；原文未改变"
		return app.TextStateOf(rich.input), nil
	}
	if rich.virtual {
		rich.moveVirtualTextHistory(undo, steps)
	}
	if undo {
		rich.appliedEdits -= steps
		rich.undoneEdits += steps
	} else {
		rich.appliedEdits += steps
		rich.undoneEdits -= steps
	}
	rich.source = current.Text()
	rich.trimHistory(current)
	if rich.virtual {
		rich.virtualEnd = rich.virtualStart + len(rich.input.String()) + len(rich.virtualSuffix)
		rich.refreshVirtualBlock()
		return app.TextStateOf(rich.input), nil
	}
	blocks := markdownedit.Parse([]byte(rich.source))
	if rich.sourceIndex < len(blocks) && blocks[rich.sourceIndex].Editable && blocks[rich.sourceIndex].Visible == rich.input.String() {
		rich.block = blocks[rich.sourceIndex]
	}
	return app.TextStateOf(rich.input), nil
}

func (state *model) pasteRenderedStandaloneMarkdown(event app.TextEvent) (app.TextState, bool) {
	rich, current := &state.rich, state.session.Current()
	if event.Kind != app.TextPaste || event.HasReplacement || current == nil || current.ReadOnly() ||
		state.mode != renderedMode || !rich.active || rich.documentID != current.ID || rich.source != current.Text() || rich.input == nil ||
		state.pendingCompositionFocus() != (gfx.ID{}) || !utf8.ValidString(event.Text) || !current.FitsSavedSize(len(event.Text)) {
		return app.TextState{}, false
	}
	atDocumentStart := !rich.virtual && rich.index == 0 && rich.block.Kind == markdownedit.Paragraph && rich.block.Editable &&
		rich.block.Start == 0 && rich.input.String() == rich.block.Visible && rich.input.Selection() == (text.Range{})
	if rich.block.Kind != markdownedit.Paragraph || rich.virtualLiteral || rich.virtualDepth != 0 ||
		!atDocumentStart && (!rich.virtual || rich.input.String() != "" || rich.input.Selection() != (text.Range{})) {
		return app.TextState{}, false
	}
	before, at := current.Text(), rich.virtualStart
	if atDocumentStart {
		at = 0
	} else if before == "" {
		if at != 0 || rich.virtualEnd != 0 || rich.virtualSuffix != "" {
			return app.TextState{}, false
		}
		at = 0
	} else if at < 0 || at > rich.virtualEnd || rich.virtualEnd > len(before) || before[at:rich.virtualEnd] != rich.virtualSuffix ||
		!strings.HasSuffix(before[:at], current.Newline()+current.Newline()) &&
			!(at == 0 && rich.virtualInsert == current.Newline()+current.Newline() && strings.HasPrefix(before, rich.virtualInsert)) {
		return app.TextState{}, false
	}
	normalized := strings.ReplaceAll(strings.ReplaceAll(event.Text, "\r\n", "\n"), "\r", "\n")
	inserted := normalized
	if current.Newline() == "\r\n" {
		inserted = strings.ReplaceAll(normalized, "\n", "\r\n")
	}
	if atDocumentStart {
		inserted += current.Newline() + current.Newline()
	}
	if !current.FitsSavedSize(len(before) + len(inserted)) {
		return app.TextState{}, false
	}
	after := before[:at] + inserted + before[at:]
	fragment := markdownedit.Parse([]byte(inserted))
	if len(fragment) == 0 || len(fragment) == 1 && fragment[0].Kind == markdownedit.Paragraph {
		return app.TextState{}, false
	}
	previous, blocks := markdownedit.Parse([]byte(before)), markdownedit.Parse([]byte(after))
	if len(blocks) != len(previous)+len(fragment) {
		return app.TextState{}, false
	}
	insertIndex := 0
	for _, block := range previous {
		if block.End > at {
			break
		}
		insertIndex++
	}
	delta := len(inserted)
	for index, block := range previous {
		target, start, end := index, block.Start, block.End
		if index >= insertIndex {
			if block.Start < at {
				return app.TextState{}, false
			}
			target += len(fragment)
			start += delta
			end += delta
		}
		candidate := blocks[target]
		if candidate.Kind != block.Kind || candidate.Start != start || candidate.End != end ||
			candidate.Visible != block.Visible || candidate.Editable != block.Editable ||
			candidate.Task != block.Task || candidate.Checked != block.Checked ||
			candidate.Code.Info != block.Code.Info || candidate.Code.Visible != block.Code.Visible ||
			(candidate.List == nil) != (block.List == nil) {
			return app.TextState{}, false
		}
		if block.List != nil && candidate.List.Depth != block.List.Depth {
			return app.TextState{}, false
		}
	}
	var projected markdown.Document
	parseTechnicalMarkdown(&projected, after, true)
	if len(projected.Blocks) != len(blocks) {
		return app.TextState{}, false
	}
	normalizeRenderedTasks(&projected, blocks)
	mapping := renderedMapping(&projected, blocks)
	for index, block := range fragment {
		target := insertIndex + index
		candidate := blocks[target]
		if candidate.Kind != block.Kind || candidate.Visible != block.Visible || candidate.Task != block.Task || candidate.Checked != block.Checked {
			return app.TextState{}, false
		}
		if (block.List == nil) != (candidate.List == nil) || block.List != nil && candidate.List.Depth != block.List.Depth {
			return app.TextState{}, false
		}
		switch block.Kind {
		case markdownedit.FencedCode:
			if !block.Code.Editable || block.Code.Math || !candidate.Code.Editable || projected.Blocks[target].Kind != markdown.Code ||
				candidate.Code.Info != block.Code.Info || candidate.Code.Visible != block.Code.Visible ||
				specialSourceBlockIndex(after, &projected, target, blocks) != target {
				return app.TextState{}, false
			}
		case markdownedit.Heading, markdownedit.ListItem, markdownedit.Quote, markdownedit.Paragraph:
			if !block.Editable || !candidate.Editable || block.Visible == "" || mapping[target] != target {
				return app.TextState{}, false
			}
		default:
			return app.TextState{}, false
		}
	}
	history, position := state.renderedHistorySnapshot(current)
	beforeIndex, beforeCaret, beforeVirtual := rich.index, rich.input.Caret(), rich.virtualState()
	current.Editor.BreakUndoGroup()
	if err := current.EditRange(at, at, inserted); err != nil {
		state.message = err.Error()
		return app.TextStateOf(rich.input), true
	}
	current.Editor.BreakUndoGroup()
	state.parseEditableMarkdown(current.Text())
	normalizeRenderedTasks(&state.parsed, blocks)
	target := insertIndex + len(fragment) - 1
	focus, input := richInputID, state.rich.input
	codeTarget := blocks[target].Kind == markdownedit.FencedCode
	if codeTarget {
		state.activateCodeBlock(target)
		if state.codeBlock.active {
			focus, input = codeInputID, state.codeBlock.input
		}
	} else {
		state.activateRendered(target)
		if state.rich.active {
			input = state.rich.input
		}
	}
	if input == nil || codeTarget && !state.codeBlock.active || !codeTarget && !state.rich.active {
		state.message = state.local("内容已插入；请手动切换源码模式检查", "Content inserted; inspect it in source mode")
		state.focusRequest = renderedModeID
		return app.TextState{Redraw: true}, true
	}
	state.rememberRenderedStructure(history, position, before, beforeIndex, beforeCaret, beforeVirtual)
	state.focusRequest = focus
	state.message = ""
	state.invalidator.Invalidate()
	result := app.TextStateOf(input)
	result.Redraw = true
	return result, true
}

func (state *model) pasteRenderedInlineMarkdown(event app.TextEvent) (app.TextState, bool) {
	rich := &state.rich
	current := state.session.Current()
	if event.Kind != app.TextPaste || event.Text == "" || !utf8.ValidString(event.Text) || current == nil || current.ReadOnly() ||
		state.mode != renderedMode || !rich.active || rich.documentID != current.ID || rich.source != current.Text() ||
		rich.input == nil || rich.input.String() != rich.block.Visible || rich.pendingCross || rich.linkOutside || rich.virtualLiteral {
		return app.TextState{}, false
	}
	if _, composing := rich.input.Composition(); composing {
		return app.TextState{}, false
	}
	fragment := markdownedit.Parse([]byte(event.Text))
	if len(fragment) != 1 || fragment[0].Kind != markdownedit.Paragraph || !fragment[0].Editable ||
		fragment[0].Start != 0 || fragment[0].End != len(event.Text) || fragment[0].Visible == "" || fragment[0].Visible == event.Text {
		return app.TextState{}, false
	}
	selection := rich.input.Selection()
	if event.HasReplacement {
		selection.Start, selection.End = event.Replacement.Start, event.Replacement.End
	}
	value := rich.input.String()
	if selection.Start < 0 || selection.End < selection.Start || selection.End > utf8.RuneCountInString(value) {
		return app.TextState{}, false
	}
	startByte, endByte := byteOffsetOfRune(value, selection.Start), byteOffsetOfRune(value, selection.End)
	start, end := 0, 0
	if rich.virtual {
		if rich.block.Kind != markdownedit.Paragraph || value != "" || rich.virtualStart < 0 || rich.virtualEnd > len(rich.source) ||
			rich.virtualStart > rich.virtualEnd || !strings.HasSuffix(rich.source[rich.virtualStart:rich.virtualEnd], rich.virtualSuffix) {
			return app.TextState{}, false
		}
		start, end = rich.virtualStart, rich.virtualStart
	} else {
		block := rich.block
		if block.Kind != markdownedit.Paragraph || !block.Editable || block.Start < 0 || block.End > len(rich.source) ||
			rich.source[block.Start:block.End] != value {
			return app.TextState{}, false
		}
		start, end = block.Start+startByte, block.Start+endByte
	}
	before := rich.source
	after := before[:start] + event.Text + before[end:]
	previous, next := markdownedit.Parse([]byte(before)), markdownedit.Parse([]byte(after))
	target := -1
	for index, block := range next {
		want := value[:startByte] + fragment[0].Visible + value[endByte:]
		if block.Kind == markdownedit.Paragraph && block.Editable && block.Start == start-startByte && block.Visible == want {
			if target >= 0 {
				return app.TextState{}, false
			}
			target = index
		}
	}
	wantCount := len(previous)
	if rich.virtual {
		wantCount++
	}
	if target < 0 || len(next) != wantCount {
		return app.TextState{}, false
	}
	delta := len(event.Text) - (end - start)
	for index, block := range previous {
		nextIndex := index
		if rich.virtual && index >= target {
			nextIndex++
		}
		if !rich.virtual && index == target {
			continue
		}
		candidate := next[nextIndex]
		if block.Start >= end {
			block.Start += delta
			block.End += delta
		}
		if block.Kind != candidate.Kind || block.Start != candidate.Start || block.End != candidate.End ||
			block.Visible != candidate.Visible || block.Editable != candidate.Editable || block.Task != candidate.Task || block.Checked != candidate.Checked {
			return app.TextState{}, false
		}
	}
	var projected markdown.Document
	parseTechnicalMarkdown(&projected, after, true)
	row := -1
	for index, mapped := range renderedMapping(&projected, next) {
		if mapped == target {
			row = index
			break
		}
	}
	if row < 0 {
		return app.TextState{}, false
	}
	history, position := state.renderedHistorySnapshot(current)
	beforeIndex, beforeCaret, beforeVirtual := rich.index, rich.input.Caret(), rich.virtualState()
	current.Editor.BreakUndoGroup()
	if err := current.EditRange(start, end, event.Text); err != nil {
		state.message = err.Error()
		return app.TextStateOf(rich.input), true
	}
	current.Editor.BreakUndoGroup()
	state.parseEditableMarkdown(current.Text())
	state.activateRendered(row)
	state.rich.input.MoveTo(selection.Start+utf8.RuneCountInString(fragment[0].Visible), false)
	state.rememberRenderedStructure(history, position, before, beforeIndex, beforeCaret, beforeVirtual)
	state.focusRequest = richInputID
	state.message = ""
	state.invalidator.Invalidate()
	result := app.TextStateOf(state.rich.input)
	result.Redraw = true
	return result, true
}

// crossHistoryGroup reports how many virtual-text edits the next rendered
// Undo or Redo must replay together. The native text editor decided the
// grouping when it coalesced typing; moveVirtualTextHistory records it on the
// edits it moved, so a recreated input editor still restores the same unit.
// A marked top edit is always reported as recognized: when any part of its
// metadata is inconsistent, or sampling proved that its native unit cannot be
// rebuilt from the retained edits, the caller must refuse the native unit
// instead of replaying a shorter prefix.
func (rich *renderedEditor) crossHistoryGroup(undo bool) (steps int, recognized, valid bool) {
	stack := rich.crossUndo
	if !undo {
		stack = rich.crossRedo
	}
	if len(stack) == 0 {
		return 1, false, false
	}
	top := stack[len(stack)-1]
	if top.unrecovered {
		// Sampling saw a virtual native unit begin at this edit but could not
		// match it completely, because the history bound had already dropped
		// its oldest edits. Replaying the retained part would apply a shorter
		// unit than the native editor did, so report the unit as recognized
		// but unmatched and let the cursor refuse it atomically.
		return 1, true, false
	}
	if !top.virtualText || top.group < 2 {
		return 1, false, false
	}
	if top.group > len(stack) {
		return top.group, true, false
	}
	steps = top.group
	for offset := 0; offset < steps; offset++ {
		edit := stack[len(stack)-1-offset]
		position := top.position - offset
		if !undo {
			position = top.position + offset
		}
		if !edit.virtualText || edit.position != position || edit.index != top.index ||
			edit.beforeVirtual == nil || edit.afterVirtual == nil {
			return steps, true, false
		}
		if offset == 0 {
			continue
		}
		previous := stack[len(stack)-offset]
		if undo {
			if edit.afterVisibleHash != previous.beforeVisibleHash || edit.afterSourceHash != previous.beforeSourceHash ||
				!sameRenderedVirtual(edit.afterVirtual, previous.beforeVirtual) {
				return steps, true, false
			}
		} else if edit.beforeVisibleHash != previous.afterVisibleHash || edit.beforeSourceHash != previous.afterSourceHash ||
			!sameRenderedVirtual(edit.beforeVirtual, previous.afterVirtual) {
			return steps, true, false
		}
	}
	return steps, true, true
}

func sameRenderedVirtual(left, right *renderedVirtualState) bool {
	if left == nil || right == nil {
		return left == right
	}
	return *left == *right
}

func (state *model) stepCrossHistory(undo, nativeApplied bool) (app.TextState, bool) {
	steps, recognized, valid := state.rich.crossHistoryGroup(undo)
	if !recognized {
		return state.stepCrossHistoryEdit(undo, nativeApplied)
	}
	// Native input history already moved one unit. Its own event path owns the
	// visible editor; only the recreated-input fallback replays the metadata.
	if nativeApplied {
		return state.stepCrossHistoryEdit(undo, nativeApplied)
	}
	stack := state.rich.crossUndo
	if !undo {
		stack = state.rich.crossRedo
	}
	position := stack[len(stack)-1].position
	if !undo {
		position--
	}
	// A marked unit deeper in the redo stack is not the next source step; the
	// ordinary history path must still be able to replay the step in front.
	if state.rich.appliedEdits+state.rich.sourceHistoryOffset != position {
		return state.stepCrossHistoryEdit(undo, nativeApplied)
	}
	if !valid {
		return state.refuseCrossHistory()
	}
	return state.stepCrossHistoryGroup(undo, steps)
}

func (state *model) refuseCrossHistory() (app.TextState, bool) {
	state.message = "无法同步跨格式撤销历史；原文未改变"
	return renderedHistoryInputState(state.rich.input), true
}

// stepCrossHistoryGroup advances the authoritative source editor through a
// marked native unit and only publishes the rendered view once the final
// source, visible target, and selection all match. Any mismatch reverses the
// source steps already performed; metadata and counters stay untouched.
func (state *model) stepCrossHistoryGroup(undo bool, steps int) (app.TextState, bool) {
	rich := &state.rich
	current := state.session.Current()
	if current == nil || current.ID != rich.documentID || steps < 2 {
		return state.refuseCrossHistory()
	}
	stack := rich.crossUndo
	if !undo {
		stack = rich.crossRedo
	}
	if steps > len(stack) {
		return state.refuseCrossHistory()
	}
	top := stack[len(stack)-1]
	position := top.position
	if !undo {
		position--
	}
	if rich.appliedEdits+rich.sourceHistoryOffset != position {
		return state.refuseCrossHistory()
	}
	firstSource, firstVisible, firstVirtual := top.afterSourceHash, top.afterVisibleHash, top.afterVirtual
	if !undo {
		firstSource, firstVisible, firstVirtual = top.beforeSourceHash, top.beforeVisibleHash, top.beforeVirtual
	}
	if firstVirtual == nil || sha256.Sum256([]byte(current.Text())) != firstSource {
		return state.refuseCrossHistory()
	}
	base := rich
	var target renderedEditor
	relocated := !rich.active || rich.index != top.index || !rich.virtual || rich.virtualState() == nil ||
		!sameRenderedVirtual(rich.virtualState(), firstVirtual)
	if relocated {
		var valid bool
		target, valid = renderedHistoryTarget(current, top.index, firstVirtual)
		if !valid {
			return state.refuseCrossHistory()
		}
		target.renderedHistory = rich.renderedHistory
		target.sourceHistoryOffset = rich.appliedEdits + rich.sourceHistoryOffset
		base = &target
	}
	if base.input == nil || sha256.Sum256([]byte(base.input.String())) != firstVisible {
		return state.refuseCrossHistory()
	}
	final := stack[len(stack)-steps]
	finalSource, finalVisible, finalVirtual, finalSelection := final.beforeSourceHash, final.beforeVisibleHash, final.beforeVirtual, final.beforeSelect
	if !undo {
		finalSource, finalVisible, finalVirtual, finalSelection = final.afterSourceHash, final.afterVisibleHash, final.afterVirtual, final.afterSelect
	}
	if finalVirtual == nil {
		return state.refuseCrossHistory()
	}
	originalSelection := current.Editor.Selection()
	if current.Editor.Caret() == originalSelection.Start {
		originalSelection.Start, originalSelection.End = originalSelection.End, originalSelection.Start
	}
	applied := 0
	reverse := func() (app.TextState, bool) {
		for step := 0; step < applied; step++ {
			if undo {
				current.Editor.Redo()
			} else {
				current.Editor.Undo()
			}
		}
		current.Editor.SetSelection(originalSelection)
		return state.refuseCrossHistory()
	}
	for offset := 0; offset < steps; offset++ {
		edit := stack[len(stack)-1-offset]
		changed := false
		if undo {
			changed = current.Editor.Undo()
		} else {
			changed = current.Editor.Redo()
		}
		if !changed {
			return reverse()
		}
		applied++
		want := edit.beforeSourceHash
		if !undo {
			want = edit.afterSourceHash
		}
		if sha256.Sum256([]byte(current.Text())) != want {
			return reverse()
		}
	}
	candidate, valid := renderedVirtualHistoryEditor(current, final.index, 0, finalVirtual)
	if !valid || final.index != top.index || sha256.Sum256([]byte(candidate.input.String())) != finalVisible {
		return reverse()
	}
	selection := finalSelection
	start, end := min(selection.Start, selection.End), max(selection.Start, selection.End)
	if start < 0 || end > candidate.input.RuneCount() {
		return reverse()
	}
	if sha256.Sum256([]byte(current.Text())) != finalSource {
		return reverse()
	}
	group := make([]renderedCrossEdit, steps)
	for offset := range steps {
		group[offset] = stack[len(stack)-1-offset]
	}
	if relocated {
		state.rich = target
		rich = &state.rich
	}
	if undo {
		rich.crossUndo = rich.crossUndo[:len(rich.crossUndo)-steps]
		for _, edit := range group {
			rich.crossRedo = appendRenderedHistory(rich.crossRedo, edit)
		}
		rich.sourceHistoryOffset -= steps
	} else {
		rich.crossRedo = rich.crossRedo[:len(rich.crossRedo)-steps]
		for _, edit := range group {
			rich.crossUndo = appendRenderedHistory(rich.crossUndo, edit)
		}
		rich.sourceHistoryOffset += steps
	}
	rich.source = current.Text()
	rich.virtual = true
	rich.virtualStart, rich.virtualEnd = candidate.virtualStart, candidate.virtualEnd
	rich.virtualSuffix, rich.virtualInsert = candidate.virtualSuffix, candidate.virtualInsert
	rich.virtualDepth = candidate.virtualDepth
	rich.index, rich.sourceIndex = candidate.index, candidate.sourceIndex
	rich.block = candidate.block
	if rich.input == nil || rich.input.String() != candidate.input.String() {
		rich.input = candidate.input
	}
	rich.input.SetSelection(selection)
	if relocated {
		state.focusRequest = richInputID
	}
	rich.trimHistory(current)
	state.message = ""
	return app.TextStateOf(rich.input), true
}

func (state *model) stepCrossHistoryEdit(undo, nativeApplied bool) (app.TextState, bool) {
	rich := &state.rich
	stack := rich.crossUndo
	if !undo {
		stack = rich.crossRedo
	}
	if len(stack) == 0 {
		return app.TextState{}, false
	}
	edit := stack[len(stack)-1]
	if edit.virtualText && nativeApplied {
		return app.TextState{}, false
	}
	position := edit.position
	if !undo {
		position--
	}
	if rich.appliedEdits+rich.sourceHistoryOffset != position {
		return app.TextState{}, false
	}
	current := state.session.Current()
	if current == nil || current.ID != rich.documentID {
		return app.TextState{}, false
	}
	wantVisible, haveSource, wantSource := edit.beforeVisibleHash, edit.afterSourceHash, edit.beforeSourceHash
	haveVisible := edit.afterVisibleHash
	haveVirtual := edit.afterVirtual
	if !undo {
		wantVisible, haveSource, wantSource = edit.afterVisibleHash, edit.beforeSourceHash, edit.afterSourceHash
		haveVisible = edit.beforeVisibleHash
		haveVirtual = edit.beforeVirtual
	}
	if sha256.Sum256([]byte(current.Text())) != haveSource || nativeApplied && rich.index != edit.index {
		return app.TextState{}, false
	}
	relocated := !nativeApplied && (!rich.active || rich.index != edit.index || haveVirtual != nil && !rich.virtual)
	if !nativeApplied && haveVirtual != nil {
		virtual := rich.virtualState()
		relocated = relocated || virtual == nil || *virtual != *haveVirtual
	}
	if relocated {
		target, valid := renderedHistoryTarget(current, edit.index, haveVirtual)
		if !valid {
			return app.TextState{}, false
		}
		target.renderedHistory = rich.renderedHistory
		target.sourceHistoryOffset = rich.appliedEdits + rich.sourceHistoryOffset
		rich = &target
	}
	expectedVisible := wantVisible
	if !nativeApplied {
		expectedVisible = haveVisible
	}
	if sha256.Sum256([]byte(rich.input.String())) != expectedVisible {
		return app.TextState{}, false
	}
	var changed bool
	if undo {
		changed = current.Editor.Undo()
	} else {
		changed = current.Editor.Redo()
	}
	block, sourceIndex, virtualEnd := markdownedit.Block{}, rich.sourceIndex, rich.virtualEnd
	valid := false
	if rich.virtual {
		virtual := rich.virtualState()
		virtual.end += len(current.Text()) - len(rich.source)
		candidate, ok := renderedVirtualHistoryEditor(current, rich.index, 0, virtual)
		if ok {
			block, sourceIndex, virtualEnd, valid = candidate.block, candidate.sourceIndex, candidate.virtualEnd, true
		}
	} else {
		blocks := markdownedit.Parse([]byte(current.Text()))
		if sourceIndex >= 0 && sourceIndex < len(blocks) && blocks[sourceIndex].Editable {
			block, valid = blocks[sourceIndex], true
		}
	}
	if !changed || sha256.Sum256([]byte(current.Text())) != wantSource || !valid || sha256.Sum256([]byte(block.Visible)) != wantVisible {
		steps := 0
		if changed {
			steps = 1
		}
		if nativeApplied {
			state.restoreRenderedHistory(undo, steps)
		} else if changed {
			if undo {
				current.Editor.Redo()
			} else {
				current.Editor.Undo()
			}
		}
		state.message = "无法同步跨格式撤销历史；原文未改变"
		return renderedHistoryInputState(state.rich.input), true
	}
	if relocated {
		state.rich = *rich
		rich = &state.rich
		state.focusRequest = richInputID
	}
	if undo {
		rich.crossUndo = rich.crossUndo[:len(rich.crossUndo)-1]
		rich.crossRedo = appendRenderedHistory(rich.crossRedo, edit)
		if nativeApplied {
			rich.appliedEdits--
			rich.undoneEdits++
		} else {
			rich.sourceHistoryOffset--
		}
	} else {
		rich.crossRedo = rich.crossRedo[:len(rich.crossRedo)-1]
		rich.crossUndo = appendRenderedHistory(rich.crossUndo, edit)
		if nativeApplied {
			rich.appliedEdits++
			rich.undoneEdits--
		} else {
			rich.sourceHistoryOffset++
		}
	}
	rich.source = current.Text()
	rich.block, rich.sourceIndex, rich.virtualEnd = block, sourceIndex, virtualEnd
	if !nativeApplied {
		if rich.input.String() != rich.block.Visible {
			rich.input = text.NewEditor(rich.block.Visible)
		}
		selection := edit.beforeSelect
		if !undo {
			selection = edit.afterSelect
		}
		rich.input.SetSelection(selection)
	}
	rich.linkOutside = edit.beforeLinkOutside
	rich.linkContinueSourceEnd = edit.beforeLinkSourceEnd
	if !undo {
		rich.linkOutside = edit.afterLinkOutside
		rich.linkContinueSourceEnd = edit.afterLinkSourceEnd
	}
	rich.linkContinuePending = !undo && edit.afterLinkContinuation
	if rich.linkContinuePending {
		rich.linkContinueCaret = max(edit.afterSelect.Start, edit.afterSelect.End)
	}
	rich.trimHistory(current)
	state.message = ""
	return app.TextStateOf(rich.input), true
}

func (state *model) stepSourceHistory(command app.TextCommand, hadInputHistory bool) app.TextState {
	rich := &state.rich
	input := rich.input
	if hadInputHistory {
		return app.TextStateOf(input)
	}
	current := state.session.Current()
	if result, handled := state.stepStructureHistory(command == app.TextUndo); handled {
		return result
	}
	beforeSource := current.Text()
	changed := false
	switch command {
	case app.TextUndo:
		changed = state.stepMarkdownEdit(current, true)
	case app.TextRedo:
		changed = state.stepMarkdownEdit(current, false)
	}
	if !changed {
		return renderedHistoryInputState(input)
	}
	if result, restored := state.restoreSpecialSourceHistory(current, beforeSource, command); restored {
		return result
	}
	if state.restoreOtherRenderedHistory(current, beforeSource, command) {
		return renderedHistoryInputState(state.rich.input)
	}
	if input == nil {
		state.specialHistorySourceFallback()
		return app.TextState{}
	}
	if rich.virtual {
		if state.restoreVirtualSourceHistory(current, command) {
			return renderedHistoryInputState(state.rich.input)
		}
		state.specialHistorySourceFallback()
		return app.TextStateOf(input)
	}
	blocks := markdownedit.Parse([]byte(current.Text()))
	if rich.sourceIndex >= len(blocks) || !blocks[rich.sourceIndex].Editable || blocks[rich.sourceIndex].Kind != rich.block.Kind {
		state.specialHistorySourceFallback()
		return app.TextStateOf(input)
	}
	block := blocks[rich.sourceIndex]
	if block.Start != rich.block.Start || current.Text()[:block.Start] != rich.source[:rich.block.Start] || current.Text()[block.End:] != rich.source[rich.block.End:] {
		state.specialHistorySourceFallback()
		return app.TextStateOf(input)
	}
	selection := current.Editor.Selection()
	source := current.Text()
	from, to, err := markdownedit.VisibleRangeAtSource([]byte(source), block, byteOffsetOfRune(source, selection.Start), byteOffsetOfRune(source, selection.End))
	if err != nil {
		state.specialHistorySourceFallback()
		return app.TextStateOf(input)
	}
	visible := text.Range{Start: utf8.RuneCountInString(block.Visible[:from]), End: utf8.RuneCountInString(block.Visible[:to])}
	if current.Editor.Caret() == selection.Start {
		visible.Start, visible.End = visible.End, visible.Start
	}
	rich.input = text.NewEditor(block.Visible)
	rich.input.SetSelection(visible)
	if command == app.TextUndo {
		rich.sourceHistoryOffset--
	} else {
		rich.sourceHistoryOffset++
	}
	rich.block = block
	rich.source = current.Text()
	rich.trimHistory(current)
	return app.TextStateOf(rich.input)
}

func (state *model) restoreRenderedHistory(undo bool, steps int) {
	current := state.session.Current()
	for range steps {
		if undo {
			current.Editor.Redo()
		} else {
			current.Editor.Undo()
		}
	}
	if undo {
		state.rich.input.Redo()
	} else {
		state.rich.input.Undo()
	}
}

func (state *model) insertRenderedNewline() gfx.EventResult {
	if !state.rich.active {
		return gfx.EventResult{}
	}
	if _, composing := state.rich.input.Composition(); composing {
		return gfx.EventResult{}
	}
	current := state.session.Current()
	if state.rich.block.IsCard() {
		rich := &state.rich
		selection := directedCodeSelection(rich.input)
		if rich.input.String() == rich.block.Visible {
			rich.input.BreakUndoGroup()
			rich.pendingCross, rich.crossInputChange, rich.crossSelection = true, true, selection
			rich.crossStart = byteOffsetOfRune(rich.block.Visible, min(selection.Start, selection.End))
			rich.crossEnd = byteOffsetOfRune(rich.block.Visible, max(selection.Start, selection.End))
		}
		rich.input.Insert("\n")
		state.syncRendered(current)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
	}
	value := state.rich.input.String()
	selection := state.rich.input.Selection()
	newline := current.Newline()
	if !state.rich.virtual && state.rich.index == 0 && (state.rich.block.Kind == markdownedit.Paragraph || state.rich.block.Kind == markdownedit.Heading) &&
		(state.rich.block.Start == 0 || state.rich.block.Kind == markdownedit.Heading) &&
		state.rich.block.Visible == value && value != "" && selection == (text.Range{}) {
		prior := state.rich
		source := current.Text()
		prefix := newline + newline
		before, after := markdownedit.Parse([]byte(source)), markdownedit.Parse([]byte(prefix+source))
		valid := len(before) > 0 && len(before) == len(after)
		for index := range before {
			original, shifted := before[index], after[index]
			if original.Kind != shifted.Kind || original.Start+len(prefix) != shifted.Start || original.End+len(prefix) != shifted.End ||
				original.Visible != shifted.Visible || original.Editable != shifted.Editable || original.Task != shifted.Task || original.Checked != shifted.Checked ||
				(original.List == nil) != (shifted.List == nil) || original.List != nil && original.List.Depth != shifted.List.Depth {
				valid = false
				break
			}
		}
		if valid {
			if err := current.EditRange(0, 0, prefix); err != nil {
				state.message = err.Error()
				return gfx.EventResult{Handled: true, Repaint: true}
			}
			state.rich = renderedEditor{
				active: true, virtual: true, index: 0, documentID: current.ID,
				source: current.Text(), input: text.NewEditor(""), block: markdownedit.Block{Kind: markdownedit.Paragraph},
				virtualInsert: prefix,
			}
			state.rememberRenderedStructure(prior.renderedHistory, prior.appliedEdits+prior.sourceHistoryOffset, prior.source, prior.index, prior.input.Caret(), prior.virtualState())
			state.historyReveal = true
			return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
		}
	}
	if state.rich.block.Kind == markdownedit.ListItem && value == "" && (!state.rich.virtual || state.rich.block.List != nil && !strings.HasPrefix(state.rich.virtualInsert, newline)) {
		return state.exitRenderedEmptyList(current)
	}
	if state.rich.virtual && value == "" && selection == (text.Range{}) {
		prior := state.rich
		switch prior.block.Kind {
		case markdownedit.Paragraph:
			if err := current.EditRange(prior.virtualStart, prior.virtualStart, newline); err != nil {
				state.message = err.Error()
				return gfx.EventResult{Handled: true, Repaint: true}
			}
			state.rich = renderedEditor{
				active: true, virtual: true, index: prior.index, documentID: current.ID,
				source: current.Text(), input: text.NewEditor(""), block: markdownedit.Block{Kind: markdownedit.Paragraph},
				virtualStart: prior.virtualStart + len(newline), virtualEnd: prior.virtualEnd + len(newline),
				virtualSuffix: prior.virtualSuffix, virtualInsert: newline, virtualDepth: prior.virtualDepth + 1,
			}
			state.rememberRenderedStructure(prior.renderedHistory, prior.appliedEdits+prior.sourceHistoryOffset, prior.source, prior.index, prior.input.Caret(), prior.virtualState())
			return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
		case markdownedit.ListItem:
			if strings.HasPrefix(prior.virtualInsert, newline) {
				marker := strings.TrimPrefix(prior.virtualInsert, newline)
				start := prior.virtualStart - len(marker)
				if start < 0 || marker == "" {
					break
				}
				if err := current.EditRange(start, prior.virtualStart, newline); err != nil {
					state.message = err.Error()
					return gfx.EventResult{Handled: true, Repaint: true}
				}
				state.rich = renderedEditor{
					active: true, virtual: true, index: prior.index, documentID: current.ID,
					source: current.Text(), input: text.NewEditor(""), block: markdownedit.Block{Kind: markdownedit.Paragraph},
					virtualStart: start + len(newline), virtualEnd: start + 2*len(newline),
					virtualSuffix: newline, virtualInsert: newline,
				}
				state.rememberRenderedStructure(prior.renderedHistory, prior.appliedEdits+prior.sourceHistoryOffset, prior.source, prior.index, prior.input.Caret(), prior.virtualState())
				return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
			}
			if prior.virtualInsert != "" && prior.virtualStart >= len(prior.virtualInsert) && current.Text()[prior.virtualStart-len(prior.virtualInsert):prior.virtualStart] == prior.virtualInsert {
				start := prior.virtualStart - len(prior.virtualInsert)
				if err := current.EditRange(start, prior.virtualStart, ""); err != nil {
					state.message = err.Error()
					return gfx.EventResult{Handled: true, Repaint: true}
				}
				state.rich = renderedEditor{
					active: true, virtual: true, index: prior.index, documentID: current.ID,
					source: current.Text(), input: text.NewEditor(""), block: markdownedit.Block{Kind: markdownedit.Paragraph},
					virtualStart: start, virtualEnd: start + len(prior.virtualSuffix),
					virtualSuffix: prior.virtualSuffix,
				}
				state.rememberRenderedStructure(prior.renderedHistory, prior.appliedEdits+prior.sourceHistoryOffset, prior.source, prior.index, prior.input.Caret(), prior.virtualState())
				return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
			}
		}
	}
	blockEnd := state.rich.block.End
	if state.rich.block.Kind == markdownedit.Heading && !state.rich.virtual {
		lineEnd := formatLineEnd(current.Text(), blockEnd)
		if markerStart, _, centered := markdownsyntax.CenterHeadingMarkerRange([]byte(current.Text()), formatLineStart(current.Text(), blockEnd), lineEnd); centered && blockEnd <= markerStart {
			blockEnd = lineEnd
		}
	}
	prose := state.rich.block.Kind == markdownedit.Paragraph || state.rich.block.Kind == markdownedit.Heading
	terminal := blockEnd <= len(current.Text()) && strings.Trim(current.Text()[blockEnd:], "\r\n") == ""
	between := state.rich.index+1 < len(state.parsed.Blocks) && strings.HasPrefix(current.Text()[blockEnd:], newline+newline)
	if prose && (!state.rich.virtual || value != "") && selection.Start == selection.End && selection.End == state.rich.input.RuneCount() && (terminal || between) {
		prior := state.rich
		suffix := ""
		if terminal {
			suffix = current.Text()[blockEnd:]
		}
		if err := current.EditRange(blockEnd, blockEnd, newline+newline); err != nil {
			state.message = err.Error()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		state.rich = renderedEditor{
			active: true, virtual: true, index: state.rich.index + 1, documentID: current.ID,
			source: current.Text(), input: text.NewEditor(""), block: markdownedit.Block{Kind: markdownedit.Paragraph},
			virtualStart: blockEnd + 2*len(newline), virtualEnd: blockEnd + 2*len(newline) + len(suffix), virtualSuffix: suffix, virtualInsert: newline + newline,
		}
		state.rememberRenderedStructure(prior.renderedHistory, prior.appliedEdits+prior.sourceHistoryOffset, prior.source, prior.index, prior.input.Caret(), prior.virtualState())
		state.historyReveal = true
		return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
	}
	if state.rich.block.Kind == markdownedit.ListItem && (!state.rich.virtual || value != "") {
		listStart, listEnd := state.rich.block.Start, state.rich.block.End
		if state.rich.virtual && (listEnd <= listStart || listEnd > len(current.Text())) {
			listStart = state.rich.virtualStart
			listEnd = state.rich.virtualEnd - len(state.rich.virtualSuffix)
		}
		if listStart >= 0 && listEnd >= listStart && listEnd <= len(current.Text()) {
			lineStart := strings.LastIndexByte(current.Text()[:listStart], '\n') + 1
			prefix := current.Text()[lineStart:listStart]
			task := state.rich.block.Task
			if task && state.rich.block.TaskStart >= lineStart && state.rich.block.TaskStart <= listStart {
				prefix = current.Text()[lineStart:state.rich.block.TaskStart]
			} else if !task {
				for _, box := range []string{"[ ] ", "[x] ", "[X] "} {
					if trimmed, ok := strings.CutSuffix(prefix, box); ok {
						prefix, task = trimmed, true
						break
					}
				}
			}
			indent := prefix[:len(prefix)-len(strings.TrimLeft(prefix, " \t"))]
			marker := nextListMarker(strings.TrimLeft(prefix, " \t"))
			if marker != "" {
				marker = indent + marker
				if task {
					marker += "[ ] "
				}
				listTerminal := listEnd == len(current.Text()) || listEnd+len(newline) == len(current.Text()) && strings.HasSuffix(current.Text(), newline)
				atLineEnd := listEnd == len(current.Text()) || strings.HasPrefix(current.Text()[listEnd:], newline)
				if selection.Start == selection.End && selection.End == state.rich.input.RuneCount() && atLineEnd {
					prior := state.rich
					insert := newline + marker
					suffix := ""
					if listTerminal {
						suffix = current.Text()[listEnd:]
					}
					if err := current.EditRange(listEnd, listEnd, insert); err != nil {
						state.message = err.Error()
						return gfx.EventResult{Handled: true, Repaint: true}
					}
					state.rich = renderedEditor{
						active: true, virtual: true, index: state.rich.index + 1, documentID: current.ID,
						source: current.Text(), input: text.NewEditor(""), block: markdownedit.Block{Kind: markdownedit.ListItem},
						virtualStart: listEnd + len(insert), virtualEnd: listEnd + len(insert) + len(suffix), virtualSuffix: suffix, virtualInsert: insert,
					}
					state.rememberRenderedStructure(prior.renderedHistory, prior.appliedEdits+prior.sourceHistoryOffset, prior.source, prior.index, prior.input.Caret(), prior.virtualState())
					return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
				}
				if selection.Start == selection.End && selection.Start > 0 && selection.End < state.rich.input.RuneCount() {
					splitSource := []byte(current.Text())
					startByte := byteOffsetOfRune(value, selection.Start)
					begin, beginErr := markdownedit.CrossBlockEdgeAt(splitSource, state.rich.block, startByte, false)
					finish, finishErr := markdownedit.CrossBlockEdgeAt(splitSource, state.rich.block, startByte, true)
					if beginErr == nil && finishErr == nil && begin.Offset <= finish.Offset {
						right := strings.TrimLeft(value[startByte:], " \t")
						trimSpaces := len(value[startByte:]) - len(right)
						finishOffset := finish.Offset
						if finishOffset+trimSpaces <= len(splitSource) && string(splitSource[finishOffset:finishOffset+trimSpaces]) == value[startByte:startByte+trimSpaces] {
							finishOffset += trimSpaces
						}
						insert := begin.Retain + newline + marker + finish.Retain
						candidate := string(splitSource[:begin.Offset]) + insert + string(splitSource[finishOffset:])
						blocks := markdownedit.Parse([]byte(candidate))
						rightStart := begin.Offset + len(begin.Retain) + len(newline) + len(marker)
						rightIndex := -1
						for idx, block := range blocks {
							if block.Editable && block.Kind == markdownedit.ListItem && block.Start == rightStart && block.Visible == right {
								rightIndex = idx
								break
							}
						}
						if rightIndex >= 0 {
							if err := current.EditRange(begin.Offset, finishOffset, insert); err != nil {
								state.message = err.Error()
								return gfx.EventResult{Handled: true, Repaint: true}
							}
							state.parseEditableMarkdown(current.Text())
							normalizeRenderedTasks(&state.parsed, blocks)
							mapping := renderedMapping(&state.parsed, blocks)
							nextIndex := state.rich.index + 1
							if current.Text() == candidate && nextIndex < len(mapping) && mapping[nextIndex] == rightIndex {
								input := text.NewEditor(right)
								input.MoveTo(0, false)
								history, position := state.rich.renderedHistory, state.rich.appliedEdits+state.rich.sourceHistoryOffset
								beforeVirtual := state.rich.virtualState()
								state.rich = renderedEditor{
									active: true, index: nextIndex, sourceIndex: rightIndex, documentID: current.ID,
									source: current.Text(), block: blocks[rightIndex], input: input,
								}
								state.rememberRenderedStructure(history, position, string(splitSource), nextIndex-1, selection.End, beforeVirtual)
								return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
							}
						}
					}
				}
			}
		}
	}
	source := []byte(current.Text())
	startByte, endByte := byteOffsetOfRune(value, selection.Start), byteOffsetOfRune(value, selection.End)
	begin, beginErr := markdownedit.CrossBlockEdgeAt(source, state.rich.block, startByte, false)
	finish, finishErr := markdownedit.CrossBlockEdgeAt(source, state.rich.block, endByte, true)
	mapped := beginErr == nil && finishErr == nil && begin.Offset <= finish.Offset
	if prose && mapped && selection.Start == selection.End && selection.Start > 0 && selection.End < state.rich.input.RuneCount() {
		if state.rich.block.Kind == markdownedit.Heading {
			lineEnd := formatLineEnd(current.Text(), state.rich.block.Start)
			markerStart, _, centered := markdownsyntax.CenterHeadingMarkerRange(source, formatLineStart(current.Text(), state.rich.block.Start), lineEnd)
			if centered && finish.Offset <= markerStart {
				left, right := value[:startByte], value[endByte:]
				insert := begin.Retain + string(source[markerStart:lineEnd]) + newline + newline + finish.Retain + string(source[finish.Offset:markerStart])
				candidate := string(source[:begin.Offset]) + insert + string(source[lineEnd:])
				blocks := markdownedit.Parse([]byte(candidate))
				leftIndex := -1
				for index, block := range blocks {
					if block.Editable && block.Kind == markdownedit.Heading && block.Start == state.rich.block.Start && block.Visible == left {
						leftIndex = index
					}
				}
				rightIndex := leftIndex + 1
				rightStart := begin.Offset + len(begin.Retain) + lineEnd - markerStart + 2*len(newline)
				if leftIndex >= 0 && rightIndex < len(blocks) && blocks[rightIndex].Editable && blocks[rightIndex].Kind == markdownedit.Paragraph &&
					blocks[rightIndex].Start == rightStart && blocks[rightIndex].Visible == right {
					prior := state.rich
					if err := current.EditRange(begin.Offset, lineEnd, insert); err != nil {
						state.message = err.Error()
						return gfx.EventResult{Handled: true, Repaint: true}
					}
					state.parseEditableMarkdown(current.Text())
					mapping := renderedMapping(&state.parsed, blocks)
					nextIndex := prior.index + 1
					if current.Text() == candidate && nextIndex < len(mapping) && mapping[nextIndex] == rightIndex {
						input := text.NewEditor(right)
						input.MoveTo(0, false)
						state.rich = renderedEditor{active: true, index: nextIndex, sourceIndex: rightIndex, documentID: current.ID, source: current.Text(), block: blocks[rightIndex], input: input}
						state.rememberRenderedStructure(prior.renderedHistory, prior.appliedEdits+prior.sourceHistoryOffset, string(source), prior.index, selection.End, prior.virtualState())
						return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
					}
					state.specialHistorySourceFallback()
					return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedModeID}
				}
			}
		}
		insert := begin.Retain + newline + newline + finish.Retain
		candidate := string(source[:begin.Offset]) + insert + string(source[finish.Offset:])
		blocks := markdownedit.Parse([]byte(candidate))
		left, right, rightIndex := value[:startByte], value[endByte:], -1
		leftEnd := begin.Offset + len(begin.Retain)
		rightStart := leftEnd + 2*len(newline)
		rightEnd := state.rich.block.End + len(insert) - (finish.Offset - begin.Offset)
		validLeft := false
		for index, block := range blocks {
			if !block.Editable {
				continue
			}
			if block.Kind == state.rich.block.Kind && block.Start == state.rich.block.Start && block.End == leftEnd && block.Visible == left {
				validLeft = true
			}
			if block.Kind == markdownedit.Paragraph && block.Start == rightStart && block.End == rightEnd && block.Visible == right {
				rightIndex = index
			}
		}
		if validLeft && rightIndex >= 0 {
			index := state.rich.index + 1
			if err := current.EditRange(begin.Offset, finish.Offset, insert); err != nil {
				state.message = err.Error()
				return gfx.EventResult{Handled: true, Repaint: true}
			}
			state.parseEditableMarkdown(current.Text())
			mapping := renderedMapping(&state.parsed, blocks)
			if current.Text() == candidate && index < len(mapping) && mapping[index] == rightIndex {
				input := text.NewEditor(right)
				input.MoveTo(0, false)
				history, position := state.rich.renderedHistory, state.rich.appliedEdits+state.rich.sourceHistoryOffset
				beforeVirtual := state.rich.virtualState()
				state.rich = renderedEditor{
					active: true, index: index, sourceIndex: rightIndex, documentID: current.ID,
					source: current.Text(), block: blocks[rightIndex], input: input,
				}
				state.rememberRenderedStructure(history, position, string(source), index-1, selection.End, beforeVirtual)
				return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
			}
			state.specialHistorySourceFallback()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedModeID}
		}
	}
	state.message = "此处无法安全换行；原文未改，请手动切源码模式处理"
	return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
}

func nextListMarker(marker string) string {
	if marker == "- " || marker == "* " || marker == "+ " {
		return marker
	}
	if len(marker) < 3 || marker[len(marker)-1] != ' ' || marker[len(marker)-2] != '.' && marker[len(marker)-2] != ')' {
		return ""
	}
	for _, digit := range marker[:len(marker)-2] {
		if digit < '0' || digit > '9' {
			return ""
		}
	}
	number, err := strconv.Atoi(marker[:len(marker)-2])
	if err != nil || number == int(^uint(0)>>1) {
		return ""
	}
	return strconv.Itoa(number+1) + marker[len(marker)-2:]
}

func (state *model) removeVirtualParagraph() gfx.EventResult {
	rich := &state.rich
	if !rich.active || !rich.virtual || rich.index == 0 && rich.virtualDepth == 0 || rich.appliedEdits != 0 || rich.input.String() != "" || rich.input.Selection() != (text.Range{}) {
		return gfx.EventResult{}
	}
	current := state.session.Current()
	if current == nil || current.ID != rich.documentID || current.Text() != rich.source {
		return gfx.EventResult{}
	}
	if n := len(rich.structureUndo); n > 0 && rich.structureUndo[n-1].noBackspaceUndo {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
	}
	if _, handled := state.stepStructureHistory(true); handled {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	return gfx.EventResult{}
}

func (state *model) mergeRenderedParagraph() gfx.EventResult {
	rich := &state.rich
	if !rich.active || rich.virtual || rich.block.Kind != markdownedit.Paragraph || rich.index < 1 {
		return gfx.EventResult{}
	}
	if _, composing := rich.input.Composition(); composing {
		return gfx.EventResult{}
	}
	selection := rich.input.Selection()
	if selection.Start != 0 || selection.End != 0 {
		return gfx.EventResult{}
	}
	current := state.session.Current()
	if current == nil || current.Text() != rich.source {
		return gfx.EventResult{}
	}
	blocks := markdownedit.Parse([]byte(rich.source))
	mapping := renderedMapping(&state.parsed, blocks)
	previousIndex := rich.index - 1
	if previousIndex >= len(mapping) || mapping[previousIndex] < 0 {
		return state.refuseRenderedParagraphMerge()
	}
	previous := blocks[mapping[previousIndex]]
	if previous.Kind == markdownedit.Heading {
		lineEnd := formatLineEnd(rich.source, previous.Start)
		markerStart, _, centered := markdownsyntax.CenterHeadingMarkerRange([]byte(rich.source), formatLineStart(rich.source, previous.Start), lineEnd)
		if centered && markerStart >= previous.End && lineEnd+2*len(current.Newline()) == rich.block.Start &&
			strings.HasPrefix(rich.source[lineEnd:rich.block.Start], current.Newline()+current.Newline()) {
			merged := previous.Visible + rich.block.Visible
			insert := rich.source[rich.block.Start:rich.block.End] + rich.source[markerStart:lineEnd]
			candidate := rich.source[:markerStart] + insert + rich.source[rich.block.End:]
			parsed := markdownedit.Parse([]byte(candidate))
			for index, block := range parsed {
				if !block.Editable || block.Kind != markdownedit.Heading || block.Start != previous.Start || block.Visible != merged {
					continue
				}
				if _, _, ok := markdownsyntax.CenterHeadingMarkerRange([]byte(candidate), formatLineStart(candidate, block.Start), formatLineEnd(candidate, block.Start)); !ok {
					continue
				}
				if err := current.EditRange(markerStart, rich.block.End, insert); err != nil {
					state.message = err.Error()
					return gfx.EventResult{Handled: true, Repaint: true}
				}
				state.parseEditableMarkdown(current.Text())
				nextMapping := renderedMapping(&state.parsed, parsed)
				if current.Text() != candidate || previousIndex >= len(nextMapping) || nextMapping[previousIndex] != index {
					state.specialHistorySourceFallback()
					return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedModeID}
				}
				input := text.NewEditor(merged)
				input.MoveTo(utf8.RuneCountInString(previous.Visible), false)
				history, position, beforeSource, beforeIndex := rich.renderedHistory, rich.appliedEdits+rich.sourceHistoryOffset, rich.source, rich.index
				state.rich = renderedEditor{active: true, index: previousIndex, sourceIndex: index, documentID: current.ID, source: current.Text(), block: parsed[index], input: input}
				state.rememberRenderedStructure(history, position, beforeSource, beforeIndex, 0, nil)
				return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
			}
		}
	}
	if (previous.Kind != markdownedit.Paragraph && previous.Kind != markdownedit.Heading) || previous.End > rich.block.Start || rich.block.Start > len(rich.source) || rich.source[previous.End:rich.block.Start] != current.Newline()+current.Newline() {
		return state.refuseRenderedParagraphMerge()
	}
	merged := previous.Visible + rich.block.Visible
	candidate := rich.source[:previous.End] + rich.source[rich.block.Start:]
	parsed := markdownedit.Parse([]byte(candidate))
	mergedIndex := -1
	for index, block := range parsed {
		if block.Kind == previous.Kind && block.Editable && block.Start == previous.Start && block.End == previous.Start+len(merged) && block.Visible == merged {
			mergedIndex = index
			break
		}
	}
	if mergedIndex < 0 {
		return state.refuseRenderedParagraphMerge()
	}
	if err := current.EditRange(previous.End, rich.block.Start, ""); err != nil {
		state.message = err.Error()
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	state.parseEditableMarkdown(current.Text())
	nextMapping := renderedMapping(&state.parsed, parsed)
	if current.Text() != candidate || previousIndex >= len(nextMapping) || nextMapping[previousIndex] != mergedIndex {
		state.specialHistorySourceFallback()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedModeID}
	}
	input := text.NewEditor(merged)
	caret := utf8.RuneCountInString(previous.Visible)
	input.MoveTo(caret, false)
	history, position, beforeSource, beforeIndex := rich.renderedHistory, rich.appliedEdits+rich.sourceHistoryOffset, rich.source, rich.index
	state.rich = renderedEditor{
		active: true, index: previousIndex, sourceIndex: mergedIndex, documentID: current.ID,
		source: current.Text(), block: parsed[mergedIndex], input: input,
	}
	state.rememberRenderedStructure(history, position, beforeSource, beforeIndex, 0, nil)
	return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
}

func (state *model) refuseRenderedParagraphMerge() gfx.EventResult {
	state.message = "此处无法安全合并段落；原文未改，请手动切换源码模式修改"
	return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
}

func (rich *renderedEditor) refreshVirtualBlock() {
	kind := rich.block.Kind
	rich.block = markdownedit.Block{Kind: kind, Visible: rich.input.String()}
	if rich.virtualLiteral || rich.block.Visible == "" && kind != markdownedit.ListItem {
		return
	}
	for index, block := range markdownedit.Parse([]byte(rich.source)) {
		if matched, ok := matchVirtualBlock(block, kind, rich.virtualStart, rich.block.Visible); ok {
			rich.block = matched
			rich.sourceIndex = index
			return
		}
	}
}

func (state *model) finishRenderedEmptyParagraph(beforeSelection text.Range) bool {
	rich := &state.rich
	current := state.session.Current()
	if current == nil || !rich.active || rich.virtual || rich.documentID != current.ID || rich.source != current.Text() ||
		rich.block.Kind != markdownedit.Paragraph {
		return false
	}
	next, ok := removableRenderedParagraph(rich.source, rich.block, rich.sourceIndex)
	if !ok {
		return false
	}
	if err := applyRenderedSource(current, rich.source, rich.block, string(next)); err != nil {
		state.message = err.Error()
		return false
	}
	rich.virtual = true
	rich.virtualStart, rich.virtualEnd = rich.block.Start, rich.block.End
	rich.virtualSuffix = ""
	rich.pendingCross, rich.crossInputChange, rich.crossSelection = true, true, beforeSelection
	rich.rememberCrossHistory(rich.source, current.Text(), rich.block.Visible, "", true)
	rich.appliedEdits++
	rich.undoneEdits = 0
	rich.source, rich.virtualEnd = current.Text(), rich.virtualStart
	rich.block = markdownedit.Block{Kind: markdownedit.Paragraph}
	rich.crossRedo, rich.structureRedo = nil, nil
	rich.trimHistory(current)
	state.focusRequest = richInputID
	state.invalidator.Invalidate()
	return true
}

func removableRenderedParagraph(source string, block markdownedit.Block, sourceIndex int) ([]byte, bool) {
	if block.Kind != markdownedit.Paragraph || block.Start < 0 || block.End > len(source) ||
		source[block.Start:block.End] != block.Visible {
		return nil, false
	}
	next, err := markdownedit.PatchRaw([]byte(source), block, "")
	if err != nil {
		return nil, false
	}
	beforeBlocks, afterBlocks := markdownedit.Parse([]byte(source)), markdownedit.Parse(next)
	if sourceIndex < 0 || sourceIndex >= len(beforeBlocks) || len(afterBlocks)+1 != len(beforeBlocks) ||
		beforeBlocks[sourceIndex].Start != block.Start || beforeBlocks[sourceIndex].End != block.End {
		return nil, false
	}
	for index, before := range beforeBlocks {
		if index == sourceIndex {
			continue
		}
		afterIndex := index
		if index > sourceIndex {
			afterIndex--
			before.Start -= block.End - block.Start
			before.End -= block.End - block.Start
		}
		after := afterBlocks[afterIndex]
		if before.Kind != after.Kind || before.Start != after.Start || before.End != after.End || before.Visible != after.Visible ||
			before.Editable != after.Editable || before.Task != after.Task || before.Checked != after.Checked {
			return nil, false
		}
	}
	return next, true
}

func virtualBlockSource(rich *renderedEditor, value string) ([]byte, error) {
	if rich.virtualStart < 0 || rich.virtualEnd > len(rich.source) || rich.virtualStart > rich.virtualEnd || rich.virtualEnd-rich.virtualStart < len(rich.virtualSuffix) || !strings.HasSuffix(rich.source[rich.virtualStart:rich.virtualEnd], rich.virtualSuffix) {
		return nil, markdownedit.ErrStaleBlock
	}
	if rich.virtualLiteral {
		return []byte(rich.source[:rich.virtualStart] + literalMarkdown(value) + rich.virtualSuffix + rich.source[rich.virtualEnd:]), nil
	}
	next := []byte(rich.source[:rich.virtualStart] + value + rich.virtualSuffix + rich.source[rich.virtualEnd:])
	if value == "" {
		return next, nil
	}
	for _, block := range markdownedit.Parse(next) {
		if _, ok := matchVirtualBlock(block, rich.block.Kind, rich.virtualStart, value); ok {
			return next, nil
		}
	}
	return nil, markdownedit.ErrReadOnlyBlock
}

func matchVirtualBlock(block markdownedit.Block, kind markdownedit.Kind, start int, value string) (markdownedit.Block, bool) {
	if block.Kind != kind || !block.Editable || block.Start != start {
		return markdownedit.Block{}, false
	}
	end := start + len(value)
	if block.End == end && block.Visible == value {
		return block, true
	}
	if prefix, ok := strings.CutSuffix(value, " "); (kind == markdownedit.Paragraph || kind == markdownedit.ListItem) && ok && block.End == end-1 && block.Visible == prefix {
		matched := block
		matched.End = end
		matched.Visible = value
		return matched, true
	}
	return markdownedit.Block{}, false
}

func (state *model) virtualListRow() bool {
	rich := &state.rich
	return rich.active && rich.virtual && rich.block.Kind == markdownedit.ListItem && rich.input.String() == "" && rich.index < len(state.parsed.Blocks) && state.parsed.Blocks[rich.index].Kind == markdown.Item && renderedPlain(&state.parsed, rich.index) == ""
}

func (state *model) virtualParagraphNeedsPlaceholder() bool {
	rich := &state.rich
	if !rich.virtual || rich.block.Visible != "" || state.virtualListRow() {
		return false
	}
	return rich.block.Kind != markdownedit.Heading || rich.index >= len(state.parsed.Blocks) || state.parsed.Blocks[rich.index].Kind != markdown.Heading
}

func (state *model) virtualParagraphDepth() int {
	return state.rich.virtualDepth
}

func (state *model) virtualParagraphTop() float32 {
	lineHeight := state.markdownBodyLineHeight(state.readingSize())
	height := float32(max(1, len(state.rich.wrapRows))) * lineHeight
	paragraphGap := markdownParagraphGap(state.dark, 0)
	top := state.preview.Height() - height - paragraphGap
	if state.rich.index == 0 {
		top = state.preview.topOffset + float32(state.virtualParagraphDepth())*(lineHeight+paragraphGap)
	}
	if state.rich.index > 0 && state.rich.index-1 < len(state.preview.blocks) {
		previous := state.preview.blocks[state.rich.index-1]
		top = previous.top + previous.height + markdownParagraphGap(state.dark, previous.heading) + float32(state.virtualParagraphDepth())*(lineHeight+paragraphGap)
	}
	return top
}

func (state *model) paintRendered(canvas *gfx.Canvas, theme ui.Theme, palette colors, bounds ui.Rect) {
	appearance := state.markdownAppearance(palette)
	current := state.session.Current()
	if state.selection.active && (state.selection.documentID != current.ID || state.selection.source != current.Text()) {
		state.selection = renderedSelection{}
	}
	if !state.rich.active && state.rich.emptyTarget != nil && byteOffsetOfRune(current.Text(), current.Editor.Caret()) != state.rich.emptyTarget.start {
		state.rich.emptyTarget = nil
	}
	state.restoreRenderedEmptyTarget(current)
	if !state.rich.active && !current.Composing() && strings.Trim(current.Text(), "\r\n") == "" {
		source := current.Text()
		position := byteOffsetOfRune(source, current.Editor.Caret())
		if position > 0 && position < len(source) && source[position-1] == '\r' && source[position] == '\n' {
			position--
		}
		history, offset := state.renderedHistorySnapshot(current)
		virtual := &renderedVirtualState{kind: markdownedit.Paragraph, start: position, end: len(source), suffix: source[position:]}
		if state.restoreRenderedStructureView(0, 0, virtual) {
			state.rich.renderedHistory, state.rich.sourceHistoryOffset = history, offset
			state.rich.trimHistory(current)
		}
	}
	state.renderedContext.selectionHits = state.renderedContext.selectionHits[:0]
	firstSelectionRectangle := len(canvas.Rectangles())
	source, blocks := state.paintPreview(canvas, theme, palette, bounds)
	if state.selection.active {
		selectionColor := palette.accent
		selectionColor.Alpha = 0.25
		for _, rectangle := range canvas.Rectangles()[firstSelectionRectangle:] {
			if rectangle.Color == selectionColor {
				state.renderedContext.selectionHits = append(state.renderedContext.selectionHits, rectangle.Bounds)
			}
		}
	}
	palette = appearance.palette
	state.rich.rect = ui.Rect{}
	mapping := state.preview.mapping
	if actual := current.Text(); actual != source {
		source = actual
		blocks = markdownedit.Parse([]byte(source))
		mapping = renderedMapping(&state.parsed, blocks)
	}
	x, width := state.markdownColumn(bounds)
	baseSize := state.readingSize()
	bodyLineHeight := state.markdownBodyLineHeight(baseSize)
	y := bounds.Y + previewTopInset - state.previewScroll
	canvas.Clip(bounds)
	defer canvas.Unclip()
	if state.selection.active {
		selectionBounds := ui.Rect{X: bounds.X + 5, Y: bounds.Y, Width: max(0, bounds.Width-10), Height: bounds.Height}
		canvas.HitWithOptions(renderedSelectionID, selectionBounds, "渲染选区", gfx.HitOptions{Role: gfx.RoleButton, Selected: true})
	}
	findCursor := 0
	first := state.preview.firstVisible(bounds.Y - y)
	if state.selection.placeExtent {
		first = min(first, state.selection.extentIndex)
	}
	for index := max(0, first); index < len(state.preview.blocks); index++ {
		layout := &state.preview.blocks[index]
		row := ui.Rect{X: x, Y: y + layout.top, Width: width, Height: layout.height}
		row.X += layout.centerX
		row.Width -= layout.centerX
		lineHeight := bodyLineHeight
		if layout.kind == markdown.Heading {
			_, lineHeight = markdownHeadingGeometry(state.parsed.Blocks[index].Level, state.dark, baseSize)
		}
		if state.selection.placeExtent && index == state.selection.extentIndex {
			if mapping[index] >= 0 {
				value := blocks[mapping[index]].Visible
				textX, fontSize, weight := renderedTextGeometry(&state.parsed, index, row, state.dark, baseSize)
				offset := canvas.TextOffsetAt(value, fontSize, weight, state.selection.clickX-textX)
				if placed, ok := layout.view.OffsetAt(ui.Point{X: state.selection.clickX, Y: state.selection.clickY}); ok {
					offset = placed
				}
				if state.selection.anchorVirtual != nil && state.selection.extentIndex >= state.selection.anchorIndex || state.selection.anchorVirtual == nil && state.selection.anchorIndex == state.selection.first {
					state.selection.lastOffset = offset
				} else {
					state.selection.firstOffset = offset
				}
				state.selection.refresh(&state.parsed, blocks, mapping)
			}
			state.selection.placeExtent = false
		}
		if row.Y >= bounds.Y+bounds.Height && !state.selection.placeExtent {
			break
		}
		if row.Y+row.Height < bounds.Y || row.Y >= bounds.Y+bounds.Height {
			continue
		}
		if state.codeBlock.active && state.codeBlock.renderedIndex == index {
			editor := row
			if technicalBlock(&state.parsed.Blocks[index], state.preview.displayMath[index]) {
				editor.Height = layout.editorHeight
				previewY := row.Y + editor.Height + 8
				if layout.vector.Width > 0 {
					left := row.X + (row.Width-float32(layout.vector.Width)*layout.vectorScale)/2
					paintVector(canvas, layout.vector, left, previewY, layout.vectorScale, appearance, palette.ink)
				} else {
					note := "不支持的 Mermaid 语法"
					if state.preview.displayMath[index] {
						note = "不支持的公式 · LaTeX"
					}
					canvas.Label(note, ui.Rect{X: row.X + 10, Y: previewY, Width: row.Width - 20, Height: 20}, gfx.TextStyle{Size: 12, Color: palette.muted})
				}
			}
			paintCodeCard(canvas, editor, appearance, true)
			editor.Y += codeHeaderHeight
			editor.Height -= codeHeaderHeight
			editor = editor.Inset(gfx.Insets{Left: 8, Top: 3, Right: 6, Bottom: 3})
			state.paintCodeBlock(canvas, theme, palette, editor)
			continue
		}
		if state.findOpen && state.findMode == renderedMode {
			for findCursor < len(state.findVisual) && state.findVisual[findCursor].block < index {
				findCursor++
			}
			for findCursor < len(state.findVisual) && state.findVisual[findCursor].block == index {
				match := state.findVisual[findCursor]
				color := palette.accent
				color.Alpha = 0.18
				if findCursor == state.findIndex {
					color.Alpha = 0.36
				}
				state.preview.PaintFindMatch(canvas, match, x, y, color)
				findCursor++
			}
		}
		if layout.kind == markdown.Table {
			state.paintTableCellHits(canvas, palette, index, layout.tableCellBase, x, y, layout)
			continue
		}
		if state.selection.active && index >= state.selection.first && index <= state.selection.last && mapping[index] < 0 {
			selectionColor := palette.accent
			selectionColor.Alpha = 0.18
			switch {
			case layout.imageWidth > 0 && layout.imageHeight > 0:
				selected := ui.Rect{X: row.X, Y: row.Y, Width: layout.imageWidth, Height: layout.imageHeight}
				canvas.Fill(selected, selectionColor)
				state.renderedContext.selectionHits = append(state.renderedContext.selectionHits, selected)
			case len(layout.inline) > 0:
				for _, run := range layout.inline {
					selected := run.bounds
					selected.X += row.X
					selected.Y += row.Y
					canvas.Fill(selected, selectionColor)
				}
			default:
				canvas.Fill(row, selectionColor)
				state.renderedContext.selectionHits = append(state.renderedContext.selectionHits, row)
			}
		}
		if state.rich.active && state.rich.index == index && !state.virtualParagraphNeedsPlaceholder() {
			block := state.rich.block
			inputBounds := row
			textX, fontSize, weight := renderedTextGeometry(&state.parsed, index, row, state.dark, baseSize)
			textColor := appearance.headingColor(layout.heading, state.dark)
			if layout.quoted {
				textColor = palette.muted
			}
			spans := state.parsed.Spans(&state.parsed.Blocks[index])
			if len(spans) == 1 && spans[0].Link != "" {
				textColor = appearance.link
			}
			if block.Kind == markdownedit.ListItem && !block.Task && !state.activeMixedSpan() {
				markerColor := palette.ink
				if layout.quoted {
					markerColor = palette.muted
				}
				paintMarkdownListMarker(canvas, state.parsed.Blocks[index].Number, textX, row.Y, baseSize, lineHeight, markerColor)
			}
			if block.Kind == markdownedit.Quote && !state.activeMixedSpan() {
				canvas.Fill(ui.Rect{X: row.X + 2, Y: row.Y, Width: 3, Height: inputBounds.Height}, appearance.quoteBar)
			}
			inputBounds.X, inputBounds.Width = textX, inputBounds.Width-(textX-row.X)
			if block.IsCard() {
				inputBounds.Y += markdownCardHeader
				inputBounds.Width -= markdownCardInset
				inputBounds.Height -= markdownCardHeader + markdownCardBottom
			}
			value := state.rich.input.String()
			state.rich.mixed = state.activeMixedSpan()
			state.rich.preview = &state.preview
			state.rich.selectionPaintX, state.rich.selectionPaintY, state.rich.selectionPainted = row.X+layout.inset, row.Y, true
			state.rich.inlineSpans = append(state.rich.inlineSpans[:0], spans...)
			state.rich.wrapped = false
			state.rich.wrapOffsets = state.rich.wrapOffsets[:0]
			if !state.rich.mixed {
				state.rich.wrapRows = canvas.WrapRows(state.rich.wrapRows[:0], value, fontSize, weight, inputBounds.Width)
				state.rich.wrapped = len(state.rich.wrapRows) > 1
				if layout.kind == markdown.Heading && index < len(state.preview.centeredHeadings) && state.preview.centeredHeadings[index] && layout.centerX == 0 {
					for _, wrapped := range state.rich.wrapRows {
						width := canvas.TextWidthWeight(value[wrapped.Start:wrapped.End], fontSize, weight)
						state.rich.wrapOffsets = append(state.rich.wrapOffsets, max(0, (inputBounds.Width-width)/2))
					}
				}
				if layout.kind == markdown.Heading {
					inputBounds.Height = float32(max(1, len(state.rich.wrapRows))) * lineHeight
				}
			}
			state.rich.wrapCanvas = canvas
			if state.rich.wrapWidth != inputBounds.Width || state.rich.wrapSize != fontSize || state.rich.wrapWeight != weight || state.rich.wrapLineHeight != lineHeight {
				state.rich.caretUpstream, state.rich.caretFromPointer, state.rich.wrapGoalActive = false, false, false
			}
			state.rich.wrapWidth = inputBounds.Width
			state.rich.wrapX, state.rich.wrapY = inputBounds.X, inputBounds.Y
			state.rich.wrapSize, state.rich.wrapWeight, state.rich.wrapLineHeight = fontSize, weight, lineHeight
			if state.rich.placeDragAnchor {
				offset := canvas.TextOffsetAt(value, fontSize, weight, state.rich.dragAnchorX-inputBounds.X)
				if state.rich.wrapped || state.rich.mixed {
					offset, _ = state.rich.OffsetAt(ui.Point{X: state.rich.dragAnchorX, Y: state.rich.dragAnchorY})
				}
				state.rich.dragAnchor = utf8.RuneCountInString(value[:offset])
				state.rich.placeDragAnchor = false
			}
			if state.rich.placeCaret {
				offset := canvas.TextOffsetAt(value, fontSize, weight, state.rich.clickX-inputBounds.X)
				if state.rich.wrapped || state.rich.mixed {
					offset, _ = state.rich.OffsetAt(ui.Point{X: state.rich.clickX, Y: state.rich.clickY})
				}
				state.rich.input.MoveTo(utf8.RuneCountInString(value[:offset]), false)
				state.rich.placeCaret = false
			}
			if state.rich.mixed {
				if canvas.Focused() == richInputID {
					if caret, ok := state.rich.CaretBounds(); ok {
						canvas.Fill(caret, palette.ink)
					}
				}
			} else {
				state.rich.paintTextRows(canvas, inputBounds, textColor, palette.accent)
			}
			composingConfirmation := state.confirmationCompositionFocus() == richInputID
			if composingConfirmation {
				canvas.PushFocusScope(confirmScope)
			}
			canvas.HitWithOptions(richInputID, inputBounds, "渲染块编辑器", gfx.HitOptions{
				Role: gfx.RoleTextField, Value: value, TextBounds: bounds,
				TextSize: fontSize, TextWeight: weight, TextColor: ui.Color{}, NavigationKeys: true,
				Multiline: true, HideNativeOverlays: true, Placement: &state.rich,
			})
			if composingConfirmation {
				canvas.PopFocusScope()
			}
			state.rich.rect = inputBounds
			continue
		}
		label := "源码编辑 Markdown 块"
		if mapping[index] >= 0 {
			label = "编辑 " + blocks[mapping[index]].Visible
		}
		id := renderedRows.At(index)
		if layout.kind == markdown.Code && layout.vector.Width == 0 && row.Height > codeHeaderHeight {
			row.Y += codeHeaderHeight
			row.Height -= codeHeaderHeight
		}
		hint := ""
		if layout.card.label != "" {
			label = layout.card.label
		}
		canvas.HitWithOptions(id, row, label, gfx.HitOptions{Role: gfx.RoleButton, Hint: hint})
		if canvas.Clicked(id) {
			state.focusRequest = state.activateRendered(index).Focus
			state.invalidator.Invalidate()
		}
	}
	if state.rich.active && state.virtualParagraphNeedsPlaceholder() {
		height := float32(max(1, len(state.rich.wrapRows))) * bodyLineHeight
		top := state.virtualParagraphTop()
		row := ui.Rect{X: x, Y: y + top, Width: width, Height: height}
		if row.Y+row.Height >= bounds.Y && row.Y < bounds.Y+bounds.Height {
			if state.rich.block.Kind == markdownedit.Quote {
				canvas.Fill(ui.Rect{X: row.X + 2, Y: row.Y, Width: 3, Height: row.Height}, palette.border)
				row.X += 14
				row.Width -= 14
			}
			value := state.rich.input.String()
			state.rich.mixed, state.rich.wrapped = false, len(state.rich.wrapRows) > 1
			state.rich.wrapCanvas = canvas
			state.rich.wrapX, state.rich.wrapY = row.X, row.Y
			state.rich.wrapSize, state.rich.wrapWeight, state.rich.wrapLineHeight = baseSize, gfx.WeightRegular, bodyLineHeight
			state.rich.paintTextRows(canvas, row, palette.ink, palette.accent)
			composingConfirmation := state.confirmationCompositionFocus() == richInputID
			if composingConfirmation {
				canvas.PushFocusScope(confirmScope)
			}
			canvas.HitWithOptions(richInputID, row, "新段落", gfx.HitOptions{
				Role: gfx.RoleTextField, Value: value, TextBounds: bounds,
				TextSize: baseSize, TextWeight: gfx.WeightRegular, TextColor: ui.Color{}, NavigationKeys: true,
				Multiline: true, HideNativeOverlays: true, Placement: &state.rich,
			})
			if composingConfirmation {
				canvas.PopFocusScope()
			}
			state.rich.rect = row
		}
	}
	bottomY := bounds.Y
	if last := len(state.preview.blocks) - 1; last >= 0 {
		block := state.preview.blocks[last]
		bottomY = max(bottomY, y+block.top+block.height)
	}
	if state.rich.active && state.virtualParagraphNeedsPlaceholder() {
		height := float32(max(1, len(state.rich.wrapRows))) * bodyLineHeight
		bottomY = max(bottomY, y+state.virtualParagraphTop()+height)
	}
	bottomY = max(bottomY, state.rich.rect.Y+state.rich.rect.Height)
	if bottomY < bounds.Y+bounds.Height {
		trailing := ui.Rect{X: bounds.X, Y: bottomY, Width: bounds.Width, Height: bounds.Y + bounds.Height - bottomY}
		canvas.HitWithOptions(renderedTrailingID, trailing, state.local("在文档末尾继续输入", "Click to type at end of document"), gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
	}
	if actual := current.Text(); actual != source {
		blocks = markdownedit.Parse([]byte(actual))
	}
	state.paintTaskMarkers(canvas, palette, bounds, x, y)
	state.paintCodeControls(canvas, theme, palette, bounds, x, y, blocks)
	if !state.preferences.TypewriterMode && state.rich.active && (state.rich.wrapped || state.rich.mixed) && canvas.Focused() == richInputID {
		if caret, ok := state.rich.CaretBounds(); ok {
			previous := state.previewScroll
			limit := max(0, state.preview.Height()-bounds.Height+60)
			if caret.Y+caret.Height > bounds.Y+bounds.Height-12 {
				state.previewScroll = min(limit, previous+caret.Y+caret.Height-(bounds.Y+bounds.Height-12))
			} else if caret.Y < bounds.Y+8 {
				state.previewScroll = max(0, previous-(bounds.Y+8-caret.Y))
			}
			if state.previewScroll != previous {
				state.invalidator.Invalidate()
			}
		}
	}
	if state.table.active && state.table.renderedIndex < len(state.preview.blocks) {
		layout := &state.preview.blocks[state.table.renderedIndex]
		top := y + layout.top
		if layout.kind == markdown.Table && top+layout.height >= bounds.Y && top < bounds.Y+bounds.Height {
			state.paintTableToolbar(canvas, palette, bounds, ui.Rect{X: x, Y: top, Width: width, Height: layout.height})
		}
	}
	state.paintRenderedWritingModes(canvas, palette, bounds, y)
}

func renderedTextGeometry(document *markdown.Document, index int, row ui.Rect, night bool, baseSize float32) (float32, float32, float32) {
	if markdownCard(&document.Blocks[index]) {
		return row.X + markdownCardInset, baseSize, gfx.WeightRegular
	}
	block := &document.Blocks[index]
	x, size, weight := row.X, baseSize, gfx.WeightRegular
	if block.Kind == markdown.Heading {
		size, _ = markdownHeadingGeometry(block.Level, night, baseSize)
		weight = gfx.WeightSemibold
		if block.Level == 1 {
			weight = gfx.WeightBold
		}
	}
	nativeInset, extra := markdownListInset(block, baseSize, row.Width)
	x += nativeInset + extra
	if block.Quote > 0 {
		x += float32(block.Quote) * 14
	}
	if block.Kind == markdown.Paragraph {
		spans := document.Spans(block)
		if len(spans) == 1 {
			switch {
			case spans[0].Style&markdown.Bold != 0:
				weight = gfx.WeightBold
			case spans[0].Style&markdown.Italic != 0:
				weight = gfx.WeightMedium
			}
		}
	}
	return x, size, weight
}

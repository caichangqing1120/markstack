package main

import (
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
)

func (rich *renderedEditor) paintTextRows(canvas *gfx.Canvas, bounds ui.Rect, ink, selectionColor ui.Color) {
	value := rich.input.String()
	selection := rich.input.Selection()
	start, end := byteOffsetOfRune(value, selection.Start), byteOffsetOfRune(value, selection.End)
	markedStart, markedEnd := 0, 0
	if marked, composing := rich.input.Composition(); composing {
		markedStart, markedEnd = byteOffsetOfRune(value, marked.Start), byteOffsetOfRune(value, marked.End)
	}
	selectionColor.Alpha = 0.25
	for rowIndex, line := range rich.wrapCache.rows {
		shift := rich.rowOffset(rowIndex)
		lineBounds := ui.Rect{X: bounds.X + shift, Y: bounds.Y + float32(rowIndex)*rich.wrapCache.lineHeight, Width: bounds.Width - shift, Height: rich.wrapCache.lineHeight}
		if end > line.Start && start < line.End {
			for _, span := range canvas.TextSelectionStyle(nil, value[line.Start:line.End], rich.wrapTextStyle(), max(start, line.Start)-line.Start, min(end, line.End)-line.Start) {
				canvas.Fill(ui.Rect{X: lineBounds.X + span.X, Y: lineBounds.Y, Width: span.Width, Height: min(rich.wrapCache.lineHeight, rich.wrapSize*1.4)}, selectionColor)
			}
		}
		if rich.revealState.active != nil {
			rich.paintRevealRow(canvas, line, lineBounds, ink, rich.revealState.muted)
		} else {
			canvas.Label(value[line.Start:line.End], lineBounds, gfx.TextStyle{Size: rich.wrapSize, Weight: rich.wrapCache.weight, Color: ink, Face: rich.face})
		}
		if markedStart < line.End && markedEnd > line.Start {
			for _, span := range canvas.TextSelectionStyle(nil, value[line.Start:line.End], rich.wrapTextStyle(), max(markedStart, line.Start)-line.Start, min(markedEnd, line.End)-line.Start) {
				canvas.Fill(ui.Rect{X: lineBounds.X + span.X, Y: lineBounds.Y + rich.wrapCache.lineHeight - 2, Width: span.Width, Height: 1}, ink)
			}
		}
	}
	if canvas.Focused() == richInputID {
		if caret, ok := rich.CaretBounds(); ok {
			canvas.Fill(caret, ink)
		}
	}
}

func renderedSpanStyle(span markdown.Span, size float32, face ...gfx.FontFace) gfx.TextStyle {
	style := gfx.TextStyle{Size: size, Weight: gfx.WeightRegular, Italic: span.Style&markdown.Italic != 0}
	if len(face) != 0 {
		style.Face = face[0]
	}
	if span.Style&markdown.Bold != 0 {
		style.Weight = gfx.WeightSemibold
	}
	return style
}

func (rich *renderedEditor) wrapTextStyle() gfx.TextStyle {
	return gfx.TextStyle{Size: rich.wrapSize, Weight: rich.wrapCache.weight, Face: rich.face}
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
	if (rich.markers != nil || rich.wrapCache.mixed) && rich.preview != nil && rich.index >= 0 && rich.index < len(rich.preview.blocks) {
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
		if len(rich.wrapCache.rows) > 0 {
			index := rich.caretRow(caret, rich.caretState.upstream && rich.caretByte == caret)
			row := rich.wrapCache.rows[index]
			offset = row.Start
			if ending {
				offset = row.End
				upstream = index+1 < len(rich.wrapCache.rows) && rich.wrapCache.rows[index+1].Start == offset
			}
		}
	}
	atEnd := rich.input.Caret() == rich.input.RuneCount() && rich.input.Selection().Start == rich.input.Selection().End
	rich.input.MoveTo(utf8.RuneCountInString(value[:offset]), event.Modifiers&gfx.ModifierShift != 0)
	rich.caretByte, rich.caretState.upstream, rich.caretState.fromPointer = offset, upstream, false
	rich.linkTail.outside = false
	// End first moves to the last glyph. At that position a second End
	// crosses the closing delimiter, like Right at a formatting boundary.
	if ending && atEnd && event.Modifiers&gfx.ModifierShift == 0 {
		leaveTrailingFormat(rich, offset)
		rich.caretState.exitByEnd = rich.atInlineExit()
	}
	rich.wrapCache.goalActive = false
	return true
}

func (rich *renderedEditor) moveVisualRow(key gfx.Key, extend bool) bool {
	if key != gfx.KeyUp && key != gfx.KeyDown {
		return false
	}
	value := rich.input.String()
	caret := byteOffsetOfRune(value, rich.input.Caret())
	if (rich.markers != nil || rich.wrapCache.mixed) && rich.preview != nil && rich.index >= 0 && rich.index < len(rich.preview.blocks) {
		current, ok := rich.CaretBounds()
		if !ok {
			return false
		}
		goal := current.X
		if rich.wrapCache.goalActive && rich.wrapCache.goalCaret == caret {
			goal = rich.wrapCache.goalX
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
			return false
		}
		rich.input.MoveTo(utf8.RuneCountInString(value[:offset]), extend)
		rich.caretByte, rich.caretState.upstream, rich.caretState.fromPointer = offset, upstream, false
		rich.linkTail.outside = false
		rich.wrapCache.goalX, rich.wrapCache.goalCaret, rich.wrapCache.goalActive = goal, offset, true
		return true
	}
	if !rich.wrapped || rich.wrapCanvas == nil {
		return false
	}
	rowIndex := rich.caretRow(caret, rich.caretState.upstream && rich.caretByte == caret)
	target := rowIndex - 1
	if key == gfx.KeyDown {
		target = rowIndex + 1
	}
	if target < 0 || target >= len(rich.wrapCache.rows) {
		return false
	}
	current, ok := rich.CaretBounds()
	if !ok {
		return false
	}
	goal := current.X
	if rich.wrapCache.goalActive && rich.wrapCache.goalCaret == caret {
		goal = rich.wrapCache.goalX
	}
	next := rich.wrapCache.rows[target]
	offset := next.Start + rich.wrapCanvas.TextOffsetAtStyle(value[next.Start:next.End], rich.wrapTextStyle(), goal-rich.wrapCache.x-rich.rowOffset(target))
	rich.input.MoveTo(utf8.RuneCountInString(value[:offset]), extend)
	upstream := target+1 < len(rich.wrapCache.rows) && rich.wrapCache.rows[target+1].Start == offset && offset == next.End
	rich.caretByte, rich.caretState.upstream, rich.caretState.fromPointer = offset, upstream, false
	rich.linkTail.outside = false
	rich.wrapCache.goalX, rich.wrapCache.goalCaret, rich.wrapCache.goalActive = goal, offset, true
	return true
}

func (rich *renderedEditor) activeMixedSpan(parsed *markdown.Document, preview *previewView) bool {
	if !rich.active || rich.revealState.active != nil || rich.revealState.live != nil || rich.virtual || rich.input == nil || rich.index < 0 || rich.index >= len(parsed.Blocks) || rich.index >= len(preview.blocks) {
		return false
	}
	if _, composing := rich.input.Composition(); composing && markdownview.Plain(parsed, rich.index) != rich.input.String() {
		return false
	}
	if preview.blocks[rich.index].technicalEditable {
		return true
	}
	spans := parsed.Spans(&parsed.Blocks[rich.index])
	return len(spans) > 1 || len(spans) == 1 && (spans[0].Style != 0 || spans[0].Link != "")
}

func (rich *renderedEditor) needsPlaceholder(parsed *markdown.Document) bool {
	if !rich.virtual || rich.block.Visible != "" || rich.virtualListRow(parsed) {
		return false
	}
	return rich.block.Kind != markdownedit.Heading || rich.index < 0 || rich.index >= len(parsed.Blocks) || parsed.Blocks[rich.index].Kind != markdown.Heading
}

func (state *renderedEditor) virtualParagraphDepth() int {
	return state.virtualBlock.depth
}

func (state *model) virtualParagraphTop() float32 {
	lineHeight := state.preferences.BodyLineHeight(float32(state.preferences.ReadingSize))
	height := float32(max(1, len(state.rich.wrapCache.rows))) * lineHeight
	paragraphGap := markdownParagraphGap(state.dark, 0)
	top := state.preview.Height() - height - paragraphGap
	if state.rich.index == 0 {
		top = state.preview.topOffset + float32(state.rich.virtualParagraphDepth())*(lineHeight+paragraphGap)
	}
	if state.rich.index > 0 && state.rich.index-1 < len(state.preview.blocks) {
		previous := state.preview.blocks[state.rich.index-1]
		top = previous.top + previous.height + markdownParagraphGap(state.dark, previous.heading) + float32(state.rich.virtualParagraphDepth())*(lineHeight+paragraphGap)
	}
	return top
}

func (state *model) paintRendered(canvas *gfx.Canvas, theme ui.Theme, palette colors, bounds ui.Rect) {
	state.rich.face, state.rich.codeFace, state.rich.codeFontSize = state.bodyFace(), state.codeFace(), float32(state.preferences.CodeSize)
	if state.rich.revealState.active != nil {
		state.refreshInlineReveal()
	}
	state.refreshMarkerView(canvas)
	if state.rich.revealState.live != nil {
		state.rich.markers = nil
	}
	state.rich.revealState.muted = palette.muted
	appearance := state.markdownAppearance(palette)
	current := state.session.Current()
	if state.selection.active && (state.selection.documentID != current.ID || state.selection.source != current.Text()) {
		state.selection = renderedSelection{}
	}
	if !state.rich.active && state.rich.virtualBlock.emptyTarget != nil && byteOffsetOfRune(current.Text(), current.Editor.Caret()) != state.rich.virtualBlock.emptyTarget.start {
		state.rich.virtualBlock.emptyTarget = nil
	}
	state.restoreRenderedEmptyTarget(current)
	if !state.rich.active && !current.Composing() && strings.Trim(current.Text(), "\r\n") == "" {
		source := current.Text()
		position := byteOffsetOfRune(source, current.Editor.Caret())
		if position > 0 && position < len(source) && source[position-1] == '\r' && source[position] == '\n' {
			position--
		}
		virtual := &markdownview.VirtualBlock{Kind: markdownedit.Paragraph, Start: position, End: len(source), Suffix: source[position:]}
		state.restoreRenderedStructureView(0, 0, virtual)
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
	state.codeBlock.cardRect = ui.Rect{}
	mapping := state.preview.mapping
	if actual := current.Text(); actual != source {
		source = actual
		blocks = markdownedit.Parse([]byte(source))
		mapping = markdownview.Mapping(&state.parsed, blocks)
	}
	x, width := state.markdownColumn(bounds)
	baseSize := float32(state.preferences.ReadingSize)
	bodyLineHeight := state.preferences.BodyLineHeight(baseSize)
	y := bounds.Y + previewTopInset - state.previewScroll
	canvas.Clip(bounds)
	defer canvas.Unclip()
	if state.selection.active {
		selectionBounds := ui.Rect{X: bounds.X + 5, Y: bounds.Y, Width: max(0, bounds.Width-10), Height: bounds.Height}
		options := gfx.HitOptions{Role: gfx.RoleButton, Selected: true}
		if state.selection.tableText != nil {
			paintTableSelectionDraft(state, canvas, palette)
			options.Role, options.Cursor, options.Multiline, options.HideNativeOverlays = gfx.RoleTextField, gfx.PointerCursorText, true, true
			options.Value = state.selection.visible
			options.TextBounds = state.selection.tableText.native.Bounds
		}
		canvas.HitWithOptions(renderedSelectionID, selectionBounds, state.local("渲染选区", "Rendered selection"), options)
	}
	findCursor := 0
	first := state.preview.firstVisible(bounds.Y - y)
	if state.selection.placeExtent {
		first = min(first, state.selection.extentIndex)
	}
	for index := max(0, first); index < len(state.preview.blocks); index++ {
		layout := &state.preview.blocks[index]
		if layout.folded {
			continue
		}
		row := ui.Rect{X: x + layout.centerX, Y: y + layout.top, Width: width - layout.centerX, Height: layout.height}
		lineHeight := bodyLineHeight
		if layout.kind == markdown.Heading {
			_, lineHeight = markdownHeadingGeometry(state.parsed.Blocks[index].Level, state.dark, baseSize)
		}
		if state.selection.placeExtent && index == state.selection.extentIndex {
			if layout.kind == markdown.Table {
				offset := layout.table.readingOffsetAt(canvas, ui.Point{X: state.selection.clickX, Y: state.selection.clickY}, x, row.Y)
				if state.selection.anchorIndex == state.selection.first {
					state.selection.lastOffset = offset
				} else {
					state.selection.firstOffset = offset
				}
				state.selection.refresh(&state.parsed, blocks, mapping)
			} else if mapping[index] >= 0 {
				value := blocks[mapping[index]].Visible
				textX, fontSize, weight := state.preview.renderedTextGeometry(&state.parsed, index, row, state.dark, baseSize)
				offset := canvas.TextOffsetAtStyle(value, gfx.TextStyle{Size: fontSize, Weight: weight, Face: state.bodyFace()}, state.selection.clickX-textX)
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
					paintTechnicalVector(canvas, layout, row.X, previewY, bounds, appearance, palette.ink, ui.Color{})
				} else if layout.diagramError != nil {
					paintMermaidDiagnostic(state, canvas, palette, ui.Rect{X: row.X, Y: previewY, Width: row.Width, Height: mermaidNoteHeight}, index, layout.diagramError)
				} else {
					body := state.parsed.Blocks[index].Text
					if state.codeBlock.input != nil {
						body = state.codeBlock.input.String()
					}
					empty := strings.TrimSpace(body) == ""
					var note string
					switch {
					case state.preview.displayMath[index] && empty:
						note = state.local("输入 LaTeX 公式后实时预览", "Type a LaTeX formula for live preview")
					case state.preview.displayMath[index]:
						note = state.local("不支持的公式 · LaTeX", "Unsupported formula · LaTeX")
					case empty:
						note = state.local("输入 Mermaid 图表语法后实时预览", "Type Mermaid syntax for live preview")
					default:
						note = state.local("不支持的 Mermaid 语法", "Unsupported Mermaid syntax")
					}
					canvas.Label(note, ui.Rect{X: row.X + 10, Y: previewY, Width: row.Width - 20, Height: 20}, gfx.TextStyle{Size: 12, Color: palette.muted})
				}
			}
			state.codeBlock.cardRect = editor
			paintCodeCard(canvas, editor, appearance, true)
			editor.Y += codeHeaderHeight
			editor.Height -= codeHeaderHeight
			editor = editor.Inset(gfx.Insets{Left: 8, Top: 3, Right: 6, Bottom: 3})
			state.paintCodeBlock(canvas, theme, palette, editor)
			continue
		}
		if state.find.open && state.find.mode == renderedMode {
			for findCursor < len(state.find.visual) && state.find.visual[findCursor].block < index {
				findCursor++
			}
			for findCursor < len(state.find.visual) && state.find.visual[findCursor].block == index {
				match := state.find.visual[findCursor]
				color := palette.accent
				color.Alpha = 0.18
				if findCursor == state.find.index {
					color.Alpha = 0.36
				}
				state.preview.PaintFindMatch(canvas, match, x, y, color)
				findCursor++
			}
		}
		if layout.kind == markdown.Table {
			paintTableCellHits(state, canvas, palette, index, layout.tableCellBase, x, y, layout)
			continue
		}
		_, _, sourceSelected := state.selection.projectedRange(index, len(markdownview.Plain(&state.parsed, index)))
		if state.selection.active && sourceSelected && mapping[index] < 0 {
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
		if layout.kind == markdown.Item {
			state.menuCtrl().markerHit(canvas, index, row, bounds, baseSize, lineHeight)
		}
		if state.rich.active && state.rich.index == index && !state.rich.needsPlaceholder(&state.parsed) {
			block := state.rich.block
			inputBounds := row
			textX, fontSize, weight := state.preview.renderedTextGeometry(&state.parsed, index, row, state.dark, baseSize)
			textX -= state.rich.revealedTaskInset(&state.parsed, index, row.Width, baseSize)
			textColor := appearance.headingColor(layout.heading, state.dark)
			if layout.quoted {
				textColor = palette.muted
			}
			spans := state.parsed.Spans(&state.parsed.Blocks[index])
			if len(spans) == 1 && spans[0].Link != "" {
				textColor = appearance.link
			}
			if block.Kind == markdownedit.ListItem && !block.Task && !state.rich.activeMixedSpan(&state.parsed, &state.preview) {
				markerColor := palette.ink
				if layout.quoted {
					markerColor = palette.muted
				}
				state.preview.paintListMarker(canvas, index, textX, row.Y, baseSize, lineHeight, markerColor)
			}
			if block.Kind == markdownedit.Quote && !state.rich.activeMixedSpan(&state.parsed, &state.preview) {
				canvas.Fill(ui.Rect{X: row.X + 2, Y: row.Y, Width: 3, Height: inputBounds.Height}, appearance.quoteBar)
			}
			inputBounds.X, inputBounds.Width = textX, inputBounds.Width-(textX-row.X)
			if block.IsCard() {
				inputBounds.Y += markdownCardHeader
				inputBounds.Width -= markdownCardInset
				inputBounds.Height -= markdownCardHeader + markdownCardBottom
			}
			if state.rich.markers != nil && layout.centerX > 0 {
				// The marker layout centers its own shaped rows over the full column.
				inputBounds.X -= layout.centerX
				inputBounds.Width += layout.centerX
			}
			value := state.rich.input.String()
			state.rich.wrapCache.mixed = state.rich.activeMixedSpan(&state.parsed, &state.preview)
			state.rich.preview = &state.preview
			state.rich.wrapCache.selectionPaintX, state.rich.wrapCache.selectionPaintY, state.rich.wrapCache.selectionPainted = row.X+layout.inset, row.Y, true
			state.rich.wrapCache.inlineSpans = append(state.rich.wrapCache.inlineSpans[:0], spans...)
			state.rich.wrapped = false
			state.rich.wrapCache.offsets = state.rich.wrapCache.offsets[:0]
			if !state.rich.wrapCache.mixed {
				state.rich.wrapCache.rows = canvas.WrapRowsStyle(state.rich.wrapCache.rows[:0], value, gfx.TextStyle{Size: fontSize, Weight: weight, Face: state.rich.face}, inputBounds.Width)
				state.rich.wrapped = len(state.rich.wrapCache.rows) > 1
				if layout.kind == markdown.Heading && index < len(state.preview.centeredHeadings) && state.preview.centeredHeadings[index] && layout.centerX == 0 {
					for _, wrapped := range state.rich.wrapCache.rows {
						width := canvas.TextWidthStyle(value[wrapped.Start:wrapped.End], gfx.TextStyle{Size: fontSize, Weight: weight, Face: state.rich.face})
						state.rich.wrapCache.offsets = append(state.rich.wrapCache.offsets, max(0, (inputBounds.Width-width)/2))
					}
				}
				if layout.kind == markdown.Heading {
					inputBounds.Height = float32(max(1, len(state.rich.wrapCache.rows))) * lineHeight
				}
			}
			state.rich.wrapCanvas = canvas
			if state.rich.wrapWidth != inputBounds.Width || state.rich.wrapSize != fontSize || state.rich.wrapCache.weight != weight || state.rich.wrapCache.lineHeight != lineHeight {
				state.rich.caretState.upstream, state.rich.caretState.fromPointer = false, false
				if state.rich.wrapCache.goalCaret >= 0 {
					state.rich.wrapCache.goalActive = false
				}
			}
			state.rich.wrapWidth = inputBounds.Width
			state.rich.wrapCache.x, state.rich.wrapCache.y = inputBounds.X, inputBounds.Y
			state.rich.wrapSize, state.rich.wrapCache.weight, state.rich.wrapCache.lineHeight = fontSize, weight, lineHeight
			if state.rich.markers != nil {
				state.rich.layoutMarkerView(canvas, inputBounds.Width, fontSize, lineHeight, weight)
				state.rich.markers.layout.technicalOrigin = ui.Point{X: inputBounds.X, Y: inputBounds.Y}
			}
			if w := &state.rich.wrapCache; w.goalActive && w.goalCaret < 0 {
				y := inputBounds.Y + lineHeight/2
				if w.goalCaret == -2 {
					y = inputBounds.Y + inputBounds.Height - lineHeight/2
				}
				pt := ui.Point{X: w.goalX, Y: y}
				w.goalActive = false
				if off, ok := state.rich.offsetAt(pt); ok && off >= 0 && off <= len(value) {
					state.rich.input.MoveTo(utf8.RuneCountInString(value[:off]), false)
					state.rich.caretState.upstream = state.rich.upstreamAt(pt, off)
					state.rich.caretByte, w.goalCaret, w.goalActive = off, off, true
				}
			}
			if state.rich.caretState.placeDragAnchor {
				offset := canvas.TextOffsetAtStyle(value, gfx.TextStyle{Size: fontSize, Weight: weight, Face: state.rich.face}, state.rich.caretState.dragAnchorX-inputBounds.X)
				if state.rich.wrapped || state.rich.wrapCache.mixed {
					offset, _ = state.rich.OffsetAt(ui.Point{X: state.rich.caretState.dragAnchorX, Y: state.rich.caretState.dragAnchorY})
				}
				state.rich.caretState.dragAnchor = utf8.RuneCountInString(value[:offset])
				state.rich.caretState.placeDragAnchor = false
			}
			if state.rich.placeCaret {
				offset := canvas.TextOffsetAtStyle(value, gfx.TextStyle{Size: fontSize, Weight: weight, Face: state.rich.face}, state.rich.clickX-inputBounds.X)
				if state.rich.wrapped || state.rich.wrapCache.mixed {
					offset, _ = state.rich.OffsetAt(ui.Point{X: state.rich.clickX, Y: state.rich.clickY})
				}
				state.rich.input.MoveTo(utf8.RuneCountInString(value[:offset]), false)
				state.rich.placeCaret = false
				state.rich.caretState.fromPointer = false
				if (activeSurfaceController{state: state}).maybeEnterLiveMath() {
					state.rich.markers = nil
					value = state.rich.input.String()
					state.rich.wrapCache.mixed = false
					state.rich.wrapCache.rows = canvas.WrapRowsStyle(state.rich.wrapCache.rows[:0], value, gfx.TextStyle{Size: fontSize, Weight: weight, Face: state.rich.face}, inputBounds.Width)
					state.rich.wrapped = len(state.rich.wrapCache.rows) > 1
				}
				canvas.RequestFrame()
			}
			if state.rich.markers != nil {
				state.rich.paintMarkerView(canvas, inputBounds, appearance, textColor, palette.muted)
			} else if state.rich.wrapCache.mixed {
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
			canvas.HitWithOptions(richInputID, inputBounds, state.local("渲染块编辑器", "Rendered block editor"), gfx.HitOptions{
				Role: gfx.RoleTextField, Value: value, TextBounds: bounds,
				TextSize: fontSize, TextWeight: weight, TextFace: state.rich.face, TextColor: ui.Color{}, NavigationKeys: true,
				Multiline: true, HideNativeOverlays: true, Placement: &state.rich,
			})
			if composingConfirmation {
				canvas.PopFocusScope()
			}
			state.rich.rect = inputBounds
			continue
		}
		label := state.local("源码编辑 Markdown 块", "Edit Markdown block source")
		if mapping[index] >= 0 {
			label = state.local("编辑 ", "Edit ") + blocks[mapping[index]].Visible
		}
		id := renderedRows.At(index)
		if layout.kind == markdown.Code && layout.vector.Width == 0 && !layout.mathFallback && !layout.emptyMath && row.Height > codeHeaderHeight {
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
	if state.rich.active && state.rich.needsPlaceholder(&state.parsed) {
		height := float32(max(1, len(state.rich.wrapCache.rows))) * bodyLineHeight
		top := state.virtualParagraphTop()
		row := ui.Rect{X: x, Y: y + top, Width: width, Height: height}
		if row.Y+row.Height >= bounds.Y && row.Y < bounds.Y+bounds.Height {
			if state.rich.block.Kind == markdownedit.Quote {
				canvas.Fill(ui.Rect{X: row.X + 2, Y: row.Y, Width: 3, Height: row.Height}, palette.border)
				row.X += 14
				row.Width -= 14
			}
			value := state.rich.input.String()
			state.rich.wrapCache.mixed, state.rich.wrapped = false, len(state.rich.wrapCache.rows) > 1
			state.rich.wrapCanvas = canvas
			state.rich.wrapCache.x, state.rich.wrapCache.y = row.X, row.Y
			state.rich.wrapSize, state.rich.wrapCache.weight, state.rich.wrapCache.lineHeight = baseSize, gfx.WeightRegular, bodyLineHeight
			state.rich.paintTextRows(canvas, row, palette.ink, palette.accent)
			if value == "" && !state.rich.richComposing() && state.rich.block.Kind == markdownedit.Paragraph && len(state.preview.blocks) == 0 {
				hint := state.local("开始写作，输入 / 插入块，或右键打开快捷菜单…", "Start writing, type / to insert, or right-click for more…")
				canvas.Label(hint, ui.Rect{X: row.X + 2, Y: row.Y, Width: max(0, row.Width-4), Height: bodyLineHeight}, gfx.TextStyle{Size: baseSize, Color: palette.muted, Face: state.rich.face})
			}
			composingConfirmation := state.confirmationCompositionFocus() == richInputID
			if composingConfirmation {
				canvas.PushFocusScope(confirmScope)
			}
			canvas.HitWithOptions(richInputID, row, state.local("新段落", "New paragraph"), gfx.HitOptions{
				Role: gfx.RoleTextField, Value: value, TextBounds: bounds,
				TextSize: baseSize, TextWeight: gfx.WeightRegular, TextFace: state.rich.face, TextColor: ui.Color{}, NavigationKeys: true,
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
	if state.rich.active && state.rich.needsPlaceholder(&state.parsed) {
		height := float32(max(1, len(state.rich.wrapCache.rows))) * bodyLineHeight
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
	rich := &state.rich
	if !state.preferences.TypewriterMode && rich.active && rich.rect.Width > 0 && (rich.wrapped || rich.wrapCache.mixed) && canvas.Focused() == richInputID {
		follow := renderedCaretFollowKey{
			selection: directedCodeSelection(rich.input), content: rich.input.String(), upstream: rich.caretState.upstream,
			viewport: bounds, width: rich.wrapWidth, size: rich.wrapSize, lineHeight: rich.wrapCache.lineHeight, face: rich.face,
		}
		if caret, ok := rich.CaretBounds(); ok && follow != rich.followKey {
			rich.followKey = follow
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
			paintTableToolbar(state, canvas, palette, bounds, ui.Rect{X: x, Y: top, Width: width, Height: layout.height})
		}
	}
	state.paintRenderedWritingModes(canvas, palette, bounds, y)
}

func (view *previewView) renderedTextGeometry(document *markdown.Document, index int, row ui.Rect, night bool, baseSize float32) (float32, float32, float32) {
	if markdownview.IsCard(&document.Blocks[index]) {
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
	nativeInset, extra := view.lists.Inset(index, block, baseSize, row.Width)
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

func (rich *renderedEditor) rowOffset(index int) float32 {
	if index >= 0 && index < len(rich.wrapCache.offsets) {
		return rich.wrapCache.offsets[index]
	}
	return 0
}

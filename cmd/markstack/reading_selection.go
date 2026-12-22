package main

import (
	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"

	"markstack/internal/chromestate"
	"markstack/internal/markdownview"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func readingSelectionValid(reading *chromestate.ReadingSelection, mode viewMode, current *session.Document) bool {
	return reading.Valid(mode == readMode, current != nil && current.Kind == workspace.MarkdownKind,
		func() int {
			if current == nil {
				return 0
			}
			return current.ID
		}(),
		func() string {
			if current == nil {
				return ""
			}
			return current.Text()
		}())
}

func (state *model) readingSelectionPoint(point gfx.Point) (chromestate.TextPoint, bool) {
	if !contains(state.previewRect, ui.Point{X: point.X, Y: point.Y}) {
		return chromestate.TextPoint{}, false
	}
	baseY := state.previewRect.Y + previewTopInset - state.previewScroll
	best, distance := -1, float32(0)
	for index := range state.preview.blocks {
		block := &state.preview.blocks[index]
		if state.preview.readingVisibleLength(index) == 0 {
			continue
		}
		top, bottom := baseY+block.top, baseY+block.top+block.height
		gap := max(top-point.Y, point.Y-bottom, 0)
		if best < 0 || gap < distance {
			best, distance = index, gap
		}
	}
	if best < 0 {
		return chromestate.TextPoint{}, false
	}
	if block := &state.preview.blocks[best]; block.card.label != "" {
		card := &block.card
		if card.metadata && len(card.metadataRows) > 0 {
			row := min(max(int((point.Y-baseY-block.top-markdownCardHeader)/block.lineHeight), 0), len(card.metadataRows)-1)
			offset := card.metadataOffsets[row]
			left, _ := state.markdownColumn(state.previewRect)
			value := card.metadataRows[row]
			if state.preview.reuse.readingCanvas != nil {
				offset += state.preview.reuse.readingCanvas.TextOffsetAtStyle(value, metadataCardStyle(block.inlineSize, state.preview.codeFace), point.X-left-markdownCardInset)
			}
			return chromestate.TextPoint{Surface: best, Offset: offset}, true
		}
		if card.content != nil {
			contentY := baseY + block.top + markdownCardHeader
			contentX, _ := state.markdownColumn(state.previewRect)
			contentX += markdownCardInset
			bestInner, distanceInner := -1, float32(0)
			for index := range card.content.blocks {
				inner := &card.content.blocks[index]
				length := inner.view.TextLen()
				if inner.kind == markdown.Table {
					length = inner.table.visibleLength()
				} else if inner.vector.Width > 0 {
					length = len(inner.sourceText)
				}
				if length == 0 {
					continue
				}
				top, bottom := contentY+inner.top, contentY+inner.top+inner.height
				gap := max(top-point.Y, point.Y-bottom, 0)
				if bestInner < 0 || gap < distanceInner {
					bestInner, distanceInner = index, gap
				}
			}
			if bestInner >= 0 {
				offset := 0
				for index := range bestInner {
					inner := &card.content.blocks[index]
					length := inner.view.TextLen()
					if inner.kind == markdown.Table {
						length = inner.table.visibleLength()
					} else if inner.vector.Width > 0 {
						length = len(inner.sourceText)
					}
					if length > 0 {
						offset += length + 1
					}
				}
				inner := &card.content.blocks[bestInner]
				if inner.vector.Width > 0 {
					return chromestate.TextPoint{Surface: best, Offset: offset + vectorObjectOffset(inner, point.X, contentX)}, true
				}
				if inner.kind == markdown.Table {
					return chromestate.TextPoint{Surface: best, Offset: offset + inner.table.readingOffsetAt(state.preview.reuse.readingCanvas, point, contentX, contentY+inner.top)}, true
				}
				if len(inner.technical) > 0 && state.preview.reuse.readingCanvas != nil {
					return chromestate.TextPoint{Surface: best, Offset: offset + inner.technicalOffsetAt(state.preview.reuse.readingCanvas, ui.Point{X: point.X, Y: point.Y})}, true
				}
				local, ok := inner.view.OffsetAt(point)
				return chromestate.TextPoint{Surface: best, Offset: offset + local}, ok
			}
		}
	}
	if block := &state.preview.blocks[best]; block.kind == markdown.Table {
		left, _ := state.markdownColumn(state.previewRect)
		return chromestate.TextPoint{Surface: best, Offset: block.table.readingOffsetAt(state.preview.reuse.readingCanvas, point, left, baseY+block.top)}, true
	}
	if block := &state.preview.blocks[best]; block.vector.Width > 0 {
		left, _ := state.markdownColumn(state.previewRect)
		return chromestate.TextPoint{Surface: best, Offset: vectorObjectOffset(block, point.X, left)}, true
	}
	if block := &state.preview.blocks[best]; len(block.technical) > 0 && state.preview.reuse.readingCanvas != nil {
		return chromestate.TextPoint{Surface: best, Offset: block.technicalOffsetAt(state.preview.reuse.readingCanvas, ui.Point{X: point.X, Y: point.Y})}, true
	}
	if block := &state.preview.blocks[best]; len(block.inline) > 0 && state.preview.reuse.readingCanvas != nil {
		left, _ := state.markdownColumn(state.previewRect)
		bestRun, distanceRun := -1, float32(0)
		for index := range block.inline {
			run := &block.inline[index]
			if run.text == "" {
				continue
			}
			bounds := run.bounds
			bounds.X += left
			bounds.Y += baseY + block.top
			gapX := max(bounds.X-point.X, point.X-bounds.X-bounds.Width, 0)
			gapY := max(bounds.Y-point.Y, point.Y-bounds.Y-bounds.Height, 0)
			distance := gapY*10000 + gapX
			if bestRun < 0 || distance < distanceRun {
				bestRun, distanceRun = index, distance
			}
		}
		if bestRun >= 0 {
			run := &block.inline[bestRun]
			offset := state.preview.reuse.readingCanvas.TextOffsetAtStyle(run.text, gfx.TextStyle{Size: block.inlineSize, Face: state.preview.fontFace}, point.X-left-run.bounds.X)
			return chromestate.TextPoint{Surface: best, Offset: run.textStart + offset}, true
		}
	}
	offset, ok := state.preview.blocks[best].view.OffsetAt(point)
	return chromestate.TextPoint{Surface: best, Offset: offset}, ok
}

func vectorObjectOffset(block *previewBlock, x, left float32) int {
	if x > left+block.width/2 {
		return len(block.sourceText)
	}
	return 0
}

func (table *previewTable) readingOffsetAt(canvas *gfx.Canvas, point gfx.Point, left, top float32) int {
	if len(table.columns) == 0 || len(table.rows) == 0 {
		return 0
	}
	row, column := 0, 0
	for index, height := range table.rows {
		if point.Y < top+height {
			row = index
			break
		}
		top += height
		row = index
	}
	for index, width := range table.columns {
		if point.X < left+width {
			column = index
			break
		}
		left += width
		column = index
	}
	cellIndex := row*len(table.columns) + column
	if cellIndex >= len(table.cells) {
		return table.visibleLength()
	}
	offset := 0
	for index := range cellIndex {
		offset += table.cells[index].textLen() + 1
	}
	cell := &table.cells[cellIndex]
	if cell.literalLines != nil && canvas != nil {
		style := gfx.TextStyle{Size: table.size, Face: table.face}
		if row == 0 {
			style.Weight = gfx.WeightSemibold
		}
		line := min(max(int((point.Y-top-6)/cell.lineHeight), 0), len(cell.literalLines)-1)
		value := cell.literalLines[line]
		alignment := gfx.AlignLeft
		if cell.align == markdown.AlignCenter {
			alignment = gfx.AlignCenter
		} else if cell.align == markdown.AlignRight {
			alignment = gfx.AlignRight
		}
		origin := canvas.LabelOrigin(value, ui.Rect{X: left + 13, Width: table.columns[column] - 26}, style, alignment)
		for _, before := range cell.literalLines[:line] {
			offset += len(before) + 1
		}
		return offset + canvas.TextOffsetAtStyle(value, style, point.X-origin)
	}
	if len(cell.technical) > 0 && canvas != nil {
		origin := ui.Point{X: left + 13 + tableTextInset(cell.align, table.columns[column], cell.technicalWidth), Y: top + 6}
		return offset + technicalRunsOffsetAt(canvas, cell.technical, origin, ui.Point{X: point.X, Y: point.Y})
	}
	cellOffset, ok := cell.view.OffsetAt(point)
	if !ok {
		cellOffset = cell.view.TextLen()
	}
	return offset + cellOffset
}

func (state *previewView) readingVisibleLength(index int) int {
	block := &state.blocks[index]
	if block.image.Width > 0 {
		return 0
	}
	if block.vector.Width > 0 {
		return len(block.sourceText)
	}
	if block.card.label != "" {
		return len(block.card.readingText())
	}
	if block.kind == markdown.Table {
		return block.table.visibleLength()
	}
	if len(block.inline) > 0 {
		return len(block.inlineText)
	}
	return block.view.TextLen()
}

func (state *model) onReadingSelectionPointer(event gfx.PointerEvent) gfx.EventResult {
	if state.mode != readMode || state.session.Pending() != nil || state.settingsOpen || state.chrome.fileMenuOpen || state.persistence.recentOpen ||
		state.palette.query != nil || state.media.imageInspector.open || state.media.manager.open {
		return gfx.EventResult{}
	}
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind {
		return gfx.EventResult{}
	}
	if event.Kind == gfx.PointerDown {
		if event.Button != gfx.PointerButtonPrimary || !contains(state.previewRect, ui.Point{X: event.X, Y: event.Y}) {
			return gfx.EventResult{}
		}
		_, row := event.Target.In(readingRows)
		_, link := event.Target.In(previewLinks)
		_, technical := event.Target.In(technicalPreviewRows)
		if !row && !link && !technical {
			return gfx.EventResult{}
		}
		state.reading.Source, state.reading.DocumentID = current.Text(), current.ID
	}
	if !readingSelectionValid(&state.reading, state.mode, state.session.Current()) {
		state.reading.Selection.Clear()
		state.reading.Dragging = false
		return gfx.EventResult{}
	}
	switch event.Kind {
	case gfx.PointerDown:
		point, ok := state.readingSelectionPoint(gfx.Point{X: event.X, Y: event.Y})
		if !ok {
			return gfx.EventResult{}
		}
		state.reading.Selection.Select(point, point)
		state.reading.Dragging = true
		if _, link := event.Target.In(previewLinks); link {
			return gfx.EventResult{}
		}
		if _, technical := event.Target.In(technicalPreviewRows); technical {
			return gfx.EventResult{}
		}
	case gfx.PointerMove, gfx.PointerUp:
		if !state.reading.Dragging {
			return gfx.EventResult{}
		}
		if point, ok := state.readingSelectionPoint(gfx.Point{X: event.X, Y: event.Y}); ok {
			state.reading.Selection.Select(state.reading.Selection.Anchor, point)
		}
		if event.Kind == gfx.PointerUp {
			state.reading.Dragging = false
			if _, link := event.Target.In(previewLinks); link && state.reading.Selection.Empty() {
				return gfx.EventResult{}
			}
			if _, technical := event.Target.In(technicalPreviewRows); technical && state.reading.Selection.Empty() {
				return gfx.EventResult{}
			}
		}
	case gfx.PointerExit:
		if !state.reading.Dragging {
			return gfx.EventResult{}
		}
		state.reading.Dragging = false
	default:
		return gfx.EventResult{}
	}
	return gfx.EventResult{Handled: true, Repaint: true, Focus: readModeID}
}

func (state *previewView) readingSelectedText(reading *chromestate.ReadingSelection, parsed *markdown.Document) string {
	return reading.Selection.Text(len(state.blocks), "\n", func(index int, part chromestate.TextRange) string {
		if state.blocks[index].image.Width > 0 {
			return ""
		}
		if block := &state.blocks[index]; block.vector.Width > 0 {
			start, end := part.Range([]byte(block.sourceText))
			return block.sourceText[start:end]
		}
		if state.blocks[index].card.label != "" {
			value := state.blocks[index].card.readingText()
			start, end := part.Range([]byte(value))
			return value[start:end]
		}
		if state.blocks[index].kind == markdown.Table {
			value := markdownview.Plain(parsed, index)
			start, end := part.Range([]byte(value))
			return value[start:end]
		}
		if block := &state.blocks[index]; len(block.inline) > 0 {
			start, end := part.Range([]byte(block.inlineText))
			return block.inlineText[start:end]
		}
		return state.blocks[index].view.SelectedText(base.TextRange{Anchor: part.Anchor, Focus: part.Focus})
	})
}

func readingHighlight(reading *chromestate.ReadingSelection) renderedSelection {
	first, last := reading.Selection.Anchor, reading.Selection.Focus
	if first.Surface > last.Surface || first.Surface == last.Surface && first.Offset > last.Offset {
		first, last = last, first
	}
	return renderedSelection{active: true, first: first.Surface, last: last.Surface, firstOffset: first.Offset, lastOffset: last.Offset}
}

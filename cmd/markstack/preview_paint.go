package main

import (
	"fmt"
	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
	"markstack/internal/icons"
	"markstack/internal/vectorrender"
	"sort"
	"strconv"
	"strings"
)

func (view *previewView) layoutBlock(layout *previewBlock, canvas *gfx.Canvas, index int, style components.MarkdownStyle, document *markdown.Document, width float32, images map[int]markdownPreviewImage, mixed map[int][]inlinePreviewPart, activeTable *tableEditor, canStoreCache bool, blockKey previewBlockCacheKey, rawSource string) {
	view.perf.blockLayoutTotal++
	if index == view.editingInline {
		view.perf.activeBlockLayoutCount++
	} else {
		view.perf.otherBlockLayoutCount++
	}
	block := &document.Blocks[index]
	isCard := markdownCard(block)
	if _, image := images[index]; image {
		isCard = false
	}
	if layout.lazyPending || layout.previewBlockContent == nil {
		layout.previewBlockContent = &previewBlockContent{}
	}
	layout.kind, layout.rule, layout.width = block.Kind, 0, width
	layout.sourceText = block.Text
	layout.cacheValid = false
	layout.lazyPending = false
	layout.centerX = 0
	if block.Kind == markdown.Heading && index < len(view.centeredHeadings) && view.centeredHeadings[index] {
		size, _ := markdownHeadingGeometry(block.Level, view.night, style.Size)
		weight := gfx.WeightSemibold
		if block.Level == 1 {
			weight = gfx.WeightBold
		}
		layout.centerX = max(0, (width-canvas.TextWidthStyle(renderedPlain(document, index), gfx.TextStyle{Size: size, Weight: weight, Face: style.Face}))/2)
	}
	_, layout.inset = markdownListInset(block, style.Size, width)
	layout.level = block.Level
	layout.number = block.Number
	layout.heading = 0
	if block.Kind == markdown.Heading {
		layout.heading = block.Level
	}
	layout.quoted = block.Quote > 0
	layout.image, layout.imageAlt, layout.imageAlign, layout.imageWidth, layout.imageHeight = gfx.Bitmap{}, "", "", 0, 0
	layout.imageRemoteLabel = ""
	layout.inline = nil
	layout.inlineText = ""
	layout.plainText = ""
	layout.plainInset = 0
	layout.plainStyle = gfx.TextStyle{}
	layout.technical = nil
	layout.technicalEditable = false
	layout.diagramError = nil
	layout.vector, layout.vectorScale, layout.editorHeight, layout.mathFallback, layout.emptyMath = vectorrender.Scene{}, 0, 0, false, false
	layout.inlineSize = style.Size
	layout.lineHeight = style.LineHeight
	layout.base = len(view.links)
	if technicalBlock(block, view.displayMath[index]) {
		if view.displayMath[index] && strings.TrimSpace(block.Text) == "" {
			layout.emptyMath = true
		} else {
			layout.vector, layout.diagramError = view.cachedTechnicalScene(canvas, block.Text, view.displayMath[index], style.Size)
			layout.mathFallback = view.displayMath[index] && layout.vector.Width == 0
			if strings.TrimSpace(block.Text) == "" {
				layout.diagramError = nil
			}
		}
	}
	layout.card.label = ""
	layout.card.kind = ""
	if isCard {
		layout.height = view.layoutCard(canvas, index, layout, style, document, block, width)
	} else if layout.vector.Width > 0 {
		layout.vectorScale = vectorFit(layout.vector, width-20)
		if view.technicalInteractive {
			layout.vectorScale, _ = fitTechnicalScene(layout.vector, width-20)
			layout.technicalViewport = view.technicalViewportFor(block)
			layout.technicalViewport.offsetX = min(layout.technicalViewport.offsetX, layout.technicalMaxOffset())
		}
		layout.height = float32(layout.vector.Height)*layout.vectorScale + 16
		if layout.technicalViewport != nil && layout.technicalMaxOffset() > 0 {
			layout.height += technicalBarHeight
		}
	} else if parts, ok := mixed[index]; ok && len(parts) > 0 {
		layout.inline, layout.height = layoutInlineMedia(canvas, parts, style, width)
		layout.inlineText = inlinePreviewText(parts)
	} else if image, ok := images[index]; ok && image.remoteLabel != "" {
		layout.imageRemoteLabel = image.remoteLabel
		layout.imageWidth, layout.imageHeight = width, 52
		layout.height = 64
	} else if image, ok := images[index]; ok && image.bitmap.Width > 0 && image.bitmap.Height > 0 {
		bitmap := image.bitmap
		layout.image, layout.imageAlt, layout.imageAlign = bitmap, image.alt, image.align
		if image.widthPx > 0 {
			targetW := min(width, float32(image.widthPx))
			scale := targetW / float32(bitmap.Width)
			layout.imageWidth = targetW
			layout.imageHeight = float32(bitmap.Height) * scale
		} else if image.widthPct > 0 {
			targetW := width * float32(image.widthPct) / 100
			scale := targetW / float32(bitmap.Width)
			layout.imageWidth = targetW
			layout.imageHeight = float32(bitmap.Height) * scale
		} else {
			scale := min(float32(1), width/float32(bitmap.Width), 320/float32(bitmap.Height)) * markdownImageScale(image.ref.Title)
			layout.imageWidth = float32(bitmap.Width) * scale
			layout.imageHeight = float32(bitmap.Height) * scale
		}
		layout.height = layout.imageHeight + 12
	} else if block.Kind == markdown.Table {
		var pinned []float32
		if activeTable != nil && activeTable.renderedIndex == index && activeTable.layoutWidth == width && activeTable.equalColumns == view.equalTableColumns {
			pinned = activeTable.columns
		}
		layout.height = layout.table.layout(view, canvas, style, document, block, width, pinned)
		for cellIndex := range layout.table.cells {
			cell := &layout.table.cells[cellIndex]
			cell.base = len(view.links) - layout.base
			if len(cell.technical) > 0 {
				view.registerTechnicalLinks(cell.technical)
			} else {
				for link := 0; link < cell.view.LinkCount(); link++ {
					view.links = append(view.links, cell.view.Link(link))
				}
			}
		}
	} else {
		part := *document
		part.Blocks = document.Blocks[index : index+1]
		blockStyle := style
		if block.Kind == markdown.Heading {
			blockStyle.Size, blockStyle.LineHeight, _ = markdownHeadingStyle(block.Level, view.night, style.Size)
		}
		spans := document.Spans(block)
		edited := index == view.editingInline
		centeredHeading := block.Kind == markdown.Heading && index < len(view.centeredHeadings) && view.centeredHeadings[index]
		layout.technicalEditable = (!edited || !view.composingInline) && view.editableTechnical(spans)
		if !edited || layout.technicalEditable {
			nativeInset, extra := markdownListInset(block, style.Size, width)
			inset := float32(block.Quote*14) + nativeInset + extra
			layout.technical, layout.height = view.layoutTechnicalInline(canvas, spans, blockStyle, width, inset)
			layout.technicalEditable = layout.technicalEditable && len(layout.technical) > 0
		}
		// Active plain single-span paragraph/list-item is rendered and hit-tested
		// directly by rich.paintTextRows using WrapRowsStyle.
		plainActive := edited && len(layout.technical) == 0 &&
			(block.Kind == markdown.Paragraph || block.Kind == markdown.Item) &&
			len(spans) == 1 && spans[0].Style == 0 && spans[0].Link == "" && spans[0].Image == ""
		// Conditionalize native layout.view.Layout strictly by actual consumers:
		// 1. Primary fallback renderer, native links, and multi-line centered heading check.
		// 2. Interactive non-edited read/rendered consumers (reading selection, cross-block
		//    selection, context menu offset lookup, heading link toolbar caret).
		needNativeView := false
		switch {
		case len(layout.technical) > 0:
			needNativeView = !edited && !view.passiveImages && (view.mode == readMode || view.mode == renderedMode)
		case plainActive:
			nativeInset, extra := markdownListInset(block, style.Size, width)
			inset := float32(block.Quote*14) + nativeInset + extra
			available := max(1, width-inset)
			plainStyle := gfx.TextStyle{Size: blockStyle.Size, Weight: gfx.WeightRegular, Face: blockStyle.Face}
			rows := canvas.WrapRowsStyle(nil, spans[0].Text, plainStyle, available)
			layout.height = float32(max(1, len(rows))) * blockStyle.LineHeight
			layout.plainText = spans[0].Text
			layout.plainInset = inset
			layout.plainStyle = plainStyle
		default:
			needNativeView = true
		}
		if needNativeView {
			rawHeight := layout.view.Layout(canvas, blockStyle, &part, width-layout.inset)
			_, headingLineHeight := markdownHeadingGeometry(block.Level, view.night, style.Size)
			if centeredHeading && len(layout.technical) == 0 && rawHeight > headingLineHeight+0.5 {
				blockStyle.HeadingAlign = markdown.AlignCenter
				rawHeight = layout.view.Layout(canvas, blockStyle, &part, width-layout.inset)
				layout.centerX = 0
			}
			if len(layout.technical) == 0 {
				layout.height = rawHeight
				for link := 0; link < layout.view.LinkCount(); link++ {
					view.links = append(view.links, layout.view.Link(link))
				}
			}
		}
		if len(layout.technical) > 0 {
			if centeredHeading {
				centerTechnicalRows(layout.technical, width)
				layout.centerX = 0
			}
			view.registerTechnicalLinks(layout.technical)
		}
		if block.Kind == markdown.Code {
			layout.height += codeHeaderHeight
			if layout.diagramError != nil {
				layout.height += mermaidNoteHeight
			}
			if layout.emptyMath {
				layout.height = max(layout.height, codeHeaderHeight+38)
			}
		}
		if !view.night && block.Kind == markdown.Heading && block.Level <= 2 {
			layout.rule = layout.top + layout.height + 5
			layout.height += 6
		}
	}
	layout.baseHeight = layout.height
	if canStoreCache {
		layout.cacheKey = blockKey
		layout.cacheRaw = rawSource
		layout.cacheValid = true
		layout.cachedLinks = append(layout.cachedLinks[:0], view.links[layout.base:]...)
	}
}

func (view *previewView) materializeSingleBlock(canvas *gfx.Canvas, index int) float32 {
	document := view.lazy.doc
	if !view.lazy.active || document == nil || index < 0 || index >= len(view.blocks) || index >= len(document.Blocks) {
		return 0
	}
	layout := &view.blocks[index]
	if !layout.lazyPending {
		return 0
	}
	oldHeight := layout.height
	block := &document.Blocks[index]
	isCard := markdownCard(block)
	_, hasImage := view.lazy.images[index]
	_, hasMixed := view.lazy.mixed[index]
	validRange := view.source != "" && block.Start >= 0 && block.End >= block.Start && block.End <= len(view.source)
	isEditedInline := index == view.editingInline
	isActiveTable := view.lazy.activeTable != nil && view.lazy.activeTable.renderedIndex == index
	canStoreCache := validRange && !isCard && !hasImage && !hasMixed && !isEditedInline && !isActiveTable
	var blockKey previewBlockCacheKey
	var rawSource string
	if canStoreCache {
		rawSource = view.source[block.Start:block.End]
		blockKey = view.blockCacheKey(document, block, index)
	}
	view.layoutBlock(layout, canvas, index, view.lazy.style, document, view.lazy.width, view.lazy.images, view.lazy.mixed, view.lazy.activeTable, canStoreCache, blockKey, rawSource)
	return layout.height - oldHeight
}

func (view *previewView) updateLocalBlockLayout(canvas *gfx.Canvas, style components.MarkdownStyle, document *markdown.Document, index int, width float32, images map[int]markdownPreviewImage, mixed map[int][]inlinePreviewPart, newSource string) {
	if index < 0 || index >= len(view.blocks) || index >= len(document.Blocks) {
		return
	}
	view.source = newSource
	layout := &view.blocks[index]
	oldHeight := layout.height
	oldBase, oldTableBase, oldLinksLen := layout.base, layout.tableCellBase, len(view.links)
	view.layoutBlock(layout, canvas, index, style, document, width, images, mixed, nil, false, previewBlockCacheKey{}, "")
	view.links = view.links[:oldLinksLen]
	layout.base = oldBase
	layout.tableCellBase = oldTableBase
	if view.lazy.active {
		view.lazy.style = style
		view.lazy.doc = document
		view.lazy.width = width
		view.lazy.images = images
		view.lazy.mixed = mixed
	}
	if dh := layout.height - oldHeight; dh != 0 {
		for i := index + 1; i < len(view.blocks); i++ {
			view.blocks[i].top += dh
			if view.blocks[i].rule > 0 {
				view.blocks[i].rule += dh
			}
		}
		view.height += dh
	}
}

func (view *previewView) ensureRangeLaidOut(canvas *gfx.Canvas, start, end int) bool {
	if !view.lazy.active || view.lazy.doc == nil || len(view.blocks) == 0 {
		return false
	}
	start = max(0, start)
	end = min(len(view.blocks)-1, end)
	if start > end {
		return false
	}
	shift := float32(0)
	changed := false
	for index := start; index <= end; index++ {
		if shift != 0 {
			view.blocks[index].top += shift
			if view.blocks[index].rule > 0 {
				view.blocks[index].rule += shift
			}
		}
		if view.blocks[index].lazyPending {
			delta := view.materializeSingleBlock(canvas, index)
			shift += delta
			changed = true
		}
	}
	if shift != 0 {
		for index := end + 1; index < len(view.blocks); index++ {
			view.blocks[index].top += shift
			if view.blocks[index].rule > 0 {
				view.blocks[index].rule += shift
			}
		}
		view.height += shift
	}
	return changed
}

func (view *previewView) ensureBlockLaidOut(canvas *gfx.Canvas, index int) {
	if !view.lazy.active || index < 0 || index >= len(view.blocks) || !view.blocks[index].lazyPending {
		return
	}
	view.ensureRangeLaidOut(canvas, index, index)
}

func (view *previewView) ensureVisibleLaidOut(canvas *gfx.Canvas, scrollTop, viewHeight float32, pinned ...int) {
	if !view.lazy.active || len(view.blocks) == 0 {
		return
	}
	for _, index := range pinned {
		view.ensureBlockLaidOut(canvas, index)
	}
	topLimit := max(float32(0), scrollTop-viewHeight*0.5)
	bottomLimit := scrollTop + viewHeight*1.5
	for range 2 {
		first := max(0, view.firstVisible(topLimit)-4)
		last := first
		for last+1 < len(view.blocks) && view.blocks[last].top < bottomLimit {
			last++
		}
		last = min(len(view.blocks)-1, last+8)
		if !view.ensureRangeLaidOut(canvas, first, last) {
			break
		}
	}
}

func centerTechnicalRows(runs []technicalRun, width float32) {
	for start := 0; start < len(runs); {
		end, left, right := start, runs[start].bounds.X, runs[start].bounds.X+runs[start].bounds.Width
		for end < len(runs) && runs[end].rowTop == runs[start].rowTop {
			left = min(left, runs[end].bounds.X)
			right = max(right, runs[end].bounds.X+runs[end].bounds.Width)
			end++
		}
		shift := max(0, (width-left-right)/2)
		for index := start; index < end; index++ {
			runs[index].bounds.X += shift
		}
		start = end
	}
}

func (view *previewView) firstVisible(top float32) int {
	return sort.Search(len(view.blocks), func(index int) bool {
		block := &view.blocks[index]
		return block.top+block.height >= top
	})
}

func (view *previewView) Paint(canvas *gfx.Canvas, paint components.MarkdownPaint) {
	view.paint(canvas, paint, -1, -1, base.TextRange{}, nil, -1, -1)
}

func paintCodeCard(canvas *gfx.Canvas, bounds ui.Rect, appearance markdownAppearance, active bool) {
	const codeRadius = float32(10)
	if active {
		ring := ui.Rect{X: bounds.X - 1.5, Y: bounds.Y - 1.5, Width: bounds.Width + 3, Height: bounds.Height + 3}
		canvas.Elevate(ring, codeRadius+1.5, gfx.ShadowXS)
		canvas.Rounded(ring, codeRadius+1.5, appearance.palette.accent.WithAlpha(0.55))
	}
	canvas.RoundedBorder(bounds, codeRadius, 1, appearance.codeBorder, appearance.codeFill)
	if active {
		divider := appearance.codeBorder
		if divider == appearance.codeFill {
			divider = appearance.palette.border
		}
		canvas.Fill(ui.Rect{X: bounds.X + 1, Y: bounds.Y + codeHeaderHeight - 1, Width: max(0, bounds.Width-2), Height: 1}, divider.WithAlpha(0.55))
	}
}

func paintTaskCheckboxBadge(canvas *gfx.Canvas, box ui.Rect, checked, hovered bool, palette colors) {
	const radius = float32(4.5)
	if checked {
		fill := palette.accent
		if hovered {
			fill = palette.accent.Mix(ui.RGB(255, 255, 255), 0.12)
		}
		canvas.Rounded(box, radius, fill)
		canvas.DrawIcon(icons.Check, box.Inset(gfx.All(2.5)), ui.RGB(255, 255, 255))
		return
	}
	borderCol := palette.borderControl
	boxFill := palette.elevated
	if hovered {
		borderCol = palette.accent.WithAlpha(0.65)
		boxFill = palette.elevated.Mix(palette.accent, 0.06)
	}
	canvas.RoundedBorder(box, radius, 1.35, borderCol, boxFill)
}

func (view *previewView) taskStatusAt(index int) (isTask, checked bool) {
	for _, tm := range view.taskMarkers {
		if tm.index == index {
			return true, tm.checked
		}
		if tm.index > index {
			break
		}
	}
	return false, false
}

func (view *previewView) PaintExcept(canvas *gfx.Canvas, paint components.MarkdownPaint, excluded int) {
	view.paint(canvas, paint, excluded, -1, base.TextRange{}, nil, -1, -1)
}

func (view *previewView) PaintSelected(canvas *gfx.Canvas, paint components.MarkdownPaint, index int, selection base.TextRange) {
	view.paint(canvas, paint, -1, index, selection, nil, -1, -1)
}

func (view *previewView) PaintMarked(canvas *gfx.Canvas, paint components.MarkdownPaint, index int, marked base.TextRange, color ui.Color) {
	if index < 0 || index >= len(view.blocks) || color.Alpha <= 0 {
		return
	}
	view.ensureBlockLaidOut(canvas, index)
	block := &view.blocks[index]
	if block.folded || block.lazyPending {
		return
	}
	paint.X += block.inset + block.centerX
	paint.Y += block.top
	paint.Look = components.MarkdownLook{Selection: color}
	paint.Links = 0
	paint.Selection = marked
	view.reuse.markedCanvas.Reset()
	view.reuse.markedMeasure.canvas = canvas
	view.reuse.markedCanvas.SetTextEngine(&view.reuse.markedMeasure)
	block.view.Paint(&view.reuse.markedCanvas, paint)
	for _, rectangle := range view.reuse.markedCanvas.Rectangles() {
		if rectangle.Color == color {
			rectangle.Bounds.Y += rectangle.Bounds.Height - 2
			rectangle.Bounds.Height = 1
			canvas.Fill(rectangle.Bounds, color)
		}
	}
}

func technicalVisibleLen(runs []technicalRun) int {
	maxEnd := 0
	for _, run := range runs {
		if end := run.start + run.visibleLength(); end > maxEnd {
			maxEnd = end
		}
	}
	return maxEnd
}

func (view *previewView) PaintFindMatch(canvas *gfx.Canvas, match renderedMatch, x, y float32, color ui.Color) {
	if match.block < 0 || match.block >= len(view.blocks) || match.start < 0 || match.start >= match.end {
		return
	}
	view.ensureBlockLaidOut(canvas, match.block)
	block := &view.blocks[match.block]
	if block.kind != markdown.Table {
		visibleLen := block.view.TextLen()
		if len(block.technical) > 0 {
			visibleLen = max(visibleLen, technicalVisibleLen(block.technical))
		} else if block.plainText != "" {
			visibleLen = max(visibleLen, len(block.plainText))
		}
		if match.end > visibleLen {
			return
		}
	}
	if block.kind != markdown.Table && len(block.technical) == 0 && block.plainText != "" {
		available := max(1, block.width-block.plainInset)
		rows := canvas.WrapRowsStyle(nil, block.plainText, block.plainStyle, available)
		rowHeight := block.lineHeight
		if rowHeight <= 0 {
			rowHeight = block.plainStyle.Size * 1.4
		}
		hlHeight := min(rowHeight, block.plainStyle.Size*1.4)
		for rowIndex, row := range rows {
			if match.end <= row.Start || match.start >= row.End {
				continue
			}
			from := max(match.start, row.Start) - row.Start
			to := min(match.end, row.End) - row.Start
			for _, span := range canvas.TextSelectionStyle(nil, block.plainText[row.Start:row.End], block.plainStyle, from, to) {
				canvas.Fill(ui.Rect{
					X:      x + block.plainInset + block.centerX + span.X,
					Y:      y + block.top + float32(rowIndex)*rowHeight,
					Width:  span.Width,
					Height: hlHeight,
				}, color)
			}
		}
		return
	}
	view.reuse.markedCanvas.Reset()
	view.reuse.markedMeasure.canvas = canvas
	view.reuse.markedCanvas.SetTextEngine(&view.reuse.markedMeasure)
	paint := components.MarkdownPaint{
		X: x + block.inset + block.centerX, Y: y + block.top,
		Look:      components.MarkdownLook{Selection: color},
		Selection: base.TextRange{Anchor: match.start, Focus: match.end},
	}
	if block.kind == markdown.Table {
		block.table.paintFindMatch(&view.reuse.markedCanvas, paint, match, view.appearance)
	} else if len(block.technical) > 0 {
		if block.view.TextLen() > 0 {
			block.view.Paint(&view.reuse.markedCanvas, paint)
			view.reuse.markedCanvas.Reset()
			view.reuse.markedCanvas.SetTextEngine(&view.reuse.markedMeasure)
		}
		paint.X = x + block.centerX
		paintTechnicalInline(&view.reuse.markedCanvas, block.technical, paint, view.appearance, 0, true)
	} else {
		block.view.Paint(&view.reuse.markedCanvas, paint)
	}
	for _, rectangle := range view.reuse.markedCanvas.Rectangles() {
		if rectangle.Color == color {
			canvas.Fill(rectangle.Bounds, color)
		}
	}
}

func (view *previewView) PaintSelectionRange(canvas *gfx.Canvas, paint components.MarkdownPaint, selection *renderedSelection) {
	view.paint(canvas, paint, -1, -1, base.TextRange{}, selection, -1, -1)
}

func (view *previewView) PaintExceptTableCell(canvas *gfx.Canvas, paint components.MarkdownPaint, blockIndex, cellIndex int) {
	view.paint(canvas, paint, -1, -1, base.TextRange{}, nil, blockIndex, cellIndex)
}

func (view *previewView) paint(canvas *gfx.Canvas, paint components.MarkdownPaint, excluded, selected int, selection base.TextRange, selectionRange *renderedSelection, tableIndex, cellIndex int) {
	view.clickedImage = -1
	view.clickedInlineValid = false
	view.imageActions = view.imageActions[:0]
	appearance := view.appearance
	canvas.Clip(paint.Clip)
	defer canvas.Unclip()
	for index := view.firstVisible(paint.Clip.Y - paint.Y); index < len(view.blocks); index++ {
		block := &view.blocks[index]
		top := paint.Y + block.top
		if top > paint.Clip.Y+paint.Clip.Height {
			break
		}
		if top+block.height < paint.Clip.Y {
			continue
		}
		if block.lazyPending || block.folded {
			continue
		}
		if block.rule > 0 {
			canvas.Fill(ui.Rect{X: paint.X, Y: paint.Y + block.rule, Width: block.width, Height: 1}, appearance.headingRule)
		}
		if block.quoted && appearance.quoteFill.Alpha > 0 {
			canvas.Fill(ui.Rect{X: paint.X, Y: top, Width: block.width, Height: block.height}, appearance.quoteFill)
		}
		if block.card.label != "" {
			part := paint
			part.Y, part.Base = top, paint.Base+block.base
			var cardSelection *base.TextRange
			if selectionRange != nil {
				if start, end, ok := selectionRange.projectedRange(index, len(block.card.readingText())); ok {
					cardSelection = &base.TextRange{Anchor: start, Focus: end}
				} else if selectionRange.locator == nil && index >= selectionRange.first && index <= selectionRange.last {
					start, end := 0, len(block.card.readingText())
					if index == selectionRange.first {
						start = selectionRange.firstOffset
					}
					if index == selectionRange.last {
						end = selectionRange.lastOffset
					}
					cardSelection = &base.TextRange{Anchor: start, Focus: end}
				}
			}
			block.card.paint(canvas, view, block, part, index == excluded, appearance, cardSelection)
			if cardSelection != nil && selectionRange.locator != nil && len(block.card.readingText()) == 0 {
				canvas.Fill(ui.Rect{X: paint.X, Y: top, Width: block.width, Height: block.height}, paint.Look.Selection)
			}
			continue
		}
		if index == excluded {
			continue
		}
		part := paint
		part.Y, part.Base = top, paint.Base+block.base
		part.X += block.centerX
		if block.kind == markdown.Code {
			part.Y += codeHeaderHeight
		}
		part.Look.Text = appearance.headingColor(block.heading, view.night)
		if block.quoted {
			part.Look.Line = appearance.quoteBar
		}
		isTask, taskChecked := view.taskStatusAt(index)
		if block.kind == markdown.Item && !block.quoted {
			part.Look.Muted = paint.Look.Text
		}
		if isTask && taskChecked {
			part.Look.Text = appearance.palette.muted
			part.Look.Muted = appearance.palette.muted
		}
		if index == selected {
			part.Selection = selection
		} else if selectionRange != nil {
			length := block.view.TextLen()
			if block.kind == markdown.Table {
				length = block.table.visibleLength()
			} else if len(block.inline) > 0 {
				length = len(block.inlineText)
			} else if block.vector.Width > 0 {
				length = len(block.sourceText)
			} else if length == 0 && len(block.technical) > 0 {
				length = technicalVisibleLen(block.technical)
			} else if length == 0 && block.plainText != "" {
				length = len(block.plainText)
			}
			if start, end, ok := selectionRange.projectedRange(index, length); ok {
				part.Selection = base.TextRange{Anchor: start, Focus: end}
			} else if selectionRange.locator == nil && index >= selectionRange.first && index <= selectionRange.last {
				start, end := 0, length
				if index == selectionRange.first {
					start = selectionRange.firstOffset
				}
				if index == selectionRange.last {
					end = selectionRange.lastOffset
				}
				part.Selection = base.TextRange{Anchor: start, Focus: end}
			}
		}

		if block.vector.Width > 0 {
			selectionColor := ui.Color{}
			if part.Look.Selection.Alpha > 0 && part.Selection.Anchor != part.Selection.Focus {
				selectionColor = part.Look.Selection
			}
			paintTechnicalVector(canvas, block, paint.X, top+8, paint.Clip, appearance, part.Look.Text, selectionColor)
		} else if len(block.technical) > 0 {
			block.technicalOrigin = ui.Point{X: part.X, Y: part.Y}
			if block.quoted {
				canvas.Fill(ui.Rect{X: paint.X + 2, Y: top, Width: 3, Height: block.height}, part.Look.Line)
			}
			if block.kind == markdown.Item {
				if isTask && view.mode == splitMode {
					paintSplitTaskCheckbox(canvas, paint.X, top, block.inset, block.level, block.lineHeight, taskChecked, appearance)
				} else {
					paintMarkdownListMarker(canvas, block.number, part.X+block.technical[0].bounds.X, part.Y, block.inlineSize, block.lineHeight, part.Look.Muted, view.fontFace)
				}
			}
			paintTechnicalInline(canvas, block.technical, part, appearance, paint.Base, block.technicalEditable || selectionRange != nil)
		} else if block.imageRemoteLabel != "" {
			bounds := ui.Rect{X: paint.X, Y: top, Width: block.imageWidth, Height: block.imageHeight}
			canvas.RoundedBorder(bounds, 6, 1, part.Look.Line.WithAlpha(.45), part.Look.Line.WithAlpha(.08))
			canvas.Label(ellipsize(canvas, block.imageRemoteLabel, max(0, bounds.Width-24), 12), ui.Rect{X: bounds.X + 12, Y: bounds.Y, Width: max(0, bounds.Width-24), Height: bounds.Height}, gfx.TextStyle{Size: 12, Color: part.Look.Text, Face: view.fontFace})
			if !view.passiveImages {
				view.imageActions = append(view.imageActions, previewImageAction{id: previewImages.At(index), index: index, part: -1, bounds: bounds})
				canvas.HitWithOptions(previewImages.At(index), bounds, block.imageRemoteLabel, gfx.HitOptions{Role: gfx.RoleButton, Hint: view.localText("只为这张图片发起网络请求", "Make a network request for this image")})
				if canvas.Clicked(previewImages.At(index)) {
					view.clickedImage = index
				}
			}
		} else if block.image.Width > 0 {
			imgX := paint.X
			if block.imageAlign == "center" {
				imgX = paint.X + max(0, (block.width-block.imageWidth)/2)
			} else if block.imageAlign == "right" {
				imgX = paint.X + max(0, block.width-block.imageWidth)
			}
			imageBounds := ui.Rect{X: imgX, Y: top, Width: block.imageWidth, Height: block.imageHeight}
			canvas.DrawBitmap(block.image, imageBounds)
			if !view.passiveImages {
				view.imageActions = append(view.imageActions, previewImageAction{id: previewImages.At(index), index: index, part: -1, bounds: imageBounds})
				canvas.HitWithOptions(previewImages.At(index), imageBounds, fmt.Sprintf(view.localText("查看图片 %s", "View image %s"), block.imageAlt), gfx.HitOptions{Role: gfx.RoleButton, Hint: view.localText("查看本地图片", "View local image")})
				if canvas.Clicked(previewImages.At(index)) {
					view.clickedImage = index
				}
			}
		} else if len(block.inline) > 0 {
			for _, run := range block.inline {
				bounds := run.bounds
				bounds.X += paint.X
				bounds.Y += top
				if run.remoteLabel != "" {
					canvas.RoundedBorder(bounds, 6, 1, part.Look.Line.WithAlpha(.45), part.Look.Line.WithAlpha(.08))
					canvas.Label(ellipsize(canvas, run.remoteLabel, max(0, bounds.Width-16), 12), bounds.Inset(gfx.Insets{Left: 8, Right: 8}), gfx.TextStyle{Size: 12, Color: part.Look.Text, Face: view.fontFace})
					if !view.passiveImages {
						id := previewInlineImages.At(index*64 + run.partIndex)
						canvas.HitWithOptions(id, bounds, run.remoteLabel, gfx.HitOptions{Role: gfx.RoleButton})
						if canvas.Clicked(id) {
							view.clickedInline = run.markdownPreviewImage
							view.clickedInlineValid = true
						}
					}
				} else if run.bitmap.Width > 0 {
					canvas.DrawBitmap(run.bitmap, bounds)
					id := previewInlineImages.At(index*64 + run.partIndex)
					view.imageActions = append(view.imageActions, previewImageAction{id: id, index: index, part: run.partIndex, bounds: bounds})
					canvas.HitWithOptions(id, bounds, fmt.Sprintf(view.localText("查看图片 %s", "View image %s"), run.alt), gfx.HitOptions{Role: gfx.RoleButton, Hint: view.localText("查看本地图片", "View local image")})
					if canvas.Clicked(id) {
						view.clickedInline = run.markdownPreviewImage
						view.clickedInlineValid = true
					}
				} else {
					if paint.Look.Selection.Alpha > 0 {
						from := max(0, min(part.Selection.Anchor, part.Selection.Focus)-run.textStart)
						to := min(len(run.text), max(part.Selection.Anchor, part.Selection.Focus)-run.textStart)
						if from < to {
							style := gfx.TextStyle{Size: block.inlineSize, Face: view.fontFace}
							for _, span := range canvas.TextSelectionStyle(nil, run.text, style, from, to) {
								canvas.Fill(ui.Rect{X: bounds.X + span.X, Y: bounds.Y, Width: span.Width, Height: bounds.Height}, paint.Look.Selection)
							}
						}
					}
					canvas.Label(run.text, bounds, gfx.TextStyle{Size: block.inlineSize, Color: paint.Look.Text, Face: view.fontFace})
				}
			}
		} else if block.kind == markdown.Table {
			part.Look.Line = appearance.tableBorder
			skip := -1
			if index == tableIndex {
				skip = cellIndex
			}
			selectedTable := false
			if selectionRange != nil {
				_, _, selectedTable = selectionRange.projectedRange(index, block.table.visibleLength())
			}
			block.table.paint(canvas, part, skip, appearance, paint.Base, selectedTable, selectionRange != nil && selectionRange.tableText != nil)
		} else {
			part.X += block.inset
			if block.kind == markdown.Code {
				paintCodeCard(canvas, ui.Rect{X: paint.X, Y: top, Width: block.width, Height: block.height}, appearance, false)
				if appearance.codeInk.Alpha > 0 {
					part.Look.Text = appearance.codeInk
				}
				part.Look.Line, part.Look.CodeFill = gfx.Color{}, gfx.Color{}
				if block.emptyMath {
					canvas.Label(view.localText("数学公式 · LaTeX", "Math Block · LaTeX"), ui.Rect{X: part.X + 10, Y: top, Width: block.width - 20, Height: codeHeaderHeight}, gfx.TextStyle{Size: 12, Color: part.Look.Muted})
					bodyH := max(24, block.height-codeHeaderHeight)
					canvas.Label(view.localText("点击输入 LaTeX 公式（如 E = mc^2）", "Click to enter LaTeX formula (e.g. E = mc^2)"), ui.Rect{X: part.X + 12, Y: top + codeHeaderHeight, Width: max(0, block.width-24), Height: bodyH}, gfx.TextStyle{Size: max(12, block.inlineSize-1), Color: part.Look.Muted})
					continue
				}
				if block.diagramError != nil {
					note := mermaidMessage(view.hooks.locale, block.diagramError)
					label := ui.Rect{X: part.X + 10, Y: top + block.height - mermaidNoteHeight, Width: max(0, block.width-20), Height: mermaidNoteHeight}
					canvas.Label(ellipsize(canvas, note, label.Width, 12), label, gfx.TextStyle{Size: 12, Color: part.Look.Muted})
				}
				if block.mathFallback {
					canvas.Label(view.localText("不支持的公式 · LaTeX", "Unsupported formula · LaTeX"), ui.Rect{X: part.X + 10, Y: top, Width: block.width - 20, Height: codeHeaderHeight}, gfx.TextStyle{Size: 12, Color: part.Look.Muted})
				}
			}
			block.view.Paint(canvas, part)
			if isTask && view.mode == splitMode {
				paintSplitTaskCheckbox(canvas, paint.X, top, block.inset, block.level, block.lineHeight, taskChecked, appearance)
			}
		}
	}
}

func paintSplitTaskCheckbox(canvas *gfx.Canvas, baseX, top, inset float32, level int, lineH float32, checked bool, appearance markdownAppearance) {
	if lineH <= 0 {
		lineH = 26
	}
	indent := max(float32(0), inset) + float32(level)*20
	marker := ui.Rect{X: baseX + indent, Y: top, Width: 24, Height: max(24, lineH)}
	canvas.Fill(marker, appearance.palette.background)
	const boxSize = float32(16)
	box := ui.Rect{
		X:      marker.X + (marker.Width-boxSize)/2,
		Y:      marker.Y + (lineH-boxSize)/2,
		Width:  boxSize,
		Height: boxSize,
	}
	paintTaskCheckboxBadge(canvas, box, checked, false, appearance.palette)
}

func paintMarkdownListMarker(canvas *gfx.Canvas, number int, textX, y, size, lineHeight float32, color gfx.Color, face gfx.FontFace) {
	marker := "•"
	if number > 0 {
		marker = strconv.Itoa(number) + "."
	}
	style := gfx.TextStyle{Size: size, Color: color, Face: face}
	width := canvas.TextWidthStyle(marker, style)
	canvas.Label(marker, ui.Rect{X: textX - 6 - width, Y: y, Width: width + 2, Height: lineHeight}, style)
}

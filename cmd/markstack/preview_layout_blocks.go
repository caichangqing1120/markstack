package main

import (
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"

	"markstack/internal/markdownview"
	"markstack/internal/vectorrender"
)

func (view *previewView) layoutBlock(layout *previewBlock, canvas *gfx.Canvas, index int, style components.MarkdownStyle, document *markdown.Document, width float32, images map[int]markdownPreviewImage, mixed map[int][]inlinePreviewPart, activeTable *tableEditor, canStoreCache bool, blockKey previewBlockCacheKey, rawSource string) {
	view.perf.blockLayoutTotal++
	if index == view.editingInline {
		view.perf.activeBlockLayoutCount++
	} else {
		view.perf.otherBlockLayoutCount++
	}
	block := &document.Blocks[index]
	isCard := markdownview.IsCard(block)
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
		layout.centerX = max(0, (width-canvas.TextWidthStyle(markdownview.Plain(document, index), gfx.TextStyle{Size: size, Weight: weight, Face: style.Face}))/2)
	}
	_, layout.inset = view.lists.Inset(index, block, style.Size, width)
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
		if block.Kind == markdown.Item {
			if _, ok := view.lists.Item(index); ok {
				// A continuation paragraph has the same native text inset without
				// an extra baked-in marker. Keep the source block immutable.
				body := *block
				body.Kind, body.Level = markdown.Paragraph, block.Level+1
				part.Blocks = []markdown.Block{body}
			}
		}
		blockStyle := style
		if block.Kind == markdown.Heading {
			blockStyle.Size, blockStyle.LineHeight, _ = markdownHeadingStyle(block.Level, view.night, style.Size)
		}
		spans := document.Spans(block)
		edited := index == view.editingInline
		centeredHeading := block.Kind == markdown.Heading && index < len(view.centeredHeadings) && view.centeredHeadings[index]
		layout.technicalEditable = (!edited || !view.composingInline) && view.editableTechnical(spans)
		if !edited || layout.technicalEditable {
			nativeInset, extra := view.lists.Inset(index, block, style.Size, width)
			inset := float32(block.Quote*14) + nativeInset + extra
			if block.Kind == markdown.Heading && inlineHasBreak(spans) {
				blockStyle.Size, blockStyle.LineHeight = markdownHeadingGeometry(block.Level, view.night, style.Size)
				weight := gfx.WeightSemibold
				if block.Level == 1 {
					weight = gfx.WeightBold
				}
				layout.technical, layout.height = view.layoutTechnicalInline(canvas, spans, blockStyle, width, inset, gfx.TextStyle{Weight: weight})
			} else {
				layout.technical, layout.height = view.layoutTechnicalInline(canvas, spans, blockStyle, width, inset)
			}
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
			needNativeView = !edited && (view.mode == readMode || view.mode == renderedMode)
		case plainActive:
			nativeInset, extra := view.lists.Inset(index, block, style.Size, width)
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
	if block.Kind == markdown.Item {
		// An empty item still needs a full line for its marker and caret.
		layout.height = max(layout.height, layout.lineHeight)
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
	isCard := markdownview.IsCard(block)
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

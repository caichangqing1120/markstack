package main

import (
	"hash/fnv"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
	"markstack/internal/markdownedit"
	"markstack/internal/session"
	"markstack/internal/vectorrender"
)

var markdownCodeFace = gfx.MonoStack(gfx.MonoFamily("Courier"), "Courier New", "Liberation Mono")

func markdownHeadingMetrics(level int, night bool) (size, lineHeight, readerScale float32) {
	if night {
		switch level {
		case 1:
			return 40, 44, 1.4
		case 2:
			return 26.08, 30, 1.25
		case 3:
			return 18.72, 24, 1.1
		case 4:
			return 17.92, 22, 1
		case 5:
			return 15.52, 20, 1
		case 6:
			return 14.88, 16, 1
		}
	}
	switch level {
	case 1:
		return 36, 43, 1.4
	case 2:
		return 28, 34, 1.25
	case 3:
		return 24, 34, 1.1
	case 4:
		return 20, 28, 1
	case 5, 6:
		return 16, 22, 1
	default:
		return 16, 26, 1
	}
}

func markdownHeadingStyle(level int, night bool, baseSize float32) (size, lineHeight, readerScale float32) {
	size, lineHeight, readerScale = markdownHeadingMetrics(level, night)
	scale := baseSize / 16
	return size / readerScale * scale, lineHeight / readerScale * scale, readerScale
}

func markdownHeadingGeometry(level int, night bool, baseSize float32) (size, lineHeight float32) {
	size, lineHeight, readerScale := markdownHeadingStyle(level, night, baseSize)
	return size * readerScale, float32(int(lineHeight*readerScale + 0.5))
}

func markdownListInset(block *markdown.Block, baseSize, width float32) (native, extra float32) {
	switch {
	case block.Kind == markdown.Item:
		native = 24 + float32(block.Level)*20
	case block.Kind == markdown.Paragraph && block.Level > 0:
		native = 24 + float32(block.Level-1)*20
	}
	available := max(0, width-float32(block.Quote*14)-max(2*baseSize, width/3))
	return native, min(native*baseSize/16, available) - native
}

func markdownHeadingColor(level int, night bool, fallback ui.Color) ui.Color {
	if !night || level == 0 {
		if !night && level == 6 {
			return ui.RGB(118, 123, 133)
		}
		return fallback
	}
	if level == 4 || level == 6 {
		return ui.RGB(255, 255, 255)
	}
	return ui.RGB(222, 222, 222)
}

func markdownParagraphGap(night bool, previousHeading int) float32 {
	if !night {
		return 16
	}
	if previousHeading == 6 {
		return 12
	}
	return 24
}

type previewBlock struct {
	view                      components.MarkdownView
	table                     previewTable
	image                     gfx.Bitmap
	imageAlt                  string
	imageWidth, imageHeight   float32
	inline                    []inlineDrawRun
	inlineText                string
	sourceText                string
	inlineSize                float32
	lineHeight                float32
	technical                 []technicalRun
	technicalEditable         bool
	technicalOrigin           ui.Point
	vector                    vectorrender.Scene
	vectorScale, editorHeight float32
	mathFallback              bool
	kind                      markdown.Kind
	number                    int
	heading                   int
	quoted                    bool
	card                      markdownCardLayout
	top, height, rule, width  float32
	baseHeight                float32
	inset                     float32
	base, tableCellBase       int
	centerX                   float32
	cachedLinks               []string
	cacheKey                  previewBlockCacheKey
	cacheRaw                  string
	cacheValid                bool
	lazyPending               bool
}

const lazyPreviewThreshold = 400

type previewBlockCacheKey struct {
	kind        markdown.Kind
	level       int
	quote       int
	number      int
	info        string
	centered    bool
	displayMath bool
	editing     bool
	digest      uint64
}

type previewStyleKey struct {
	documentID                     int
	width, size, lineHeight, scale float32
	readingTheme, bodyFont         string
	night                          bool
	mode                           viewMode
	monoFace                       gfx.MonoFace
}

type vectorCacheKey struct {
	math  bool
	size  float32
	value string
}

type vectorCacheEntry struct {
	scene vectorrender.Scene
	ok    bool
}

type previewView struct {
	layoutKey          previewLayoutKey
	documentID         int
	readingTheme       string
	mode               viewMode
	source             string
	prevStyleKey       previewStyleKey
	prevBlocks         []previewBlock
	vectorCache        map[vectorCacheKey]vectorCacheEntry
	sourceBlocks       []markdownedit.Block
	mapping            []int
	taskMarkers        []previewTaskMarker
	appearance         markdownAppearance
	night              bool
	blocks             []previewBlock
	centeredHeadings   []bool
	links              []string
	height             float32
	topOffset          float32
	clickedImage       int
	clickedInline      markdownPreviewImage
	clickedInlineValid bool
	markedCanvas       gfx.Canvas
	markedMeasure      previewMeasurements
	readingCanvas      *gfx.Canvas
	inlineSource       string
	sourceInlines      []markdownedit.InlineSpan
	formulas           map[*markdown.Span][]inlineFormula
	displayMath        map[int]bool
	editingInline      int
	composingInline    bool
	lazyActive         bool
	lazyStyle          components.MarkdownStyle
	lazyDoc            *markdown.Document
	lazyWidth          float32
	lazyImages         map[int]markdownPreviewImage
	lazyMixed          map[int][]inlinePreviewPart
	lazyActiveTable    *tableEditor
}

type previewLayoutKey struct {
	documentID                             int
	path, source                           string
	width, size, scale                     float32
	readingTheme, lineSpacing, editorWidth string
	bodyFont                               string
	night, formatted                       bool
	mode                                   viewMode
	editingInline                          int
	codeBlockActive                        bool
	codeBlockIndex, codeBlockLines         int
	codeBlockWrap, codeBlockLineNums       bool
	tableActive                            bool
	tableIndex, tableRow, tableCol         int
	tableValue                             string
}

type previewTaskMarker struct {
	label   string
	index   int
	checked bool
}

func (state *model) parseEditableMarkdown(source string) {
	state.preview.layoutKey = previewLayoutKey{}
	state.parseMarkdownProjection(source)
}

type previewMeasurements struct {
	canvas *gfx.Canvas
}

func (measure *previewMeasurements) Width(value string, size, weight float32) float32 {
	return measure.canvas.TextWidthWeight(value, size, weight)
}

func (measure *previewMeasurements) Caret(value string, size, weight float32, offset int) float32 {
	return measure.canvas.TextCaret(value, size, weight, offset)
}

func (measure *previewMeasurements) Selection(dst []gfx.TextSpan, value string, size, weight float32, start, end int) []gfx.TextSpan {
	return measure.canvas.TextSelection(dst, value, size, weight, start, end)
}

func (measure *previewMeasurements) OffsetAt(value string, size, weight, position float32) int {
	return measure.canvas.TextOffsetAt(value, size, weight, position)
}

func (measure *previewMeasurements) WidthStyle(value string, size, weight float32, italic bool) float32 {
	return measure.canvas.TextWidthStyle(value, gfx.TextStyle{Size: size, Weight: weight, Italic: italic})
}

func (measure *previewMeasurements) CaretStyle(value string, size, weight float32, italic bool, offset int) float32 {
	return measure.canvas.TextCaretStyle(value, gfx.TextStyle{Size: size, Weight: weight, Italic: italic}, offset)
}

func (measure *previewMeasurements) SelectionStyle(dst []gfx.TextSpan, value string, size, weight float32, italic bool, start, end int) []gfx.TextSpan {
	return measure.canvas.TextSelectionStyle(dst, value, gfx.TextStyle{Size: size, Weight: weight, Italic: italic}, start, end)
}

func (measure *previewMeasurements) OffsetAtStyle(value string, size, weight float32, italic bool, position float32) int {
	return measure.canvas.TextOffsetAtStyle(value, gfx.TextStyle{Size: size, Weight: weight, Italic: italic}, position)
}

func (view *previewView) Height() float32       { return view.height }
func (view *previewView) LinkCount() int        { return len(view.links) }
func (view *previewView) Link(index int) string { return view.links[index] }

func (view *previewView) CaretAtUpstream(canvas *gfx.Canvas, index int, value string, offset int) (ui.Rect, bool) {
	if canvas == nil || index < 0 || index >= len(view.blocks) || offset <= 0 || offset > len(value) {
		return ui.Rect{}, false
	}
	copyView := view.blocks[index].view
	previousOffset := gfx.GraphemeStart(value, offset-1)
	previous, previousOK := copyView.CaretAt(previousOffset)
	current, currentOK := copyView.CaretAt(offset)
	if !previousOK || !currentOK || previous.Y >= current.Y {
		return ui.Rect{}, false
	}
	view.markedCanvas.Reset()
	view.markedMeasure.canvas = canvas
	view.markedCanvas.SetTextEngine(&view.markedMeasure)
	selectionColor := ui.RGB(255, 255, 255)
	copyView.Paint(&view.markedCanvas, components.MarkdownPaint{
		Look:      components.MarkdownLook{Selection: selectionColor},
		Selection: base.TextRange{Anchor: previousOffset, Focus: offset},
	})
	local, ok := copyView.CaretAt(previousOffset)
	if !ok {
		return ui.Rect{}, false
	}
	for _, rectangle := range view.markedCanvas.Rectangles() {
		bounds := rectangle.Bounds
		if rectangle.Color != selectionColor || bounds.Y != local.Y || bounds.Width <= 0 {
			continue
		}
		ending := bounds.X
		if math.Abs(float64(local.X-bounds.X)) <= math.Abs(float64(local.X-bounds.X-bounds.Width)) {
			ending += bounds.Width
		}
		previous.X += ending - local.X
		return previous, true
	}
	return ui.Rect{}, false
}

func (view *previewView) reserveBlockHeight(index int, minimum float32) {
	block := &view.blocks[index]
	height := max(block.baseHeight, minimum)
	delta := height - block.height
	if delta == 0 {
		return
	}
	block.height = height
	if block.rule > 0 {
		block.rule += delta
	}
	view.shiftBlocks(index+1, delta)
}

func (view *previewView) shiftBlocks(index int, offset float32) {
	for following := index; following < len(view.blocks); following++ {
		block := &view.blocks[following]
		block.top += offset
		if block.rule > 0 {
			block.rule += offset
		}
	}
	view.height += offset
}

func (view *previewView) cachedTechnicalScene(canvas *gfx.Canvas, value string, math bool, size float32) (vectorrender.Scene, bool) {
	key := vectorCacheKey{math: math, size: size, value: value}
	if view.vectorCache != nil {
		if entry, exists := view.vectorCache[key]; exists {
			return entry.scene, entry.ok
		}
	}
	scene, err := technicalScene(canvas, value, math, size)
	entry := vectorCacheEntry{scene: scene, ok: err == nil && scene.Width > 0}
	if view.vectorCache == nil {
		view.vectorCache = make(map[vectorCacheKey]vectorCacheEntry)
	} else if len(view.vectorCache) >= 128 {
		clear(view.vectorCache)
	}
	view.vectorCache[key] = entry
	return entry.scene, entry.ok
}

func (view *previewView) blockCacheKey(document *markdown.Document, block *markdown.Block, index int) previewBlockCacheKey {
	centered := block.Kind == markdown.Heading && index < len(view.centeredHeadings) && view.centeredHeadings[index]
	h := fnv.New64a()
	writeString := func(s string) {
		var buf [4]byte
		buf[0] = byte(len(s))
		buf[1] = byte(len(s) >> 8)
		buf[2] = byte(len(s) >> 16)
		buf[3] = byte(len(s) >> 24)
		_, _ = h.Write(buf[:])
		_, _ = h.Write([]byte(s))
	}
	writeInt := func(v int) {
		var buf [8]byte
		for i := range 8 {
			buf[i] = byte(v >> (i * 8))
		}
		_, _ = h.Write(buf[:])
	}
	writeSpans := func(spans []markdown.Span) {
		writeInt(len(spans))
		for i := range spans {
			sp := &spans[i]
			writeString(sp.Text)
			writeInt(int(sp.Style))
			writeString(sp.Link)
			writeString(sp.Image)
			formulas := view.formulas[sp]
			writeInt(len(formulas))
			for _, f := range formulas {
				writeInt(f.tail)
				writeInt(f.length)
				writeString(f.body)
				writeInt(int(f.style))
			}
		}
	}
	writeString(block.Info)
	writeString(block.Text)
	writeSpans(document.Spans(block))
	if block.Kind == markdown.Table {
		writeInt(block.Columns)
		cells := document.Cells(block)
		writeInt(len(cells))
		for _, cell := range cells {
			writeInt(int(cell.Align))
			writeSpans(document.CellSpans(cell))
		}
	}
	return previewBlockCacheKey{
		kind:        block.Kind,
		level:       block.Level,
		quote:       block.Quote,
		number:      block.Number,
		info:        block.Info,
		centered:    centered,
		displayMath: view.displayMath[index],
		editing:     index == view.editingInline,
		digest:      h.Sum64(),
	}
}

func (view *previewView) Layout(canvas *gfx.Canvas, style components.MarkdownStyle, document *markdown.Document, width float32, images map[int]markdownPreviewImage, mixed map[int][]inlinePreviewPart, activeTable *tableEditor) float32 {
	view.layoutKey = previewLayoutKey{}
	styleKey := previewStyleKey{
		documentID: view.documentID, width: width, size: style.Size, lineHeight: style.LineHeight,
		scale: canvas.PixelScale(), readingTheme: view.readingTheme, night: view.night, mode: view.mode, monoFace: style.MonoFace,
	}
	oldBlocks := view.blocks
	canReuseAny := styleKey == view.prevStyleKey && len(oldBlocks) > 0 && view.source != ""
	lazyMode := len(document.Blocks) > lazyPreviewThreshold
	view.lazyActive = lazyMode
	if lazyMode {
		view.lazyStyle = style
		view.lazyDoc = document
		view.lazyWidth = width
		view.lazyImages = images
		view.lazyMixed = mixed
		view.lazyActiveTable = activeTable
	} else {
		view.lazyDoc = nil
		view.lazyImages = nil
		view.lazyMixed = nil
		view.lazyActiveTable = nil
	}
	var used []bool
	var byHash map[uint64][]int
	minMat, maxMat := len(oldBlocks), -1
	if canReuseAny {
		used = make([]bool, len(oldBlocks))
		if lazyMode {
			for i := range oldBlocks {
				if !oldBlocks[i].lazyPending && oldBlocks[i].cacheValid {
					if i < minMat {
						minMat = i
					}
					if i > maxMat {
						maxMat = i
					}
				}
			}
		}
	}
	nextBlocks := view.prevBlocks[:0]
	if cap(nextBlocks) < len(document.Blocks) {
		nextBlocks = make([]previewBlock, len(document.Blocks))
	} else {
		nextBlocks = nextBlocks[:len(document.Blocks)]
		clear(nextBlocks)
	}
	view.links = view.links[:0]
	view.height = 0
	if len(document.Blocks) != 0 {
		view.height = view.topOffset
	}
	tableCells := 0
	for index := range document.Blocks {
		block := &document.Blocks[index]
		layout := &nextBlocks[index]
		if view.night {
			gap := float32(0)
			if index > 0 {
				previous := &document.Blocks[index-1]
				heading := 0
				if previous.Kind == markdown.Heading {
					heading = previous.Level
				}
				gap = markdownParagraphGap(view.night, heading)
				if previous.Kind == markdown.Item && block.Kind == markdown.Item {
					gap = 8
				}
			}
			if block.Kind == markdown.Heading && block.Level == 1 {
				gap = 80
			}
			view.height += gap * style.Size / 16
		} else if index > 0 {
			previous := &document.Blocks[index-1]
			switch {
			case block.Kind == markdown.Heading && block.Level <= 2:
				view.height += 14
			case previous.Kind == markdown.Item && block.Kind == markdown.Item:
				view.height += 6
			default:
				view.height += markdownParagraphGap(view.night, 0)
			}
		}

		isCard := markdownCard(block)
		_, hasImage := images[index]
		_, hasMixed := mixed[index]
		validRange := view.source != "" && block.Start >= 0 && block.End >= block.Start && block.End <= len(view.source)
		isEditedInline := index == view.editingInline
		isActiveTable := activeTable != nil && activeTable.renderedIndex == index
		canStoreCache := validRange && !isCard && !hasImage && !hasMixed && !isEditedInline && !isActiveTable
		nearMaterialized := !lazyMode || (index < len(oldBlocks) && !oldBlocks[index].lazyPending && oldBlocks[index].cacheValid) || (maxMat >= 0 && index >= minMat-4 && index <= maxMat+4)

		var blockKey previewBlockCacheKey
		var rawSource string
		if canStoreCache && (!lazyMode || (canReuseAny && nearMaterialized)) {
			rawSource = view.source[block.Start:block.End]
			blockKey = view.blockCacheKey(document, block, index)
		}
		if canReuseAny && canStoreCache && nearMaterialized {
			match := -1
			if index < len(oldBlocks) && !used[index] && !oldBlocks[index].lazyPending && oldBlocks[index].cacheValid && oldBlocks[index].cacheKey == blockKey && oldBlocks[index].cacheRaw == rawSource {
				match = index
			} else if !lazyMode || maxMat >= 0 {
				if byHash == nil {
					if lazyMode {
						byHash = make(map[uint64][]int, max(8, maxMat-minMat+1))
						for i := minMat; i <= maxMat; i++ {
							if !used[i] && !oldBlocks[i].lazyPending && oldBlocks[i].cacheValid {
								byHash[oldBlocks[i].cacheKey.digest] = append(byHash[oldBlocks[i].cacheKey.digest], i)
							}
						}
					} else {
						byHash = make(map[uint64][]int, len(oldBlocks))
						for i := range oldBlocks {
							if !used[i] && !oldBlocks[i].lazyPending && oldBlocks[i].cacheValid {
								byHash[oldBlocks[i].cacheKey.digest] = append(byHash[oldBlocks[i].cacheKey.digest], i)
							}
						}
					}
				}
				for _, i := range byHash[blockKey.digest] {
					if !used[i] && oldBlocks[i].cacheKey == blockKey && oldBlocks[i].cacheRaw == rawSource {
						match = i
						break
					}
				}
			}
			if match >= 0 {
				used[match] = true
				*layout = oldBlocks[match]
				oldBlocks[match] = previewBlock{}
				layout.lazyPending = false
				layout.top = view.height
				layout.base = len(view.links)
				layout.tableCellBase = tableCells
				layout.height = layout.baseHeight
				if layout.rule > 0 {
					layout.rule = layout.top + layout.height - 1
				}
				view.links = append(view.links, layout.cachedLinks...)
				if block.Kind == markdown.Table {
					tableCells += len(layout.table.cells)
				}
				view.height += layout.height
				continue
			}
		}

		if lazyMode {
			layout.kind, layout.top, layout.rule, layout.width = block.Kind, view.height, 0, width
			layout.sourceText = block.Text
			layout.cacheValid = false
			layout.lazyPending = true
			layout.number = block.Number
			layout.heading = 0
			if block.Kind == markdown.Heading {
				layout.heading = block.Level
			}
			layout.quoted = block.Quote > 0
			_, layout.inset = markdownListInset(block, style.Size, width)
			layout.inlineSize = style.Size
			layout.lineHeight = style.LineHeight
			layout.tableCellBase = tableCells
			if block.Kind == markdown.Table {
				tableCells += len(document.Cells(block))
			}
			est := estimatePreviewBlockHeight(document, block, style, width, view.night)
			layout.height = est
			layout.baseHeight = est
			view.height += est
			continue
		}

		layout.top = view.height
		layout.tableCellBase = tableCells
		view.layoutBlock(layout, canvas, index, style, document, width, images, mixed, activeTable, canStoreCache, blockKey, rawSource)
		if block.Kind == markdown.Table {
			tableCells += len(layout.table.cells)
		}
		view.height += layout.height
	}
	clear(oldBlocks)
	view.prevStyleKey = styleKey
	view.blocks = nextBlocks
	view.prevBlocks = oldBlocks[:0]
	return view.height
}

func estimatePreviewBlockHeight(document *markdown.Document, block *markdown.Block, style components.MarkdownStyle, width float32, night bool) float32 {
	lineH := max(18, style.LineHeight)
	if block.Kind == markdown.Heading {
		_, headingLH := markdownHeadingGeometry(block.Level, night, style.Size)
		h := headingLH
		if !night && block.Level <= 2 {
			h += 6
		}
		return h
	}
	if block.Kind == markdown.Table {
		rows := max(2, len(document.Cells(block))/max(1, block.Columns))
		return float32(rows) * max(28, lineH+10)
	}
	lines := strings.Count(block.Text, "\n") + 1
	charsPerLine := max(20, int(max(120, width)/max(1, style.Size*0.65)))
	if len(block.Text) > charsPerLine {
		lines = max(lines, (len(block.Text)+charsPerLine-1)/charsPerLine)
	}
	h := float32(lines) * lineH
	if block.Kind == markdown.Code {
		h += codeHeaderHeight + 16
	}
	return h
}

func (view *previewView) layoutBlock(layout *previewBlock, canvas *gfx.Canvas, index int, style components.MarkdownStyle, document *markdown.Document, width float32, images map[int]markdownPreviewImage, mixed map[int][]inlinePreviewPart, activeTable *tableEditor, canStoreCache bool, blockKey previewBlockCacheKey, rawSource string) {
	block := &document.Blocks[index]
	isCard := markdownCard(block)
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
		layout.centerX = max(0, (width-canvas.TextWidthWeight(renderedPlain(document, index), size, weight))/2)
	}
	_, layout.inset = markdownListInset(block, style.Size, width)
	layout.number = block.Number
	layout.heading = 0
	if block.Kind == markdown.Heading {
		layout.heading = block.Level
	}
	layout.quoted = block.Quote > 0
	layout.image, layout.imageAlt, layout.imageWidth, layout.imageHeight = gfx.Bitmap{}, "", 0, 0
	layout.inline = nil
	layout.inlineText = ""
	layout.technical = nil
	layout.technicalEditable = false
	layout.vector, layout.vectorScale, layout.editorHeight, layout.mathFallback = vectorrender.Scene{}, 0, 0, false
	layout.inlineSize = style.Size
	layout.lineHeight = style.LineHeight
	layout.base = len(view.links)
	if technicalBlock(block, view.displayMath[index]) {
		layout.vector, _ = view.cachedTechnicalScene(canvas, block.Text, view.displayMath[index], style.Size)
		layout.mathFallback = view.displayMath[index] && layout.vector.Width == 0
	}
	layout.card.label = ""
	if isCard {
		layout.height = view.layoutCard(canvas, layout, style, block, width)
	} else if layout.vector.Width > 0 {
		layout.vectorScale = vectorFit(layout.vector, width-20)
		layout.height = float32(layout.vector.Height)*layout.vectorScale + 16
	} else if parts, ok := mixed[index]; ok && len(parts) > 0 {
		layout.inline, layout.height = layoutInlineMedia(canvas, parts, style, width)
		layout.inlineText = inlinePreviewText(parts)
	} else if image, ok := images[index]; ok && image.bitmap.Width > 0 && image.bitmap.Height > 0 {
		bitmap := image.bitmap
		layout.image, layout.imageAlt = bitmap, image.alt
		scale := min(float32(1), width/float32(bitmap.Width), 320/float32(bitmap.Height)) * markdownImageScale(image.ref.Title)
		layout.imageWidth = float32(bitmap.Width) * scale
		layout.imageHeight = float32(bitmap.Height) * scale
		layout.height = layout.imageHeight + 12
	} else if block.Kind == markdown.Table {
		var pinned []float32
		if activeTable != nil && activeTable.renderedIndex == index && activeTable.layoutWidth == width {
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
		layout.technicalEditable = (!edited || !view.composingInline) && view.editableTechnical(spans)
		if !edited || layout.technicalEditable {
			nativeInset, extra := markdownListInset(block, style.Size, width)
			inset := float32(block.Quote*14) + nativeInset + extra
			layout.technical, layout.height = view.layoutTechnicalInline(canvas, spans, blockStyle, width, inset)
			layout.technicalEditable = layout.technicalEditable && len(layout.technical) > 0
		}
		rawHeight := layout.view.Layout(canvas, blockStyle, &part, width-layout.inset)
		_, headingLineHeight := markdownHeadingGeometry(block.Level, view.night, style.Size)
		if block.Kind == markdown.Heading && index < len(view.centeredHeadings) && view.centeredHeadings[index] && rawHeight > headingLineHeight+0.5 {
			blockStyle.HeadingAlign = markdown.AlignCenter
			rawHeight = layout.view.Layout(canvas, blockStyle, &part, width-layout.inset)
			layout.centerX = 0
		}
		if len(layout.technical) > 0 {
			if block.Kind == markdown.Heading && index < len(view.centeredHeadings) && view.centeredHeadings[index] {
				centerTechnicalRows(layout.technical, width)
				layout.centerX = 0
			}
			view.registerTechnicalLinks(layout.technical)
		} else {
			layout.height = rawHeight
			for link := 0; link < layout.view.LinkCount(); link++ {
				view.links = append(view.links, layout.view.Link(link))
			}
		}
		if block.Kind == markdown.Code {
			layout.height += codeHeaderHeight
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
	document := view.lazyDoc
	if !view.lazyActive || document == nil || index < 0 || index >= len(view.blocks) || index >= len(document.Blocks) {
		return 0
	}
	layout := &view.blocks[index]
	if !layout.lazyPending {
		return 0
	}
	oldHeight := layout.height
	block := &document.Blocks[index]
	isCard := markdownCard(block)
	_, hasImage := view.lazyImages[index]
	_, hasMixed := view.lazyMixed[index]
	validRange := view.source != "" && block.Start >= 0 && block.End >= block.Start && block.End <= len(view.source)
	isEditedInline := index == view.editingInline
	isActiveTable := view.lazyActiveTable != nil && view.lazyActiveTable.renderedIndex == index
	canStoreCache := validRange && !isCard && !hasImage && !hasMixed && !isEditedInline && !isActiveTable
	var blockKey previewBlockCacheKey
	var rawSource string
	if canStoreCache {
		rawSource = view.source[block.Start:block.End]
		blockKey = view.blockCacheKey(document, block, index)
	}
	view.layoutBlock(layout, canvas, index, view.lazyStyle, document, view.lazyWidth, view.lazyImages, view.lazyMixed, view.lazyActiveTable, canStoreCache, blockKey, rawSource)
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
	if view.lazyActive {
		view.lazyStyle = style
		view.lazyDoc = document
		view.lazyWidth = width
		view.lazyImages = images
		view.lazyMixed = mixed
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
	if !view.lazyActive || view.lazyDoc == nil || len(view.blocks) == 0 {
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
	if !view.lazyActive || index < 0 || index >= len(view.blocks) || !view.blocks[index].lazyPending {
		return
	}
	view.ensureRangeLaidOut(canvas, index, index)
}

func (view *previewView) ensureVisibleLaidOut(canvas *gfx.Canvas, scrollTop, viewHeight float32, pinned ...int) {
	if !view.lazyActive || len(view.blocks) == 0 {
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
	if active {
		ring := ui.Rect{X: bounds.X - 2, Y: bounds.Y - 2, Width: bounds.Width + 4, Height: bounds.Height + 4}
		canvas.Elevate(ring, 10, gfx.ShadowSM)
		canvas.Rounded(ring, 10, appearance.palette.accent)
	}
	canvas.RoundedBorder(bounds, 8, 1, appearance.codeBorder, appearance.codeFill)
	strip := ui.Rect{X: bounds.X + 1, Y: bounds.Y + 1, Width: bounds.Width - 2, Height: codeHeaderHeight - 2}
	canvas.Clip(strip)
	canvas.Rounded(bounds.Inset(gfx.All(1)), 7, appearance.codeFill.Mix(appearance.palette.border, 0.23))
	canvas.Unclip()
	divider := appearance.codeBorder
	if divider == appearance.codeFill {
		divider = appearance.palette.border
	}
	canvas.Fill(ui.Rect{X: bounds.X + 1, Y: bounds.Y + codeHeaderHeight - 1, Width: bounds.Width - 2, Height: 1}, divider)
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
	paint.X += block.inset + block.centerX
	paint.Y += block.top
	paint.Look = components.MarkdownLook{Selection: color}
	paint.Links = 0
	paint.Selection = marked
	view.markedCanvas.Reset()
	view.markedMeasure.canvas = canvas
	view.markedCanvas.SetTextEngine(&view.markedMeasure)
	block.view.Paint(&view.markedCanvas, paint)
	for _, rectangle := range view.markedCanvas.Rectangles() {
		if rectangle.Color == color {
			rectangle.Bounds.Y += rectangle.Bounds.Height - 2
			rectangle.Bounds.Height = 1
			canvas.Fill(rectangle.Bounds, color)
		}
	}
}

func (view *previewView) PaintFindMatch(canvas *gfx.Canvas, match renderedMatch, x, y float32, color ui.Color) {
	if match.block < 0 || match.block >= len(view.blocks) || match.start < 0 || match.start >= match.end {
		return
	}
	view.ensureBlockLaidOut(canvas, match.block)
	block := &view.blocks[match.block]
	if block.kind != markdown.Table && match.end > block.view.TextLen() {
		return
	}
	view.markedCanvas.Reset()
	view.markedMeasure.canvas = canvas
	view.markedCanvas.SetTextEngine(&view.markedMeasure)
	paint := components.MarkdownPaint{
		X: x + block.inset + block.centerX, Y: y + block.top,
		Look:      components.MarkdownLook{Selection: color},
		Selection: base.TextRange{Anchor: match.start, Focus: match.end},
	}
	if block.kind == markdown.Table {
		block.table.paintFindMatch(&view.markedCanvas, paint, match, view.appearance)
	} else {
		block.view.Paint(&view.markedCanvas, paint)
	}
	for _, rectangle := range view.markedCanvas.Rectangles() {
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
		if block.lazyPending {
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
			block.card.paint(canvas, block, part, index == excluded, appearance, cardSelection)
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
		if block.kind == markdown.Item && !block.quoted {
			part.Look.Muted = paint.Look.Text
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
			left := paint.X + (block.width-float32(block.vector.Width)*block.vectorScale)/2
			paintVector(canvas, block.vector, left, top+8, block.vectorScale, paint.Clip, appearance, part.Look.Text)
			if part.Look.Selection.Alpha > 0 && part.Selection.Anchor != part.Selection.Focus {
				canvas.Fill(ui.Rect{X: left, Y: top + 8, Width: float32(block.vector.Width) * block.vectorScale, Height: float32(block.vector.Height) * block.vectorScale}, part.Look.Selection)
			}
		} else if len(block.technical) > 0 {
			block.technicalOrigin = ui.Point{X: part.X, Y: part.Y}
			if block.quoted {
				canvas.Fill(ui.Rect{X: paint.X + 2, Y: top, Width: 3, Height: block.height}, part.Look.Line)
			}
			if block.kind == markdown.Item {
				paintMarkdownListMarker(canvas, block.number, part.X+block.technical[0].bounds.X, part.Y, block.inlineSize, block.lineHeight, part.Look.Muted)
			}
			paintTechnicalInline(canvas, block.technical, part, appearance, paint.Base, block.technicalEditable || selectionRange != nil)
		} else if block.image.Width > 0 {
			imageBounds := ui.Rect{X: paint.X, Y: top, Width: block.imageWidth, Height: block.imageHeight}
			canvas.DrawBitmap(block.image, imageBounds)
			canvas.HitWithOptions(previewImages.At(index), imageBounds, "查看图片 "+block.imageAlt, gfx.HitOptions{Role: gfx.RoleButton, Hint: "查看本地图片"})
			if canvas.Clicked(previewImages.At(index)) {
				view.clickedImage = index
			}
		} else if len(block.inline) > 0 {
			for _, run := range block.inline {
				bounds := run.bounds
				bounds.X += paint.X
				bounds.Y += top
				if run.bitmap.Width > 0 {
					canvas.DrawBitmap(run.bitmap, bounds)
					id := previewInlineImages.At(index*64 + run.partIndex)
					canvas.HitWithOptions(id, bounds, "查看图片 "+run.alt, gfx.HitOptions{Role: gfx.RoleButton, Hint: "查看本地图片"})
					if canvas.Clicked(id) {
						view.clickedInline = run.markdownPreviewImage
						view.clickedInlineValid = true
					}
				} else {
					if paint.Look.Selection.Alpha > 0 {
						from := max(0, min(part.Selection.Anchor, part.Selection.Focus)-run.textStart)
						to := min(len(run.text), max(part.Selection.Anchor, part.Selection.Focus)-run.textStart)
						if from < to {
							style := gfx.TextStyle{Size: block.inlineSize}
							for _, span := range canvas.TextSelectionStyle(nil, run.text, style, from, to) {
								canvas.Fill(ui.Rect{X: bounds.X + span.X, Y: bounds.Y, Width: span.Width, Height: bounds.Height}, paint.Look.Selection)
							}
						}
					}
					canvas.Label(run.text, bounds, gfx.TextStyle{Size: block.inlineSize, Color: paint.Look.Text})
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
			block.table.paint(canvas, part, skip, appearance, paint.Base, selectedTable)
		} else {
			part.X += block.inset
			if block.kind == markdown.Code {
				paintCodeCard(canvas, ui.Rect{X: paint.X, Y: top, Width: block.width, Height: block.height}, appearance, false)
				part.Look.Line, part.Look.CodeFill = gfx.Color{}, gfx.Color{}
				if block.mathFallback {
					canvas.Label("不支持的公式 · LaTeX", ui.Rect{X: part.X + 10, Y: top, Width: block.width - 20, Height: codeHeaderHeight}, gfx.TextStyle{Size: 12, Color: part.Look.Muted})
				}
			}
			block.view.Paint(canvas, part)
		}
	}
}

func paintMarkdownListMarker(canvas *gfx.Canvas, number int, textX, y, size, lineHeight float32, color gfx.Color) {
	marker := "•"
	if number > 0 {
		marker = strconv.Itoa(number) + "."
	}
	width := canvas.TextWidthWeight(marker, size, gfx.WeightRegular)
	canvas.Label(marker, ui.Rect{X: textX - 6 - width, Y: y, Width: width + 2, Height: lineHeight}, gfx.TextStyle{Size: size, Color: color})
}

type previewCell struct {
	document       markdown.Document
	view           components.MarkdownView
	align          markdown.Align
	base           int
	technical      []technicalRun
	technicalWidth float32
	literalLines   []string
	lineHeight     float32
}

type previewTable struct {
	cells       []previewCell
	columns     []float32
	rows        []float32
	width, size float32
}

func (table *previewTable) layout(view *previewView, canvas *gfx.Canvas, style components.MarkdownStyle, document *markdown.Document, block *markdown.Block, width float32, pinned []float32) float32 {
	table.size = style.Size
	cells := document.Cells(block)
	var literal []markdownedit.Cell
	startIdx := sort.Search(len(view.sourceBlocks), func(i int) bool { return view.sourceBlocks[i].Start >= block.Start })
	for idx := startIdx; idx < len(view.sourceBlocks) && view.sourceBlocks[idx].Start <= block.Start; idx++ {
		b := view.sourceBlocks[idx]
		if b.Kind == markdownedit.Table && b.Start == block.Start && len(b.Cells) == len(cells) {
			literal = b.Cells
			break
		}
	}
	for len(table.cells) < len(cells) {
		table.cells = append(table.cells, previewCell{})
	}
	table.cells = table.cells[:len(cells)]
	table.columns = make([]float32, block.Columns)
	table.rows = make([]float32, len(cells)/block.Columns)
	for index, source := range cells {
		cell := &table.cells[index]
		spans := document.CellSpans(source)
		cell.literalLines = nil
		cell.lineHeight = style.LineHeight
		if index < len(literal) && literal[index].Editable && strings.Contains(literal[index].Visible, "\n") {
			cell.literalLines = strings.Split(literal[index].Visible, "\n")
			spans = nil
			for i, line := range cell.literalLines {
				if i > 0 {
					spans = append(spans, markdown.Span{Text: "\n"})
				}
				spans = append(spans, markdown.Span{Text: line})
			}
		}
		setInlineDocument(&cell.document, spans, index < block.Columns)
		cell.align = source.Align
		var plain strings.Builder
		for _, span := range spans {
			plain.WriteString(span.Text)
		}
		weight := gfx.WeightRegular
		if index < block.Columns {
			weight = gfx.WeightSemibold
		}
		column := index % block.Columns
		measure := canvas.TextWidthWeight(plain.String(), style.Size, weight)
		if cell.literalLines != nil {
			measure = 0
			for _, line := range cell.literalLines {
				measure = max(measure, canvas.TextWidthWeight(line, style.Size, weight))
			}
		}
		table.columns[column] = max(table.columns[column], max(64, measure+30))
	}
	var total float32
	for _, column := range table.columns {
		total += column
	}
	if len(pinned) == len(table.columns) && len(pinned) > 0 {
		copy(table.columns, pinned)
	} else if total > width {
		remaining, free := width, block.Columns
		fixed := make([]bool, block.Columns)
		for free > 0 {
			share, changed := remaining/float32(free), false
			for index, column := range table.columns {
				if !fixed[index] && column <= share {
					fixed[index], changed = true, true
					remaining -= column
					free--
				}
			}
			if !changed {
				break
			}
		}
		for index := range table.columns {
			if !fixed[index] {
				table.columns[index] = max(66, remaining/float32(free))
			}
		}
	} else if total < width {
		scale := width / total
		for index := range table.columns {
			table.columns[index] *= scale
		}
	}
	table.width = 0
	for _, column := range table.columns {
		table.width += column
	}
	for index := range table.cells {
		cell := &table.cells[index]
		cellWidth := max(40, table.columns[index%block.Columns]-26)
		height := cell.view.Layout(canvas, components.MarkdownStyle{Size: style.Size, LineHeight: style.LineHeight, MonoFace: style.MonoFace}, &cell.document, cellWidth)
		spans := document.CellSpans(cells[index])
		var technicalHeight float32
		if cell.literalLines != nil {
			cell.technical = nil
			height = float32(len(cell.literalLines)) * style.LineHeight
		} else {
			cell.technical, technicalHeight = view.layoutTechnicalInline(canvas, spans, style, cellWidth, 0)
		}
		cell.technicalWidth = 0
		for _, run := range cell.technical {
			cell.technicalWidth = max(cell.technicalWidth, run.bounds.X+run.bounds.Width)
		}
		if len(cell.technical) > 0 {
			height = technicalHeight
		}
		row := index / block.Columns
		table.rows[row] = max(table.rows[row], max(38, height+12))
	}
	var height float32
	for _, row := range table.rows {
		height += row
	}
	return height
}

func (table *previewTable) visibleLength() int {
	length := max(0, len(table.cells)-1)
	for index := range table.cells {
		length += table.cells[index].textLen()
	}
	return length
}

func (table *previewTable) readingText() string {
	if len(table.columns) == 0 {
		return ""
	}
	var value strings.Builder
	for index := range table.cells {
		if index > 0 {
			if index%len(table.columns) == 0 {
				value.WriteByte('\n')
			} else {
				value.WriteByte('\t')
			}
		}
		cell := &table.cells[index].view
		value.WriteString(cell.SelectedText(base.TextRange{Focus: cell.TextLen()}))
	}
	return value.String()
}

func (table *previewTable) paintFindMatch(canvas *gfx.Canvas, paint components.MarkdownPaint, match renderedMatch, appearance markdownAppearance) {
	if len(table.columns) == 0 || match.cell < 0 || match.cell >= len(table.cells) || match.cellStart < 0 {
		return
	}
	cell := &table.cells[match.cell]
	end := match.cellStart + match.end - match.start
	if end > cell.textLen() {
		return
	}
	row, column := match.cell/len(table.columns), match.cell%len(table.columns)
	if row >= len(table.rows) {
		return
	}
	for _, height := range table.rows[:row] {
		paint.Y += height
	}
	for _, width := range table.columns[:column] {
		paint.X += width
	}
	width := table.columns[column]
	paint.X += 13
	paint.Y += 6
	paint.Base += cell.base
	paint.Selection = base.TextRange{Anchor: match.cellStart, Focus: end}
	if cell.literalLines != nil {
		cell.paintLiteral(canvas, paint, table.size, row == 0, width-26)
		return
	}
	if len(cell.technical) > 0 {
		paint.X += tableTextInset(cell.align, width, cell.technicalWidth)
		paintTechnicalInline(canvas, cell.technical, paint, appearance, 0, true)
		return
	}
	if cell.align != markdown.AlignLeft {
		var textWidth float32
		weight := gfx.WeightRegular
		if row == 0 {
			weight = gfx.WeightSemibold
		}
		for _, block := range cell.document.Blocks {
			for _, span := range cell.document.Spans(&block) {
				textWidth += canvas.TextWidthWeight(span.Text, table.size, weight)
			}
		}
		paint.X += tableTextInset(cell.align, width, textWidth)
	}
	cell.view.Paint(canvas, paint)
}

func (table *previewTable) paint(canvas *gfx.Canvas, paint components.MarkdownPaint, skip int, appearance markdownAppearance, linkOffset int, selected bool) {
	fullSelection := false
	if selected {
		visibleLength := table.visibleLength()
		fullSelection = paint.Selection.Anchor == 0 && paint.Selection.Focus >= visibleLength && visibleLength > 0
	}
	var offsetY float32
	visibleOffset := 0
	for row, height := range table.rows {
		if row%2 == 0 {
			fill := appearance.tableStripe
			if row == 0 {
				fill = appearance.tableHeader
			}
			canvas.Fill(ui.Rect{X: paint.X, Y: paint.Y + offsetY, Width: table.width, Height: height}, fill)
		}
		if fullSelection {
			canvas.Fill(ui.Rect{X: paint.X, Y: paint.Y + offsetY, Width: table.width, Height: height}, paint.Look.Selection)
		}
		var offsetX float32
		for column, width := range table.columns {
			cellIndex := row*len(table.columns) + column
			if cellIndex > 0 {
				visibleOffset++
			}
			cellLength := table.cells[cellIndex].textLen()
			cellStart := visibleOffset
			visibleOffset += cellLength
			if cellIndex == skip {
				offsetX += width
				continue
			}
			cell := &table.cells[cellIndex]
			part := paint
			part.X, part.Y, part.Base = paint.X+offsetX+13, paint.Y+offsetY+6, paint.Base+cell.base
			part.Selection = base.TextRange{}
			if selected && !fullSelection && paint.Selection.Focus > cellStart && paint.Selection.Anchor < visibleOffset {
				part.Selection = base.TextRange{Anchor: max(0, paint.Selection.Anchor-cellStart), Focus: min(cellLength, paint.Selection.Focus-cellStart)}
			}
			if cell.literalLines != nil {
				cell.paintLiteral(canvas, part, table.size, row == 0, width-26)
				offsetX += width
				continue
			}
			if len(cell.technical) > 0 {
				part.X += tableTextInset(cell.align, width, cell.technicalWidth)
				paintTechnicalInline(canvas, cell.technical, part, appearance, linkOffset, selected)
				offsetX += width
				continue
			}
			if cell.align != markdown.AlignLeft {
				cellWidth := float32(0)
				weight := gfx.WeightRegular
				if row == 0 {
					weight = gfx.WeightSemibold
				}
				for _, block := range cell.document.Blocks {
					for _, span := range cell.document.Spans(&block) {
						cellWidth += canvas.TextWidthWeight(span.Text, table.size, weight)
					}
				}
				part.X += tableTextInset(cell.align, width, cellWidth)
			}
			cell.view.Paint(canvas, part)
			offsetX += width
		}
		offsetY += height
		canvas.Fill(ui.Rect{X: paint.X, Y: paint.Y + offsetY - 1, Width: table.width, Height: 1}, paint.Look.Line)
	}
	canvas.Fill(ui.Rect{X: paint.X, Y: paint.Y, Width: table.width, Height: 1}, paint.Look.Line)
	canvas.Fill(ui.Rect{X: paint.X, Y: paint.Y, Width: 1, Height: offsetY}, paint.Look.Line)
	var right float32
	for _, column := range table.columns {
		right += column
		canvas.Fill(ui.Rect{X: paint.X + right - 1, Y: paint.Y, Width: 1, Height: offsetY}, paint.Look.Line)
	}
}

func (cell *previewCell) textLen() int {
	if cell.literalLines != nil {
		return len(strings.Join(cell.literalLines, "\n"))
	}
	return cell.view.TextLen()
}
func (cell *previewCell) paintLiteral(canvas *gfx.Canvas, paint components.MarkdownPaint, size float32, header bool, width float32) {
	style := gfx.TextStyle{Size: size, Color: paint.Look.Text}
	if header {
		style.Weight = gfx.WeightSemibold
	}
	start := 0
	for index, line := range cell.literalLines {
		band := ui.Rect{X: paint.X, Y: paint.Y + float32(index)*cell.lineHeight, Width: width, Height: cell.lineHeight}
		var x float32
		// markdown alignment enum has a different zero value; map explicitly.
		alignment := gfx.AlignLeft
		if cell.align == markdown.AlignCenter {
			alignment = gfx.AlignCenter
		}
		if cell.align == markdown.AlignRight {
			alignment = gfx.AlignRight
		}
		x = canvas.LabelOrigin(line, band, style, alignment)
		for _, span := range canvas.TextSelectionStyle(nil, line, style, max(0, min(len(line), paint.Selection.Anchor-start)), max(0, min(len(line), paint.Selection.Focus-start))) {
			canvas.Fill(ui.Rect{X: x + span.X, Y: band.Y, Width: span.Width, Height: band.Height}, paint.Look.Selection)
		}
		canvas.LabelAligned(line, band, style, alignment)
		start += len(line) + 1
	}
}

func tableTextInset(align markdown.Align, width, textWidth float32) float32 {
	if align == markdown.AlignLeft {
		return 0
	}
	free := max(0, width-26-textWidth)
	if align == markdown.AlignCenter {
		free /= 2
	}
	return free
}

func setInlineDocument(document *markdown.Document, spans []markdown.Span, header bool) {
	var seed strings.Builder
	for index := range spans {
		if index%2 == 0 {
			seed.WriteString("x")
		} else {
			seed.WriteString("**x**")
		}
	}
	document.Parse(seed.String())
	if len(document.Blocks) == 0 {
		return
	}
	output := document.Spans(&document.Blocks[0])
	copy(output, spans)
	if header {
		for index := range output {
			output[index].Style |= markdown.Bold
		}
	}
}

func (state *model) tryApplyLocalPreviewPatch(canvas *gfx.Canvas, current *session.Document, source string, width, readingSize, bodyLineHeight float32, key previewLayoutKey) bool {
	if !state.rich.active || state.rich.virtual || state.rich.documentID != current.ID || state.mode != renderedMode {
		return false
	}
	prevKey := state.preview.layoutKey
	if prevKey.documentID != key.documentID || prevKey.source == "" || prevKey.source == source {
		return false
	}
	prevKey.source = key.source
	prevKey.editingInline = key.editingInline
	if prevKey != key || state.preview.editingInline != state.rich.index || key.codeBlockActive || key.tableActive {
		return false
	}
	snap := state.rich.commandSnapshot
	if snap == nil || !snap.Local || !bytesEqualString(snap.Source, source) {
		return false
	}
	ri := state.rich.index
	si := snap.LocalBlockIndex
	if si < 0 || si >= len(snap.Blocks) || ri < 0 || ri >= len(state.parsed.Blocks) || ri >= len(state.preview.blocks) ||
		len(state.preview.sourceBlocks) != len(snap.Blocks) || len(state.preview.mapping) != len(state.parsed.Blocks) ||
		state.preview.mapping[ri] != si {
		return false
	}
	rb := &state.parsed.Blocks[ri]
	nb := snap.Blocks[si]
	if !nb.Editable || nb.Styled() || strings.ContainsAny(nb.Visible, "\r\n") || hasTechnicalSyntax(nb.Visible) {
		return false
	}
	if !((nb.Kind == markdownedit.Paragraph && rb.Kind == markdown.Paragraph && rb.Quote == 0) ||
		(nb.Kind == markdownedit.Quote && rb.Kind == markdown.Paragraph && rb.Quote > 0) ||
		(nb.Kind == markdownedit.Heading && rb.Kind == markdown.Heading) ||
		(nb.Kind == markdownedit.ListItem && rb.Kind == markdown.Item)) {
		return false
	}
	if (ri < len(state.preview.displayMath) && state.preview.displayMath[ri]) || markdownCard(rb) || state.preview.blocks[ri].lazyPending {
		return false
	}
	spans := state.parsed.Spans(rb)
	if len(spans) != 1 || spans[0].Style != 0 || spans[0].Link != "" || spans[0].Image != "" {
		return false
	}
	if state.preview.formulas != nil && state.preview.formulas[&spans[0]] != nil {
		return false
	}
	if state.markdownMediaID == current.ID && state.markdownMediaPath == current.Path && state.markdownMediaBlocks != nil && state.markdownMediaSource == state.preview.source {
		state.markdownMediaSource = source
	} else {
		state.markdownPreviewImages(current)
	}
	delta := snap.LocalDelta
	oldEnd := rb.End
	prevSource := state.preview.source
	if !state.localLinks.shiftAfterLocalEdit(prevSource, source, oldEnd, delta) {
		return false
	}
	spans[0].Text = nb.Visible
	rb.Text = nb.Visible
	if nb.Kind == markdownedit.Paragraph {
		rb.Start = nb.Start
		rb.End = nb.End
	} else {
		rb.End += delta
	}
	for i := ri + 1; i < len(state.parsed.Blocks); i++ {
		state.parsed.Blocks[i].Start += delta
		state.parsed.Blocks[i].End += delta
	}
	state.preview.source = source
	state.preview.sourceBlocks = snap.Blocks
	if state.preview.inlineSource == prevSource {
		state.preview.inlineSource = ""
		state.preview.sourceInlines = nil
	}
	state.preview.updateLocalBlockLayout(canvas, components.MarkdownStyle{Size: readingSize, LineHeight: bodyLineHeight, MonoFace: markdownCodeFace, Highlight: markdownCodeRuns}, &state.parsed, ri, width, state.markdownMediaBlocks, state.markdownInlineBlocks, source)
	return true
}

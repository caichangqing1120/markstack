package main

import (
	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
	"hash/fnv"
	"markstack/internal/diagramrender"
	"markstack/internal/markdownedit"
	"markstack/internal/vectorrender"
	"markstack/internal/workspace"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The desktop startup replaces the platform fallback with JetBrains Mono.
// All code views use the base face's cell width, including CJK fallback runs.
var markdownCodeFace = defaultCodeFace()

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

// Heavy layout state is only needed once a row enters the viewport. Lazy
// and folded rows can still answer read-only text and geometry queries.
type previewBlockContent struct {
	view components.MarkdownView
	card markdownCardLayout
}

type previewBlock struct {
	*previewBlockContent
	table                     previewTable
	image                     gfx.Bitmap
	imageAlt                  string
	imageRemoteLabel          string
	imageAlign                string
	imageWidth, imageHeight   float32
	inline                    []inlineDrawRun
	inlineText                string
	plainText                 string
	plainInset                float32
	plainStyle                gfx.TextStyle
	sourceText                string
	inlineSize                float32
	lineHeight                float32
	technical                 []technicalRun
	technicalEditable         bool
	technicalOrigin           ui.Point
	vector                    vectorrender.Scene
	vectorScale, editorHeight float32
	technicalViewport         *technicalViewport
	diagramError              *diagramrender.Diagnostic
	mathFallback              bool
	emptyMath                 bool
	kind                      markdown.Kind
	level                     int
	number                    int
	heading                   int
	quoted                    bool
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
	folded                    bool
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
	cjkSpacing                     bool
	mode                           viewMode
	monoFace                       gfx.MonoFace
	fontFace                       gfx.FontFace
	codeSize                       float32
	fontGeneration                 uint32
	technicalInteractive           bool
	equalTableColumns              bool
	codeTabSize                    int
	uiLocale                       string
}

type vectorCacheKey struct {
	math           bool
	size           float32
	value          string
	face           gfx.FontFace
	fontGeneration uint32
}

type vectorCacheEntry struct {
	scene      vectorrender.Scene
	diagnostic *diagramrender.Diagnostic
}

const maxCachedVectors = 128

type previewReuseCache struct {
	prevStyleKey  previewStyleKey
	prevBlocks    []previewBlock
	vectorCache   *boundedLRU[vectorCacheKey, vectorCacheEntry]
	markedCanvas  gfx.Canvas
	markedMeasure previewMeasurements
	readingCanvas *gfx.Canvas
}

type compositionProjectionBaseline struct {
	active     bool
	documentID int
	source     string
	blockIndex int
	blockText  string
	spanText   string
}

type previewPerfCounters struct {
	frameSeq               uint64
	fullParseCount         uint64
	imageScanCount         uint64
	blockLayoutTotal       uint64
	activeBlockLayoutCount uint64
	otherBlockLayoutCount  uint64
	imeLocalHitCount       uint64
	imeLocalFallbackCount  uint64
}

type previewLazyState struct {
	active      bool
	style       components.MarkdownStyle
	doc         *markdown.Document
	width       float32
	images      map[int]markdownPreviewImage
	mixed       map[int][]inlinePreviewPart
	activeTable *tableEditor
}

type previewCardHooks struct {
	resolveLocalImage   func(destination string) (gfx.Bitmap, bool)
	resolveTransclusion func(target, section string) (title, body string, ok bool)
	isDetailsOpen       func(blockStart int, defaultOpen bool) bool
	onToggleDetails     func(blockStart int, nextOpen bool)
	onOpenTransclusion  func(target, section string)
	onToggleFrontBool   func(lineIdx int, key string, nextVal bool)
	propertyDisplay     propertyDisplay
	onPropertyDisplay   func(propertyDisplay)
	onEditProperties    func()
	activeCodeGroupTab  func(groupKey string) int
	onSelectCodeGroup   func(groupKey string, tabIdx int)
	onEditCardSource    func(blockStart, blockEnd int, label string)
	local               func(zh, en string) string
	locale              string
}

func (view *previewView) localText(zh, en string) string {
	if view != nil && view.hooks.local != nil {
		return view.hooks.local(zh, en)
	}
	return zh
}

type previewView struct {
	asyncImage              previewAsyncImageState
	layoutKey               previewLayoutKey
	sourceSnapshot          *markdownedit.Snapshot
	typingBuffer            markdownedit.TypingBuffer
	splitRevision           uint64
	documentID              int
	readingTheme            string
	bodyFont                string
	fontFace                gfx.FontFace
	codeFace                gfx.MonoFace
	codeSize                float32
	mode                    viewMode
	source                  string
	reuse                   previewReuseCache
	sourceBlocks            []markdownedit.Block
	mapping                 []int
	taskMarkers             []previewTaskMarker
	appearance              markdownAppearance
	night                   bool
	blocks                  []previewBlock
	folds                   []sectionSpan
	embeds                  workspace.ExpansionMap
	centeredHeadings        []bool
	links                   []string
	height                  float32
	topOffset               float32
	clickedImage            int
	clickedInline           markdownPreviewImage
	clickedInlineValid      bool
	imageActions            []previewImageAction
	inlineSource            string
	sourceInlines           []markdownedit.InlineSpan
	formulas                map[*markdown.Span][]inlineFormula
	displayMath             map[int]bool
	technicalViewports      map[technicalViewportKey]*technicalViewport
	viewportBlocks          []int
	technicalInteractive    bool
	equalTableColumns       bool
	codeTabSize             int
	passiveImages           bool
	editingInline           int
	composingInline         bool
	lazy                    previewLazyState
	cjkVisualSpacing        bool
	compBaseline            compositionProjectionBaseline
	perf                    previewPerfCounters
	disableLocalComposition bool
	hooks                   previewCardHooks
}

type previewLayoutKey struct {
	documentID                             int
	path, source                           string
	width, size, scale                     float32
	readingTheme, lineSpacing, editorWidth string
	bodyFont                               string
	fontFace                               gfx.FontFace
	codeFace                               gfx.MonoFace
	codeSize                               float32
	fontGeneration                         uint32
	night, formatted, cjkSpacing           bool
	mode                                   viewMode
	editingInline                          int
	composing                              bool
	composingText                          string
	composingStart, composingEnd           int
	codeBlockActive                        bool
	codeBlockIndex, codeBlockLines         int
	codeBlockWrap, codeBlockLineNums       bool
	tableActive                            bool
	tableIndex, tableRow, tableCol         int
	tableValue                             string
	equalTableColumns                      bool
	codeTabSize                            int
	uiLocale                               string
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

func (measure *previewMeasurements) WidthFace(value string, style gfx.TextStyle) float32 {
	return measure.canvas.TextWidthStyle(value, style)
}

func (measure *previewMeasurements) CaretFace(value string, style gfx.TextStyle, offset int) float32 {
	return measure.canvas.TextCaretStyle(value, style, offset)
}

func (measure *previewMeasurements) SelectionFace(dst []gfx.TextSpan, value string, style gfx.TextStyle, start, end int) []gfx.TextSpan {
	return measure.canvas.TextSelectionStyle(dst, value, style, start, end)
}

func (measure *previewMeasurements) HitFace(value string, style gfx.TextStyle, position float32) gfx.TextHit {
	return measure.canvas.TextHitAtStyle(value, style, position)
}

func (view *previewView) LinkCount() int { return len(view.links) }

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
	view.reuse.markedCanvas.Reset()
	view.reuse.markedMeasure.canvas = canvas
	view.reuse.markedCanvas.SetTextEngine(&view.reuse.markedMeasure)
	selectionColor := ui.RGB(255, 255, 255)
	copyView.Paint(&view.reuse.markedCanvas, components.MarkdownPaint{
		Look:      components.MarkdownLook{Selection: selectionColor},
		Selection: base.TextRange{Anchor: previousOffset, Focus: offset},
	})
	local, ok := copyView.CaretAt(previousOffset)
	if !ok {
		return ui.Rect{}, false
	}
	for _, rectangle := range view.reuse.markedCanvas.Rectangles() {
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

func (view *previewView) cachedTechnicalScene(canvas *gfx.Canvas, value string, math bool, size float32) (vectorrender.Scene, *diagramrender.Diagnostic) {
	key := vectorCacheKey{math: math, size: size, value: value, face: view.fontFace, fontGeneration: canvas.FontGeneration()}
	if entry, exists := view.reuse.vectorCache.Get(key); exists {
		return entry.scene, entry.diagnostic
	}
	scene, err := technicalScene(canvas, value, math, size, view.fontFace)
	diagnostic, _ := err.(*diagramrender.Diagnostic)
	entry := vectorCacheEntry{scene: scene, diagnostic: diagnostic}
	if view.reuse.vectorCache == nil {
		view.reuse.vectorCache = newBoundedLRU[vectorCacheKey, vectorCacheEntry](maxCachedVectors)
	}
	view.reuse.vectorCache.Put(key, entry)
	return entry.scene, entry.diagnostic
}

func runeOffsetByteBoundary(value string, runeOffset int) (int, bool) {
	if runeOffset < 0 {
		return 0, false
	}
	bytePos := 0
	for count := 0; count < runeOffset; count++ {
		if bytePos >= len(value) {
			return 0, false
		}
		_, size := utf8.DecodeRuneInString(value[bytePos:])
		bytePos += size
	}
	if bytePos > len(value) || (bytePos < len(value) && !utf8.RuneStart(value[bytePos])) {
		return 0, false
	}
	return bytePos, true
}

func (view *previewView) restoreCompositionBaseline(document *markdown.Document) {
	if !view.compBaseline.active {
		return
	}
	if document != nil && view.compBaseline.blockIndex >= 0 && view.compBaseline.blockIndex < len(document.Blocks) {
		rb := &document.Blocks[view.compBaseline.blockIndex]
		if spans := document.Spans(rb); len(spans) == 1 {
			spans[0].Text = view.compBaseline.spanText
			rb.Text = view.compBaseline.blockText
		}
	}
	view.compBaseline = compositionProjectionBaseline{}
}

// tryApplyLocalCompositionProjection projects uncommitted IME preedit text onto
// a single plain-text paragraph block without mutating committed source bytes,
// sourceBlocks byte ranges, links, folds, or Undo history.
func (view *previewView) tryApplyLocalCompositionProjection(
	canvas *gfx.Canvas,
	style components.MarkdownStyle,
	document *markdown.Document,
	rich *renderedEditor,
	currentID int,
	source string,
	width float32,
	key previewLayoutKey,
	images map[int]markdownPreviewImage,
	mixed map[int][]inlinePreviewPart,
	tableActive, codeBlockActive bool,
) bool {
	if view.disableLocalComposition {
		return false
	}
	// Gate 1: renderedMode, active non-virtual rich editor, document identity & committed source match baseline.
	if key.mode != renderedMode || !key.composing || document == nil || images == nil ||
		rich == nil || !rich.active || rich.virtual || rich.input == nil ||
		rich.documentID != currentID || rich.source != source ||
		view.documentID != currentID || view.source != source || len(view.embeds) > 0 {
		return false
	}
	// Gate 7: only composition text/range changed; layout geometry, fonts, theme, spacing are identical.
	prevKey := view.layoutKey
	if prevKey.documentID != key.documentID || prevKey.source == "" || prevKey.source != key.source {
		return false
	}
	wasComposing := prevKey.composing
	prevKey.composing = key.composing
	prevKey.composingText = key.composingText
	prevKey.composingStart = key.composingStart
	prevKey.composingEnd = key.composingEnd
	if prevKey != key || key.tableActive || key.codeBlockActive || tableActive || codeBlockActive {
		return false
	}
	// Gate 2: rich.index, sourceBlocks, and rendered mapping match the same block.
	ri, si := rich.index, rich.sourceIndex
	if ri < 0 || ri >= len(document.Blocks) || ri >= len(view.blocks) ||
		si < 0 || si >= len(view.sourceBlocks) ||
		len(view.mapping) != len(document.Blocks) || view.mapping[ri] != si ||
		view.editingInline != ri {
		return false
	}
	sb := view.sourceBlocks[si]
	if sb.Start != rich.block.Start || sb.End != rich.block.End || sb.Visible != rich.block.Visible || sb.Kind != rich.block.Kind {
		return false
	}
	// Gate 8: active block is neither folded nor lazyPending, and no child editor competes.
	layout := &view.blocks[ri]
	if layout.folded || layout.lazyPending {
		return false
	}
	// Gate 3: plain single-span unstyled paragraph with no links, images, formulas, HTML, cards, or inlineReveal.
	if rich.revealState.active != nil || rich.markers != nil ||
		rich.imeState.pendingCross || rich.imeState.compositionSelection != nil ||
		rich.linkTail.outside || rich.virtualBlock.literal {
		return false
	}
	rb := &document.Blocks[ri]
	if rb.Kind != markdown.Paragraph || rb.Quote != 0 || rb.Level != 0 ||
		sb.Kind != markdownedit.Paragraph || !sb.Editable || sb.Styled() || sb.IsCard() || sb.HasRawInlineHTML ||
		markdownCard(rb) || view.displayMath[ri] {
		return false
	}
	if sb.Start < 0 || sb.End > len(source) || source[sb.Start:sb.End] != sb.Visible {
		return false
	}
	if _, hasImage := images[ri]; hasImage {
		return false
	}
	if _, hasMixed := mixed[ri]; hasMixed {
		return false
	}
	if len(layout.cachedLinks) > 0 || len(layout.inline) > 0 || layout.image.Width > 0 || layout.vector.Width > 0 {
		return false
	}
	spans := document.Spans(rb)
	if len(spans) != 1 || spans[0].Style != 0 || spans[0].Link != "" || spans[0].Image != "" {
		return false
	}
	if view.formulas != nil && len(view.formulas[&spans[0]]) > 0 {
		return false
	}
	if strings.ContainsAny(sb.Visible, "\r\n") || hasTechnicalSyntax(sb.Visible) {
		return false
	}
	// Gate 4 & 5: valid rune offsets and UTF-8 byte boundaries (reverse selection direction preserved untouched).
	value := rich.input.String()
	if strings.ContainsAny(value, "\r\n") || !utf8.ValidString(value) || !utf8.ValidString(sb.Visible) {
		return false
	}
	totalRunes := rich.input.RuneCount()
	marked, composing := rich.input.Composition()
	if !composing || marked.Start < 0 || marked.End < marked.Start || marked.End > totalRunes {
		return false
	}
	sel := rich.input.Selection()
	caret := rich.input.Caret()
	if sel.Start < 0 || sel.End < 0 || sel.Start > totalRunes || sel.End > totalRunes || caret < 0 || caret > totalRunes {
		return false
	}
	repLo := min(rich.compositionStart.Start, rich.compositionStart.End)
	repHi := max(rich.compositionStart.Start, rich.compositionStart.End)
	origRunes := utf8.RuneCountInString(sb.Visible)
	if repLo < 0 || repHi > origRunes {
		return false
	}
	start, ok1 := runeOffsetByteBoundary(value, marked.Start)
	end, ok2 := runeOffsetByteBoundary(value, marked.End)
	_, ok3 := runeOffsetByteBoundary(value, sel.Start)
	_, ok4 := runeOffsetByteBoundary(value, sel.End)
	repLoB, ok5 := runeOffsetByteBoundary(sb.Visible, repLo)
	repHiB, ok6 := runeOffsetByteBoundary(sb.Visible, repHi)
	if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 || start > end || repLoB > repHiB {
		return false
	}
	// Gate 6: strict prefix/suffix match against committed visible text (no fuzzy guessing).
	original := sb.Visible
	prefix, suffix := value[:start], value[end:]
	if len(prefix)+len(suffix) > len(original) || !strings.HasPrefix(original, prefix) || !strings.HasSuffix(original, suffix) {
		return false
	}
	from, to := len(prefix), len(original)-len(suffix)
	if from != repLoB || to != repHiB || !markdownedit.EditableRange(rich.block, from, to) {
		return false
	}
	// Gate 9: always regenerate preedit projection from the saved committed span baseline,
	// remeasure only the active block, and shift following blocks' top/rule/view.height via shiftBlocks.
	if !wasComposing {
		if spans[0].Text != original {
			return false
		}
		view.compBaseline = compositionProjectionBaseline{
			active:     true,
			documentID: currentID,
			source:     source,
			blockIndex: ri,
			blockText:  rb.Text,
			spanText:   spans[0].Text,
		}
	} else if !view.compBaseline.active || view.compBaseline.documentID != currentID ||
		view.compBaseline.source != source || view.compBaseline.blockIndex != ri ||
		view.compBaseline.spanText != original {
		return false
	}
	spans[0].Text = view.compBaseline.spanText[:from] + value[start:end] + view.compBaseline.spanText[to:]
	rb.Text = view.compBaseline.blockText
	view.composingInline = true
	oldHeight := layout.height
	oldBase, oldTableBase, oldLinksLen := layout.base, layout.tableCellBase, len(view.links)
	view.layoutBlock(layout, canvas, ri, style, document, width, images, mixed, nil, false, previewBlockCacheKey{}, "")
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
		view.shiftBlocks(ri+1, dh)
	}
	view.layoutKey = key
	view.perf.imeLocalHitCount++
	return true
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
	view.fontFace, view.codeFace, view.codeSize = style.Face, style.MonoFace, style.CodeSize
	view.layoutKey = previewLayoutKey{}
	if view.codeTabSize != 0 {
		style.TabWidth = view.codeTabSize
	}
	styleKey := previewStyleKey{
		documentID: view.documentID, width: width, size: style.Size, lineHeight: style.LineHeight,
		scale: canvas.PixelScale(), readingTheme: view.readingTheme, bodyFont: view.bodyFont, night: view.night, cjkSpacing: view.cjkVisualSpacing, mode: view.mode, monoFace: style.MonoFace,
		fontFace: view.fontFace, codeSize: view.codeSize, fontGeneration: canvas.FontGeneration(),
		technicalInteractive: view.technicalInteractive,
		equalTableColumns:    view.equalTableColumns, codeTabSize: style.TabWidth,
		uiLocale: view.hooks.locale,
	}
	oldBlocks := view.blocks
	canReuseAny := styleKey == view.reuse.prevStyleKey && len(oldBlocks) > 0 && view.source != ""
	lazyMode := len(document.Blocks) > lazyPreviewThreshold
	view.lazy.active = lazyMode
	if lazyMode {
		view.lazy.style = style
		view.lazy.doc = document
		view.lazy.width = width
		view.lazy.images = images
		view.lazy.mixed = mixed
		view.lazy.activeTable = activeTable
	} else {
		view.lazy.doc = nil
		view.lazy.images = images
		view.lazy.mixed = nil
		view.lazy.activeTable = nil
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
	nextBlocks := view.reuse.prevBlocks[:0]
	if cap(nextBlocks) < len(document.Blocks) {
		nextBlocks = make([]previewBlock, len(document.Blocks))
	} else {
		nextBlocks = nextBlocks[:len(document.Blocks)]
		clear(nextBlocks)
	}
	view.links = view.links[:0]
	view.viewportBlocks = view.viewportBlocks[:0]
	view.height = 0
	if len(document.Blocks) != 0 {
		view.height = view.topOffset
	}
	tableCells := 0
	foldIndex := 0
	empty := &previewBlockContent{}
	for index := range document.Blocks {
		block := &document.Blocks[index]
		layout := &nextBlocks[index]
		rawStart, _ := view.embeds.SourceOffset(block.Start)
		for foldIndex < len(view.folds) && rawStart >= view.folds[foldIndex].end {
			foldIndex++
		}
		if foldIndex < len(view.folds) && rawStart >= view.folds[foldIndex].body {
			// Keep the projection index, including table-cell IDs, stable across
			// fold/unfold. A hidden row has no text, hit targets or lazy layout.
			layout.previewBlockContent = empty
			layout.folded, layout.kind, layout.top = true, block.Kind, view.height
			if block.Kind == markdown.Table {
				tableCells += len(document.Cells(block))
			}
			continue
		}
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
		// The layout pass already visits every block. Include lazy candidates
		// and nested cards so subsequent paints only walk possible viewports.
		if view.technicalInteractive && (isCard || technicalBlock(block, view.displayMath[index])) {
			view.viewportBlocks = append(view.viewportBlocks, index)
		}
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
				if layout.vector.Width > 0 && view.technicalInteractive {
					layout.technicalViewport = view.technicalViewportFor(block)
				}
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

		if lazyMode && !hasImage && !hasMixed {
			layout.previewBlockContent = empty
			layout.kind, layout.top, layout.rule, layout.width = block.Kind, view.height, 0, width
			layout.sourceText = block.Text
			layout.cacheValid = false
			layout.lazyPending = true
			layout.level = block.Level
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
		view.asyncImageGeometry(layout, images[index], width)
		if block.Kind == markdown.Table {
			tableCells += len(layout.table.cells)
		}
		view.height += layout.height
	}
	clear(oldBlocks)
	view.reuse.prevStyleKey = styleKey
	view.blocks = nextBlocks
	view.reuse.prevBlocks = oldBlocks[:0]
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
	avail := max(120, width)
	if block.Kind == markdown.Item {
		avail -= 24 + float32(block.Level)*20
	}
	avail = max(80, avail-float32(block.Quote*14))
	size := max(1, style.Size)
	lines := 0
	curW := float32(0)
	for _, r := range block.Text {
		if r == '\n' {
			lines += max(1, int(math.Ceil(float64(curW/avail))))
			curW = 0
			continue
		}
		if r == '\r' {
			continue
		}
		if r >= 0x1100 && (unicode.In(r, unicode.Han, unicode.Hangul, unicode.Hiragana, unicode.Katakana) ||
			(r >= 0x3000 && r <= 0x303f) || (r >= 0xff00 && r <= 0xffef)) {
			curW += size
		} else {
			curW += size * 0.55
		}
	}
	lines += max(1, int(math.Ceil(float64(curW/avail))))
	h := float32(lines) * lineH
	if block.Kind == markdown.Code {
		h += codeHeaderHeight + 16
	}
	return h
}

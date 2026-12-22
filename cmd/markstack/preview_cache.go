package main

import (
	"hash/fnv"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"

	"markstack/internal/diagramrender"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
	"markstack/internal/vectorrender"
)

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
	if strings.ContainsAny(sb.Visible, "\r\n") || markdownview.HasTechnicalSyntax(sb.Visible) {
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
				writeInt(f.Tail)
				writeInt(f.Length)
				writeString(f.Body)
				writeInt(int(f.Style))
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

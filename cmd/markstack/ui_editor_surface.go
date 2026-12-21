package main

import (
	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"markstack/internal/markdownedit"
	"markstack/internal/workspace"
	"strings"
	"unicode"
)

func (state *model) paintDocument(canvas *gfx.Canvas, theme ui.Theme, palette colors, bounds ui.Rect) {
	if !state.reading.Selection.Empty() && !readingSelectionValid(&state.reading, state.mode, state.session.Current()) {
		state.reading.Selection.Clear()
		state.reading.Dragging = false
	}
	state.sourceRect, state.previewRect = ui.Rect{}, ui.Rect{}
	state.previewLinkHits = state.previewLinkHits[:0]
	state.rich.rect = ui.Rect{}
	if state.mode != renderedMode {
		if state.selection.active || state.rich.active {
			state.deactivateRenderedView(state.session.Current())
		}
		state.chrome.headingMenuOpen = false
	}
	current := state.session.Current()
	_, csvBound := state.csvBinding(current)
	if state.mode == editMode || current == nil || current.Kind != workspace.MarkdownKind && !csvBound {
		state.preview.layoutKey = previewLayoutKey{}
		state.preview.reuse.prevStyleKey = previewStyleKey{}
	}
	if current == nil || bounds.Width < 1 || bounds.Height < 1 {
		state.panels.refPane.rect, state.panels.refPane.bodyRect = ui.Rect{}, ui.Rect{}
		return
	}
	if state.panels.refPane.open && bounds.Width >= 660 {
		refW := min(float32(520), bounds.Width*0.44)
		state.paintReferencePane(canvas, theme, palette, ui.Rect{X: bounds.X, Y: bounds.Y, Width: refW, Height: bounds.Height})
		canvas.Fill(ui.Rect{X: bounds.X + refW, Y: bounds.Y, Width: 1, Height: bounds.Height}, palette.border)
		bounds = ui.Rect{X: bounds.X + refW + 1, Y: bounds.Y, Width: bounds.Width - refW - 1, Height: bounds.Height}
	} else {
		state.panels.refPane.rect, state.panels.refPane.bodyRect = ui.Rect{}, ui.Rect{}
	}
	if current.ReadOnly() {
		top := float32(12)
		if state.find.open {
			top = 96
		}
		state.paintSource(canvas, theme, palette, ui.Rect{X: bounds.X + 14, Y: bounds.Y + top, Width: bounds.Width - 28, Height: bounds.Height - top - 12})
		return
	}
	if state.find.open && (state.mode == renderedMode || state.mode == readMode) {
		inset := float32(60)
		if documentReplaceAvailable(state.mode, state.session.Current()) {
			inset = 96
		}
		bounds.Y += inset
		bounds.Height = max(0, bounds.Height-inset)
	}
	if current.Kind == workspace.RichHTMLKind {
		if state.mode == readMode && state.preferences.ReadingTheme == "soft" {
			palette = state.readingPalette(palette)
			canvas.Fill(bounds, palette.background)
		}
		state.paintRichHTML(canvas, theme, palette, bounds)
		return
	}
	prepareDocumentFolds(state)
	if grid, ok := state.csvGridFor(current); ok && state.mode == renderedMode {
		paintCSVGrid(state, canvas, theme, palette, bounds, grid)
		return
	}
	if current.Kind == workspace.CodeKind || current.Kind == workspace.PlainKind {
		width := min(float32(1050), max(0, bounds.Width-36))
		x := bounds.X + (bounds.Width-width)/2
		topInset := float32(16)
		if state.find.open {
			topInset = 96
		}
		state.paintSource(canvas, theme, palette, ui.Rect{X: x, Y: bounds.Y + topInset, Width: width, Height: bounds.Height - topInset - 14})
		return
	}
	if state.mode == splitMode {
		if bounds.Width >= 640 {
			half := bounds.Width / 2
			canvas.Fill(ui.Rect{X: bounds.X + half, Y: bounds.Y, Width: 1, Height: bounds.Height}, palette.border)
			state.paintSource(canvas, theme, palette, ui.Rect{X: bounds.X + 18, Y: bounds.Y + 40, Width: half - 36, Height: bounds.Height - 55})
			state.paintPreview(canvas, theme, palette, ui.Rect{X: bounds.X + half + 1, Y: bounds.Y, Width: half - 1, Height: bounds.Height})
			return
		}
		half := bounds.Height / 2
		canvas.Fill(ui.Rect{X: bounds.X, Y: bounds.Y + half, Width: bounds.Width, Height: 1}, palette.border)
		state.paintSource(canvas, theme, palette, ui.Rect{X: bounds.X + 18, Y: bounds.Y + 20, Width: bounds.Width - 36, Height: half - 30})
		state.paintPreview(canvas, theme, palette, ui.Rect{X: bounds.X, Y: bounds.Y + half + 1, Width: bounds.Width, Height: bounds.Height - half - 1})
		return
	}
	if state.mode == readMode {
		state.paintPreview(canvas, theme, palette, bounds)
		return
	}
	if state.mode == renderedMode {
		state.paintRendered(canvas, theme, palette, bounds)
		return
	}
	x, width := centeredEditorColumn(bounds, 872, 26)
	switch state.preferences.EditorWidth {
	case "wide":
		x, width = centeredEditorColumn(bounds, 1112, 26)
	case "full":
		x, width = centeredEditorColumn(bounds, bounds.Width, 32)
	}
	topInset := float32(45)
	if state.find.open {
		topInset = 96
	}
	state.paintSource(canvas, theme, palette, ui.Rect{X: x, Y: bounds.Y + topInset, Width: width, Height: bounds.Height - (topInset + 24)})
}

func (state *model) paintSource(canvas *gfx.Canvas, theme ui.Theme, palette colors, bounds ui.Rect) {
	if bounds.Width < 40 || bounds.Height < 64 {
		return
	}
	state.sourceRect = bounds
	sourceTheme := theme
	sourceTheme.Border = palette.background
	sourceTheme.Ring = palette.background
	sourceTheme.Input = ui.Color{}
	sourceTheme.Metrics.FontSizeM = state.sourceSize()
	current := state.session.Current()
	if current.Kind == workspace.CodeKind && state.preferences.CodeSize != 0 {
		sourceTheme.Metrics.FontSizeM = state.codeSize()
	}
	value := current.Text()
	focused := canvas.Focused() == sourceID
	selection := current.Editor.Selection()
	byteAt := current.Editor.ByteOffset
	if current.Kind == workspace.MarkdownKind && !current.ReadOnly() && !current.Composing() {
		state.stats.updateSummary(value)
		if state.stats.offsetsValid {
			byteAt = state.stats.byteAt
		}
	}
	label := state.local("Markdown 源码编辑器", "Markdown source editor")
	switch current.Kind {
	case workspace.RichHTMLKind:
		label = state.local("HTML 原文编辑器", "HTML source editor")
	case workspace.CodeKind:
		label = state.local("代码编辑器", "Code editor")
	case workspace.PlainKind:
		label = state.local("纯文本编辑器", "Plain text editor")
	}
	snapshot := components.CodeEditorSnapshot{
		ID: sourceID, Label: label, Value: value,
		TabWidth:    state.codeTabSize(),
		ScrollbarID: sourceScrollbarID,
		Placeholder: state.local("开始写作…", "Start writing…"), Focused: focused, ShowCaret: focused,
		SelectionStart: byteAt(selection.Start),
		SelectionEnd:   byteAt(selection.End),
		Caret:          byteAt(current.Editor.Caret()),
	}
	snapshot.MonoFace = state.codeFace()
	if current.ReadOnly() {
		snapshot.Label = largeFilePreviewLabel(state.local)
		snapshot.ReadOnly = true
		snapshot.ShowCaret = false
		snapshot.Wrap = true
		snapshot.FontSize = sourceTheme.Metrics.FontSizeM
		state.source.Paint(canvas, sourceTheme, bounds, snapshot)
		return
	}
	if marked, composing := current.Editor.Composition(); composing {
		snapshot.CompositionStart = byteOffsetOfRune(value, marked.Start)
		snapshot.CompositionEnd = byteOffsetOfRune(value, marked.End)
	}
	canvas.Clip(bounds.Inset(gfx.All(4)))
	snapshot.FontSize, snapshot.Wrap, snapshot.Language = state.sourceSize(), true, "markdown"
	if current.Kind == workspace.RichHTMLKind {
		snapshot.Language, snapshot.LineNumbers = "html", true
	} else if current.Kind == workspace.CodeKind {
		snapshot.HorizontalScrollbarID = sourceHorizontalScrollbarID
		language := codeLanguage(current.Path)
		if language == "" {
			language = codeLanguage(current.Title)
		}
		state.codeHighlight.Prepare(current.ID, value, language, palette, state.dark)
		snapshot.Language, snapshot.LineNumbers, snapshot.CurrentLine, snapshot.MatchBrackets, snapshot.Wrap = language, true, true, true, false
		if len(state.codeHighlight.lines) > 0 {
			snapshot.HighlightLine = func(_ string, lineIndex int, line string, runs []components.CodeEditorRun) []components.CodeEditorRun {
				return state.codeHighlight.Runs(lineIndex, line, runs)
			}
		}
	} else if current.Kind == workspace.PlainKind {
		snapshot.Language = ""
	} else if current.Kind == workspace.MarkdownKind {
		applySourceFolds(state, &snapshot)
		snapshot.Decorations = buildSourceSpellDecorations(state, value)
		if state.writing.sentence && !current.Composing() {
			state.stats.updateSummary(value)
			row := state.stats.lineAt(snapshot.Caret)
			lineStart, lineEnd := state.stats.lineStarts[row], len(value)
			if row+1 < len(state.stats.lineStarts) {
				lineEnd = state.stats.lineStarts[row+1]
			}
			start, end := sentenceRange(value[lineStart:lineEnd], snapshot.Caret-lineStart)
			start, end = start+lineStart, end+lineStart
			snapshot.HighlightLine = func(_ string, index int, line string, runs []components.CodeEditorRun) []components.CodeEditorRun {
				if index < 0 || index >= len(state.stats.lineStarts) {
					return markdownSourceRuns(line, palette, runs)
				}
				at := state.stats.lineStarts[index]
				return sentenceSourceRuns(state, line, palette, runs, start-at, end-at)
			}
		} else if state.preferences.FocusMode && !current.Composing() {
			first, last := state.sourceFocusLines(snapshot.Caret)
			snapshot.HighlightLine = func(_ string, index int, line string, runs []components.CodeEditorRun) []components.CodeEditorRun {
				return state.sourceFocusRuns(line, palette, runs, index < first || index > last)
			}
		} else {
			snapshot.Highlight = func(_ string, line string, runs []components.CodeEditorRun) []components.CodeEditorRun {
				return markdownSourceRuns(line, palette, runs)
			}
		}
	}
	composingConfirmation := state.confirmationCompositionFocus() == sourceID
	if composingConfirmation {
		canvas.PushFocusScope(confirmScope)
	}
	frame := bounds
	if current.Kind == workspace.MarkdownKind && state.preferences.TypewriterMode {
		frame.Y += state.sourceShift
	}
	state.source.Paint(canvas, sourceTheme, frame, snapshot)
	if len(snapshot.FoldMarkers) > 0 {
		checkSourceFoldClick(state, canvas)
	}
	if view := state.navHistory.views[current]; view != nil && view.restoreScroll {
		view.restoreScroll = false
		if state.viewport.PendingSourceAnchor < 0 && snapshot.SelectionStart == snapshot.SelectionEnd && snapshot.Caret == view.position.Offset {
			state.source.SetScrollY(view.position.SourceScroll)
			canvas.RequestFrame()
		}
	}
	if maxScroll := state.source.MaxScrollY(); maxScroll > 0 {
		height := max(0, bounds.Height-16)
		if !snapshot.HorizontalScrollbarID.IsZero() {
			height = max(0, height-12)
		}
		track := ui.Rect{X: frame.X + frame.Width - 13, Y: frame.Y + 8, Width: 10, Height: height}
		geometry := components.BeginScrollArea(nil, sourceTheme, track, ui.Size{Width: 10, Height: height + maxScroll}).Offset(0, state.source.ScrollY()).Geometry()
		thumb := palette.muted
		thumb.Alpha *= 0.65
		canvas.Rounded(geometry.VerticalThumb, 5, thumb)
		track.X -= 10
		paintNavigationMarks(state, canvas, palette, track, true)
	}
	if current.Kind == workspace.MarkdownKind && !state.paintSourceAnchor(canvas, snapshot.Caret) && focused && state.preferences.TypewriterMode {
		key := writingCaret{document: current.ID, mode: state.mode, offset: snapshot.Caret, viewport: bounds, source: value}
		if caret, ok := state.source.CaretBounds(); ok {
			previous := state.sourceWritingScroll()
			target := previous + caret.Y + caret.Height/2 - (bounds.Y + bounds.Height/2)
			state.setSourceWritingScroll(state.followWritingCaret(canvas, key, previous, target))
			if previous != state.sourceWritingScroll() {
				canvas.RequestFrame()
			}
		}
	}
	if composingConfirmation {
		canvas.PopFocusScope()
	}
	canvas.Unclip()
}

func (state *model) paintPreview(canvas *gfx.Canvas, theme ui.Theme, palette colors, bounds ui.Rect) (string, []markdownedit.Block) {
	state.preview.perf.frameSeq++
	syncRemoteImageResults(state)
	state.previewRect = bounds
	current := state.session.Current()
	docID := 0
	blocked := true
	if current != nil {
		docID = current.ID
		blocked = state.viewport.PendingAnchor >= 0 || state.anchor.Active || state.historyReveal
	}
	glideMinimum, glideMaximum := state.previewLimits(state.previewRect)
	if result := state.viewport.Step(canvas.Now(), canvas.HasClock(), canvas.ReduceMotion(), docID, state.mode, state.previewScroll, glideMinimum, glideMaximum, blocked); result.Apply {
		state.previewScroll = result.Scroll
		if result.RequestFrame {
			canvas.RequestFrame()
		}
	} else if result.RequestFrame {
		canvas.RequestFrame()
	}
	// The document has native viewport input routing. Auxiliary hover/reference/
	// presentation previews keep their existing full-scene fit.
	state.preview.technicalInteractive = true
	appearance := state.markdownAppearance(palette)
	state.preview.appearance = appearance
	palette = appearance.palette
	canvas.Fill(bounds, palette.background)
	current = state.session.Current()
	source := current.Text()
	state.preview.embeds = nil
	if (state.mode == readMode || state.mode == splitMode) && current.Kind == workspace.MarkdownKind && state.session.Root != "" && strings.Contains(source, "![[") {
		root, rel := workspace.DocumentReferenceRoot(state.session.Root, current.Path)
		expanded, positions := workspace.ExpandTransclusionsMapped(root, rel, []byte(source), 3)
		state.preview.embeds = positions
		source = string(expanded)
	}
	docID, docPath := current.ID, current.Path
	state.preview.hooks.resolveLocalImage = func(destination string) (gfx.Bitmap, bool) {
		return previewImageBitmap(state, current, destination)
	}
	state.preview.hooks.resolveTransclusion = func(target, section string) (string, string, bool) {
		return state.resolveTransclusionCard(nil, docPath, target, section)
	}
	state.preview.hooks.isDetailsOpen = func(blockStart int, defaultOpen bool) bool {
		return state.cards.isDetailsBlockOpen(docID, blockStart, defaultOpen)
	}
	state.preview.hooks.onToggleDetails = func(blockStart int, nextOpen bool) {
		state.cards.setDetailsBlockOpen(docID, blockStart, nextOpen)
		state.preview.layoutKey = previewLayoutKey{}
		state.invalidator.Invalidate()
	}
	state.preview.hooks.local = state.local
	state.preview.hooks.locale = string(state.effectiveLocale())
	state.preview.hooks.activeCodeGroupTab = func(groupKey string) int {
		return state.cards.activeCodeGroupTab(docID, groupKey)
	}
	state.preview.hooks.onSelectCodeGroup = func(groupKey string, tabIdx int) {
		state.cards.setActiveCodeGroupTab(docID, groupKey, tabIdx)
		state.preview.layoutKey = previewLayoutKey{}
		state.invalidator.Invalidate()
	}
	state.preview.hooks.onEditCardSource = func(blockStart, blockEnd int, label string) {
		from, to, exact := state.preview.embeds.SourceRange(blockStart, blockEnd)
		if !exact {
			return
		}
		if !state.flushCardDraft() {
			return
		}
		state.revealSourceLocation(from, to, label)
		state.focusRequest = blockDrawerInputID
		state.invalidator.Invalidate()
	}
	state.preview.hooks.onOpenTransclusion = func(target, section string) {
		state.openTranscludedTarget(target, section)
	}
	state.preview.hooks.onToggleFrontBool = nil
	// Existing Markdown cards allow a single boolean toggle while reading.
	// The separate property editor is restricted to editable modes.
	if !current.ReadOnly() {
		state.preview.hooks.onToggleFrontBool = func(lineIdx int, key string, nextVal bool) {
			if state.session.Current() == current {
				state.toggleFrontMatterBool(lineIdx, key, nextVal)
			}
		}
	}
	bindPropertyControls(state, canvas, current, bounds, palette)
	readingSize := state.readingSize()
	bodyLineHeight := state.markdownBodyLineHeight(readingSize)
	x, width := state.markdownColumn(bounds)
	if source == "" && !(state.mode == renderedMode && state.rich.active && state.rich.virtual) {
		hint := state.local("开始写作，或键入 / 插入标题、表格与代码块…", "Start writing, or type / to insert blocks…")
		hintY := bounds.Y + previewTopInset
		if state.mode == renderedMode && state.chrome.formatBarRect.Height > 0 {
			hintY = bounds.Y + formatBodyInset
		}
		style := gfx.TextStyle{Size: readingSize, Color: palette.muted.WithAlpha(0.75), Face: state.bodyFace()}
		canvas.Label(ellipsizeStyle(canvas, hint, width, style), ui.Rect{X: x, Y: hintY, Width: width, Height: max(28, bodyLineHeight)}, style)
	}
	var activeTable *tableEditor
	if state.table.active && state.table.documentID == current.ID {
		activeTable = &state.table
	}
	var marked text.Range
	composing := state.rich.input != nil && state.rich.richComposing()
	if composing {
		marked, _ = state.rich.input.Composition()
	}
	editingInline := -1
	if state.mode == renderedMode && state.rich.active && !state.virtualParagraphNeedsPlaceholder() && state.rich.documentID == current.ID {
		editingInline = state.rich.index
	}
	cacheable := !state.virtualParagraphNeedsPlaceholder() && state.selection.anchorVirtual == nil
	formatted := state.mode == renderedMode && state.chrome.formatBarRect.Height > 0
	state.preview.bodyFont = state.preferences.BodyFont
	state.preview.equalTableColumns = !state.preferences.TableAutoWidth
	state.preview.codeTabSize = state.codeTabSize()
	state.preview.fontFace, state.preview.codeFace, state.preview.codeSize = state.bodyFace(), state.codeFace(), state.codeSize()
	state.preview.cjkVisualSpacing = state.preferences.CJKVisualSpacing
	key := previewLayoutKey{
		documentID: current.ID, path: current.Path, source: source,
		width: width, size: readingSize, scale: canvas.PixelScale(), readingTheme: state.preferences.ReadingTheme, night: state.dark, mode: state.mode, editingInline: editingInline,
		lineSpacing: state.preferences.LineSpacing, editorWidth: state.preferences.EditorWidth, bodyFont: state.preferences.BodyFont, formatted: formatted, cjkSpacing: state.preferences.CJKVisualSpacing,
		fontFace: state.bodyFace(), codeFace: state.codeFace(), codeSize: state.codeSize(), fontGeneration: canvas.FontGeneration(),
		equalTableColumns: !state.preferences.TableAutoWidth, codeTabSize: state.codeTabSize(),
		uiLocale: string(state.effectiveLocale()),
	}
	if composing {
		key.composing = true
		key.composingText = state.rich.input.String()
		key.composingStart = marked.Start
		key.composingEnd = marked.End
	}
	if activeTable != nil {
		key.tableActive = true
		key.tableIndex = activeTable.renderedIndex
		key.tableRow = activeTable.row
		key.tableCol = activeTable.column
		if activeTable.input != nil {
			key.tableValue = activeTable.input.String()
		}
	}
	code := &state.codeBlock
	if state.mode == renderedMode && code.active && code.documentID == current.ID && code.input != nil && code.renderedIndex >= 0 {
		codeVal := code.input.String()
		wrap := !state.preferences.DisableCodeWrap
		lineNumbers := !state.preferences.HideCodeLineNumbers
		key.codeBlockActive, key.codeBlockIndex = true, code.renderedIndex
		key.codeBlockWrap, key.codeBlockLineNums = wrap, lineNumbers
		key.codeBlockLines = activeCodeBlockVisualLines(canvas, theme, codeVal, width, state.codeSize(), state.codeFace(), state.codeTabSize(), wrap, lineNumbers)
	}
	if !cacheable || state.preview.layoutKey != key || state.media.markdownBlocks == nil {
		if !composing && state.tryApplyLocalPreviewPatch(canvas, current, source, width, readingSize, bodyLineHeight, key) {
			state.preview.compBaseline = compositionProjectionBaseline{}
			state.preview.layoutKey = key
		} else if composing && cacheable && state.preview.tryApplyLocalCompositionProjection(
			canvas,
			state.markdownStyle(readingSize, bodyLineHeight),
			&state.parsed,
			&state.rich,
			current.ID,
			source,
			width,
			key,
			state.media.markdownBlocks,
			state.media.markdownInlineBlocks,
			state.table.active,
			state.codeBlock.active,
		) {
			// Local single-block preedit display projection succeeded.
		} else {
			if composing {
				state.preview.perf.imeLocalFallbackCount++
			}
			state.preview.compBaseline = compositionProjectionBaseline{}
			tProj := perfTraceStart()
			if state.media.markdownBlocks == nil {
				state.preview.reuse.prevStyleKey = previewStyleKey{}
			}
			state.preview.perf.fullParseCount++
			sourceBlocks := state.parseMarkdownProjectionWithBlocks(source)
			perfTracePhase("parseProjection", tProj, "")
			state.preview.documentID = current.ID
			state.preview.readingTheme = state.preferences.ReadingTheme
			state.preview.mode = state.mode
			state.preview.source = source
			state.preview.editingInline = editingInline
			state.preview.composingInline = composing
			tLinks := perfTraceStart()
			state.localLinks.update(source)
			state.localLinks.project(&state.parsed)
			perfTracePhase("localLinks", tLinks, "")
			state.preview.sourceBlocks = sourceBlocks
			normalizeRenderedTasks(&state.parsed, sourceBlocks)
			state.projectRenderedComposition()
			images := state.markdownPreviewImagesForSource(current, source)
			state.preview.night = state.dark
			state.preview.topOffset = 0
			if formatted {
				state.preview.topOffset = formatBodyInset - previewTopInset
			}
			tLayout := perfTraceStart()
			state.preview.Layout(canvas, state.markdownStyle(readingSize, bodyLineHeight), &state.parsed, width, images, state.media.markdownInlineBlocks, activeTable)
			state.cards.pruneCodeGroupTabs(current.ID, &state.parsed, state.session.Tabs)
			perfTracePhase("previewLayout", tLayout, "")
			if state.mode == renderedMode || state.preview.sourceSnapshot != nil {
				state.preview.mapping = renderedMapping(&state.parsed, sourceBlocks)
			}
			state.preview.taskMarkers = state.preview.taskMarkers[:0]
			renderedTasks(&state.parsed, sourceBlocks, func(index int, block markdownedit.Block) {
				if index < len(state.preview.blocks) && state.preview.blocks[index].folded {
					return
				}
				state.preview.taskMarkers = append(state.preview.taskMarkers, previewTaskMarker{index: index, checked: block.Checked, label: state.local("任务 ", "Task ") + renderedPlain(&state.parsed, index)})
			})
			if cacheable {
				state.preview.layoutKey = key
			}
		}
	}
	activeTableIdx, activeCodeIdx, activeRichIdx := -1, -1, -1
	if activeTable != nil {
		activeTableIdx = activeTable.renderedIndex
	}
	if state.mode == renderedMode && state.codeBlock.active && state.codeBlock.documentID == current.ID {
		activeCodeIdx = state.codeBlock.renderedIndex
	}
	if state.mode == renderedMode && state.rich.active && state.rich.documentID == current.ID {
		activeRichIdx = state.rich.index
	}
	state.preview.ensureVisibleLaidOut(canvas, state.previewScroll, bounds.Height, activeTableIdx, activeCodeIdx, activeRichIdx)
	sourceBlocks := state.preview.sourceBlocks
	if activeTable != nil && activeTable.renderedIndex < len(state.preview.blocks) && state.preview.blocks[activeTable.renderedIndex].kind == markdown.Table {
		layout := &state.preview.blocks[activeTable.renderedIndex]
		activeTable.columns = append(activeTable.columns[:0], layout.table.columns...)
		activeTable.layoutWidth = width
		activeTable.equalColumns = !state.preferences.TableAutoWidth
	}
	if key.codeBlockActive && key.codeBlockIndex < len(state.preview.blocks) {
		index := key.codeBlockIndex
		fontSize := state.codeSize()
		_, cellHeight := canvas.MonoCellSize(fontSize, state.codeFace())
		lineHeight := max(cellHeight, float32(int(fontSize*1.5+0.5)))
		minimum := max(float32(64), float32(key.codeBlockLines)*lineHeight+26)
		layout := &state.preview.blocks[index]
		layout.editorHeight = minimum + codeHeaderHeight
		if technicalBlock(&state.parsed.Blocks[index], state.preview.displayMath[index]) {
			minimum = layout.editorHeight + 30
			if layout.diagramError != nil {
				minimum = layout.editorHeight + mermaidNoteHeight + 8
			}
			if layout.vector.Width > 0 {
				minimum = layout.editorHeight + layout.baseHeight
			}
			state.preview.reserveBlockHeight(index, minimum)
		} else {
			state.preview.reserveBlockHeight(index, layout.editorHeight)
		}
	}
	if state.mode == renderedMode && state.rich.active && !state.virtualParagraphNeedsPlaceholder() && state.rich.documentID == current.ID && state.rich.index >= 0 && state.rich.index < len(state.preview.blocks) {
		index := state.rich.index
		block := &state.parsed.Blocks[index]
		textInset, size, weight := renderedTextGeometry(&state.parsed, index, ui.Rect{Width: width}, state.dark, readingSize)
		textInset -= state.revealedTaskInset(index, width, readingSize)
		lineHeight := bodyLineHeight
		if block.Kind == markdown.Heading {
			_, lineHeight = markdownHeadingGeometry(block.Level, state.dark, readingSize)
		}
		minimum := lineHeight
		if state.rich.markers != nil {
			minimum = state.rich.layoutMarkerView(canvas, width-textInset, size, lineHeight, weight)
		} else if !state.activeMixedSpan() {
			available := width - textInset
			if state.rich.block.IsCard() {
				available -= markdownCardInset
			}
			state.rich.wrapCache.rows = canvas.WrapRowsStyle(state.rich.wrapCache.rows[:0], state.rich.input.String(), gfx.TextStyle{Size: size, Weight: weight, Face: state.bodyFace()}, available)
			minimum = float32(max(1, len(state.rich.wrapCache.rows))) * lineHeight
		}
		if state.rich.block.IsCard() {
			minimum += markdownCardHeader + markdownCardBottom
		}
		if state.preview.blocks[index].rule > 0 {
			minimum += 6
		}
		state.preview.reserveBlockHeight(index, minimum)
	}
	virtualIndex, virtualDepth := -1, 0
	textHeight := bodyLineHeight
	if state.mode == renderedMode && state.rich.active && state.virtualParagraphNeedsPlaceholder() {
		virtualWidth := width
		if state.rich.block.Kind == markdownedit.Quote {
			virtualWidth -= 14
		}
		state.rich.wrapCache.rows = canvas.WrapRowsStyle(state.rich.wrapCache.rows[:0], state.rich.input.String(), gfx.TextStyle{Size: readingSize, Weight: gfx.WeightRegular, Face: state.bodyFace()}, virtualWidth)
		textHeight = float32(max(1, len(state.rich.wrapCache.rows))) * bodyLineHeight
		virtualIndex, virtualDepth = state.rich.index, state.rich.virtualParagraphDepth()
	} else if state.mode == renderedMode && state.selection.active && state.selection.anchorVirtual != nil && state.selection.documentID == current.ID && state.selection.source == current.Text() {
		virtualIndex, virtualDepth = state.selection.anchorIndex, state.selection.anchorVirtual.depth
	}
	if virtualIndex >= 0 && virtualIndex <= len(state.preview.blocks) {
		state.preview.layoutKey = previewLayoutKey{}
		paragraphGap := markdownParagraphGap(state.dark, 0)
		gap := float32(virtualDepth)*(bodyLineHeight+paragraphGap) + textHeight + paragraphGap
		state.preview.shiftBlocks(virtualIndex, gap)
	}
	state.anchorInlineReveal(canvas, bounds)
	restoreTableLayoutAnchor(state, bounds, current)
	state.revealRenderedHistoryTarget(canvas, theme, bounds)
	minimum, maximum := state.previewLimits(bounds)
	state.previewScroll = max(minimum, min(state.previewScroll, maximum))
	state.preview.ensureVisibleLaidOut(canvas, state.previewScroll, bounds.Height)
	state.previewAnchor(canvas, bounds)
	markdownLook := components.MarkdownLookFor(theme)
	markdownLook.Text = palette.ink
	markdownLook.Muted = palette.muted
	markdownLook.Link = appearance.link
	if state.mode == renderedMode && state.selection.active || state.mode == readMode && !state.reading.Selection.Empty() {
		markdownLook.Selection = palette.accent
		markdownLook.Selection.Alpha = 0.25
	}
	markdownLook.CodeFill = appearance.codeFill
	markdownLook.InlineCodeFill = appearance.inlineCodeBackground
	markdownLook.Line = palette.border
	appearance.applyCodeLook(&markdownLook, state.dark)
	paint := components.MarkdownPaint{
		Look: markdownLook, X: x, Y: bounds.Y + previewTopInset - state.previewScroll, Clip: bounds, Links: previewLinks,
	}
	state.preview.reuse.readingCanvas = canvas
	if state.mode == readMode {
		for index := state.preview.firstVisible(bounds.Y - paint.Y); index < len(state.preview.blocks); index++ {
			block := &state.preview.blocks[index]
			top := paint.Y + block.top
			if top >= bounds.Y+bounds.Height {
				break
			}
			if state.preview.readingVisibleLength(index) == 0 || top+block.height < bounds.Y {
				continue
			}
			label := renderedPlain(&state.parsed, index)
			if block.card.label != "" {
				label = block.card.readingText()
			} else if block.kind == markdown.Table {
				label = block.table.readingText()
			} else if len(block.inline) > 0 {
				label = block.inlineText
			}
			canvas.HitWithOptions(readingRows.At(index), ui.Rect{X: x, Y: top, Width: width, Height: block.height}, label, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorText})
		}
	}
	resetTechnicalViewportFrames(&state.preview)
	firstHit := len(canvas.Hits())
	if state.mode == renderedMode && state.codeBlock.active && state.codeBlock.documentID == current.ID {
		state.preview.PaintExcept(canvas, paint, state.codeBlock.renderedIndex)
	} else if state.mode == renderedMode && state.rich.active && !state.virtualParagraphNeedsPlaceholder() {
		if state.rich.markers == nil && state.activeMixedSpan() {
			selection := state.rich.input.Selection()
			value := state.rich.input.String()
			state.preview.PaintSelected(canvas, paint, state.rich.index, base.TextRange{
				Anchor: byteOffsetOfRune(value, selection.Start), Focus: byteOffsetOfRune(value, selection.End),
			})
			if marked, composing := state.rich.input.Composition(); composing {
				start, end := byteOffsetOfRune(value, marked.Start), byteOffsetOfRune(value, marked.End)
				block := &state.parsed.Blocks[state.rich.index]
				level := 0
				if block.Kind == markdown.Heading {
					level = block.Level
				}
				color := appearance.headingColor(level, state.dark)
				if block.Quote > 0 {
					color = palette.muted
				}
				offset := 0
				for _, span := range state.parsed.Spans(block) {
					if start >= offset && end <= offset+len(span.Text) {
						if span.Link != "" {
							color = appearance.link
						}
						break
					}
					offset += len(span.Text)
				}
				state.preview.PaintMarked(canvas, paint, state.rich.index, base.TextRange{Anchor: start, Focus: end}, color)
			}
		} else {
			state.preview.PaintExcept(canvas, paint, state.rich.index)
		}
	} else if state.mode == renderedMode && state.table.active && canvas.Focused() == tableInputID && state.table.documentID == current.ID && state.table.renderedIndex < len(state.preview.blocks) {
		columns := len(state.preview.blocks[state.table.renderedIndex].table.columns)
		state.preview.PaintExceptTableCell(canvas, paint, state.table.renderedIndex, state.table.row*columns+state.table.column)
	} else if state.mode == renderedMode && state.selection.active {
		state.preview.PaintSelectionRange(canvas, paint, &state.selection)
	} else if state.mode == readMode && !state.reading.Selection.Empty() {
		selection := state.readingHighlight()
		state.preview.PaintSelectionRange(canvas, paint, &selection)
	} else {
		state.preview.Paint(canvas, paint)
	}
	if state.mode == renderedMode {
		canvas.Clip(paint.Clip)
		paintRenderedSpellUnderlines(state, canvas, x, paint.Y, paint.Clip, activeRichIdx)
		canvas.Unclip()
	}
	state.captureMarkdownLinkHits(canvas, firstHit)
	paintFoldBadges(state, canvas, palette, bounds, x, width, paint.Y)
	paintNavigationMarks(state, canvas, palette, ui.Rect{X: bounds.Right() - 11, Y: bounds.Y + 8, Width: 10, Height: bounds.Height - 16}, false)
	paintDocumentImageToolbar(state, canvas, palette, current, bounds)
	if state.preview.clickedImage >= 0 {
		image := state.media.markdownBlocks[state.preview.clickedImage]
		if image.remoteLabel != "" {
			if err := requestRemoteImage(state, current, image.ref.Destination); err != nil {
				state.message = err.Error()
			}
		} else {
			state.openImageInspector(current, state.preview.clickedImage)
		}
	}
	if state.preview.clickedInlineValid {
		image := state.preview.clickedInline
		if image.remoteLabel != "" {
			if err := requestRemoteImage(state, current, image.ref.Destination); err != nil {
				state.message = err.Error()
			}
		} else {
			state.openImageInspectorBitmap(current, image)
		}
	}
	if state.mode == readMode {
		canvas.Clip(paint.Clip)
		state.paintTaskMarkers(canvas, palette, paint.Clip, x, paint.Y)
		canvas.Unclip()
	}
	if state.mode == renderedMode {
		canvas.Clip(paint.Clip)
		state.paintGutterBlockHandle(canvas, palette, paint.Clip, x, width, paint.Y)
		canvas.Unclip()
	}
	if state.mode != renderedMode {
		canvas.Clip(paint.Clip)
		for index := state.preview.firstVisible(bounds.Y - paint.Y); index < len(state.preview.blocks); index++ {
			block := state.preview.blocks[index]
			top := paint.Y + block.top
			if top >= bounds.Y+bounds.Height {
				break
			}
			if block.vector.Width > 0 || block.mathFallback || block.emptyMath {
				canvas.HitWithOptions(technicalPreviewRows.At(index), ui.Rect{X: x, Y: top, Width: width, Height: block.height}, state.local("编辑公式或图表源码", "Edit math or diagram source"), gfx.HitOptions{Role: gfx.RoleButton})
			}
		}
		state.paintCodeControls(canvas, theme, palette, paint.Clip, x, paint.Y, sourceBlocks)
		canvas.Unclip()
	}
	return source, sourceBlocks
}

func codeDecimalDigits(value int) int {
	digits := 1
	for value >= 10 {
		value /= 10
		digits++
	}
	return digits
}

func activeCodeBlockVisualLines(canvas *gfx.Canvas, theme ui.Theme, value string, blockWidth, fontSize float32, face gfx.MonoFace, tabSize int, wrap, lineNumbers bool) int {
	logical := strings.Count(value, "\n") + 1
	if !wrap {
		return logical
	}
	cellWidth, _ := canvas.MonoCellSize(fontSize, face)
	if cellWidth <= 0 {
		return logical
	}
	editorWidth := max(0, blockWidth-14)
	inset := theme.Metrics.TextInsetX()
	var numberLane float32
	if lineNumbers {
		numberLane = float32(max(codeDecimalDigits(logical), 2)+2) * cellWidth
	}
	contentWidth := max(0, editorWidth-2*inset-numberLane)
	cols := max(1, int(contentWidth/cellWidth))
	visual := 0
	for line := range strings.SplitSeq(value, "\n") {
		cells := 0
		for _, r := range line {
			switch {
			case r == '\t':
				cells += tabSize - (cells % tabSize)
			case r >= 0x1100 && (unicode.In(r, unicode.Han, unicode.Hangul, unicode.Hiragana, unicode.Katakana) ||
				r >= 0x3000 && r <= 0x303f || r >= 0xff00 && r <= 0xffef || r >= 0x1f300):
				cells += 2
			default:
				cells++
			}
		}
		visual += max(1, (cells+cols-1)/cols)
	}
	return max(logical, visual)
}

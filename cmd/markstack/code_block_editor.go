package main

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
	"markstack/internal/session"
	"markstack/internal/workspace"
	"strings"
	"time"
	"unicode/utf8"
)

type codeBlockEditor struct {
	active             bool
	documentID         int
	renderedIndex      int
	sourceIndex        int
	source             string
	block              markdownedit.Block
	input              *text.Editor
	pendingBefore      *text.Range
	textInput          app.TextInput
	view               components.CodeEditor
	highlights         codeBlockLineHighlights
	languageInput      *text.Editor
	languageText       app.TextInput
	languageQuery      string
	languageOptions    []string
	languagePopover    ui.Rect
	suggestionViewport ui.Rect
	cardRect           ui.Rect
	selectedSuggestion int
	suggestionScroll   float32
	emptySelected      bool
}

type codeBlockLineHighlights struct {
	renderedIndex   int
	language, value string
	dark            bool
	lines           map[string][]components.MarkdownCodeRun
}

func (cache *codeBlockLineHighlights) prepare(renderedIndex int, language, value string, dark bool) {
	if cache.lines == nil || cache.renderedIndex != renderedIndex || cache.language != language || cache.value != value || cache.dark != dark {
		*cache = codeBlockLineHighlights{renderedIndex: renderedIndex, language: language, value: value, dark: dark, lines: make(map[string][]components.MarkdownCodeRun)}
	}
}

func (cache *codeBlockLineHighlights) runs(line string) []components.MarkdownCodeRun {
	runs, found := cache.lines[line]
	if !found {
		runs = markdownCodeRuns(cache.language, line, nil)
		cache.lines[line] = runs
	}
	return runs
}

const (
	codeHeaderHeight         = 32
	codeLanguageRowHeight    = 25
	codeLanguageMaxRows      = 9
	codeLanguageSearchHeight = 36
)

type codeCopyFeedback struct {
	documentID, copiedBlockIndex int
	source                       string
	expires                      time.Duration
}

var (
	codeLanguageButtons     = controlTree.Sub(page, controlTree.Name("code-language-buttons"))
	codeCopyButtons         = controlTree.Sub(page, controlTree.Name("code-copy-buttons"))
	mermaidJumpButtons      = controlTree.Sub(page, controlTree.Name("mermaid-jump-buttons"))
	mermaidRepairButtons    = controlTree.Sub(page, controlTree.Name("mermaid-repair-buttons"))
	codeAIButtons           = controlTree.Sub(page, controlTree.Name("code-ai-buttons"))
	codeExitButtons         = controlTree.Sub(page, controlTree.Name("code-exit-buttons"))
	codeDeleteButtons       = controlTree.Sub(page, controlTree.Name("code-delete-buttons"))
	codeLineNumberButtons   = controlTree.Sub(page, controlTree.Name("code-line-number-buttons"))
	codeWrapButtons         = controlTree.Sub(page, controlTree.Name("code-wrap-buttons"))
	codeLanguageInputID     = controlTree.ID(page, "code-language-input")
	codeLanguageSuggestions = controlTree.Sub(page, controlTree.Name("code-language-suggestions"))
	codeLanguageBackdropID  = controlTree.ID(page, "code-language-backdrop")
)

func (state *codeBlockEditor) codeBlockComposing() bool {
	if state.input == nil {
		return false
	}
	_, composing := state.input.Composition()
	return composing
}

func (state *model) activateCodeBlock(index int) gfx.EventResult {
	current := state.session.Current()
	if current == nil || state.mode != renderedMode || index < 0 || index >= len(state.parsed.Blocks) || state.parsed.Blocks[index].Kind != markdown.Code {
		return gfx.EventResult{}
	}
	if focus := state.pendingCompositionFocus(); !focus.IsZero() {
		return gfx.EventResult{Handled: true, Focus: focus}
	}
	if !state.flushCardDraft() {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	blocks := markdownedit.Parse([]byte(current.Text()))
	sourceIndex := specialSourceBlockIndex(current.Text(), &state.parsed, index, blocks)
	if sourceIndex < 0 {
		state.deactivateRenderedView(current)
		state.rich.virtualBlock.emptyTarget = nil
		state.codeBlock = codeBlockEditor{}
		state.table = tableEditor{}
		state.explainMarkdownRawBlock(state.parsed.Blocks[index].Start, state.parsed.Blocks[index].End)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedModeID}
	}
	block := blocks[sourceIndex]
	state.deactivateRenderedView(current)
	state.table = tableEditor{}
	state.selection = renderedSelection{}
	state.codeBlock = codeBlockEditor{
		active: true, documentID: current.ID, renderedIndex: index, sourceIndex: sourceIndex,
		source: current.Text(), block: block, input: text.NewEditor(block.Code.Visible),
	}
	state.codeBlock.input.MoveTo(utf8.RuneCountInString(block.Code.Visible), false)
	return gfx.EventResult{Handled: true, Repaint: true, Focus: codeInputID}
}

func (state *model) refuseCodeBlockInput(beforeSelection *text.Range) {
	// Rejected candidate never enters the source history. Keep its literal text
	// in the card until the user fixes or explicitly discards the draft.
	state.message = state.local("此输入会改变卡片边界；原文未改，输入已保留在卡片中，按 Esc 放弃本次草稿", "This input would change the card boundary. The source is unchanged and the input stays in the card; press Esc to discard this draft")
	state.focusRequest = codeInputID
	state.invalidator.Invalidate()
}

func (state *model) onCodeBlockTextEvent(event app.TextEvent) (app.TextState, error) {
	state.stopPreviewGlide()
	if event.Kind == app.TextPaste {
		event.Text = normalizeRenderedClipboard(event.Text)
	}
	input := state.codeBlock.input
	if input == nil {
		return app.TextState{}, nil
	}
	if event.Kind == app.TextCommandEvent && event.Command == app.TextSelectAll {
		state.selectFencedCode()
		return app.TextStateOf(input), nil
	}
	state.codeBlock.emptySelected = false
	if event.Kind == app.TextCommandEvent && (event.Command == app.TextUndo || event.Command == app.TextRedo) {
		if _, composing := input.Composition(); composing {
			return app.TextStateOf(input), nil
		}
		state.historyReveal = true
		return state.stepCodeBlockHistory(event.Command), nil
	}
	if event.Kind == app.TextCommandEvent && !state.codeBlock.codeBlockComposing() {
		if next, handled := state.handleCodeBlockHorizontalTextCommand(event.Command); handled {
			return next, nil
		}
		switch event.Command {
		case app.TextInsertNewline:
			state.insertCodeNewline()
			return renderedInputState(state.codeBlock.input), nil
		case app.TextDeleteBackward, app.TextDeleteForward,
			app.TextDeleteWordBackward, app.TextDeleteWordForward,
			app.TextDeleteToLineStart, app.TextDeleteToLineEnd:
			if result := state.deleteCodeBlockOnDelete(); result.Handled {
				next := renderedInputState(state.codeBlock.input)
				next.Redraw = result.Repaint
				return next, nil
			}
		}
	}
	if _, composing := input.Composition(); !composing && input.CommittedString() == state.codeBlock.block.Code.Visible {
		before := directedCodeSelection(input)
		if event.HasReplacement && event.Replacement != (app.TextRange{Start: input.Selection().Start, End: input.Selection().End}) {
			before = text.Range{Start: event.Replacement.Start, End: event.Replacement.End}
		}
		state.codeBlock.pendingBefore = &before
	}
	event.Apply(input)
	return app.TextStateOf(input), nil
}

func (state *model) selectFencedCode() gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: codeInputID}
	if focus := state.pendingCompositionFocus(); !focus.IsZero() {
		result.Focus = focus
		return result
	}
	code, current := &state.codeBlock, state.session.Current()
	if current == nil || !code.active || code.documentID != current.ID || code.source != current.Text() || code.input == nil {
		return gfx.EventResult{}
	}
	if code.input.RuneCount() == 0 && !code.emptySelected {
		code.emptySelected = true
		return result
	}
	if code.input.Selection() != (text.Range{End: code.input.RuneCount()}) {
		code.input.SetSelection(text.Range{End: code.input.RuneCount()})
		return result
	}
	if !state.flushCardDraft() {
		return result
	}
	state.parseEditableMarkdown(current.Text())
	if code.renderedIndex < 0 || code.renderedIndex >= len(state.parsed.Blocks) || state.parsed.Blocks[code.renderedIndex].Kind != markdown.Code {
		return result
	}
	last := len(state.parsed.Blocks) - 1
	blocks := markdownedit.Parse([]byte(current.Text()))
	selection := renderedSelection{
		active: true, documentID: current.ID, source: current.Text(),
		first: 0, last: last, firstOffset: 0, lastOffset: len(renderedPlain(&state.parsed, last)),
		anchorIndex: code.renderedIndex, anchorOffset: len(renderedPlain(&state.parsed, code.renderedIndex)), extentIndex: last,
	}
	selection.refresh(&state.parsed, blocks, renderedMapping(&state.parsed, blocks))
	selection.editable = false
	state.deactivateRenderedView(current)
	state.codeBlock = codeBlockEditor{}
	state.selection = selection
	state.message = ""
	state.focusRequest = renderedSelectionID
	state.invalidator.Invalidate()
	result.Focus = renderedSelectionID
	return result
}

func (state *model) openCodeLanguage(index int) gfx.EventResult {
	if !state.flushCardDraft() {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	if focus := state.pendingFormatCompositionFocus(); !focus.IsZero() {
		return gfx.EventResult{Handled: true, Focus: focus}
	}
	if !state.codeBlock.active || state.codeBlock.renderedIndex != index {
		result := state.activateCodeBlock(index)
		if !state.codeBlock.active {
			return result
		}
	}
	if state.codeBlock.block.Code.Math {
		return gfx.EventResult{}
	}
	code := &state.codeBlock
	code.languageInput = text.NewEditor("")
	code.languageOptions, code.suggestionScroll = nil, 0
	if code.renderedIndex >= 0 {
		state.historyReveal = true
	}
	return gfx.EventResult{Handled: true, Repaint: true, Focus: codeLanguageInputID}
}

func (state *model) finishCodeLanguage(apply bool) gfx.EventResult {
	if state.codeBlock.languageInput == nil {
		return gfx.EventResult{}
	}
	language := strings.TrimSpace(state.codeBlock.languageInput.String())
	if apply {
		if options := state.codeBlock.fenceLanguageSuggestions(); len(options) > 0 {
			language = options[state.codeBlock.selectedSuggestion]
		}
	}
	return state.applyCodeLanguage(apply, language)
}

func (state *model) applyCodeLanguage(apply bool, language string) gfx.EventResult {
	if !state.flushCardDraft() {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	code, current := &state.codeBlock, state.session.Current()
	if code.languageInput == nil || current == nil || !code.active || code.documentID != current.ID || code.source != current.Text() {
		return gfx.EventResult{}
	}
	if focus := state.pendingFormatCompositionFocus(); !focus.IsZero() {
		return gfx.EventResult{Handled: true, Focus: focus}
	}
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: codeInputID}
	if !apply {
		code.languageInput = nil
		return result
	}
	if workspace.NormalizeCodeLanguage(language) == "plaintext" {
		language = ""
	}
	patch, err := markdownedit.PatchFenceLanguage([]byte(code.source), code.block, language)
	if err != nil {
		state.message = state.local("无效的代码语言标识", "Invalid code language identifier")
		result.Focus = codeLanguageInputID
		return result
	}
	source := code.source
	if patch.Text != source[patch.Start:patch.End] {
		bodyStart := code.block.Code.Start
		selection := directedCodeSelection(code.input)
		before := codeSelectionInSource(source, bodyStart, code.input.String(), selection)
		next := source[:patch.Start] + patch.Text + source[patch.End:]
		updatedStart := bodyStart + len(patch.Text) - (patch.End - patch.Start)
		after := codeSelectionInSource(next, updatedStart, code.input.String(), selection)
		if err := applyMarkdownPatch(current, patch, before, after); err != nil {
			state.message = err.Error()
			result.Focus = codeLanguageInputID
			return result
		}
		blocks := markdownedit.Parse([]byte(next))
		code.block, code.source = blocks[code.sourceIndex], next
		state.rich.syncInactiveViewSource(current, source)
	}
	code.languageInput = nil
	state.message = ""
	return result
}

func codeSelectionInSource(source string, bodyStart int, visible string, selection text.Range) text.Range {
	base := utf8.RuneCountInString(source[:bodyStart])
	if bodyStart < 2 || source[bodyStart-2] != '\r' {
		return shiftedSelection(selection, base)
	}
	position := func(offset int) int {
		return base + offset + strings.Count(visible[:byteOffsetOfRune(visible, offset)], "\n")
	}
	return text.Range{Start: position(selection.Start), End: position(selection.End)}
}

func (state *model) copyCode(index int) gfx.EventResult {
	if index < 0 || index >= len(state.parsed.Blocks) || state.parsed.Blocks[index].Kind != markdown.Code {
		return gfx.EventResult{}
	}
	if focus := state.pendingFormatCompositionFocus(); !focus.IsZero() {
		return gfx.EventResult{Handled: true, Focus: focus}
	}
	value := state.parsed.Blocks[index].Text
	if err := app.SetClipboardText(value); err != nil {
		state.message = err.Error()
	} else {
		state.message = state.local("已复制代码", "Code copied")
		current := state.session.Current()
		state.codeCopy = codeCopyFeedback{documentID: current.ID, copiedBlockIndex: index, source: current.Text()}
		state.showToast("已复制代码块", "Copied code block")
	}
	result := gfx.EventResult{Handled: true, Repaint: true}
	if state.codeBlock.active && state.codeBlock.renderedIndex == index {
		result.Focus = codeInputID
	}
	return result
}

func (state *model) onCodeControl(target gfx.ID) gfx.EventResult {
	if index, ok := target.In(mermaidJumpButtons); ok {
		return handleMermaidDiagnostic(state, index, false)
	}
	if index, ok := target.In(mermaidRepairButtons); ok {
		return handleMermaidDiagnostic(state, index, true)
	}
	if index, ok := target.In(codeCopyButtons); ok {
		return state.copyCode(index)
	}
	if index, ok := target.In(codeAIButtons); ok {
		if focus := state.pendingFormatCompositionFocus(); !focus.IsZero() {
			return gfx.EventResult{Handled: true, Focus: focus}
		}
		if !state.codeBlock.active || state.codeBlock.renderedIndex != index {
			if result := state.activateCodeBlock(index); !state.codeBlock.active {
				return result
			}
		}
		state.aiCtrl().openAIQuickPromptAt(codeInputID)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	if index, ok := target.In(codeLanguageButtons); ok {
		return state.openCodeLanguage(index)
	}
	if index, ok := target.In(codeLanguageSuggestions); ok {
		options := state.codeBlock.fenceLanguageSuggestions()
		if index >= 0 && index < len(options) {
			return state.applyCodeLanguage(true, options[index])
		}
	}
	if index, ok := target.In(codeExitButtons); ok && state.codeBlock.active && state.codeBlock.renderedIndex == index {
		return state.exitCodeBlockToParagraph()
	}
	if index, ok := target.In(codeDeleteButtons); ok && state.codeBlock.active && state.codeBlock.renderedIndex == index {
		return state.deleteCodeBlock(false)
	}
	_, lines := target.In(codeLineNumberButtons)
	_, wrap := target.In(codeWrapButtons)
	if lines || wrap {
		if focus := state.pendingFormatCompositionFocus(); !focus.IsZero() {
			return gfx.EventResult{Handled: true, Focus: focus}
		}
		state.cmdReg().changeFormatPreference(func(next *session.Preferences) {
			if lines {
				next.HideCodeLineNumbers = !next.HideCodeLineNumbers
			}
			if wrap {
				next.DisableCodeWrap = !next.DisableCodeWrap
			}
		})
		result := gfx.EventResult{Handled: true, Repaint: true}
		if state.codeBlock.active {
			result.Focus = codeInputID
		}
		return result
	}
	return gfx.EventResult{}
}

func (state *codeBlockEditor) fenceLanguageSuggestions() []string {
	code := state
	input := code.languageInput
	if input == nil {
		return nil
	}
	if _, composing := input.Composition(); composing {
		return nil
	}
	query := strings.TrimSpace(input.String())
	if code.languageOptions == nil || query != code.languageQuery {
		options := workspace.CodeLanguageSuggestions(query, 50)
		if query == "" {
			options = append([]string{"plaintext"}, options...)
		}
		code.languageQuery, code.languageOptions = query, options
		code.selectedSuggestion, code.suggestionScroll = 0, 0
	}
	return code.languageOptions
}

func (state *model) paintCodeControls(canvas *gfx.Canvas, theme ui.Theme, palette colors, clip ui.Rect, x, y float32, blocks []markdownedit.Block) {
	source := state.session.Current().Text()
	var anchor ui.Rect
	for index := state.preview.firstVisible(clip.Y - y); index < len(state.preview.blocks); index++ {
		layout := &state.preview.blocks[index]
		top := y + layout.top
		if top >= clip.Y+clip.Height {
			break
		}
		if layout.kind != markdown.Code || top+codeHeaderHeight <= clip.Y || layout.width < 90 {
			continue
		}
		active := state.codeBlock.active && state.codeBlock.renderedIndex == index
		if !active && (layout.vector.Width > 0 || layout.mathFallback || layout.emptyMath) {
			continue
		}
		copyID := codeCopyButtons.At(index)
		langID := codeLanguageButtons.At(index)
		blockHovered := active || state.gutter.hoverBlock == index ||
			canvas.Hovered() == copyID || canvas.Hovered() == langID ||
			canvas.Focused() == copyID || canvas.Focused() == langID

		right := x + layout.width - 8
		control := func(id gfx.ID, controlWidth float32, value, label string, icon gfx.Icon, toggled, highlighted, quiet bool) {
			if value != "" {
				controlWidth = max(controlWidth, canvas.TextWidthWeight(value, palette.textSize(11.5), gfx.WeightMedium)+10)
			}
			right -= controlWidth
			paintCodeHeaderButton(canvas, palette, id, ui.Rect{X: right, Y: top + 4, Width: controlWidth, Height: 24}, value, label, icon, toggled, highlighted, quiet)
			right -= 3
		}
		copied := state.codeWasCopied(canvas, index, source)
		caption := state.local("复制", "Copy")
		if copied {
			caption = state.local("✓ 已复制", "✓ Copied")
		}
		copyWidth := float32(60)
		if copied {
			copyWidth = 68
		}
		if layout.width < 160 {
			copyWidth = 30
			if copied {
				caption = "✓"
			}
		}
		control(copyID, copyWidth, caption, state.local("复制代码", "Copy code"), gfx.Icon{}, false, copied, !blockHovered && !copied)
		editable := state.mode == renderedMode && !state.preview.displayMath[index] && specialSourceBlockIndex(source, &state.parsed, index, blocks) >= 0
		if editable && active && layout.width >= 260 {
			control(codeAIButtons.At(index), 28, "", state.keybindingHint(state.local("唤醒 AI 助手", "Open AI Assistant"), keybindings.AIQuickPrompt), icons.Sparkles, true, state.aiCtrl().visibleAIBar() != nil, false)
		}
		if active {
			if layout.width >= 380 {
				control(codeDeleteButtons.At(index), 44, state.local("删除", "Delete"), state.local("删除代码块", "Delete code block"), gfx.Icon{}, false, false, false)
			}
			exitCaption, exitWidth := state.local("↓ 新段落", "↓ Paragraph"), float32(82)
			if layout.width < max(320, palette.scaled(340)) {
				exitCaption, exitWidth = "↓", 26
			}
			control(codeExitButtons.At(index), exitWidth, exitCaption, state.local("下方新段落", "Paragraph below"), gfx.Icon{}, false, false, false)
			if layout.width >= 280 {
				control(codeWrapButtons.At(index), 40, state.local("换行", "Wrap"), state.local("自动换行", "Word wrap"), gfx.Icon{}, true, !state.preferences.DisableCodeWrap, false)
				lineCaption, lineWidth := "#", float32(28)
				if layout.width >= max(360, palette.scaled(320)) {
					lineCaption, lineWidth = state.local("行号", "Lines"), 40
				}
				control(codeLineNumberButtons.At(index), lineWidth, lineCaption, state.local("行号", "Line numbers"), gfx.Icon{}, true, !state.preferences.HideCodeLineNumbers, false)
			}
		}

		tag := markdownedit.FenceLanguage(state.parsed.Blocks[index].Info)
		language := state.codeLanguageName(tag)
		if editable {
			if active && tag == "" {
				language = state.local("选择语言…", "Choose language…")
			}
			if active || blockHovered {
				language += " ▾"
			}
		}
		font := palette.textSize(11)
		weight := float32(gfx.WeightMedium)
		if active {
			weight = gfx.WeightSemibold
		}
		pillW := min(max(0, right-x-10), canvas.TextWidthWeight(language, font, weight)+16)
		if pillW <= 0 {
			continue
		}
		pillX := right - pillW
		if active {
			pillX = x + 8
		}
		field := ui.Rect{X: pillX, Y: top + 5, Width: pillW, Height: 22}
		var fill, border, ink ui.Color
		ink = palette.muted
		if editable && active && state.codeBlock.languageInput != nil {
			fill, border, ink = palette.accentFill, palette.accentFill, palette.accentInk
		} else if editable && (canvas.Hovered() == langID || canvas.Focused() == langID) {
			fill, border, ink = palette.hover, palette.borderControl, palette.ink
		} else if active {
			fill, border, ink = palette.well.WithAlpha(0.75), palette.border, palette.inkSecondary
			if editable && tag == "" {
				fill, border, ink = palette.selected, palette.accent.WithAlpha(0.35), palette.accent
			}
		} else if blockHovered {
			fill, ink = palette.well.WithAlpha(0.55), palette.inkSecondary
		}
		if fill.Alpha > 0 {
			canvas.Rounded(field, radiusSM, fill)
		}
		if border.Alpha > 0 {
			canvas.RoundedBorder(field, radiusSM, 1, border, ui.Color{})
		}
		canvas.LabelCenter(ellipsizeWeight(canvas, language, field.Width-8, font, weight), field, gfx.TextStyle{Size: font, Weight: weight, Color: ink})
		if editable {
			canvas.HitWithOptions(langID, field, state.local("代码语言：", "Code language: ")+language, gfx.HitOptions{Role: gfx.RoleButton, Expandable: true, Expanded: active && state.codeBlock.languageInput != nil})
		}
		if active {
			anchor = field
		}
	}
	state.paintTechnicalViewportControls(canvas, theme, palette, clip)
	state.paintCodeLanguagePopover(canvas, theme, palette, anchor, clip)
}

func (state *model) codeWasCopied(canvas *gfx.Canvas, index int, source string) bool {
	feedback := &state.codeCopy
	if feedback.documentID != state.session.Current().ID || feedback.copiedBlockIndex != index || feedback.source != source {
		return false
	}
	now := canvas.Now()
	if feedback.expires == 0 {
		feedback.expires = now + toastDuration
	}
	if now >= feedback.expires {
		*feedback = codeCopyFeedback{}
		return false
	}
	canvas.RequestFrameIn(feedback.expires - now)
	return true
}

func (state *model) codeLanguageName(tag string) string {
	if tag == "" || workspace.NormalizeCodeLanguage(tag) == "plaintext" {
		return state.local("纯文本", "Plain text")
	}
	return workspace.CodeLanguageDisplayName(tag)
}

func (state *model) paintCodeLanguagePopover(canvas *gfx.Canvas, theme ui.Theme, palette colors, anchor, clip ui.Rect) {
	code := &state.codeBlock
	if code.languageInput == nil || clip.Height < codeLanguageSearchHeight || clip.Width < 16 {
		return
	}
	options := state.codeBlock.fenceLanguageSuggestions()
	const gap = 5
	width := min(float32(248), clip.Width-2*gap)
	below := max(clip.Y+gap, min(anchor.Y+anchor.Height+gap, clip.Y+clip.Height-gap))
	above := max(clip.Y+gap, min(anchor.Y-gap, clip.Y+clip.Height-gap))
	wanted := float32(codeLanguageSearchHeight + min(len(options), codeLanguageMaxRows)*codeLanguageRowHeight + gap)
	belowRoom, aboveRoom := clip.Y+clip.Height-gap-below, above-clip.Y-gap
	room := belowRoom
	showAbove := wanted > belowRoom && aboveRoom > belowRoom
	if showAbove {
		room = aboveRoom
	}
	box := ui.Rect{X: min(max(clip.X+gap, anchor.X), clip.X+clip.Width-width-gap), Y: below, Width: width, Height: min(wanted, room)}
	if showAbove {
		box.Y = above - box.Height
	}
	if box.Height < codeLanguageSearchHeight+gap {
		box.Y, box.Height = clip.Y+gap, min(wanted, clip.Height-2*gap)
	}
	code.languagePopover = box
	canvas.PushLayer(layerInlinePopover)
	defer canvas.PopLayer()
	canvas.HitWithOptions(codeLanguageBackdropID, clip, "", gfx.HitOptions{SkipFocus: true})
	paintPopoverSurface(canvas, palette, box)
	field := ui.Rect{X: box.X + gap, Y: box.Y + gap, Width: box.Width - 2*gap, Height: codeLanguageSearchHeight - 2*gap}
	theme.Metrics.FontSizeM = palette.textSize(12)
	components.PaintInput(canvas, theme, field, components.InputSnapshot{ID: codeLanguageInputID, Label: state.local("代码语言", "Code language"), Value: code.languageInput.String(), Placeholder: state.local("搜索 48+ 种语言…", "Search 48+ languages…"), Focused: canvas.Focused() == codeLanguageInputID, PlatformEditing: true, NavigationKeys: true})
	list := ui.Rect{X: field.X, Y: box.Y + codeLanguageSearchHeight, Width: field.Width, Height: max(0, box.Height-codeLanguageSearchHeight-gap)}
	code.suggestionViewport = list
	if list.Height == 0 || len(options) == 0 {
		return
	}
	extent := float32(len(options) * codeLanguageRowHeight)
	code.suggestionScroll = min(code.suggestionScroll, max(0, extent-list.Height))
	current := workspace.NormalizeCodeLanguage(markdownedit.FenceLanguage(code.block.Code.Info))
	if current == "" {
		current = "plaintext"
	}
	canvas.Clip(list)
	for index := int(code.suggestionScroll / codeLanguageRowHeight); index < len(options); index++ {
		bounds := ui.Rect{X: list.X, Y: list.Y + float32(index*codeLanguageRowHeight) - code.suggestionScroll, Width: list.Width - 7, Height: codeLanguageRowHeight}
		if bounds.Y >= list.Y+list.Height {
			break
		}
		option := options[index]
		id := codeLanguageSuggestions.At(index)
		selected := index == code.selectedSuggestion
		if selected {
			canvas.Rounded(bounds, radiusSM, palette.selected)
		} else if canvas.Hovered() == id || canvas.Focused() == id {
			canvas.Rounded(bounds, radiusSM, palette.hover)
		}
		name := state.codeLanguageName(option)
		ink := palette.ink
		if selected {
			ink = palette.accent
		}
		canvas.Label(ellipsize(canvas, name, bounds.Width-40, palette.textSize(12)), bounds.Inset(gfx.Insets{Left: 9, Right: 28}), gfx.TextStyle{Size: palette.textSize(12), Color: ink})
		if option == current {
			canvas.DrawIcon(icons.Check, ui.Rect{X: bounds.X + bounds.Width - 22, Y: bounds.Y + (bounds.Height-13)/2, Width: 13, Height: 13}, palette.accent)
		}
		canvas.HitWithOptions(id, bounds, name, gfx.HitOptions{Role: gfx.RoleOption, Selected: option == current, SkipFocus: true})
	}
	canvas.Unclip()
	if extent > list.Height {
		thumb := max(14, list.Height*list.Height/extent)
		top := list.Y + (list.Height-thumb)*code.suggestionScroll/(extent-list.Height)
		canvas.Rounded(ui.Rect{X: list.X + list.Width - 4, Y: top, Width: 3, Height: thumb}, 1.5, palette.scrollbar)
	}
}

func paintCodeHeaderButton(canvas *gfx.Canvas, palette colors, id gfx.ID, bounds ui.Rect, value, label string, icon gfx.Icon, toggle, highlighted, quiet bool) {
	ink, role := palette.inkSecondary, gfx.RoleButton
	if quiet {
		ink = palette.muted
	}
	if toggle {
		role = gfx.RoleCheckbox
	}
	if highlighted {
		ink = palette.accent
		if toggle {
			canvas.Rounded(bounds, radiusSM, palette.selected)
		}
	} else if canvas.Hovered() == id || canvas.Focused() == id {
		canvas.Rounded(bounds, radiusSM, palette.hover)
		ink = palette.ink
	}
	if len(icon.Commands) > 0 && value == "" {
		const iconSize = float32(14)
		canvas.DrawIcon(icon, ui.Rect{
			X:      bounds.X + (bounds.Width-iconSize)/2,
			Y:      bounds.Y + (bounds.Height-iconSize)/2,
			Width:  iconSize,
			Height: iconSize,
		}, ink)
	} else {
		canvas.LabelCenter(value, bounds, gfx.TextStyle{Size: palette.textSize(11.5), Weight: gfx.WeightMedium, Color: ink})
	}
	canvas.HitWithOptions(id, bounds, label, gfx.HitOptions{Role: role, Checked: toggle && highlighted, Hint: label})
}

func (state *model) onCodeLanguageKey(event gfx.KeyEvent) gfx.EventResult {
	if state.codeBlock.languageInput == nil || event.Release || event.Modifiers != 0 {
		return gfx.EventResult{}
	}
	if event.Key == gfx.KeyEscape {
		return state.finishCodeLanguage(false)
	}
	if event.Target != codeLanguageInputID {
		return gfx.EventResult{}
	}
	switch event.Key {
	case gfx.KeyEnter:
		return state.finishCodeLanguage(true)
	case gfx.KeyUp, gfx.KeyDown:
		code := &state.codeBlock
		if _, composing := code.languageInput.Composition(); composing {
			return gfx.EventResult{}
		}
		if options := state.codeBlock.fenceLanguageSuggestions(); len(options) > 0 {
			step := 1
			if event.Key == gfx.KeyUp {
				step = -1
			}
			code.selectedSuggestion = max(0, min(len(options)-1, code.selectedSuggestion+step))
			top := float32(code.selectedSuggestion * codeLanguageRowHeight)
			code.suggestionScroll = min(top, max(code.suggestionScroll, top+codeLanguageRowHeight-code.suggestionViewport.Height))
		}
		return gfx.EventResult{Handled: true, Repaint: true, Focus: codeLanguageInputID}
	}
	return gfx.EventResult{}
}

func (state *model) onCodeLanguagePointer(event gfx.PointerEvent) gfx.EventResult {
	if state.codeBlock.languageInput == nil || event.Kind != gfx.PointerDown && event.Kind != gfx.PointerUp {
		return gfx.EventResult{}
	}
	if event.Target == codeLanguageInputID {
		return gfx.EventResult{}
	}
	if event.Kind == gfx.PointerDown {
		return gfx.EventResult{Handled: true, Focus: codeLanguageInputID}
	}
	if _, option := event.Target.In(codeLanguageSuggestions); option && event.Button == gfx.PointerButtonPrimary {
		return state.onCodeControl(event.Target)
	}
	if !contains(state.codeBlock.languagePopover, ui.Point{X: event.X, Y: event.Y}) {
		return state.finishCodeLanguage(false)
	}
	return gfx.EventResult{Handled: true, Focus: codeLanguageInputID}
}

func (state *codeBlockEditor) scrollCodeLanguage(event gfx.ScrollEvent) gfx.EventResult {
	code := state
	if code.languageInput == nil {
		return gfx.EventResult{}
	}
	if !contains(code.languagePopover, ui.Point{X: event.X, Y: event.Y}) {
		return gfx.EventResult{Handled: true}
	}
	maximum := max(0, float32(len(state.fenceLanguageSuggestions())*codeLanguageRowHeight)-code.suggestionViewport.Height)
	next := max(0, min(code.suggestionScroll+event.StepY(codeLanguageRowHeight), maximum))
	changed := next != code.suggestionScroll
	code.suggestionScroll = next
	return gfx.EventResult{Handled: true, Repaint: changed}
}

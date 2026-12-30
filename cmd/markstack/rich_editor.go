package main

import (
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"markstack/internal/markdownview"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

type renderedEditor struct {
	pair              *pendingPair
	remainingCloser   string
	markers           *renderedMarkerView
	markerCache       renderedMarkerCache
	revealState       renderedRevealState
	commandSnapshot   *markdownedit.Snapshot
	active            bool
	virtual           bool
	virtualBlock      renderedVirtualBlock
	index             int
	sourceIndex       int
	documentID        int
	source            string
	block             markdownedit.Block
	input             *text.Editor
	textInput         vivaapp.TextInput
	rect              ui.Rect
	clickX            float32
	clickY            float32
	placeCaret        bool
	caretState        renderedCaretState
	typed             bool
	wrapped           bool
	wrapCanvas        *gfx.Canvas
	wrapSize          float32
	wrapWidth         float32
	face              gfx.FontFace
	codeFace          gfx.MonoFace
	codeFontSize      float32
	wrapCache         renderedWrapCache
	caretByte         int
	linkTail          renderedLinkTail
	preview           *previewView
	compositionStart  text.Range
	imeState          renderedIMEState
	followKey         renderedCaretFollowKey
	locatorCache      renderedLocatorCache
	liveSuppress      bool
	liveSuppressBlock int
	liveSuppressCaret int
}

// Scroll offset is deliberately excluded: only editing or reflow should reveal the caret.
type renderedCaretFollowKey struct {
	selection               text.Range
	content                 string
	upstream                bool
	viewport                ui.Rect
	width, size, lineHeight float32
	face                    gfx.FontFace
}

func (rich *renderedEditor) replaceVisible(value string) ([]byte, error) {
	if rich.linkTail.outside {
		if rich.linkTail.continueSourceEnd > 0 {
			return markdownedit.ReplaceAfterLinkAt([]byte(rich.source), rich.block, value,
				byteOffsetOfRune(rich.block.Visible, rich.linkTail.continueCaret), rich.linkTail.continueSourceEnd)
		}
		return markdownedit.ReplaceAfterStandaloneLink([]byte(rich.source), rich.block, value)
	}
	return markdownedit.Replace([]byte(rich.source), rich.block, value)
}

func (state *model) activateRendered(index int) gfx.EventResult {
	return state.activateRenderedBlock(index, nil, nil)
}

func (state *model) activateRenderedBlock(index int, blocks []markdownedit.Block, mapping []int) gfx.EventResult {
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
	if !(activeSurfaceController{state: state}).ActivateExclusive(surfaceRich) {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	docText := current.Text()
	if mapping == nil {
		if state.preview.documentID == current.ID && state.preview.source == docText && len(state.preview.sourceBlocks) > 0 {
			blocks, mapping = state.preview.sourceBlocks, state.preview.mapping
		} else {
			blocks = markdownedit.Parse([]byte(docText))
		}
		if len(mapping) != len(state.parsed.Blocks) {
			mapping = markdownview.Mapping(&state.parsed, blocks)
		}
	}
	state.chrome.headingMenuOpen = false
	state.chrome.linkOpen = false
	if mapping[index] < 0 {
		state.deactivateRenderedView(current)
		state.rich.virtualBlock.emptyTarget = nil
		state.revealSourceLocation(state.parsed.Blocks[index].Start, state.parsed.Blocks[index].Start, "此块的语法暂不支持排版编辑，原文可在此查看")
		state.focusRequest = renderedModeID
		return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedModeID}
	}
	block := blocks[mapping[index]]
	prevLocator, snap := state.rich.locatorCache, state.rich.commandSnapshot
	state.rich = renderedEditor{
		active: true, index: index, sourceIndex: mapping[index], documentID: current.ID, source: docText,
		block: block, input: text.NewEditor(block.Visible),
	}
	if prevLocator.locatorFor(current.ID, docText) != nil {
		state.rich.locatorCache = prevLocator
	}
	if snap != nil && bytesEqualString(snap.Source, docText) {
		state.rich.commandSnapshot = snap
	} else if snap := state.preview.sourceSnapshot; snap != nil && state.preview.documentID == current.ID && bytesEqualString(snap.Source, docText) {
		state.rich.commandSnapshot = snap
	}
	state.rich.input.MoveTo(utf8.RuneCountInString(block.Visible), false)
	return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
}

func (state *model) openVirtualParagraph(index, position int) bool {
	target := &markdownview.VirtualBlock{Kind: markdownedit.Paragraph, Start: position, End: position}
	if !state.restoreRenderedStructureView(index, 0, target) {
		return false
	}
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
		if index := markdownview.Mapping(&state.parsed, blocks)[last]; index >= 0 {
			block := blocks[index]
			if block.Kind == markdownedit.Paragraph && block.Editable && !block.IsCard() {
				state.historyReveal = true
				return state.activateRendered(last)
			}
		}
	}
	return state.openParagraphAfter(state.formatContext(), len(strings.TrimRight(source, "\r\n")), count)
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
	beforeSel := text.Range{Start: utf8.RuneCountInString(before[:start]), End: utf8.RuneCountInString(before[:endBefore])}
	at := utf8.RuneCountInString(after[:endAfter])
	return current.ApplyPatches([]session.Patch{{Start: start, End: endBefore, Text: after[start:endAfter]}}, beforeSel, text.Range{Start: at, End: at})
}

func (state *model) insertRenderedNewline() gfx.EventResult {
	if result, handled := state.splitRenderedCommand(); handled {
		return result
	}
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
			rich.imeState.pendingCross = true
			rich.imeState.crossStart = byteOffsetOfRune(rich.block.Visible, min(selection.Start, selection.End))
			rich.imeState.crossEnd = byteOffsetOfRune(rich.block.Visible, max(selection.Start, selection.End))
		}
		rich.input.Insert("\n")
		state.syncRendered(current)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
	}
	if sel, ok := state.markdownCommandSelection(vivaapp.TextEvent{}); ok {
		return applyMarkdownCommandWithSelection(state, sel, command.Split([]byte(current.Text()), sel, current.Newline()), false)
	}
	state.explainMarkdownRawBlock(state.rich.block.Start, state.rich.block.End)
	return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
}

func (state *model) mergeRenderedParagraph() gfx.EventResult {
	if result, handled := state.mergeRenderedCommand(); handled {
		return result
	}
	return gfx.EventResult{}
}

func (rich *renderedEditor) refreshVirtualBlock() {
	kind := rich.block.Kind
	rich.block = markdownedit.Block{Kind: kind, Visible: rich.input.String()}
	if rich.virtualBlock.literal || rich.block.Visible == "" && kind != markdownedit.ListItem {
		return
	}
	for index, block := range markdownedit.Parse([]byte(rich.source)) {
		if matched, ok := markdownedit.MatchVirtualBlock(block, kind, rich.virtualBlock.start, rich.block.Visible); ok {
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
	next, ok := markdownedit.RemovableRenderedParagraph(rich.source, rich.block, rich.sourceIndex)
	if !ok {
		return false
	}
	if err := state.applyRenderedTyping(current, rich.source, rich.block, string(next)); err != nil {
		state.message = err.Error()
		return false
	}
	rich.virtual = true
	rich.virtualBlock.start, rich.virtualBlock.end = rich.block.Start, rich.block.End
	rich.virtualBlock.suffix = ""
	rich.imeState.pendingCross = false
	rich.typed = true
	rich.source, rich.virtualBlock.end = current.Text(), rich.virtualBlock.start
	rich.block = markdownedit.Block{Kind: markdownedit.Paragraph}
	state.rememberCurrentView(false)
	state.focusRequest = richInputID
	state.invalidator.Invalidate()
	return true
}

func virtualBlockSource(rich *renderedEditor, value string) ([]byte, error) {
	if rich.virtualBlock.start < 0 || rich.virtualBlock.end > len(rich.source) || rich.virtualBlock.start > rich.virtualBlock.end || rich.virtualBlock.end-rich.virtualBlock.start < len(rich.virtualBlock.suffix) || !strings.HasSuffix(rich.source[rich.virtualBlock.start:rich.virtualBlock.end], rich.virtualBlock.suffix) {
		return nil, markdownedit.ErrStaleBlock
	}
	if rich.virtualBlock.literal {
		return []byte(rich.source[:rich.virtualBlock.start] + markdownedit.LiteralMarkdown(value) + rich.virtualBlock.suffix + rich.source[rich.virtualBlock.end:]), nil
	}
	next := []byte(rich.source[:rich.virtualBlock.start] + value + rich.virtualBlock.suffix + rich.source[rich.virtualBlock.end:])
	if value == "" {
		return next, nil
	}
	for _, block := range markdownedit.Parse(next) {
		if _, ok := markdownedit.MatchVirtualBlock(block, rich.block.Kind, rich.virtualBlock.start, value); ok {
			return next, nil
		}
	}
	return nil, markdownedit.ErrReadOnlyBlock
}

func (rich *renderedEditor) virtualListRow(parsed *markdown.Document) bool {
	// Marked text belongs to the empty source row. Using the live input
	// here would insert a second paragraph until the IME commits.
	return rich.active && rich.virtual && rich.block.Kind == markdownedit.ListItem && rich.block.Visible == "" &&
		rich.index >= 0 && rich.index < len(parsed.Blocks) && parsed.Blocks[rich.index].Kind == markdown.Item &&
		markdownview.Plain(parsed, rich.index) == ""
}

func syncPendingRenderedForSelection(state *model) {
	current := state.session.Current()
	rich := &state.rich
	if current == nil || !rich.active || rich.input == nil || rich.revealState.live != nil {
		return
	}
	if rich.revealState.active == nil && rich.documentID == current.ID && rich.source == current.Text() && !rich.imeState.pendingCross && rich.input.String() != rich.block.Visible {
		if _, composing := rich.input.Composition(); !composing {
			var err error
			if rich.virtual {
				_, err = virtualBlockSource(rich, rich.input.String())
			} else {
				_, err = rich.replaceVisible(rich.input.String())
			}
			if err == nil {
				sel := rich.input.Selection()
				backward := rich.input.Caret() == sel.Start
				state.syncRendered(current)
				if state.rich.active && state.rich.input != nil {
					restoreRenderedInputSelection(state.rich.input, sel, backward)
				}
			}
		}
	}
	state.prepareInlineShortcut()
}

func tryRenderedSelectionSmartWrap(state *model, event vivaapp.TextEvent) (vivaapp.TextState, bool) {
	current := state.session.Current()
	rich := &state.rich
	if current == nil || current.ReadOnly() || current.Kind != workspace.MarkdownKind ||
		state.mode != renderedMode || !rich.active || rich.input == nil ||
		rich.block.IsCard() || rich.virtualBlock.literal || state.slash.documentID != 0 || event.Kind == vivaapp.TextInsert && state.preferences.DisableSelectionWrap {
		return vivaapp.TextState{}, false
	}
	if _, composing := rich.input.Composition(); composing || !state.pendingFormatCompositionFocus().IsZero() {
		return vivaapp.TextState{}, false
	}
	if event.Kind != vivaapp.TextInsert && event.Kind != vivaapp.TextPaste {
		return vivaapp.TextState{}, false
	}
	sel := rich.input.Selection()
	if event.HasReplacement && (event.Replacement.Start != sel.Start || event.Replacement.End != sel.End) {
		return vivaapp.TextState{}, false
	}
	if sel.Start == sel.End {
		return vivaapp.TextState{}, false
	}
	if rich.revealState.active != nil {
		if rich.input.String() != rich.revealState.active.Value {
			return vivaapp.TextState{}, false
		}
		mapped := revealSelection(rich.revealState.active, rich.input)
		if min(mapped.Anchor, mapped.Head) < rich.block.Start || max(mapped.Anchor, mapped.Head) > rich.block.End {
			return vivaapp.TextState{}, false
		}
	}
	lo, hi := min(sel.Start, sel.End), max(sel.Start, sel.End)
	val := rich.input.String()
	loByte, hiByte := byteOffsetOfRune(val, lo), byteOffsetOfRune(val, hi)
	if loByte < 0 || hiByte > len(val) || loByte >= hiByte {
		return vivaapp.TextState{}, false
	}
	selected := val[loByte:hiByte]
	if strings.TrimSpace(selected) == "" || strings.ContainsAny(selected, "\r\n") {
		return vivaapp.TextState{}, false
	}

	switch event.Kind {
	case vivaapp.TextInsert:
		var wrapCmd formatCommand
		switch event.Text {
		case "*":
			wrapCmd = cmdItalic
		case "`":
			wrapCmd = cmdInlineCode
		case "~":
			wrapCmd = cmdStrike
		case "=":
			wrapCmd = cmdHighlight
		default:
			return vivaapp.TextState{}, false
		}
		syncPendingRenderedForSelection(state)
		if !state.rich.active || state.rich.input == nil || state.rich.input.Selection().Start == state.rich.input.Selection().End {
			return vivaapp.TextState{}, false
		}
		beforeSource := current.Text()
		prevMessage := state.message
		if !state.runRenderedInline(wrapCmd) || current.Text() == beforeSource {
			state.message = prevMessage
			return vivaapp.TextState{}, false
		}
		state.refreshInlineReveal()
		next := renderedInputState(state.rich.input)
		next.Redraw = true
		return next, true

	case vivaapp.TextPaste:
		normalizedURL := markdownedit.PastedWebAddress(strings.TrimSpace(event.Text))
		if normalizedURL == "" {
			return vivaapp.TextState{}, false
		}
		syncPendingRenderedForSelection(state)
		if !state.rich.active || state.rich.input == nil || state.rich.input.Selection().Start == state.rich.input.Selection().End {
			return vivaapp.TextState{}, false
		}
		srcSel, ok := state.renderedInlineSelection(false)
		if !ok || srcSel.Anchor == srcSel.Head {
			return vivaapp.TextState{}, false
		}
		beforeSource := current.Text()
		res := command.SetLink([]byte(beforeSource), srcSel, normalizedURL, current.Newline())
		if res.Err != nil {
			return vivaapp.TextState{}, false
		}
		if len(res.Patches) == 0 {
			next := renderedInputState(state.rich.input)
			next.Redraw = true
			return next, true
		}
		prevMessage := state.message
		state.commitRenderedInline(srcSel, res, true)
		if current.Text() == beforeSource {
			state.message = prevMessage
			return vivaapp.TextState{}, false
		}
		state.refreshInlineReveal()
		next := renderedInputState(state.rich.input)
		next.Redraw = true
		return next, true
	}
	return vivaapp.TextState{}, false
}

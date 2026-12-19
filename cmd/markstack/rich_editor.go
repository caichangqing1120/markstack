package main

import (
	"markstack/internal/editing"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

type renderedEditor struct {
	pair             *pendingPair
	remainingCloser  string
	markers          *renderedMarkerView
	markerCache      renderedMarkerCache
	revealState      renderedRevealState
	commandSnapshot  *markdownedit.Snapshot
	active           bool
	virtual          bool
	virtualBlock     renderedVirtualBlock
	index            int
	sourceIndex      int
	documentID       int
	source           string
	block            markdownedit.Block
	input            *text.Editor
	textInput        app.TextInput
	rect             ui.Rect
	clickX           float32
	clickY           float32
	placeCaret       bool
	caretState       renderedCaretState
	typed            bool
	wrapped          bool
	wrapCanvas       *gfx.Canvas
	wrapSize         float32
	wrapWidth        float32
	face             gfx.FontFace
	codeFace         gfx.MonoFace
	codeFontSize     float32
	wrapCache        renderedWrapCache
	caretByte        int
	linkTail         renderedLinkTail
	preview          *previewView
	compositionStart text.Range
	imeState         renderedIMEState
	followKey        renderedCaretFollowKey
	locatorCache     renderedLocatorCache
}

type renderedLocatorCache struct {
	documentID int
	source     string
	locator    *markdownedit.Locator
	builds     uint64
}

// readOnlyLocator returns a cached read-only Locator for unchanged (documentID, source).
// Callers MUST treat the returned Locator as immutable and MUST NOT call Locator.Shift on it.
func (rich *renderedEditor) readOnlyLocator(documentID int, source string) *markdownedit.Locator {
	if rich != nil && rich.locatorCache.locator != nil &&
		rich.locatorCache.documentID == documentID &&
		rich.locatorCache.source == source {
		return rich.locatorCache.locator
	}
	locator := markdownedit.NewLocator([]byte(source))
	if rich != nil {
		rich.locatorCache = renderedLocatorCache{
			documentID: documentID,
			source:     source,
			locator:    locator,
			builds:     rich.locatorCache.builds + 1,
		}
	}
	return locator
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
	if !state.flushCardDraft() {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	state.codeBlock = codeBlockEditor{}
	state.table = tableEditor{}
	state.chrome.headingMenuOpen = false
	state.chrome.linkOpen = false
	docText := current.Text()
	var blocks []markdownedit.Block
	var mapping []int
	if state.preview.source == docText && len(state.preview.sourceBlocks) > 0 {
		blocks = state.preview.sourceBlocks
		if len(state.preview.mapping) == len(state.parsed.Blocks) {
			mapping = state.preview.mapping
		} else {
			mapping = renderedMapping(&state.parsed, blocks)
		}
	} else {
		blocks = markdownedit.Parse([]byte(docText))
		mapping = renderedMapping(&state.parsed, blocks)
	}
	if mapping[index] < 0 {
		state.deactivateRenderedView(current)
		state.rich.virtualBlock.emptyTarget = nil
		state.revealSourceLocation(state.parsed.Blocks[index].Start, state.parsed.Blocks[index].Start, "此块的语法暂不支持排版编辑，原文可在此查看")
		state.focusRequest = renderedModeID
		return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedModeID}
	}
	state.sourceLocation.clearIfClean(&state.sourceLocation)
	block := blocks[mapping[index]]
	state.selection = renderedSelection{}
	prevLocator := state.rich.locatorCache
	state.rich = renderedEditor{
		active: true, index: index, sourceIndex: mapping[index], documentID: current.ID, source: docText,
		block: block, input: text.NewEditor(block.Visible),
	}
	if prevLocator.locator != nil && prevLocator.documentID == current.ID && prevLocator.source == docText {
		state.rich.locatorCache = prevLocator
	}
	if snap := state.preview.sourceSnapshot; snap != nil && state.preview.documentID == current.ID && bytesEqualString(snap.Source, docText) {
		state.rich.commandSnapshot = snap
	}
	state.rich.input.MoveTo(utf8.RuneCountInString(block.Visible), false)
	return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
}

func (state *model) openVirtualParagraph(index, position int) bool {
	target := &renderedVirtualState{kind: markdownedit.Paragraph, start: position, end: position}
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
		if index := renderedMapping(&state.parsed, blocks)[last]; index >= 0 {
			block := blocks[index]
			if block.Kind == markdownedit.Paragraph && block.Editable && !block.IsCard() {
				state.historyReveal = true
				return state.activateRendered(last)
			}
		}
	}
	return state.openParagraphAfter(state.formatContext(), len(strings.TrimRight(source, "\r\n")), count)
}

func renderedPlain(document *markdown.Document, index int) string {
	block := &document.Blocks[index]
	if block.Kind == markdown.Code || markdownCard(block) {
		return block.Text
	}
	var visible strings.Builder
	if block.Kind == markdown.Table {
		for cellIndex, cell := range document.Cells(block) {
			if cellIndex > 0 {
				if cellIndex%block.Columns == 0 {
					visible.WriteByte('\n')
				} else {
					visible.WriteByte('\t')
				}
			}
			for _, span := range document.CellSpans(cell) {
				visible.WriteString(span.Text)
			}
		}
		return visible.String()
	}
	for _, span := range document.Spans(block) {
		visible.WriteString(span.Text)
	}
	return visible.String()
}

func renderedTasks(document *markdown.Document, blocks []markdownedit.Block, visit func(int, markdownedit.Block)) {
	index := 0
	for _, block := range blocks {
		if block.List == nil || !block.Task {
			continue
		}
		for index < len(document.Blocks) && document.Blocks[index].Start < block.List.Line {
			index++
		}
		if index < len(document.Blocks) && document.Blocks[index].Start == block.List.Line && document.Blocks[index].Kind == markdown.Item {
			visit(index, block)
		}
	}
}

func normalizeRenderedTasks(document *markdown.Document, blocks []markdownedit.Block) {
	renderedTasks(document, blocks, func(index int, block markdownedit.Block) {
		spans := document.Spans(&document.Blocks[index])
		if len(spans) > 0 && len(spans[0].Text) >= 3 && spans[0].Text[0] == '[' && spans[0].Text[2] == ']' && strings.ContainsRune(" xX", rune(spans[0].Text[1])) {
			spans[0].Text = strings.TrimLeft(spans[0].Text[3:], " \t")
		}
	})
}

// Use source identity first. Content is only a compatibility fallback for
// renderer spans whose source extent is unavailable.
func renderedMapping(document *markdown.Document, blocks []markdownedit.Block) []int {
	mapping := make([]int, len(document.Blocks))
	cursor := 0
	for index, rendered := range document.Blocks {
		mapping[index] = -1
		// A projection may split one source extent across several render blocks.
		// Only discard source blocks wholly to the left, never scan candidates
		// away as a side effect of matching (or failing to match) this block.
		for cursor < len(blocks) && blocks[cursor].End <= rendered.Start {
			cursor++
		}
		best, extent := -1, int(^uint(0)>>1)
		for j := cursor; j < len(blocks); j++ {
			block := blocks[j]
			if block.Start > rendered.End {
				break
			}
			if !block.Editable {
				continue
			}
			if rendered.End > rendered.Start && block.Start >= rendered.Start && block.End <= rendered.End && block.End-block.Start < extent {
				best, extent = j, block.End-block.Start
			}
		}
		if best < 0 {
			for j := cursor; j < len(blocks); j++ {
				if blocks[j].Start > rendered.End {
					break
				}
				if blocks[j].Editable && renderedMatches(document, index, blocks[j]) {
					best = j
					break
				}
			}
		}
		if best >= 0 {
			mapping[index] = best
		}
	}
	return mapping
}

func renderedMatches(document *markdown.Document, index int, block markdownedit.Block) bool {
	rendered := &document.Blocks[index]
	plain := strings.TrimRight(block.Visible, " ")
	if block.Start < rendered.Start || block.End > rendered.End && block.End-len(block.Visible)+len(plain) > rendered.End {
		return false
	}
	switch block.Kind {
	case markdownedit.FrontMatter:
		return rendered.Info == metadataCardInfo && rendered.Text == block.Visible
	case markdownedit.Callout:
		return strings.HasPrefix(rendered.Info, calloutCardInfo) && rendered.Text == block.Visible
	case markdownedit.Heading:
		if rendered.Kind != markdown.Heading {
			return false
		}
	case markdownedit.Paragraph, markdownedit.Quote:
		if rendered.Kind != markdown.Paragraph || (block.Kind == markdownedit.Quote) != (rendered.Quote > 0) {
			return false
		}
	case markdownedit.ListItem:
		if rendered.Kind != markdown.Item {
			return false
		}
	default:
		return false
	}
	var visible strings.Builder
	for _, span := range document.Spans(rendered) {
		visible.WriteString(span.Text)
	}
	return visible.String() == block.Visible || visible.String() == plain
}

func (state *model) syncRendered(current *session.Document) {
	rich := &state.rich
	if !rich.active || rich.documentID != current.ID || rich.input == nil {
		return
	}
	if current.Text() != rich.source {
		state.rich = renderedEditor{}
		return
	}
	if _, composing := rich.input.Composition(); composing || rich.revealState.active != nil || rich.input.String() == rich.block.Visible && !rich.imeState.pendingCross {
		return
	}
	rich.caretState.inlineExit = 0
	replacement := rich.input.String()
	if rich.virtualBlock.literal {
		state.syncM2Literal(min(rich.input.Caret(), utf8.RuneCountInString(rich.block.Visible)))
		return
	}
	if rich.virtual && rich.block.Kind == markdownedit.Quote {
		sel := editing.TextSelection(rich.virtualBlock.start, rich.virtualBlock.end-len(rich.virtualBlock.suffix))
		applyMarkdownCommandWithSelection(state, sel, command.InsertText([]byte(rich.source), sel, replacement, current.Newline()), false)
		return
	}
	if rich.virtual {
		next, err := virtualBlockSource(rich, replacement)
		if err != nil {
			state.refuseRenderedInput(rich.block.Visible, replacement)
			return
		}
		before := rich.source
		if err := state.applyRenderedTyping(current, before, rich.block, string(next)); err != nil {
			state.message = err.Error()
			return
		}
		if current.Text() != string(next) {
			state.message = state.local("无法同步新段落；原文未改变", "Could not sync the new paragraph; the source is unchanged")
			return
		}
		if before == current.Text() {
			rich.imeState.pendingCross = false
			return
		}

		rich.virtualBlock.end = rich.virtualBlock.start + len(replacement) + len(rich.virtualBlock.suffix)
		rich.typed = true
		rich.source = current.Text()

		rich.refreshVirtualBlock()
		rich.imeState.pendingCross = false
		state.rememberCurrentView(false)
		state.message = ""
		return
	}
	previous := rich.block
	var (
		next           []byte
		directPatch    session.Patch
		hasDirectPatch bool
		err            error
	)
	if rich.linkTail.outside {
		next, err = rich.replaceVisible(replacement)
	} else if rich.imeState.pendingCross {
		end := len(replacement) - (len(previous.Visible) - rich.imeState.crossEnd)
		if end < rich.imeState.crossStart || !strings.HasPrefix(replacement, previous.Visible[:rich.imeState.crossStart]) || !strings.HasSuffix(replacement, previous.Visible[rich.imeState.crossEnd:]) {
			err = markdownedit.ErrReadOnlyBlock
		} else {
			next, err = markdownedit.ReplaceSelection([]byte(rich.source), previous, rich.imeState.crossStart, rich.imeState.crossEnd, replacement[rich.imeState.crossStart:end])
		}
	} else {
		next, directPatch, hasDirectPatch, err = state.commandOrdinaryReplacementWithPatch(rich.source, previous, replacement)
	}
	if err != nil {
		rich.imeState.pendingCross = false
		rich.linkTail.outside = false
		rich.linkTail.continueSourceEnd = 0
		if previous.IsCard() {
			state.message = state.local("无效卡片草稿，尚未保存（Esc 放弃）", "Invalid card draft, not saved (Esc to discard)")
			return
		}
		state.refuseRenderedInput(previous.Visible, replacement)
		return
	}
	if hasDirectPatch {
		err = state.applyRenderedTypingPatch(current, directPatch)
	} else {
		err = state.applyRenderedTyping(current, rich.source, previous, string(next))
	}
	if err != nil {
		state.message = err.Error()
		return
	}

	rich.linkTail.outside = false
	rich.linkTail.continueSourceEnd = 0
	rich.typed = true
	rich.source = current.Text()
	blocks := []markdownedit.Block(nil)
	if rich.commandSnapshot != nil && bytesEqualString(rich.commandSnapshot.Source, rich.source) {
		blocks = rich.commandSnapshot.Blocks
	} else {
		blocks = markdownedit.Parse([]byte(rich.source))
	}
	if rich.sourceIndex >= len(blocks) || blocks[rich.sourceIndex].Visible != replacement || !blocks[rich.sourceIndex].Editable {
		state.rich = renderedEditor{}
		return
	}
	rich.block = blocks[rich.sourceIndex]
	rich.imeState.pendingCross = false
	state.rememberCurrentView(false)
	state.message = ""
}

func (state *model) refuseRenderedInput(previous, replacement string) {
	rich := &state.rich
	oldRunes, newRunes := []rune(previous), []rune(replacement)
	start := 0
	for start < len(oldRunes) && start < len(newRunes) && oldRunes[start] == newRunes[start] {
		start++
	}
	oldEnd, newEnd := len(oldRunes), len(newRunes)
	for oldEnd > start && newEnd > start && oldRunes[oldEnd-1] == newRunes[newEnd-1] {
		oldEnd--
		newEnd--
	}
	caret := rich.input.Caret()
	if caret >= newEnd {
		caret += oldEnd - newEnd
	} else if caret > start {
		caret = start
	}
	rich.input = text.NewEditor(previous)
	rich.input.MoveTo(caret, false)
	rich.imeState.pendingCross = false
	if sel, ok := state.markdownCommandSelection(app.TextEvent{}); ok {
		from, to := byteOffsetOfRune(previous, start), byteOffsetOfRune(previous, oldEnd)
		locator := rich.readOnlyLocator(rich.documentID, rich.source)
		if i := locator.BlockAt(rich.block.Start); i >= 0 {
			sel = editing.TextSelection(locator.VisibleToSource(i, from), locator.VisibleToSourceUpstream(i, to))
			r := command.InsertText([]byte(rich.source), sel, string(newRunes[start:newEnd]), state.session.Current().Newline())
			r = state.rich.validateRenderedReplacement(r, replacement)
			if r.Err == nil {
				applyMarkdownCommandWithSelection(state, sel, r, false)
				return
			}
			state.message = state.commandErrorText(r.Err)
		}
	}
	state.focusRequest = richInputID
	state.invalidator.Invalidate()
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
	if sel, ok := state.markdownCommandSelection(app.TextEvent{}); ok {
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
		if matched, ok := matchVirtualBlock(block, kind, rich.virtualBlock.start, rich.block.Visible); ok {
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
	next, ok := removableRenderedParagraph(rich.source, rich.block, rich.sourceIndex)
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

func removableRenderedParagraph(source string, block markdownedit.Block, sourceIndex int) ([]byte, bool) {
	if block.Kind != markdownedit.Paragraph || block.Start < 0 || block.End > len(source) ||
		source[block.Start:block.End] != block.Visible {
		return nil, false
	}
	next, err := markdownedit.PatchRaw([]byte(source), block, "")
	if err != nil {
		return nil, false
	}
	beforeBlocks, afterBlocks := markdownedit.Parse([]byte(source)), markdownedit.Parse(next)
	if sourceIndex < 0 || sourceIndex >= len(beforeBlocks) || len(afterBlocks)+1 != len(beforeBlocks) ||
		beforeBlocks[sourceIndex].Start != block.Start || beforeBlocks[sourceIndex].End != block.End {
		return nil, false
	}
	for index, before := range beforeBlocks {
		if index == sourceIndex {
			continue
		}
		afterIndex := index
		if index > sourceIndex {
			afterIndex--
			before.Start -= block.End - block.Start
			before.End -= block.End - block.Start
		}
		after := afterBlocks[afterIndex]
		if before.Kind != after.Kind || before.Start != after.Start || before.End != after.End || before.Visible != after.Visible ||
			before.Editable != after.Editable || before.Task != after.Task || before.Checked != after.Checked {
			return nil, false
		}
	}
	return next, true
}

func virtualBlockSource(rich *renderedEditor, value string) ([]byte, error) {
	if rich.virtualBlock.start < 0 || rich.virtualBlock.end > len(rich.source) || rich.virtualBlock.start > rich.virtualBlock.end || rich.virtualBlock.end-rich.virtualBlock.start < len(rich.virtualBlock.suffix) || !strings.HasSuffix(rich.source[rich.virtualBlock.start:rich.virtualBlock.end], rich.virtualBlock.suffix) {
		return nil, markdownedit.ErrStaleBlock
	}
	if rich.virtualBlock.literal {
		return []byte(rich.source[:rich.virtualBlock.start] + literalMarkdown(value) + rich.virtualBlock.suffix + rich.source[rich.virtualBlock.end:]), nil
	}
	next := []byte(rich.source[:rich.virtualBlock.start] + value + rich.virtualBlock.suffix + rich.source[rich.virtualBlock.end:])
	if value == "" {
		return next, nil
	}
	for _, block := range markdownedit.Parse(next) {
		if _, ok := matchVirtualBlock(block, rich.block.Kind, rich.virtualBlock.start, value); ok {
			return next, nil
		}
	}
	return nil, markdownedit.ErrReadOnlyBlock
}

func matchVirtualBlock(block markdownedit.Block, kind markdownedit.Kind, start int, value string) (markdownedit.Block, bool) {
	if block.Kind != kind || !block.Editable || block.Start != start {
		return markdownedit.Block{}, false
	}
	end := start + len(value)
	if block.End == end && block.Visible == value {
		return block, true
	}
	if prefix, ok := strings.CutSuffix(value, " "); (kind == markdownedit.Paragraph || kind == markdownedit.ListItem) && ok && block.End == end-1 && block.Visible == prefix {
		matched := block
		matched.End = end
		matched.Visible = value
		return matched, true
	}
	return markdownedit.Block{}, false
}

func (state *model) virtualListRow() bool {
	rich := &state.rich
	return rich.active && rich.virtual && rich.block.Kind == markdownedit.ListItem && rich.input.String() == "" && rich.index < len(state.parsed.Blocks) && state.parsed.Blocks[rich.index].Kind == markdown.Item && renderedPlain(&state.parsed, rich.index) == ""
}

func syncPendingRenderedForSelection(state *model) {
	current := state.session.Current()
	rich := &state.rich
	if current == nil || !rich.active || rich.input == nil {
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

func tryRenderedSelectionSmartWrap(state *model, event app.TextEvent) (app.TextState, bool) {
	current := state.session.Current()
	rich := &state.rich
	if current == nil || current.ReadOnly() || current.Kind != workspace.MarkdownKind ||
		state.mode != renderedMode || !rich.active || rich.input == nil ||
		rich.block.IsCard() || rich.virtualBlock.literal || state.slash.documentID != 0 || event.Kind == app.TextInsert && state.preferences.DisableSelectionWrap {
		return app.TextState{}, false
	}
	if _, composing := rich.input.Composition(); composing || !state.pendingFormatCompositionFocus().IsZero() {
		return app.TextState{}, false
	}
	if event.Kind != app.TextInsert && event.Kind != app.TextPaste {
		return app.TextState{}, false
	}
	sel := rich.input.Selection()
	if event.HasReplacement && (event.Replacement.Start != sel.Start || event.Replacement.End != sel.End) {
		return app.TextState{}, false
	}
	if sel.Start == sel.End {
		return app.TextState{}, false
	}
	if rich.revealState.active != nil {
		if rich.input.String() != rich.revealState.active.value {
			return app.TextState{}, false
		}
		mapped := rich.revealState.active.selection(rich.input)
		if min(mapped.Anchor, mapped.Head) < rich.block.Start || max(mapped.Anchor, mapped.Head) > rich.block.End {
			return app.TextState{}, false
		}
	}
	lo, hi := min(sel.Start, sel.End), max(sel.Start, sel.End)
	val := rich.input.String()
	loByte, hiByte := byteOffsetOfRune(val, lo), byteOffsetOfRune(val, hi)
	if loByte < 0 || hiByte > len(val) || loByte >= hiByte {
		return app.TextState{}, false
	}
	selected := val[loByte:hiByte]
	if strings.TrimSpace(selected) == "" || strings.ContainsAny(selected, "\r\n") {
		return app.TextState{}, false
	}

	switch event.Kind {
	case app.TextInsert:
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
			return app.TextState{}, false
		}
		syncPendingRenderedForSelection(state)
		if !state.rich.active || state.rich.input == nil || state.rich.input.Selection().Start == state.rich.input.Selection().End {
			return app.TextState{}, false
		}
		beforeSource := current.Text()
		prevMessage := state.message
		if !state.runRenderedInline(wrapCmd) || current.Text() == beforeSource {
			state.message = prevMessage
			return app.TextState{}, false
		}
		state.refreshInlineReveal()
		next := renderedInputState(state.rich.input)
		next.Redraw = true
		return next, true

	case app.TextPaste:
		normalizedURL := pastedWebAddress(strings.TrimSpace(event.Text))
		if normalizedURL == "" {
			return app.TextState{}, false
		}
		syncPendingRenderedForSelection(state)
		if !state.rich.active || state.rich.input == nil || state.rich.input.Selection().Start == state.rich.input.Selection().End {
			return app.TextState{}, false
		}
		srcSel, ok := state.renderedInlineSelection(false)
		if !ok || srcSel.Anchor == srcSel.Head {
			return app.TextState{}, false
		}
		beforeSource := current.Text()
		res := command.SetLink([]byte(beforeSource), srcSel, normalizedURL, current.Newline())
		if res.Err != nil {
			return app.TextState{}, false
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
			return app.TextState{}, false
		}
		state.refreshInlineReveal()
		next := renderedInputState(state.rich.input)
		next.Redraw = true
		return next, true
	}
	return app.TextState{}, false
}

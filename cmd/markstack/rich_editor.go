package main

import (
	"crypto/sha256"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/markdownedit"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

type renderedEditor struct {
	active                bool
	virtual               bool
	virtualLiteral        bool
	virtualStart          int
	virtualEnd            int
	virtualSuffix         string
	virtualInsert         string
	virtualDepth          int
	emptyTarget           *renderedEmptyTarget
	virtualBeforeSelect   text.Range
	virtualEdit           bool
	index                 int
	sourceIndex           int
	documentID            int
	source                string
	block                 markdownedit.Block
	input                 *text.Editor
	textInput             app.TextInput
	rect                  ui.Rect
	clickX                float32
	clickY                float32
	placeCaret            bool
	dragAnchor            int
	dragAnchorX           float32
	dragAnchorY           float32
	placeDragAnchor       bool
	appliedEdits          int
	undoneEdits           int
	sourceHistoryOffset   int
	wrapped               bool
	mixed                 bool
	inlineSpans           []markdown.Span
	wrapRows              []gfx.TextRow
	wrapCanvas            *gfx.Canvas
	wrapX                 float32
	wrapY                 float32
	wrapSize              float32
	wrapWeight            float32
	wrapLineHeight        float32
	wrapWidth             float32
	wrapGoalX             float32
	wrapGoalCaret         int
	wrapGoalActive        bool
	selectionPaintX       float32
	selectionPaintY       float32
	selectionPainted      bool
	caretByte             int
	caretUpstream         bool
	caretFromPointer      bool
	linkOutside           bool
	linkContinuePending   bool
	linkContinueCaret     int
	linkContinueSourceEnd int
	preview               *previewView
	pendingCross          bool
	crossStart            int
	crossEnd              int
	crossSelection        text.Range
	crossInputChange      bool
	compositionStart      text.Range
	compositionEdit       bool
	renderedHistory
}

type renderedCrossEdit struct {
	beforeSourceHash, afterSourceHash       [32]byte
	beforeVisibleHash, afterVisibleHash     [32]byte
	beforeSelect, afterSelect               text.Range
	beforeLinkOutside, afterLinkOutside     bool
	afterLinkContinuation                   bool
	beforeLinkSourceEnd, afterLinkSourceEnd int
	beforeVirtual, afterVirtual             *renderedVirtualState
	inputChanged                            bool
	virtualText                             bool
	index                                   int
	position                                int
	// group is the number of virtual-text edits one native Undo or Redo
	// moved together. The text editor coalesces typing into one unit, so
	// replaying the rendered history must restore that same unit as one step.
	group int
	// unrecovered marks the newest retained edit of a sampled native virtual
	// unit whose oldest edits were already dropped by the history bound. The
	// unit cannot be replayed as a whole, so its cursor must refuse it instead
	// of applying a shorter prefix.
	unrecovered bool
}

func (rich *renderedEditor) replaceVisible(value string) ([]byte, error) {
	if rich.linkOutside {
		if rich.linkContinueSourceEnd > 0 {
			return markdownedit.ReplaceAfterLinkAt([]byte(rich.source), rich.block, value,
				byteOffsetOfRune(rich.block.Visible, rich.linkContinueCaret), rich.linkContinueSourceEnd)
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
		return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
	}
	state.codeBlock = codeBlockEditor{}
	state.table = tableEditor{}
	state.headingMenuOpen = false
	state.linkOpen = false
	blocks := markdownedit.Parse([]byte(current.Text()))
	mapping := renderedMapping(&state.parsed, blocks)
	if mapping[index] < 0 {
		state.deactivateRenderedView(current)
		state.rich.emptyTarget = nil
		state.revealSourceLocation(state.parsed.Blocks[index].Start, state.parsed.Blocks[index].Start, "此块的语法暂不支持排版编辑，原文可在此查看")
		state.focusRequest = renderedModeID
		return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedModeID}
	}
	state.sourceLocation = nil
	block := blocks[mapping[index]]
	history, position := state.renderedHistorySnapshot(current)
	state.selection = renderedSelection{}
	state.rich = renderedEditor{
		active: true, index: index, sourceIndex: mapping[index], documentID: current.ID, source: current.Text(),
		block: block, input: text.NewEditor(block.Visible),
		renderedHistory: history, sourceHistoryOffset: position,
	}
	state.rich.trimHistory(current)
	state.rich.input.MoveTo(utf8.RuneCountInString(block.Visible), false)
	return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
}

func (state *model) openVirtualParagraph(index, position int) bool {
	current := state.session.Current()
	history, offset := state.renderedHistorySnapshot(current)
	target := &renderedVirtualState{kind: markdownedit.Paragraph, start: position, end: position}
	if !state.restoreRenderedStructureView(index, 0, target) {
		return false
	}
	state.rich.renderedHistory, state.rich.sourceHistoryOffset = history, offset
	state.rich.trimHistory(current)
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
	if _, composing := rich.input.Composition(); composing || rich.input.String() == rich.block.Visible && !rich.pendingCross {
		return
	}
	replacement := rich.input.String()
	if rich.virtualLiteral {
		state.syncM2Literal(min(rich.input.Caret(), utf8.RuneCountInString(rich.block.Visible)))
		return
	}
	if rich.virtual {
		next, err := virtualBlockSource(rich, replacement)
		if err != nil {
			state.refuseRenderedInput(rich.block.Visible, replacement)
			return
		}
		before := rich.source
		if err := applyRenderedSource(current, before, rich.block, string(next)); err != nil {
			state.message = err.Error()
			return
		}
		if current.Text() != string(next) {
			state.message = "无法同步新段落；原文未改变"
			return
		}
		if before == current.Text() {
			rich.pendingCross = false
			return
		}
		if rich.virtualEdit {
			rich.pendingCross, rich.crossInputChange = true, true
			rich.crossSelection = rich.virtualBeforeSelect
			rich.rememberCrossHistory(before, current.Text(), rich.block.Visible, replacement, true)
		}
		rich.virtualEdit = false
		rich.virtualEnd = rich.virtualStart + len(replacement) + len(rich.virtualSuffix)
		rich.appliedEdits++
		rich.undoneEdits = 0
		rich.source = current.Text()
		if before != rich.source {
			rich.crossRedo, rich.structureRedo = nil, nil
		}
		rich.refreshVirtualBlock()
		rich.trimHistory(current)
		state.message = ""
		return
	}
	previous := rich.block
	var next []byte
	var err error
	if rich.linkOutside {
		next, err = rich.replaceVisible(replacement)
	} else if rich.pendingCross {
		end := len(replacement) - (len(previous.Visible) - rich.crossEnd)
		if end < rich.crossStart || !strings.HasPrefix(replacement, previous.Visible[:rich.crossStart]) || !strings.HasSuffix(replacement, previous.Visible[rich.crossEnd:]) {
			err = markdownedit.ErrReadOnlyBlock
		} else {
			next, err = markdownedit.ReplaceSelection([]byte(rich.source), previous, rich.crossStart, rich.crossEnd, replacement[rich.crossStart:end])
		}
	} else {
		next, err = markdownedit.Replace([]byte(rich.source), previous, replacement)
	}
	if err != nil {
		rich.pendingCross = false
		rich.linkOutside = false
		rich.linkContinueSourceEnd = 0
		if previous.IsCard() {
			state.message = state.local("无效卡片草稿，尚未保存（Esc 放弃）", "Invalid card draft, not saved (Esc to discard)")
			return
		}
		state.refuseRenderedInput(previous.Visible, replacement)
		return
	}
	beforeSource := rich.source
	if err := applyRenderedSource(current, rich.source, previous, string(next)); err != nil {
		state.message = err.Error()
		return
	}
	if beforeSource != current.Text() {
		rich.structureRedo = nil
	}
	if rich.linkOutside {
		caret := utf8.RuneCountInString(previous.Visible)
		if rich.linkContinueSourceEnd > 0 {
			caret = rich.linkContinueCaret
		}
		rich.pendingCross, rich.crossInputChange = true, true
		rich.crossSelection = text.Range{Start: caret, End: caret}
	}
	rich.rememberCrossHistory(beforeSource, current.Text(), previous.Visible, replacement, false)
	rich.linkOutside = false
	rich.linkContinueSourceEnd = 0
	rich.crossRedo = rich.crossRedo[:0]
	rich.appliedEdits++
	rich.undoneEdits = 0
	rich.trimHistory(current)
	rich.source = current.Text()
	blocks := markdownedit.Parse([]byte(rich.source))
	if rich.sourceIndex >= len(blocks) || blocks[rich.sourceIndex].Visible != replacement || !blocks[rich.sourceIndex].Editable {
		state.rich = renderedEditor{}
		return
	}
	rich.block = blocks[rich.sourceIndex]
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
	rich.appliedEdits, rich.undoneEdits = 0, 0
	rich.pendingCross = false
	state.message = "此处无法安全排版编辑；原文未改，请手动切源码模式处理"
	if start == 0 && oldEnd == 0 && newEnd > 0 && strings.TrimSpace(string(newRunes[:newEnd])) == "" {
		switch {
		case rich.block.Kind == markdownedit.Heading:
			state.message = state.local("标题开头的空格是 Markdown 结构空白，排版模式无法显示；原文未改，请切源码模式修改", "Leading heading spaces are Markdown structural whitespace and cannot be shown here. Source unchanged; edit in Source mode.")
		case rich.block.Kind == markdownedit.ListItem && rich.block.Task:
			state.message = state.local("任务开头的空格是 Markdown 结构空白，排版模式无法显示；原文未改，请切源码模式修改", "Leading task spaces are Markdown structural whitespace and cannot be shown here. Source unchanged; edit in Source mode.")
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
	return current.EditRange(start, endBefore, after[start:endAfter])
}

func (state *model) pasteRenderedStandaloneMarkdown(event app.TextEvent) (app.TextState, bool) {
	rich, current := &state.rich, state.session.Current()
	if event.Kind != app.TextPaste || event.HasReplacement || current == nil || current.ReadOnly() ||
		state.mode != renderedMode || !rich.active || rich.documentID != current.ID || rich.source != current.Text() || rich.input == nil ||
		state.pendingCompositionFocus() != (gfx.ID{}) || !utf8.ValidString(event.Text) || !current.FitsSavedSize(len(event.Text)) {
		return app.TextState{}, false
	}
	atDocumentStart := !rich.virtual && rich.index == 0 && rich.block.Kind == markdownedit.Paragraph && rich.block.Editable &&
		rich.block.Start == 0 && rich.input.String() == rich.block.Visible && rich.input.Selection() == (text.Range{})
	if rich.block.Kind != markdownedit.Paragraph || rich.virtualLiteral || rich.virtualDepth != 0 ||
		!atDocumentStart && (!rich.virtual || rich.input.String() != "" || rich.input.Selection() != (text.Range{})) {
		return app.TextState{}, false
	}
	before, at := current.Text(), rich.virtualStart
	if atDocumentStart {
		at = 0
	} else if before == "" {
		if at != 0 || rich.virtualEnd != 0 || rich.virtualSuffix != "" {
			return app.TextState{}, false
		}
		at = 0
	} else if at < 0 || at > rich.virtualEnd || rich.virtualEnd > len(before) || before[at:rich.virtualEnd] != rich.virtualSuffix ||
		!strings.HasSuffix(before[:at], current.Newline()+current.Newline()) &&
			!(at == 0 && rich.virtualInsert == current.Newline()+current.Newline() && strings.HasPrefix(before, rich.virtualInsert)) {
		return app.TextState{}, false
	}
	normalized := strings.ReplaceAll(strings.ReplaceAll(event.Text, "\r\n", "\n"), "\r", "\n")
	inserted := normalized
	if current.Newline() == "\r\n" {
		inserted = strings.ReplaceAll(normalized, "\n", "\r\n")
	}
	if atDocumentStart {
		inserted += current.Newline() + current.Newline()
	}
	if !current.FitsSavedSize(len(before) + len(inserted)) {
		return app.TextState{}, false
	}
	after := before[:at] + inserted + before[at:]
	fragment := markdownedit.Parse([]byte(inserted))
	if len(fragment) == 0 || len(fragment) == 1 && fragment[0].Kind == markdownedit.Paragraph {
		return app.TextState{}, false
	}
	previous, blocks := markdownedit.Parse([]byte(before)), markdownedit.Parse([]byte(after))
	if len(blocks) != len(previous)+len(fragment) {
		return app.TextState{}, false
	}
	insertIndex := 0
	for _, block := range previous {
		if block.End > at {
			break
		}
		insertIndex++
	}
	delta := len(inserted)
	for index, block := range previous {
		target, start, end := index, block.Start, block.End
		if index >= insertIndex {
			if block.Start < at {
				return app.TextState{}, false
			}
			target += len(fragment)
			start += delta
			end += delta
		}
		candidate := blocks[target]
		if candidate.Kind != block.Kind || candidate.Start != start || candidate.End != end ||
			candidate.Visible != block.Visible || candidate.Editable != block.Editable ||
			candidate.Task != block.Task || candidate.Checked != block.Checked ||
			candidate.Code.Info != block.Code.Info || candidate.Code.Visible != block.Code.Visible ||
			(candidate.List == nil) != (block.List == nil) {
			return app.TextState{}, false
		}
		if block.List != nil && candidate.List.Depth != block.List.Depth {
			return app.TextState{}, false
		}
	}
	var projected markdown.Document
	parseTechnicalMarkdown(&projected, after, true)
	if len(projected.Blocks) != len(blocks) {
		return app.TextState{}, false
	}
	normalizeRenderedTasks(&projected, blocks)
	mapping := renderedMapping(&projected, blocks)
	for index, block := range fragment {
		target := insertIndex + index
		candidate := blocks[target]
		if candidate.Kind != block.Kind || candidate.Visible != block.Visible || candidate.Task != block.Task || candidate.Checked != block.Checked {
			return app.TextState{}, false
		}
		if (block.List == nil) != (candidate.List == nil) || block.List != nil && candidate.List.Depth != block.List.Depth {
			return app.TextState{}, false
		}
		switch block.Kind {
		case markdownedit.FencedCode:
			if !block.Code.Editable || block.Code.Math || !candidate.Code.Editable || projected.Blocks[target].Kind != markdown.Code ||
				candidate.Code.Info != block.Code.Info || candidate.Code.Visible != block.Code.Visible ||
				specialSourceBlockIndex(after, &projected, target, blocks) != target {
				return app.TextState{}, false
			}
		case markdownedit.Heading, markdownedit.ListItem, markdownedit.Quote, markdownedit.Paragraph:
			if !block.Editable || !candidate.Editable || block.Visible == "" || mapping[target] != target {
				return app.TextState{}, false
			}
		default:
			return app.TextState{}, false
		}
	}
	history, position := state.renderedHistorySnapshot(current)
	beforeIndex, beforeCaret, beforeVirtual := rich.index, rich.input.Caret(), rich.virtualState()
	current.Editor.BreakUndoGroup()
	if err := current.EditRange(at, at, inserted); err != nil {
		state.message = err.Error()
		return app.TextStateOf(rich.input), true
	}
	current.Editor.BreakUndoGroup()
	state.parseEditableMarkdown(current.Text())
	normalizeRenderedTasks(&state.parsed, blocks)
	target := insertIndex + len(fragment) - 1
	focus, input := richInputID, state.rich.input
	codeTarget := blocks[target].Kind == markdownedit.FencedCode
	if codeTarget {
		state.activateCodeBlock(target)
		if state.codeBlock.active {
			focus, input = codeInputID, state.codeBlock.input
		}
	} else {
		state.activateRendered(target)
		if state.rich.active {
			input = state.rich.input
		}
	}
	if input == nil || codeTarget && !state.codeBlock.active || !codeTarget && !state.rich.active {
		state.message = state.local("内容已插入；请手动切换源码模式检查", "Content inserted; inspect it in source mode")
		state.focusRequest = renderedModeID
		return app.TextState{Redraw: true}, true
	}
	state.rememberRenderedStructure(history, position, before, beforeIndex, beforeCaret, beforeVirtual)
	state.focusRequest = focus
	state.message = ""
	state.invalidator.Invalidate()
	result := app.TextStateOf(input)
	result.Redraw = true
	return result, true
}

func (state *model) pasteRenderedInlineMarkdown(event app.TextEvent) (app.TextState, bool) {
	rich := &state.rich
	current := state.session.Current()
	if event.Kind != app.TextPaste || event.Text == "" || !utf8.ValidString(event.Text) || current == nil || current.ReadOnly() ||
		state.mode != renderedMode || !rich.active || rich.documentID != current.ID || rich.source != current.Text() ||
		rich.input == nil || rich.input.String() != rich.block.Visible || rich.pendingCross || rich.linkOutside || rich.virtualLiteral {
		return app.TextState{}, false
	}
	if _, composing := rich.input.Composition(); composing {
		return app.TextState{}, false
	}
	fragment := markdownedit.Parse([]byte(event.Text))
	if len(fragment) != 1 || fragment[0].Kind != markdownedit.Paragraph || !fragment[0].Editable ||
		fragment[0].Start != 0 || fragment[0].End != len(event.Text) || fragment[0].Visible == "" || fragment[0].Visible == event.Text {
		return app.TextState{}, false
	}
	selection := rich.input.Selection()
	if event.HasReplacement {
		selection.Start, selection.End = event.Replacement.Start, event.Replacement.End
	}
	value := rich.input.String()
	if selection.Start < 0 || selection.End < selection.Start || selection.End > utf8.RuneCountInString(value) {
		return app.TextState{}, false
	}
	startByte, endByte := byteOffsetOfRune(value, selection.Start), byteOffsetOfRune(value, selection.End)
	start, end := 0, 0
	if rich.virtual {
		if rich.block.Kind != markdownedit.Paragraph || value != "" || rich.virtualStart < 0 || rich.virtualEnd > len(rich.source) ||
			rich.virtualStart > rich.virtualEnd || !strings.HasSuffix(rich.source[rich.virtualStart:rich.virtualEnd], rich.virtualSuffix) {
			return app.TextState{}, false
		}
		start, end = rich.virtualStart, rich.virtualStart
	} else {
		block := rich.block
		if block.Kind != markdownedit.Paragraph || !block.Editable || block.Start < 0 || block.End > len(rich.source) ||
			rich.source[block.Start:block.End] != value {
			return app.TextState{}, false
		}
		start, end = block.Start+startByte, block.Start+endByte
	}
	before := rich.source
	after := before[:start] + event.Text + before[end:]
	previous, next := markdownedit.Parse([]byte(before)), markdownedit.Parse([]byte(after))
	target := -1
	for index, block := range next {
		want := value[:startByte] + fragment[0].Visible + value[endByte:]
		if block.Kind == markdownedit.Paragraph && block.Editable && block.Start == start-startByte && block.Visible == want {
			if target >= 0 {
				return app.TextState{}, false
			}
			target = index
		}
	}
	wantCount := len(previous)
	if rich.virtual {
		wantCount++
	}
	if target < 0 || len(next) != wantCount {
		return app.TextState{}, false
	}
	delta := len(event.Text) - (end - start)
	for index, block := range previous {
		nextIndex := index
		if rich.virtual && index >= target {
			nextIndex++
		}
		if !rich.virtual && index == target {
			continue
		}
		candidate := next[nextIndex]
		if block.Start >= end {
			block.Start += delta
			block.End += delta
		}
		if block.Kind != candidate.Kind || block.Start != candidate.Start || block.End != candidate.End ||
			block.Visible != candidate.Visible || block.Editable != candidate.Editable || block.Task != candidate.Task || block.Checked != candidate.Checked {
			return app.TextState{}, false
		}
	}
	var projected markdown.Document
	parseTechnicalMarkdown(&projected, after, true)
	row := -1
	for index, mapped := range renderedMapping(&projected, next) {
		if mapped == target {
			row = index
			break
		}
	}
	if row < 0 {
		return app.TextState{}, false
	}
	history, position := state.renderedHistorySnapshot(current)
	beforeIndex, beforeCaret, beforeVirtual := rich.index, rich.input.Caret(), rich.virtualState()
	current.Editor.BreakUndoGroup()
	if err := current.EditRange(start, end, event.Text); err != nil {
		state.message = err.Error()
		return app.TextStateOf(rich.input), true
	}
	current.Editor.BreakUndoGroup()
	state.parseEditableMarkdown(current.Text())
	state.activateRendered(row)
	state.rich.input.MoveTo(selection.Start+utf8.RuneCountInString(fragment[0].Visible), false)
	state.rememberRenderedStructure(history, position, before, beforeIndex, beforeCaret, beforeVirtual)
	state.focusRequest = richInputID
	state.message = ""
	state.invalidator.Invalidate()
	result := app.TextStateOf(state.rich.input)
	result.Redraw = true
	return result, true
}

// crossHistoryGroup reports how many virtual-text edits the next rendered
// Undo or Redo must replay together. The native text editor decided the
// grouping when it coalesced typing; moveVirtualTextHistory records it on the
// edits it moved, so a recreated input editor still restores the same unit.
// A marked top edit is always reported as recognized: when any part of its
// metadata is inconsistent, or sampling proved that its native unit cannot be
// rebuilt from the retained edits, the caller must refuse the native unit
// instead of replaying a shorter prefix.
func (rich *renderedEditor) crossHistoryGroup(undo bool) (steps int, recognized, valid bool) {
	stack := rich.crossUndo
	if !undo {
		stack = rich.crossRedo
	}
	if len(stack) == 0 {
		return 1, false, false
	}
	top := stack[len(stack)-1]
	if top.unrecovered {
		// Sampling saw a virtual native unit begin at this edit but could not
		// match it completely, because the history bound had already dropped
		// its oldest edits. Replaying the retained part would apply a shorter
		// unit than the native editor did, so report the unit as recognized
		// but unmatched and let the cursor refuse it atomically.
		return 1, true, false
	}
	if !top.virtualText || top.group < 2 {
		return 1, false, false
	}
	if top.group > len(stack) {
		return top.group, true, false
	}
	steps = top.group
	for offset := 0; offset < steps; offset++ {
		edit := stack[len(stack)-1-offset]
		position := top.position - offset
		if !undo {
			position = top.position + offset
		}
		if !edit.virtualText || edit.position != position || edit.index != top.index ||
			edit.beforeVirtual == nil || edit.afterVirtual == nil {
			return steps, true, false
		}
		if offset == 0 {
			continue
		}
		previous := stack[len(stack)-offset]
		if undo {
			if edit.afterVisibleHash != previous.beforeVisibleHash || edit.afterSourceHash != previous.beforeSourceHash ||
				!sameRenderedVirtual(edit.afterVirtual, previous.beforeVirtual) {
				return steps, true, false
			}
		} else if edit.beforeVisibleHash != previous.afterVisibleHash || edit.beforeSourceHash != previous.afterSourceHash ||
			!sameRenderedVirtual(edit.beforeVirtual, previous.afterVirtual) {
			return steps, true, false
		}
	}
	return steps, true, true
}

func sameRenderedVirtual(left, right *renderedVirtualState) bool {
	if left == nil || right == nil {
		return left == right
	}
	return *left == *right
}

func (state *model) stepCrossHistory(undo, nativeApplied bool) (app.TextState, bool) {
	steps, recognized, valid := state.rich.crossHistoryGroup(undo)
	if !recognized {
		return state.stepCrossHistoryEdit(undo, nativeApplied)
	}
	// Native input history already moved one unit. Its own event path owns the
	// visible editor; only the recreated-input fallback replays the metadata.
	if nativeApplied {
		return state.stepCrossHistoryEdit(undo, nativeApplied)
	}
	stack := state.rich.crossUndo
	if !undo {
		stack = state.rich.crossRedo
	}
	position := stack[len(stack)-1].position
	if !undo {
		position--
	}
	// A marked unit deeper in the redo stack is not the next source step; the
	// ordinary history path must still be able to replay the step in front.
	if state.rich.appliedEdits+state.rich.sourceHistoryOffset != position {
		return state.stepCrossHistoryEdit(undo, nativeApplied)
	}
	if !valid {
		return state.refuseCrossHistory()
	}
	return state.stepCrossHistoryGroup(undo, steps)
}

func (state *model) refuseCrossHistory() (app.TextState, bool) {
	state.message = "无法同步跨格式撤销历史；原文未改变"
	return renderedHistoryInputState(state.rich.input), true
}

// stepCrossHistoryGroup advances the authoritative source editor through a
// marked native unit and only publishes the rendered view once the final
// source, visible target, and selection all match. Any mismatch reverses the
// source steps already performed; metadata and counters stay untouched.
func (state *model) stepCrossHistoryGroup(undo bool, steps int) (app.TextState, bool) {
	rich := &state.rich
	current := state.session.Current()
	if current == nil || current.ID != rich.documentID || steps < 2 {
		return state.refuseCrossHistory()
	}
	stack := rich.crossUndo
	if !undo {
		stack = rich.crossRedo
	}
	if steps > len(stack) {
		return state.refuseCrossHistory()
	}
	top := stack[len(stack)-1]
	position := top.position
	if !undo {
		position--
	}
	if rich.appliedEdits+rich.sourceHistoryOffset != position {
		return state.refuseCrossHistory()
	}
	firstSource, firstVisible, firstVirtual := top.afterSourceHash, top.afterVisibleHash, top.afterVirtual
	if !undo {
		firstSource, firstVisible, firstVirtual = top.beforeSourceHash, top.beforeVisibleHash, top.beforeVirtual
	}
	if firstVirtual == nil || sha256.Sum256([]byte(current.Text())) != firstSource {
		return state.refuseCrossHistory()
	}
	base := rich
	var target renderedEditor
	relocated := !rich.active || rich.index != top.index || !rich.virtual || rich.virtualState() == nil ||
		!sameRenderedVirtual(rich.virtualState(), firstVirtual)
	if relocated {
		var valid bool
		target, valid = renderedHistoryTarget(current, top.index, firstVirtual)
		if !valid {
			return state.refuseCrossHistory()
		}
		target.renderedHistory = rich.renderedHistory
		target.sourceHistoryOffset = rich.appliedEdits + rich.sourceHistoryOffset
		base = &target
	}
	if base.input == nil || sha256.Sum256([]byte(base.input.String())) != firstVisible {
		return state.refuseCrossHistory()
	}
	final := stack[len(stack)-steps]
	finalSource, finalVisible, finalVirtual, finalSelection := final.beforeSourceHash, final.beforeVisibleHash, final.beforeVirtual, final.beforeSelect
	if !undo {
		finalSource, finalVisible, finalVirtual, finalSelection = final.afterSourceHash, final.afterVisibleHash, final.afterVirtual, final.afterSelect
	}
	if finalVirtual == nil {
		return state.refuseCrossHistory()
	}
	originalSelection := current.Editor.Selection()
	if current.Editor.Caret() == originalSelection.Start {
		originalSelection.Start, originalSelection.End = originalSelection.End, originalSelection.Start
	}
	applied := 0
	reverse := func() (app.TextState, bool) {
		for step := 0; step < applied; step++ {
			if undo {
				current.Editor.Redo()
			} else {
				current.Editor.Undo()
			}
		}
		current.Editor.SetSelection(originalSelection)
		return state.refuseCrossHistory()
	}
	for offset := 0; offset < steps; offset++ {
		edit := stack[len(stack)-1-offset]
		changed := false
		if undo {
			changed = current.Editor.Undo()
		} else {
			changed = current.Editor.Redo()
		}
		if !changed {
			return reverse()
		}
		applied++
		want := edit.beforeSourceHash
		if !undo {
			want = edit.afterSourceHash
		}
		if sha256.Sum256([]byte(current.Text())) != want {
			return reverse()
		}
	}
	candidate, valid := renderedVirtualHistoryEditor(current, final.index, 0, finalVirtual)
	if !valid || final.index != top.index || sha256.Sum256([]byte(candidate.input.String())) != finalVisible {
		return reverse()
	}
	selection := finalSelection
	start, end := min(selection.Start, selection.End), max(selection.Start, selection.End)
	if start < 0 || end > candidate.input.RuneCount() {
		return reverse()
	}
	if sha256.Sum256([]byte(current.Text())) != finalSource {
		return reverse()
	}
	group := make([]renderedCrossEdit, steps)
	for offset := range steps {
		group[offset] = stack[len(stack)-1-offset]
	}
	if relocated {
		state.rich = target
		rich = &state.rich
	}
	if undo {
		rich.crossUndo = rich.crossUndo[:len(rich.crossUndo)-steps]
		for _, edit := range group {
			rich.crossRedo = appendRenderedHistory(rich.crossRedo, edit)
		}
		rich.sourceHistoryOffset -= steps
	} else {
		rich.crossRedo = rich.crossRedo[:len(rich.crossRedo)-steps]
		for _, edit := range group {
			rich.crossUndo = appendRenderedHistory(rich.crossUndo, edit)
		}
		rich.sourceHistoryOffset += steps
	}
	rich.source = current.Text()
	rich.virtual = true
	rich.virtualStart, rich.virtualEnd = candidate.virtualStart, candidate.virtualEnd
	rich.virtualSuffix, rich.virtualInsert = candidate.virtualSuffix, candidate.virtualInsert
	rich.virtualDepth = candidate.virtualDepth
	rich.index, rich.sourceIndex = candidate.index, candidate.sourceIndex
	rich.block = candidate.block
	if rich.input == nil || rich.input.String() != candidate.input.String() {
		rich.input = candidate.input
	}
	rich.input.SetSelection(selection)
	if relocated {
		state.focusRequest = richInputID
	}
	rich.trimHistory(current)
	state.message = ""
	return app.TextStateOf(rich.input), true
}

func (state *model) stepCrossHistoryEdit(undo, nativeApplied bool) (app.TextState, bool) {
	rich := &state.rich
	stack := rich.crossUndo
	if !undo {
		stack = rich.crossRedo
	}
	if len(stack) == 0 {
		return app.TextState{}, false
	}
	edit := stack[len(stack)-1]
	if edit.virtualText && nativeApplied {
		return app.TextState{}, false
	}
	position := edit.position
	if !undo {
		position--
	}
	if rich.appliedEdits+rich.sourceHistoryOffset != position {
		return app.TextState{}, false
	}
	current := state.session.Current()
	if current == nil || current.ID != rich.documentID {
		return app.TextState{}, false
	}
	wantVisible, haveSource, wantSource := edit.beforeVisibleHash, edit.afterSourceHash, edit.beforeSourceHash
	haveVisible := edit.afterVisibleHash
	haveVirtual := edit.afterVirtual
	if !undo {
		wantVisible, haveSource, wantSource = edit.afterVisibleHash, edit.beforeSourceHash, edit.afterSourceHash
		haveVisible = edit.beforeVisibleHash
		haveVirtual = edit.beforeVirtual
	}
	if sha256.Sum256([]byte(current.Text())) != haveSource || nativeApplied && rich.index != edit.index {
		return app.TextState{}, false
	}
	relocated := !nativeApplied && (!rich.active || rich.index != edit.index || haveVirtual != nil && !rich.virtual)
	if !nativeApplied && haveVirtual != nil {
		virtual := rich.virtualState()
		relocated = relocated || virtual == nil || *virtual != *haveVirtual
	}
	if relocated {
		target, valid := renderedHistoryTarget(current, edit.index, haveVirtual)
		if !valid {
			return app.TextState{}, false
		}
		target.renderedHistory = rich.renderedHistory
		target.sourceHistoryOffset = rich.appliedEdits + rich.sourceHistoryOffset
		rich = &target
	}
	expectedVisible := wantVisible
	if !nativeApplied {
		expectedVisible = haveVisible
	}
	if sha256.Sum256([]byte(rich.input.String())) != expectedVisible {
		return app.TextState{}, false
	}
	var changed bool
	if undo {
		changed = current.Editor.Undo()
	} else {
		changed = current.Editor.Redo()
	}
	block, sourceIndex, virtualEnd := markdownedit.Block{}, rich.sourceIndex, rich.virtualEnd
	valid := false
	if rich.virtual {
		virtual := rich.virtualState()
		virtual.end += len(current.Text()) - len(rich.source)
		candidate, ok := renderedVirtualHistoryEditor(current, rich.index, 0, virtual)
		if ok {
			block, sourceIndex, virtualEnd, valid = candidate.block, candidate.sourceIndex, candidate.virtualEnd, true
		}
	} else {
		blocks := markdownedit.Parse([]byte(current.Text()))
		if sourceIndex >= 0 && sourceIndex < len(blocks) && blocks[sourceIndex].Editable {
			block, valid = blocks[sourceIndex], true
		}
	}
	if !changed || sha256.Sum256([]byte(current.Text())) != wantSource || !valid || sha256.Sum256([]byte(block.Visible)) != wantVisible {
		steps := 0
		if changed {
			steps = 1
		}
		if nativeApplied {
			state.restoreRenderedHistory(undo, steps)
		} else if changed {
			if undo {
				current.Editor.Redo()
			} else {
				current.Editor.Undo()
			}
		}
		state.message = "无法同步跨格式撤销历史；原文未改变"
		return renderedHistoryInputState(state.rich.input), true
	}
	if relocated {
		state.rich = *rich
		rich = &state.rich
		state.focusRequest = richInputID
	}
	if undo {
		rich.crossUndo = rich.crossUndo[:len(rich.crossUndo)-1]
		rich.crossRedo = appendRenderedHistory(rich.crossRedo, edit)
		if nativeApplied {
			rich.appliedEdits--
			rich.undoneEdits++
		} else {
			rich.sourceHistoryOffset--
		}
	} else {
		rich.crossRedo = rich.crossRedo[:len(rich.crossRedo)-1]
		rich.crossUndo = appendRenderedHistory(rich.crossUndo, edit)
		if nativeApplied {
			rich.appliedEdits++
			rich.undoneEdits--
		} else {
			rich.sourceHistoryOffset++
		}
	}
	rich.source = current.Text()
	rich.block, rich.sourceIndex, rich.virtualEnd = block, sourceIndex, virtualEnd
	if !nativeApplied {
		if rich.input.String() != rich.block.Visible {
			rich.input = text.NewEditor(rich.block.Visible)
		}
		selection := edit.beforeSelect
		if !undo {
			selection = edit.afterSelect
		}
		rich.input.SetSelection(selection)
	}
	rich.linkOutside = edit.beforeLinkOutside
	rich.linkContinueSourceEnd = edit.beforeLinkSourceEnd
	if !undo {
		rich.linkOutside = edit.afterLinkOutside
		rich.linkContinueSourceEnd = edit.afterLinkSourceEnd
	}
	rich.linkContinuePending = !undo && edit.afterLinkContinuation
	if rich.linkContinuePending {
		rich.linkContinueCaret = max(edit.afterSelect.Start, edit.afterSelect.End)
	}
	rich.trimHistory(current)
	state.message = ""
	return app.TextStateOf(rich.input), true
}

func (state *model) stepSourceHistory(command app.TextCommand, hadInputHistory bool) app.TextState {
	rich := &state.rich
	input := rich.input
	if hadInputHistory {
		return app.TextStateOf(input)
	}
	current := state.session.Current()
	if result, handled := state.stepStructureHistory(command == app.TextUndo); handled {
		return result
	}
	beforeSource := current.Text()
	changed := false
	switch command {
	case app.TextUndo:
		changed = state.stepMarkdownEdit(current, true)
	case app.TextRedo:
		changed = state.stepMarkdownEdit(current, false)
	}
	if !changed {
		return renderedHistoryInputState(input)
	}
	if result, restored := state.restoreSpecialSourceHistory(current, beforeSource, command); restored {
		return result
	}
	if state.restoreOtherRenderedHistory(current, beforeSource, command) {
		return renderedHistoryInputState(state.rich.input)
	}
	if input == nil {
		state.specialHistorySourceFallback()
		return app.TextState{}
	}
	if rich.virtual {
		if state.restoreVirtualSourceHistory(current, command) {
			return renderedHistoryInputState(state.rich.input)
		}
		state.specialHistorySourceFallback()
		return app.TextStateOf(input)
	}
	blocks := markdownedit.Parse([]byte(current.Text()))
	if rich.sourceIndex >= len(blocks) || !blocks[rich.sourceIndex].Editable || blocks[rich.sourceIndex].Kind != rich.block.Kind {
		state.specialHistorySourceFallback()
		return app.TextStateOf(input)
	}
	block := blocks[rich.sourceIndex]
	if block.Start != rich.block.Start || current.Text()[:block.Start] != rich.source[:rich.block.Start] || current.Text()[block.End:] != rich.source[rich.block.End:] {
		state.specialHistorySourceFallback()
		return app.TextStateOf(input)
	}
	selection := current.Editor.Selection()
	source := current.Text()
	from, to, err := markdownedit.VisibleRangeAtSource([]byte(source), block, byteOffsetOfRune(source, selection.Start), byteOffsetOfRune(source, selection.End))
	if err != nil {
		state.specialHistorySourceFallback()
		return app.TextStateOf(input)
	}
	visible := text.Range{Start: utf8.RuneCountInString(block.Visible[:from]), End: utf8.RuneCountInString(block.Visible[:to])}
	if current.Editor.Caret() == selection.Start {
		visible.Start, visible.End = visible.End, visible.Start
	}
	rich.input = text.NewEditor(block.Visible)
	rich.input.SetSelection(visible)
	if command == app.TextUndo {
		rich.sourceHistoryOffset--
	} else {
		rich.sourceHistoryOffset++
	}
	rich.block = block
	rich.source = current.Text()
	rich.trimHistory(current)
	return app.TextStateOf(rich.input)
}

func (state *model) restoreRenderedHistory(undo bool, steps int) {
	current := state.session.Current()
	for range steps {
		if undo {
			current.Editor.Redo()
		} else {
			current.Editor.Undo()
		}
	}
	if undo {
		state.rich.input.Redo()
	} else {
		state.rich.input.Undo()
	}
}

func (state *model) insertRenderedNewline() gfx.EventResult {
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
			rich.pendingCross, rich.crossInputChange, rich.crossSelection = true, true, selection
			rich.crossStart = byteOffsetOfRune(rich.block.Visible, min(selection.Start, selection.End))
			rich.crossEnd = byteOffsetOfRune(rich.block.Visible, max(selection.Start, selection.End))
		}
		rich.input.Insert("\n")
		state.syncRendered(current)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
	}
	value := state.rich.input.String()
	selection := state.rich.input.Selection()
	newline := current.Newline()
	if !state.rich.virtual && state.rich.index == 0 && (state.rich.block.Kind == markdownedit.Paragraph || state.rich.block.Kind == markdownedit.Heading) &&
		(state.rich.block.Start == 0 || state.rich.block.Kind == markdownedit.Heading) &&
		state.rich.block.Visible == value && value != "" && selection == (text.Range{}) {
		prior := state.rich
		source := current.Text()
		prefix := newline + newline
		before, after := markdownedit.Parse([]byte(source)), markdownedit.Parse([]byte(prefix+source))
		valid := len(before) > 0 && len(before) == len(after)
		for index := range before {
			original, shifted := before[index], after[index]
			if original.Kind != shifted.Kind || original.Start+len(prefix) != shifted.Start || original.End+len(prefix) != shifted.End ||
				original.Visible != shifted.Visible || original.Editable != shifted.Editable || original.Task != shifted.Task || original.Checked != shifted.Checked ||
				(original.List == nil) != (shifted.List == nil) || original.List != nil && original.List.Depth != shifted.List.Depth {
				valid = false
				break
			}
		}
		if valid {
			if err := current.EditRange(0, 0, prefix); err != nil {
				state.message = err.Error()
				return gfx.EventResult{Handled: true, Repaint: true}
			}
			state.rich = renderedEditor{
				active: true, virtual: true, index: 0, documentID: current.ID,
				source: current.Text(), input: text.NewEditor(""), block: markdownedit.Block{Kind: markdownedit.Paragraph},
				virtualInsert: prefix,
			}
			state.rememberRenderedStructure(prior.renderedHistory, prior.appliedEdits+prior.sourceHistoryOffset, prior.source, prior.index, prior.input.Caret(), prior.virtualState())
			state.historyReveal = true
			return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
		}
	}
	if state.rich.block.Kind == markdownedit.ListItem && value == "" && (!state.rich.virtual || state.rich.block.List != nil && !strings.HasPrefix(state.rich.virtualInsert, newline)) {
		return state.exitRenderedEmptyList(current)
	}
	if state.rich.virtual && value == "" && selection == (text.Range{}) {
		prior := state.rich
		switch prior.block.Kind {
		case markdownedit.Paragraph:
			if err := current.EditRange(prior.virtualStart, prior.virtualStart, newline); err != nil {
				state.message = err.Error()
				return gfx.EventResult{Handled: true, Repaint: true}
			}
			state.rich = renderedEditor{
				active: true, virtual: true, index: prior.index, documentID: current.ID,
				source: current.Text(), input: text.NewEditor(""), block: markdownedit.Block{Kind: markdownedit.Paragraph},
				virtualStart: prior.virtualStart + len(newline), virtualEnd: prior.virtualEnd + len(newline),
				virtualSuffix: prior.virtualSuffix, virtualInsert: newline, virtualDepth: prior.virtualDepth + 1,
			}
			state.rememberRenderedStructure(prior.renderedHistory, prior.appliedEdits+prior.sourceHistoryOffset, prior.source, prior.index, prior.input.Caret(), prior.virtualState())
			return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
		case markdownedit.ListItem:
			if strings.HasPrefix(prior.virtualInsert, newline) {
				marker := strings.TrimPrefix(prior.virtualInsert, newline)
				start := prior.virtualStart - len(marker)
				if start < 0 || marker == "" {
					break
				}
				if err := current.EditRange(start, prior.virtualStart, newline); err != nil {
					state.message = err.Error()
					return gfx.EventResult{Handled: true, Repaint: true}
				}
				state.rich = renderedEditor{
					active: true, virtual: true, index: prior.index, documentID: current.ID,
					source: current.Text(), input: text.NewEditor(""), block: markdownedit.Block{Kind: markdownedit.Paragraph},
					virtualStart: start + len(newline), virtualEnd: start + 2*len(newline),
					virtualSuffix: newline, virtualInsert: newline,
				}
				state.rememberRenderedStructure(prior.renderedHistory, prior.appliedEdits+prior.sourceHistoryOffset, prior.source, prior.index, prior.input.Caret(), prior.virtualState())
				return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
			}
			if prior.virtualInsert != "" && prior.virtualStart >= len(prior.virtualInsert) && current.Text()[prior.virtualStart-len(prior.virtualInsert):prior.virtualStart] == prior.virtualInsert {
				start := prior.virtualStart - len(prior.virtualInsert)
				if err := current.EditRange(start, prior.virtualStart, ""); err != nil {
					state.message = err.Error()
					return gfx.EventResult{Handled: true, Repaint: true}
				}
				state.rich = renderedEditor{
					active: true, virtual: true, index: prior.index, documentID: current.ID,
					source: current.Text(), input: text.NewEditor(""), block: markdownedit.Block{Kind: markdownedit.Paragraph},
					virtualStart: start, virtualEnd: start + len(prior.virtualSuffix),
					virtualSuffix: prior.virtualSuffix,
				}
				state.rememberRenderedStructure(prior.renderedHistory, prior.appliedEdits+prior.sourceHistoryOffset, prior.source, prior.index, prior.input.Caret(), prior.virtualState())
				return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
			}
		}
	}
	blockEnd := state.rich.block.End
	prose := state.rich.block.Kind == markdownedit.Paragraph || state.rich.block.Kind == markdownedit.Heading
	terminal := blockEnd <= len(current.Text()) && strings.Trim(current.Text()[blockEnd:], "\r\n") == ""
	between := state.rich.index+1 < len(state.parsed.Blocks) && strings.HasPrefix(current.Text()[blockEnd:], newline+newline)
	if prose && (!state.rich.virtual || value != "") && selection.Start == selection.End && selection.End == state.rich.input.RuneCount() && (terminal || between) {
		prior := state.rich
		suffix := ""
		if terminal {
			suffix = current.Text()[blockEnd:]
		}
		if err := current.EditRange(blockEnd, blockEnd, newline+newline); err != nil {
			state.message = err.Error()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		state.rich = renderedEditor{
			active: true, virtual: true, index: state.rich.index + 1, documentID: current.ID,
			source: current.Text(), input: text.NewEditor(""), block: markdownedit.Block{Kind: markdownedit.Paragraph},
			virtualStart: blockEnd + 2*len(newline), virtualEnd: blockEnd + 2*len(newline) + len(suffix), virtualSuffix: suffix, virtualInsert: newline + newline,
		}
		state.rememberRenderedStructure(prior.renderedHistory, prior.appliedEdits+prior.sourceHistoryOffset, prior.source, prior.index, prior.input.Caret(), prior.virtualState())
		state.historyReveal = true
		return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
	}
	if state.rich.block.Kind == markdownedit.ListItem && (!state.rich.virtual || value != "") {
		listStart, listEnd := state.rich.block.Start, state.rich.block.End
		if state.rich.virtual && (listEnd <= listStart || listEnd > len(current.Text())) {
			listStart = state.rich.virtualStart
			listEnd = state.rich.virtualEnd - len(state.rich.virtualSuffix)
		}
		if listStart >= 0 && listEnd >= listStart && listEnd <= len(current.Text()) {
			lineStart := strings.LastIndexByte(current.Text()[:listStart], '\n') + 1
			prefix := current.Text()[lineStart:listStart]
			task := state.rich.block.Task
			if task && state.rich.block.TaskStart >= lineStart && state.rich.block.TaskStart <= listStart {
				prefix = current.Text()[lineStart:state.rich.block.TaskStart]
			} else if !task {
				for _, box := range []string{"[ ] ", "[x] ", "[X] "} {
					if trimmed, ok := strings.CutSuffix(prefix, box); ok {
						prefix, task = trimmed, true
						break
					}
				}
			}
			indent := prefix[:len(prefix)-len(strings.TrimLeft(prefix, " \t"))]
			marker := nextListMarker(strings.TrimLeft(prefix, " \t"))
			if marker != "" {
				marker = indent + marker
				if task {
					marker += "[ ] "
				}
				listTerminal := listEnd == len(current.Text()) || listEnd+len(newline) == len(current.Text()) && strings.HasSuffix(current.Text(), newline)
				atLineEnd := listEnd == len(current.Text()) || strings.HasPrefix(current.Text()[listEnd:], newline)
				if selection.Start == selection.End && selection.End == state.rich.input.RuneCount() && atLineEnd {
					prior := state.rich
					insert := newline + marker
					suffix := ""
					if listTerminal {
						suffix = current.Text()[listEnd:]
					}
					if err := current.EditRange(listEnd, listEnd, insert); err != nil {
						state.message = err.Error()
						return gfx.EventResult{Handled: true, Repaint: true}
					}
					state.rich = renderedEditor{
						active: true, virtual: true, index: state.rich.index + 1, documentID: current.ID,
						source: current.Text(), input: text.NewEditor(""), block: markdownedit.Block{Kind: markdownedit.ListItem},
						virtualStart: listEnd + len(insert), virtualEnd: listEnd + len(insert) + len(suffix), virtualSuffix: suffix, virtualInsert: insert,
					}
					state.rememberRenderedStructure(prior.renderedHistory, prior.appliedEdits+prior.sourceHistoryOffset, prior.source, prior.index, prior.input.Caret(), prior.virtualState())
					return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
				}
				if selection.Start == selection.End && selection.Start > 0 && selection.End < state.rich.input.RuneCount() {
					splitSource := []byte(current.Text())
					startByte := byteOffsetOfRune(value, selection.Start)
					begin, beginErr := markdownedit.CrossBlockEdgeAt(splitSource, state.rich.block, startByte, false)
					finish, finishErr := markdownedit.CrossBlockEdgeAt(splitSource, state.rich.block, startByte, true)
					if beginErr == nil && finishErr == nil && begin.Offset <= finish.Offset {
						right := strings.TrimLeft(value[startByte:], " \t")
						trimSpaces := len(value[startByte:]) - len(right)
						finishOffset := finish.Offset
						if finishOffset+trimSpaces <= len(splitSource) && string(splitSource[finishOffset:finishOffset+trimSpaces]) == value[startByte:startByte+trimSpaces] {
							finishOffset += trimSpaces
						}
						insert := begin.Retain + newline + marker + finish.Retain
						candidate := string(splitSource[:begin.Offset]) + insert + string(splitSource[finishOffset:])
						blocks := markdownedit.Parse([]byte(candidate))
						rightStart := begin.Offset + len(begin.Retain) + len(newline) + len(marker)
						rightIndex := -1
						for idx, block := range blocks {
							if block.Editable && block.Kind == markdownedit.ListItem && block.Start == rightStart && block.Visible == right {
								rightIndex = idx
								break
							}
						}
						if rightIndex >= 0 {
							if err := current.EditRange(begin.Offset, finishOffset, insert); err != nil {
								state.message = err.Error()
								return gfx.EventResult{Handled: true, Repaint: true}
							}
							state.parseEditableMarkdown(current.Text())
							normalizeRenderedTasks(&state.parsed, blocks)
							mapping := renderedMapping(&state.parsed, blocks)
							nextIndex := state.rich.index + 1
							if current.Text() == candidate && nextIndex < len(mapping) && mapping[nextIndex] == rightIndex {
								input := text.NewEditor(right)
								input.MoveTo(0, false)
								history, position := state.rich.renderedHistory, state.rich.appliedEdits+state.rich.sourceHistoryOffset
								beforeVirtual := state.rich.virtualState()
								state.rich = renderedEditor{
									active: true, index: nextIndex, sourceIndex: rightIndex, documentID: current.ID,
									source: current.Text(), block: blocks[rightIndex], input: input,
								}
								state.rememberRenderedStructure(history, position, string(splitSource), nextIndex-1, selection.End, beforeVirtual)
								return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
							}
						}
					}
				}
			}
		}
	}
	source := []byte(current.Text())
	startByte, endByte := byteOffsetOfRune(value, selection.Start), byteOffsetOfRune(value, selection.End)
	begin, beginErr := markdownedit.CrossBlockEdgeAt(source, state.rich.block, startByte, false)
	finish, finishErr := markdownedit.CrossBlockEdgeAt(source, state.rich.block, endByte, true)
	mapped := beginErr == nil && finishErr == nil && begin.Offset <= finish.Offset
	if prose && mapped && selection.Start == selection.End && selection.Start > 0 && selection.End < state.rich.input.RuneCount() {
		insert := begin.Retain + newline + newline + finish.Retain
		candidate := string(source[:begin.Offset]) + insert + string(source[finish.Offset:])
		blocks := markdownedit.Parse([]byte(candidate))
		left, right, rightIndex := value[:startByte], value[endByte:], -1
		leftEnd := begin.Offset + len(begin.Retain)
		rightStart := leftEnd + 2*len(newline)
		rightEnd := state.rich.block.End + len(insert) - (finish.Offset - begin.Offset)
		validLeft := false
		for index, block := range blocks {
			if !block.Editable {
				continue
			}
			if block.Kind == state.rich.block.Kind && block.Start == state.rich.block.Start && block.End == leftEnd && block.Visible == left {
				validLeft = true
			}
			if block.Kind == markdownedit.Paragraph && block.Start == rightStart && block.End == rightEnd && block.Visible == right {
				rightIndex = index
			}
		}
		if validLeft && rightIndex >= 0 {
			index := state.rich.index + 1
			if err := current.EditRange(begin.Offset, finish.Offset, insert); err != nil {
				state.message = err.Error()
				return gfx.EventResult{Handled: true, Repaint: true}
			}
			state.parseEditableMarkdown(current.Text())
			mapping := renderedMapping(&state.parsed, blocks)
			if current.Text() == candidate && index < len(mapping) && mapping[index] == rightIndex {
				input := text.NewEditor(right)
				input.MoveTo(0, false)
				history, position := state.rich.renderedHistory, state.rich.appliedEdits+state.rich.sourceHistoryOffset
				beforeVirtual := state.rich.virtualState()
				state.rich = renderedEditor{
					active: true, index: index, sourceIndex: rightIndex, documentID: current.ID,
					source: current.Text(), block: blocks[rightIndex], input: input,
				}
				state.rememberRenderedStructure(history, position, string(source), index-1, selection.End, beforeVirtual)
				return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
			}
			state.specialHistorySourceFallback()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedModeID}
		}
	}
	state.message = "此处无法安全换行；原文未改，请手动切源码模式处理"
	return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
}

func nextListMarker(marker string) string {
	if marker == "- " || marker == "* " || marker == "+ " {
		return marker
	}
	if len(marker) < 3 || marker[len(marker)-1] != ' ' || marker[len(marker)-2] != '.' && marker[len(marker)-2] != ')' {
		return ""
	}
	for _, digit := range marker[:len(marker)-2] {
		if digit < '0' || digit > '9' {
			return ""
		}
	}
	number, err := strconv.Atoi(marker[:len(marker)-2])
	if err != nil || number == int(^uint(0)>>1) {
		return ""
	}
	return strconv.Itoa(number+1) + marker[len(marker)-2:]
}

func (state *model) removeVirtualParagraph() gfx.EventResult {
	rich := &state.rich
	if !rich.active || !rich.virtual || rich.index == 0 && rich.virtualDepth == 0 || rich.appliedEdits != 0 || rich.input.String() != "" || rich.input.Selection() != (text.Range{}) {
		return gfx.EventResult{}
	}
	current := state.session.Current()
	if current == nil || current.ID != rich.documentID || current.Text() != rich.source {
		return gfx.EventResult{}
	}
	if n := len(rich.structureUndo); n > 0 && rich.structureUndo[n-1].noBackspaceUndo {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
	}
	if _, handled := state.stepStructureHistory(true); handled {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	return gfx.EventResult{}
}

func (state *model) mergeRenderedParagraph() gfx.EventResult {
	rich := &state.rich
	if !rich.active || rich.virtual || rich.block.Kind != markdownedit.Paragraph || rich.index < 1 {
		return gfx.EventResult{}
	}
	if _, composing := rich.input.Composition(); composing {
		return gfx.EventResult{}
	}
	selection := rich.input.Selection()
	if selection.Start != 0 || selection.End != 0 {
		return gfx.EventResult{}
	}
	current := state.session.Current()
	if current == nil || current.Text() != rich.source {
		return gfx.EventResult{}
	}
	blocks := markdownedit.Parse([]byte(rich.source))
	mapping := renderedMapping(&state.parsed, blocks)
	previousIndex := rich.index - 1
	if previousIndex >= len(mapping) || mapping[previousIndex] < 0 {
		return state.refuseRenderedParagraphMerge()
	}
	previous := blocks[mapping[previousIndex]]
	if (previous.Kind != markdownedit.Paragraph && previous.Kind != markdownedit.Heading) || previous.End > rich.block.Start || rich.block.Start > len(rich.source) || rich.source[previous.End:rich.block.Start] != current.Newline()+current.Newline() {
		return state.refuseRenderedParagraphMerge()
	}
	merged := previous.Visible + rich.block.Visible
	candidate := rich.source[:previous.End] + rich.source[rich.block.Start:]
	parsed := markdownedit.Parse([]byte(candidate))
	mergedIndex := -1
	for index, block := range parsed {
		if block.Kind == previous.Kind && block.Editable && block.Start == previous.Start && block.End == previous.Start+len(merged) && block.Visible == merged {
			mergedIndex = index
			break
		}
	}
	if mergedIndex < 0 {
		return state.refuseRenderedParagraphMerge()
	}
	if err := current.EditRange(previous.End, rich.block.Start, ""); err != nil {
		state.message = err.Error()
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	state.parseEditableMarkdown(current.Text())
	nextMapping := renderedMapping(&state.parsed, parsed)
	if current.Text() != candidate || previousIndex >= len(nextMapping) || nextMapping[previousIndex] != mergedIndex {
		state.specialHistorySourceFallback()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedModeID}
	}
	input := text.NewEditor(merged)
	caret := utf8.RuneCountInString(previous.Visible)
	input.MoveTo(caret, false)
	history, position, beforeSource, beforeIndex := rich.renderedHistory, rich.appliedEdits+rich.sourceHistoryOffset, rich.source, rich.index
	state.rich = renderedEditor{
		active: true, index: previousIndex, sourceIndex: mergedIndex, documentID: current.ID,
		source: current.Text(), block: parsed[mergedIndex], input: input,
	}
	state.rememberRenderedStructure(history, position, beforeSource, beforeIndex, 0, nil)
	return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
}

func (state *model) refuseRenderedParagraphMerge() gfx.EventResult {
	state.message = "此处无法安全合并段落；原文未改，请手动切换源码模式修改"
	return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
}

func (rich *renderedEditor) refreshVirtualBlock() {
	kind := rich.block.Kind
	rich.block = markdownedit.Block{Kind: kind, Visible: rich.input.String()}
	if rich.virtualLiteral || rich.block.Visible == "" && kind != markdownedit.ListItem {
		return
	}
	for index, block := range markdownedit.Parse([]byte(rich.source)) {
		if matched, ok := matchVirtualBlock(block, kind, rich.virtualStart, rich.block.Visible); ok {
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
	if err := applyRenderedSource(current, rich.source, rich.block, string(next)); err != nil {
		state.message = err.Error()
		return false
	}
	rich.virtual = true
	rich.virtualStart, rich.virtualEnd = rich.block.Start, rich.block.End
	rich.virtualSuffix = ""
	rich.pendingCross, rich.crossInputChange, rich.crossSelection = true, true, beforeSelection
	rich.rememberCrossHistory(rich.source, current.Text(), rich.block.Visible, "", true)
	rich.appliedEdits++
	rich.undoneEdits = 0
	rich.source, rich.virtualEnd = current.Text(), rich.virtualStart
	rich.block = markdownedit.Block{Kind: markdownedit.Paragraph}
	rich.crossRedo, rich.structureRedo = nil, nil
	rich.trimHistory(current)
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
	if rich.virtualStart < 0 || rich.virtualEnd > len(rich.source) || rich.virtualStart > rich.virtualEnd || rich.virtualEnd-rich.virtualStart < len(rich.virtualSuffix) || !strings.HasSuffix(rich.source[rich.virtualStart:rich.virtualEnd], rich.virtualSuffix) {
		return nil, markdownedit.ErrStaleBlock
	}
	if rich.virtualLiteral {
		return []byte(rich.source[:rich.virtualStart] + literalMarkdown(value) + rich.virtualSuffix + rich.source[rich.virtualEnd:]), nil
	}
	next := []byte(rich.source[:rich.virtualStart] + value + rich.virtualSuffix + rich.source[rich.virtualEnd:])
	if value == "" {
		return next, nil
	}
	for _, block := range markdownedit.Parse(next) {
		if _, ok := matchVirtualBlock(block, rich.block.Kind, rich.virtualStart, value); ok {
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

package main

import (
	"bytes"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"markstack/internal/session"
)

// Command-sized rollout gates. A gate has no legacy counterpart once its
// regression suite passes; unsupported editor surfaces explicitly decline it.
const (
	renderedCommandPaste     = true
	renderedCommandSplit     = true
	renderedCommandMerge     = true
	renderedCommandIndent    = true
	renderedCommandBlockKind = true
)

func (state *model) markdownCommandSelection(event app.TextEvent) (editing.Selection, bool) {
	current, rich := state.session.Current(), &state.rich
	if current == nil || current.ReadOnly() || state.mode != renderedMode || !rich.active || rich.input == nil || rich.documentID != current.ID || rich.source != current.Text() || state.richComposing() || rich.pendingCross || rich.linkOutside || rich.virtualLiteral || rich.reveal == nil && rich.input.String() != rich.block.Visible {
		return editing.Selection{}, false
	}
	if rich.reveal != nil {
		sel := rich.reveal.selection(rich.input)
		sel.Affinity = editing.AffinityFromUpstream(rich.caretUpstream)
		return sel, sel.Validate(current.Text()) == nil
	}
	sel := directedCodeSelection(rich.input)
	if event.HasReplacement {
		sel = text.Range{Start: event.Replacement.Start, End: event.Replacement.End}
	}
	value := rich.input.String()
	a, b := byteOffsetOfRune(value, sel.Start), byteOffsetOfRune(value, sel.End)
	if rich.virtual {
		s := editing.TextSelection(rich.virtualStart+a, rich.virtualStart+b)
		return s, s.Validate(current.Text()) == nil
	}
	if rich.block.Start >= 0 && rich.block.End <= len(rich.source) && rich.source[rich.block.Start:rich.block.End] == value {
		s := editing.TextSelection(rich.block.Start+a, rich.block.Start+b)
		return s, s.Validate(current.Text()) == nil
	}
	locator := markdownedit.NewLocator([]byte(current.Text()))
	i := locator.BlockAt(rich.block.Start)
	if i < 0 || locator.Blocks[i].Visible != rich.block.Visible {
		return editing.Selection{}, false
	}
	start, end := locator.VisibleToSource(i, a), locator.VisibleToSource(i, b)
	if a == b && rich.caretUpstream {
		start = locator.VisibleToSourceUpstream(i, a)
		end = start
	}
	if a != b {
		lo, hi := min(a, b), max(a, b)
		start = locator.VisibleToSource(i, lo)
		end = locator.VisibleToSourceUpstream(i, hi)
		if a > b {
			start, end = end, start
		}
	}
	s := editing.TextSelection(start, end)
	s.Affinity = editing.AffinityFromUpstream(rich.caretUpstream)
	return s, s.Validate(current.Text()) == nil
}

func runeSelection(src []byte, s editing.Selection) text.Range {
	return text.Range{Start: utf8.RuneCount(src[:s.Anchor]), End: utf8.RuneCount(src[:s.Head])}
}

// applyMarkdownCommand validates before touching source, selection or Undo. The
// existing view-history metadata remains until M-E; source history is native.
func (state *model) applyMarkdownCommand(before editing.Selection, r command.Result, sourceHistory ...bool) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
	if state.selection.active {
		result.Focus = renderedSelectionID
	}
	current := state.session.Current()
	if current == nil || !state.pendingCompositionFocus().IsZero() {
		return result
	}
	if r.Err != nil {
		state.message = r.Err.Error()
		state.invalidator.Invalidate()
		return result
	}
	if len(r.Patches) == 0 {
		return result
	}
	source := current.Text()
	next := command.Apply([]byte(source), r.Patches)
	if !current.FitsSavedSize(len(next)) {
		state.message = "内容超过文档大小限制，原文未改"
		return result
	}
	if before.Validate(source) != nil || r.Sel.Validate(string(next)) != nil {
		return result
	}
	wasCrossSelection := state.selection.active
	wasAtomicSelection := state.selection.active && !state.selection.editable
	prior := state.rich
	history, position := state.renderedHistorySnapshot(current)
	beforeIndex, beforeCaret, beforeVirtual := prior.index, 0, prior.virtualState()
	if prior.input != nil {
		beforeCaret = prior.input.Caret()
	}
	if state.selection.active {
		beforeIndex = state.selection.anchorIndex
		beforeVirtual = state.selection.anchorVirtual
		anchor := renderedPlain(&state.parsed, beforeIndex)
		offset := min(len(anchor), max(0, state.selection.anchorOffset))
		beforeCaret = utf8.RuneCountInString(anchor[:offset])
	}
	patches := make([]session.Patch, len(r.Patches))
	for i, p := range r.Patches {
		patches[i] = session.Patch{Start: p.Start, End: p.End, Text: p.Text}
	}
	current.RememberViewSelection(before)
	if err := current.ApplyPatches(patches, runeSelection([]byte(source), before), runeSelection(next, r.Sel)); err != nil {
		state.message = err.Error()
		return result
	}
	current.RememberViewSelection(r.Sel)
	state.rich = renderedEditor{}
	state.table = tableEditor{}
	state.codeBlock = codeBlockEditor{}
	state.selection = renderedSelection{}
	state.parseEditableMarkdown(current.Text())
	restored := false
	if r.Slot != nil {
		s := r.Slot
		index := prior.index
		v := &renderedVirtualState{kind: s.Kind, start: s.Start, end: s.End, suffix: s.Suffix, insert: s.Insert, depth: s.Depth}
		restored = state.restoreRenderedStructureView(index, 0, v)
	} else {
		restored = state.restoreMarkdownCommandCaret(r.Sel)
	}
	if restored {
		if state.rich.input != nil || state.codeBlock.input != nil {
			state.rememberRenderedStructure(history, position, source, beforeIndex, beforeCaret, beforeVirtual)
			if n := len(state.rich.structureUndo); n > 0 {
				if len(sourceHistory) > 0 && sourceHistory[0] {
					state.rich.structureUndo[n-1].sourceBefore = &before
					state.rich.structureUndo[n-1].sourceAfter = &r.Sel
					state.rich.structureUndo[n-1].beforeReveal = prior.reveal != nil
					state.rich.structureUndo[n-1].afterReveal = state.rich.reveal != nil
				}
				if wasAtomicSelection {
					s := before
					state.rich.structureUndo[n-1].beforeAtomicSelection = &s
				}
				if !wasCrossSelection && prior.input != nil {
					selection := directedCodeSelection(prior.input)
					state.rich.structureUndo[n-1].commandSelection = selection.Start != selection.End
					state.rich.structureUndo[n-1].beforeCommandSelection = selection
				}
				if state.rich.virtual && state.rich.input != nil && state.rich.input.String() == "" && len(r.Patches) == 1 && r.Patches[0].Text == "" && prior.block.Kind != markdownedit.ListItem {
					state.rich.structureUndo[n-1].noBackspaceUndo = true
				}
			}
		}
		result.Focus = state.focusRequest
		state.message = ""
	} else {
		// The source selection remains authoritative even for a newly inserted raw
		// block. Retain the edit and offer the existing exact-source inspection.
		state.revealSourceLocation(r.Sel.Head, r.Sel.Head, "已定位插入位置")
		result.Focus = renderedModeID
	}
	state.historyReveal = true
	state.invalidator.Invalidate()
	return result
}

func (state *model) restoreMarkdownCommandCaret(sel editing.Selection) bool {
	current := state.session.Current()
	src := current.Text()
	at := sel.Head
	locator := markdownedit.NewLocator([]byte(src))
	blocks := markdownedit.Parse([]byte(src))
	normalizeRenderedTasks(&state.parsed, blocks)
	mapping := renderedMapping(&state.parsed, blocks)
	for row, mapped := range mapping {
		if mapped < 0 {
			continue
		}
		b := blocks[mapped]
		li := locator.BlockAt(b.Start)
		if li < 0 {
			continue
		}
		span := locator.Spans[li]
		if at < span.Start || at > b.End {
			continue
		}
		if b.Visible == "" && b.Kind == markdownedit.ListItem {
			start := b.Start
			line := strings.LastIndexByte(src[:start], '\n') + 1
			v := &renderedVirtualState{kind: b.Kind, start: start, end: start, insert: src[line:start]}
			if line > 0 {
				v.insert = current.Newline() + v.insert
			}
			if !state.restoreRenderedStructureView(row, 0, v) {
				return false
			}
			state.rich.block = b
			state.focusRequest = richInputID
			state.setInlineRevealSelection(sel)
			return true
		}
		a, z := locator.SourceToVisible(li, sel.Anchor), locator.SourceToVisible(li, sel.Head)
		if a < 0 || z < 0 || a > len(b.Visible) || z > len(b.Visible) {
			continue
		}
		state.activateRendered(row)
		if state.rich.active {
			state.rich.input.SetSelection(text.Range{Start: utf8.RuneCountInString(b.Visible[:a]), End: utf8.RuneCountInString(b.Visible[:z])})
			state.focusRequest = richInputID
			state.setInlineRevealSelection(sel)
			return true
		}
	}
	for row, b := range state.parsed.Blocks {
		if b.Kind != markdown.Code {
			continue
		}
		for _, block := range blocks {
			if block.Kind == markdownedit.FencedCode && block.Code.Editable && at >= block.Code.Start && at <= b.End {
				state.activateCodeBlock(row)
				if state.codeBlock.active {
					end := min(at, block.Code.Start+len(strings.ReplaceAll(block.Code.Visible, "\n", current.Newline())))
					p := strings.ReplaceAll(src[block.Code.Start:end], "\r\n", "\n")
					state.codeBlock.input.MoveTo(utf8.RuneCountInString(p), false)
					state.focusRequest = codeInputID
					return true
				}
			}
		}
	}
	// A blank paragraph has no AST node. Keep its exact gap in the view metadata.
	if at == len(src) || at < len(src) && strings.Trim(src[at:sourceLineEnd(src, at)], " \t\r") == "" {
		row := 0
		for _, b := range state.parsed.Blocks {
			if b.Start < at {
				row++
			}
		}
		end := at
		for end < len(src) && src[end] != '\n' {
			end++
		}
		if end < len(src) {
			end++
		}
		if strings.Trim(src[at:], "\r\n") == "" {
			end = len(src)
		}
		if strings.ContainsAny(src[at:end], " \t") {
			end = at
		}
		v := &renderedVirtualState{kind: markdownedit.Paragraph, start: at, end: end, suffix: src[at:end]}
		if at >= len(current.Newline()) && strings.HasSuffix(src[:at], current.Newline()) {
			v.insert = current.Newline()
			if at >= 2*len(current.Newline()) && strings.HasSuffix(src[:at], current.Newline()+current.Newline()) {
				v.insert += current.Newline()
			}
		}
		if state.restoreRenderedStructureView(row, 0, v) {
			state.focusRequest = richInputID
			state.setInlineRevealSelection(sel)
			return true
		}
	}
	return false
}

func (state *model) pasteRenderedCommand(event app.TextEvent) (app.TextState, bool) {
	if !renderedCommandPaste || event.Kind != app.TextPaste || state.rich.linkContinuePending || state.rich.block.IsCard() || !state.literalQuoteCommandSurface() && state.rich.active && state.rich.block.Start >= 0 && state.rich.block.End <= len(state.rich.source) && state.rich.source[state.rich.block.Start:state.rich.block.End] != state.rich.block.Visible {
		return app.TextState{}, false
	}
	sel, ok := state.markdownCommandSelection(event)
	if !ok {
		return app.TextState{}, false
	}
	r := command.InsertMarkdown([]byte(state.rich.source), sel, event.Text, state.session.Current().Newline())
	if state.rich.block.Kind == markdownedit.Quote && r.Err == nil {
		// A paste that introduces a nested editor surface must not strand the
		// caret in a read-only composite quote after committing the source.
		if !state.editableQuoteCommandResult(r) {
			state.message = "此引用中的嵌套结构暂不支持粘贴，原文未改"
			return renderedHistoryInputState(state.rich.input), true
		}
	}
	result := state.applyMarkdownCommand(sel, r)
	state.focusRequest = result.Focus
	input := state.rich.input
	if state.codeBlock.active {
		input = state.codeBlock.input
	}
	next := renderedHistoryInputState(input)
	next.Redraw = true
	return next, true
}

func (state *model) editableQuoteCommandResult(r command.Result) bool {
	next := command.Apply([]byte(state.rich.source), r.Patches)
	l := markdownedit.NewLocator(next)
	i := l.BlockAt(r.Sel.Head)
	return i >= 0 && l.Blocks[i].Editable && l.Blocks[i].Kind == markdownedit.Quote && r.Sel.Head >= l.Blocks[i].Start && r.Sel.Head <= l.Blocks[i].End
}

func (state *model) literalQuoteCommandSurface() bool {
	if state.rich.block.Kind != markdownedit.Quote {
		return false
	}
	l := markdownedit.NewLocator([]byte(state.rich.source))
	i := l.BlockAt(state.rich.block.Start)
	if i < 0 {
		return false
	}
	for _, in := range l.Blocks[i].Inlines {
		if in.Kind != "block-marker" {
			return false
		}
	}
	return l.Blocks[i].Editable
}

func (state *model) splitRenderedCommand() (gfx.EventResult, bool) {
	if !renderedCommandSplit || state.rich.block.IsCard() {
		return gfx.EventResult{}, false
	}
	sel, ok := state.markdownCommandSelection(app.TextEvent{})
	if !ok {
		return gfx.EventResult{}, false
	}
	locator := markdownedit.NewLocator([]byte(state.rich.source))
	a, b := sel.Range()
	for _, block := range locator.Blocks {
		for _, in := range block.Inlines {
			if in.Kind == "link" && (a > in.Span.Start && a < in.Span.End || b > in.Span.Start && b < in.Span.End) {
				return gfx.EventResult{}, false
			}
		}
	}
	var r command.Result
	if slot := state.markdownCommandSlot(); slot != nil {
		r = command.SplitSlot([]byte(state.rich.source), sel, *slot, state.session.Current().Newline())
	} else {
		r = command.Split([]byte(state.rich.source), sel, state.session.Current().Newline())
	}
	if state.rich.block.Kind == markdownedit.Quote && r.Err == nil && !state.editableQuoteCommandResult(r) {
		return gfx.EventResult{}, false
	}
	return state.applyMarkdownCommand(sel, r), true
}

func (state *model) markdownCommandSlot() *command.Slot {
	if !state.rich.virtual {
		return nil
	}
	v := state.rich.virtualState()
	return &command.Slot{Kind: v.kind, Start: v.start, End: v.end, Suffix: v.suffix, Insert: v.insert, Depth: v.depth}
}

func (state *model) mergeRenderedCommand() (gfx.EventResult, bool) {
	if !renderedCommandMerge || state.rich.block.IsCard() || state.rich.input == nil || state.rich.input.Selection() != (text.Range{}) {
		return gfx.EventResult{}, false
	}
	sel, ok := state.markdownCommandSelection(app.TextEvent{})
	if !ok {
		return gfx.EventResult{}, false
	}
	if slot := state.markdownCommandSlot(); slot != nil {
		if state.rich.appliedEdits != 0 || state.rich.input.String() != "" || state.rich.index == 0 && slot.Depth == 0 {
			return gfx.EventResult{}, false
		}
		r := command.MergeBackwardSlot([]byte(state.rich.source), sel, *slot, state.session.Current().Newline())
		if r.UndoSlot {
			if n := len(state.rich.structureUndo); n > 0 && state.rich.structureUndo[n-1].noBackspaceUndo {
				return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}, true
			}
			if _, handled := state.stepStructureHistory(true); handled {
				return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}, true
			}
			return gfx.EventResult{}, false
		}
		return state.applyMarkdownCommand(sel, r), true
	}
	return state.applyMarkdownCommand(sel, command.MergeBackward([]byte(state.rich.source), sel, state.session.Current().Newline())), true
}

func (state *model) applyRenderedSelectionCommand(inserted string, split bool) gfx.EventResult {
	current := state.session.Current()
	selection := state.selection
	if current == nil || !selection.active || selection.documentID != current.ID || selection.source != current.Text() || !state.pendingCompositionFocus().IsZero() {
		return gfx.EventResult{Handled: true, Focus: renderedSelectionID}
	}
	sel, deletable := state.renderedDeletionSelection(selection)
	if !selection.editable && (inserted != "" || split || !deletable) {
		state.message = "请完整选择只读块后删除或剪切"
		return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedSelectionID}
	}
	if err := sel.Validate(current.Text()); err != nil {
		state.message = err.Error()
		return gfx.EventResult{Handled: true, Focus: renderedSelectionID}
	}
	var r command.Result
	if split {
		r = command.Split([]byte(current.Text()), sel, current.Newline())
	} else if inserted == "" {
		r = command.DeleteRange([]byte(current.Text()), sel, current.Newline())
	} else {
		r = command.InsertMarkdown([]byte(current.Text()), sel, inserted, current.Newline())
	}
	return state.applyMarkdownCommand(sel, r)
}

// commandOrdinaryReplacement is used only by the established literal block
// typing path, preserving the input editor's composition/typing history.
func (state *model) commandOrdinaryReplacement(source string, block markdownedit.Block, value string) ([]byte, error) {
	if block.Kind != markdownedit.Paragraph || block.Visible != source[block.Start:block.End] {
		return markdownedit.Replace([]byte(source), block, value)
	}
	patches := command.Diff([]byte(block.Visible), []byte(value))
	if len(patches) == 0 {
		return []byte(source), nil
	}
	p := patches[0]
	if strings.ContainsAny(p.Text+block.Visible[p.Start:p.End], "\r\n`~|#>*_-+=![]\\&<$") {
		return markdownedit.Replace([]byte(source), block, value)
	}
	if state.rich.commandSnapshot == nil || !bytes.Equal(state.rich.commandSnapshot.Source, []byte(source)) {
		state.rich.commandSnapshot = markdownedit.ParseSnapshot([]byte(source))
	}
	sel := editing.TextSelection(block.Start+p.Start, block.Start+p.End)
	r := command.InsertTextIn(state.rich.commandSnapshot, sel, p.Text, state.session.Current().Newline())
	if r.Err != nil {
		return nil, r.Err
	}
	state.rich.commandSnapshot = r.Snapshot
	return command.Apply([]byte(source), r.Patches), nil
}

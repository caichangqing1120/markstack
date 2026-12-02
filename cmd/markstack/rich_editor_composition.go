package main

import (
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/internal/editing"
	"markstack/internal/markdownedit"
)

// pendingCompositionFocus names the native editor that owns uncommitted
// composition text, so a block or mode switch can keep the marked text and its
// focus instead of clearing the editor that holds it.
func (state *model) pendingCompositionFocus() gfx.ID {
	if state.rich.active && state.rich.input != nil && state.richComposing() {
		return richInputID
	}
	if state.codeBlock.active && state.codeBlockComposing() {
		return codeInputID
	}
	if state.codeBlock.languageInput != nil {
		if _, composing := state.codeBlock.languageInput.Composition(); composing {
			return codeLanguageInputID
		}
	}
	if state.table.active && state.table.input != nil && state.tableComposing() {
		return tableInputID
	}
	if state.html.active && state.html.input != nil && state.htmlComposing() {
		return htmlInputID
	}
	if current := state.session.Current(); current != nil && current.Composing() {
		return sourceID
	}
	return gfx.ID{}
}

func (state *model) projectRenderedComposition() {
	rich := &state.rich
	current := state.session.Current()
	if state.mode != renderedMode || !rich.active || rich.virtual || rich.input == nil || current == nil ||
		rich.reveal != nil || rich.documentID != current.ID || rich.source != current.Text() || rich.index < 0 || rich.index >= len(state.parsed.Blocks) {
		return
	}
	marked, composing := rich.input.Composition()
	plain := renderedPlain(&state.parsed, rich.index)
	if !composing || plain != rich.block.Visible && plain != strings.TrimRight(rich.block.Visible, " ") {
		return
	}
	value := rich.input.String()
	start, end := byteOffsetOfRune(value, marked.Start), byteOffsetOfRune(value, marked.End)
	prefix, suffix := value[:start], value[end:]
	original := rich.block.Visible
	if len(prefix)+len(suffix) > len(original) || !strings.HasPrefix(original, prefix) || !strings.HasSuffix(original, suffix) {
		return
	}
	from, to := len(prefix), len(original)-len(suffix)
	if !markdownedit.EditableRange(rich.block, from, to) {
		state.projectCrossStyleComposition(from, to, value[start:end])
		return
	}
	spans := state.parsed.Spans(&state.parsed.Blocks[rich.index])
	offset := 0
	for index := range spans {
		span := &spans[index]
		if from >= offset && to <= offset+len(span.Text) {
			span.Text = span.Text[:from-offset] + value[start:end] + span.Text[to-offset:]
			return
		}
		offset += len(span.Text)
	}
	if from >= len(plain) && len(plain) < len(original) {
		state.projectCrossStyleComposition(from, to, value[start:end])
	}
}

func (state *model) projectCrossStyleComposition(from, to int, marked string) {
	rich := &state.rich
	var next []byte
	var err error
	plain := renderedPlain(&state.parsed, rich.index)
	if from >= len(plain) && len(plain) < len(rich.block.Visible) && strings.TrimRight(rich.block.Visible, " ") == plain {
		next, err = markdownedit.Replace([]byte(rich.source), rich.block, rich.input.String())
	} else {
		next, err = markdownedit.ReplaceSelection([]byte(rich.source), rich.block, from, to, marked)
	}
	if err != nil {
		return
	}
	projected := &state.compositionPreview
	projected.Parse(string(next))
	if len(projected.Blocks) != len(state.parsed.Blocks) || renderedPlain(projected, rich.index) != rich.input.String() {
		return
	}
	for index := range projected.Blocks {
		before, after := &state.parsed.Blocks[index], &projected.Blocks[index]
		if before.Kind != after.Kind || before.Level != after.Level || before.Quote != after.Quote ||
			before.Number != after.Number || before.Columns != after.Columns || before.Info != after.Info || before.Text != after.Text {
			return
		}
		if index != rich.index {
			original, spans := state.parsed.Spans(before), projected.Spans(after)
			if len(original) != len(spans) {
				return
			}
			copy(spans, original)
		}
		after.Start, after.End = before.Start, before.End
	}
	state.parsed, state.compositionPreview = state.compositionPreview, state.parsed
}

func (state *model) onRenderedTextEvent(event app.TextEvent) (app.TextState, error) {
	rich := &state.rich
	if rich.reveal == nil && rich.input != nil && event.Kind == app.TextInsert && strings.HasPrefix(event.Text, " ") && rich.input.Selection() == (text.Range{}) {
		// Native replacement ranges refer to Visible, before the prefix is
		// installed. Convert once through source; never insert at prefix byte 0.
		var replacement editing.Selection
		valid := true
		if event.HasReplacement {
			replacement, valid = inlineSourceSelection(rich.source, rich.block, text.Range{Start: event.Replacement.Start, End: event.Replacement.End})
		}
		if valid {
			state.refreshInlineReveal()
		}
		if event.HasReplacement && rich.reveal != nil {
			p := rich.reveal
			event.Replacement = app.TextRange{Start: utf8.RuneCountInString(p.value[:p.viewAt(replacement.Anchor)]), End: utf8.RuneCountInString(p.value[:p.viewAt(replacement.Head)])}
		}
	}
	if rich.reveal != nil {
		result, _ := state.onInlineRevealText(event)
		return result, nil
	}
	if rich.input == nil {
		return app.TextState{}, nil
	}
	if result, handled := state.pasteRenderedCommand(event); handled {
		return result, nil
	}
	if event.Kind == app.TextPaste && strings.ContainsAny(event.Text, "\r\n\u0085\u2028\u2029") {
		state.message = state.local("多行内容无法安全粘贴到此排版块；原文未改，请手动切换源码模式", "Cannot safely paste multiple lines into this rendered block; source unchanged. Edit in source mode.")
		state.invalidator.Invalidate()
		result := app.TextStateOf(rich.input)
		result.Redraw = true
		return result, nil
	}

	if _, composing := rich.input.Composition(); !composing && state.slashTextEvent(event) {
		state.invalidator.Invalidate()
		return state.m2TextResult(), nil
	}
	if state.slash.documentID != 0 && event.Kind == app.TextCommandEvent && event.Command == app.TextInsertNewline {
		if result := state.onSlashKey(gfx.KeyEvent{Key: gfx.KeyEnter, Target: richInputID}); result.Handled {
			state.focusRequest = result.Focus
			return state.m2TextResult(), nil
		}
	}
	if current := state.session.Current(); current != nil && rich.active && rich.documentID == current.ID && rich.source == current.Text() && !rich.pendingCross && rich.input.String() != rich.block.Visible {
		if _, composing := rich.input.Composition(); !composing {
			var err error
			if rich.virtual {
				_, err = virtualBlockSource(rich, rich.input.String())
			} else {
				_, err = rich.replaceVisible(rich.input.String())
			}
			if err == nil {
				state.syncRendered(current)
				rich = &state.rich
			}
		}
	}
	if event.Kind == app.TextCommandEvent && event.Command == app.TextInsertNewline {
		if _, composing := rich.input.Composition(); !composing {
			if result := state.enterM2Marker(); result.Handled {
				state.focusRequest = result.Focus
				state.invalidator.Invalidate()
				return state.m2TextResult(), nil
			}
			if result := state.insertRenderedNewline(); result.Handled {
				state.focusRequest = result.Focus
				state.invalidator.Invalidate()
				return state.m2TextResult(), nil
			}
		}
	}
	if event.Kind == app.TextCancelComposition {
		// The input method cancelled: CancelComposition restores the text and
		// selection the marked string replaced, so this is not an edit and must
		// leave no composition-only state behind.
		event.Apply(rich.input)
		rich.compositionEdit = false
		rich.compositionStart = text.Range{}
		rich.pendingCross = false
		rich.virtualEdit = false
		state.invalidator.Invalidate()
		return app.TextStateOf(rich.input), nil
	}
	if rich.linkContinuePending {
		selection := rich.input.Selection()
		if event.Kind == app.TextSetSelection && (event.Selection.Start != selection.Start || event.Selection.End != selection.End) {
			rich.linkContinuePending = false
			rich.linkContinueSourceEnd = 0
		} else if (event.Kind == app.TextInsert || event.Kind == app.TextPaste || event.Kind == app.TextSetMarked && event.Text != "") && !event.HasReplacement {
			if current := state.session.Current(); current != nil && max(selection.Start, selection.End) == rich.linkContinueCaret && rich.source == current.Text() {
				rich.input.MoveTo(rich.linkContinueCaret, false)
				rich.linkOutside = rich.linkContinueSourceEnd > 0 || rich.block.StandaloneLink() && rich.linkContinueCaret == rich.input.RuneCount()
			}
			rich.linkContinuePending = false
		}
	}
	value := rich.input.String()
	if rich.linkOutside {
		boundary := utf8.RuneCountInString(rich.block.Visible)
		if rich.linkContinueSourceEnd > 0 {
			boundary = rich.linkContinueCaret
		}
		switch event.Kind {
		case app.TextSetSelection:
			if _, composing := rich.input.Composition(); !composing &&
				(!rich.caretFromPointer || event.Selection.Start != boundary || event.Selection.End != boundary) {
				rich.linkOutside = false
				rich.linkContinueSourceEnd = 0
			}
		case app.TextInsert, app.TextPaste:
			if _, composing := rich.input.Composition(); !composing {
				selection := rich.input.Selection()
				start, end := selection.Start, selection.End
				if event.HasReplacement {
					start, end = event.Replacement.Start, event.Replacement.End
				}
				if start != boundary || end != boundary {
					rich.linkOutside = false
					rich.linkContinueSourceEnd = 0
				}
			}
		case app.TextCommandEvent:
			rich.linkOutside = false
			rich.linkContinueSourceEnd = 0
		}
	}
	if event.Kind != app.TextSetSelection || !rich.caretFromPointer || rich.caretByte < 0 || rich.caretByte > len(value) ||
		event.Selection.End != utf8.RuneCountInString(value[:rich.caretByte]) {
		rich.caretUpstream = false
	}
	rich.caretFromPointer, rich.wrapGoalActive = false, false
	if event.Kind == app.TextPasteNoText {
		current := state.session.Current()
		if current == nil || !rich.active || rich.virtual || rich.source != current.Text() || rich.block.Kind != markdownedit.Paragraph ||
			rich.block.Start < 0 || rich.block.End > len(rich.source) || rich.source[rich.block.Start:rich.block.End] != rich.block.Visible {
			state.message = "此排版位置无法安全粘贴图片；请切源码模式"
			return app.TextStateOf(rich.input), nil
		}
		selection := rich.input.Selection()
		if selection.Start != selection.End {
			state.message = "请将光标定位到单个文字位置再粘贴图片"
			return app.TextStateOf(rich.input), nil
		}
		position := rich.block.Start + byteOffsetOfRune(rich.input.String(), selection.Start)
		if err := state.pasteMarkdownClipboardImage(current, position, position); err != nil {
			state.message = err.Error()
			return app.TextStateOf(rich.input), nil
		}
		result := app.TextStateOf(rich.input)
		result.Redraw = true
		if state.imageHost.paste != nil {
			state.invalidator.Invalidate()
			return result, nil
		}
		state.deactivateRenderedView(current)
		state.parseEditableMarkdown(current.Text())
		state.focusRequest = renderedModeID
		state.invalidator.Invalidate()
		return app.TextState{Redraw: true}, nil
	}
	if event.Kind == app.TextCommandEvent && event.Command == app.TextDeleteBackward {
		if result := state.mergeRenderedParagraph(); result.Handled {
			state.focusRequest = result.Focus
			state.invalidator.Invalidate()
			next := renderedHistoryInputState(state.rich.input)
			next.Redraw = true
			return next, nil
		}
	}
	marked, composing := rich.input.Composition()
	if rich.virtual && !composing && (event.Kind != app.TextCommandEvent || event.Command != app.TextUndo && event.Command != app.TextRedo) {
		rich.virtualBeforeSelect = rich.input.Selection()
		if rich.input.Caret() == rich.virtualBeforeSelect.Start {
			rich.virtualBeforeSelect.Start, rich.virtualBeforeSelect.End = rich.virtualBeforeSelect.End, rich.virtualBeforeSelect.Start
		}
		if event.HasReplacement {
			rich.virtualBeforeSelect = text.Range{Start: event.Replacement.Start, End: event.Replacement.End}
		}
		rich.virtualEdit = true
	}
	if composing {
		if event.HasReplacement && event.Replacement.Start == marked.Start && event.Replacement.End == marked.End &&
			(event.Kind == app.TextSetMarked || event.Kind == app.TextInsert || event.Kind == app.TextPaste) {
			event.HasReplacement = false
		}
		if event.Kind == app.TextPaste {
			event.Kind = app.TextInsert
		}
	}
	if event.Kind == app.TextSetMarked && !composing {
		rich.compositionStart = rich.input.Selection()
		if event.HasReplacement {
			rich.compositionStart = text.Range{Start: event.Replacement.Start, End: event.Replacement.End}
		}
		rich.compositionEdit = false
	}
	if event.Kind == app.TextCommandEvent && event.Command == app.TextUndo && composing {
		if rich.compositionEdit {
			event.Apply(rich.input)
		} else {
			rich.input.SetSelection(rich.compositionStart)
		}
		rich.pendingCross = false
		rich.virtualEdit = false
		return app.TextStateOf(rich.input), nil
	}
	if event.Kind == app.TextCommandEvent && !composing && (event.Command == app.TextUndo || event.Command == app.TextRedo) {
		state.historyReveal = true
		current := state.session.Current()
		if current == nil || current.ID != rich.documentID {
			return app.TextStateOf(rich.input), nil
		}
		stack := rich.crossUndo
		hasInputHistory := rich.input.CanUndo()
		if event.Command == app.TextRedo {
			stack = rich.crossRedo
			hasInputHistory = rich.input.CanRedo()
		}
		if len(stack) > 0 && (!stack[len(stack)-1].inputChanged || !hasInputHistory) {
			if result, handled := state.stepCrossHistory(event.Command == app.TextUndo, false); handled {
				return result, nil
			}
		}
	}
	if !rich.virtual && !composing && (event.Kind == app.TextInsert || event.Kind == app.TextPaste || event.Kind == app.TextSetMarked || event.Kind == app.TextCommandEvent && (event.Command == app.TextDeleteBackward || event.Command == app.TextDeleteForward)) {
		selection := rich.input.Selection()
		start, end := selection.Start, selection.End
		if event.HasReplacement {
			start, end = event.Replacement.Start, event.Replacement.End
		}
		value := rich.input.String()
		startByte, endByte := byteOffsetOfRune(value, start), byteOffsetOfRune(value, end)
		crossEdit := !markdownedit.EditableRange(rich.block, startByte, endByte)
		if !crossEdit && startByte < endByte && event.Text == "" &&
			(event.Kind == app.TextPaste || event.Kind == app.TextCommandEvent) {
			_, err := markdownedit.RemoveInlineToken([]byte(rich.source), rich.block, startByte, endByte)
			crossEdit = err == nil
		}
		if crossEdit {
			replacement := event.Text
			if event.Kind == app.TextCommandEvent {
				replacement = ""
			}
			if _, err := markdownedit.ReplaceSelection([]byte(rich.source), rich.block, startByte, endByte, replacement); err != nil {
				state.message = "跨格式选区无法安全替换；原文未改，请切源码模式处理"
				state.invalidator.Invalidate()
				result := app.TextStateOf(rich.input)
				result.Redraw = true
				return result, nil
			}
			rich.input.BreakUndoGroup()
			rich.pendingCross = true
			rich.crossStart, rich.crossEnd = startByte, endByte
			rich.crossSelection = text.Range{Start: start, End: end}
			caret := rich.input.Caret()
			if event.HasReplacement {
				caret = event.Replacement.End
			}
			if caret == start {
				rich.crossSelection.Start, rich.crossSelection.End = rich.crossSelection.End, rich.crossSelection.Start
			}
			rich.crossInputChange = false
		}
	}
	previous := rich.input.String()
	beforeSelection := rich.input.Selection()
	if rich.input.Caret() == beforeSelection.Start {
		beforeSelection.Start, beforeSelection.End = beforeSelection.End, beforeSelection.Start
	}
	if event.HasReplacement {
		beforeSelection = text.Range{Start: event.Replacement.Start, End: event.Replacement.End}
	}
	if composing {
		beforeSelection = rich.compositionStart
	}
	hadInputHistory := false
	if event.Kind == app.TextCommandEvent {
		switch event.Command {
		case app.TextUndo:
			hadInputHistory = rich.input.CanUndo()
		case app.TextRedo:
			hadInputHistory = rich.input.CanRedo()
		}
	}
	event.Apply(rich.input)
	if previous != rich.input.String() {
		if rich.pendingCross {
			rich.crossInputChange = true
		}
		if composing || event.Kind == app.TextSetMarked {
			rich.compositionEdit = true
		}
	}
	if event.Kind != app.TextCommandEvent || event.Command != app.TextUndo && event.Command != app.TextRedo {
		if event.Kind == app.TextInsert && !composing && previous == "" && rich.input.String() == "/" {
			state.startSlashMenu(false)
		}
		if _, pending := rich.input.Composition(); !pending && (previous != rich.input.String() || composing && rich.block.Visible != rich.input.String()) {
			if event.Kind == app.TextInsert && !composing && state.updateM2Typing(beforeSelection.End) {
				return state.m2TextResult(), nil
			}
			if composing && rich.block.Kind == markdownedit.Paragraph && (m2Marker.MatchString(rich.input.String()) || m2SpaceKind(rich.input.String()) != "") {
				if start, end, ok := state.m2ParagraphRange(); ok && state.stageM2Literal(start, end, rich.input.String(), beforeSelection.End, markdownedit.Paragraph) {
					return state.m2TextResult(), nil
				}
			}
			if state.syncM2Literal(beforeSelection.End) {
				return state.m2TextResult(), nil
			}
		}
		if previous != "" && rich.input.String() == "" {
			if _, pending := rich.input.Composition(); !pending && state.finishRenderedEmptyParagraph(beforeSelection) {
				return renderedHistoryInputState(state.rich.input), nil
			}
		}
		return app.TextStateOf(rich.input), nil
	}
	undo := event.Command == app.TextUndo
	if result, handled := state.stepCrossHistory(undo, hadInputHistory); handled {
		return result, nil
	}
	if previous == rich.input.String() {
		return state.stepSourceHistory(event.Command, hadInputHistory), nil
	}
	limit := rich.appliedEdits
	if !undo {
		limit = rich.undoneEdits
	}
	var next []byte
	var err error
	if rich.virtual {
		next, err = virtualBlockSource(rich, rich.input.String())
	} else {
		next, err = markdownedit.Replace([]byte(rich.source), rich.block, rich.input.String())
	}
	if err != nil {
		state.restoreRenderedHistory(undo, 0)
		return app.TextStateOf(rich.input), nil
	}
	current := state.session.Current()
	want := string(next)
	steps := 0
	for current.Text() != want && steps < limit {
		var changed bool
		if undo {
			changed = current.Editor.Undo()
		} else {
			changed = current.Editor.Redo()
		}
		if !changed {
			break
		}
		steps++
	}
	if current.Text() != want {
		state.restoreRenderedHistory(undo, steps)
		state.message = "无法同步撤销历史；原文未改变"
		return app.TextStateOf(rich.input), nil
	}
	if rich.virtual {
		rich.moveVirtualTextHistory(undo, steps)
	}
	if undo {
		rich.appliedEdits -= steps
		rich.undoneEdits += steps
	} else {
		rich.appliedEdits += steps
		rich.undoneEdits -= steps
	}
	rich.source = current.Text()
	rich.trimHistory(current)
	if rich.virtual {
		rich.virtualEnd = rich.virtualStart + len(rich.input.String()) + len(rich.virtualSuffix)
		rich.refreshVirtualBlock()
		return app.TextStateOf(rich.input), nil
	}
	blocks := markdownedit.Parse([]byte(rich.source))
	if rich.sourceIndex < len(blocks) && blocks[rich.sourceIndex].Editable && blocks[rich.sourceIndex].Visible == rich.input.String() {
		rich.block = blocks[rich.sourceIndex]
	}
	return app.TextStateOf(rich.input), nil
}

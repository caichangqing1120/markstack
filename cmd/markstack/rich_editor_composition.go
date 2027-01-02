package main

import (
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/editing"
	"markstack/internal/editorcore"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"markstack/internal/markdownview"
)

// pendingCompositionFocus names the native editor that owns uncommitted
// composition text, so a block or mode switch can keep the marked text and its
// focus instead of clearing the editor that holds it.
func (state *model) pendingCompositionFocus() gfx.ID {
	if id, composing := (activeSurfaceController{state: state}).Composing(); composing {
		return id
	}
	return gfx.ID{}
}

func (state *model) projectRenderedComposition() {
	rich := &state.rich
	current := state.session.Current()
	if state.mode != renderedMode || !rich.active || rich.virtual || rich.input == nil || current == nil ||
		rich.revealState.active != nil || rich.documentID != current.ID || rich.source != current.Text() || rich.index < 0 || rich.index >= len(state.parsed.Blocks) {
		return
	}
	marked, composing := rich.input.Composition()
	plain := markdownview.Plain(&state.parsed, rich.index)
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
	rb := &state.parsed.Blocks[rich.index]
	spans := state.parsed.Spans(rb)
	offset := 0
	for index := range spans {
		span := &spans[index]
		if from >= offset && to <= offset+len(span.Text) {
			if len(spans) == 1 && span.Style == 0 && span.Link == "" && span.Image == "" && span.Text == original {
				state.preview.compBaseline = compositionProjectionBaseline{
					active:     true,
					documentID: current.ID,
					source:     rich.source,
					blockIndex: rich.index,
					blockText:  rb.Text,
					spanText:   span.Text,
				}
			}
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
	plain := markdownview.Plain(&state.parsed, rich.index)
	if from >= len(plain) && len(plain) < len(rich.block.Visible) && strings.TrimRight(rich.block.Visible, " ") == plain {
		next, err = markdownedit.Replace([]byte(rich.source), rich.block, rich.input.String())
	} else {
		next, err = markdownedit.ReplaceSelection([]byte(rich.source), rich.block, from, to, marked)
	}
	if err != nil {
		return
	}
	projected := &state.rich.imeState.preview
	// Match the committed projection, including literal HTML and technical
	// spans. Viva alone hides comments and would invalidate adjacent rows.
	formulas, display := markdownview.Parse(projected, string(next), true)
	if len(projected.Blocks) != len(state.parsed.Blocks) || markdownview.Plain(projected, rich.index) != rich.input.String() {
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
	state.parsed, state.rich.imeState.preview = state.rich.imeState.preview, state.parsed
	state.preview.formulas, state.preview.displayMath = formulas, display
}

func (state *model) onRenderedTextEvent(event vivaapp.TextEvent) (vivaapp.TextState, error) {
	return applyRenderedTextEvent(state, event, true)
}

func applyRenderedTextEvent(state *model, event vivaapp.TextEvent, automaticPaste bool) (vivaapp.TextState, error) {
	state.viewport.Stop()
	if state.rich.input != nil && state.rich.richComposing() && textSelectionEvent(event) {
		return vivaapp.TextStateOf(state.rich.input), nil
	}
	if event.Kind == vivaapp.TextCommandEvent && (event.Command == vivaapp.TextMoveWordRight || event.Command == vivaapp.TextMoveLineEnd) && state.aiCtrl().ghostSuggestionValid() {
		if state.aiCtrl().acceptAIGhost(true) {
			return state.rich.m2TextResult(), nil
		}
	}
	if event.Kind == vivaapp.TextCommandEvent && event.Command == vivaapp.TextSelectAll && expandSelectAllRendered(state, state.rich.input) {
		return vivaapp.TextState{Redraw: true}, nil
	}
	rich := &state.rich
	if rich.revealState.active == nil && rich.input != nil && event.Kind == vivaapp.TextInsert && event.HasReplacement && strings.HasPrefix(event.Text, " ") && rich.input.Selection() == (text.Range{}) {
		// Native replacement ranges name the old Visible surface. Map them once
		// before installing the explicit source-prefix editor.
		replacement, valid := inlineSourceSelection(rich.source, rich.block, text.Range{Start: event.Replacement.Start, End: event.Replacement.End})
		if valid {
			state.refreshInlineReveal()
		}
		if rich.revealState.active != nil {
			p := rich.revealState.active
			event.Replacement = vivaapp.TextRange{Start: utf8.RuneCountInString(p.Value[:p.ViewAt(replacement.Anchor)]), End: utf8.RuneCountInString(p.Value[:p.ViewAt(replacement.Head)])}
		}
	}
	if event.Kind == vivaapp.TextCommandEvent && event.Command == vivaapp.TextInsertLineBreak && rich.input != nil {
		if rich.richComposing() || rich.revealState.live != nil {
			return vivaapp.TextStateOf(rich.input), nil
		}
		if sel, ok := state.markdownCommandSelection(event); ok {
			prior := *rich
			result := applyMarkdownCommandWithSelection(state, sel, command.HardBreak([]byte(rich.source), sel, state.session.Current().Newline()), false)
			// Native caret queries can arrive before the next paint. Keep the
			// same row origin and remeasure the new text, never reuse stale offsets.
			if rich.active && rich.input != nil && rich.index == prior.index && rich.source != prior.source && prior.wrapCanvas != nil && prior.wrapWidth > 0 {
				rich.wrapCanvas, rich.rect, rich.wrapSize, rich.wrapWidth, rich.face, rich.wrapped = prior.wrapCanvas, prior.rect, prior.wrapSize, prior.wrapWidth, prior.face, true
				w := prior.wrapCache
				rich.wrapCache = renderedWrapCache{x: w.x, y: w.y, weight: w.weight, lineHeight: w.lineHeight,
					rows: rich.wrapCanvas.WrapRows(nil, rich.input.String(), rich.wrapSize, w.weight, rich.wrapWidth)}
			}
			state.focusRequest = result.Focus
			state.invalidator.Invalidate()
			return state.rich.m2TextResult(), nil
		}
		if !rich.virtual {
			return vivaapp.TextStateOf(rich.input), nil
		}
	}
	if rich.revealState.live != nil {
		result, _ := (activeSurfaceController{state: state}).onLiveSpanText(event)
		return result, nil
	}
	if rich.input != nil {
		if result, handled := tryRenderedSelectionSmartWrap(state, event); handled {
			return result, nil
		}
	}
	if rich.revealState.active != nil {
		result, _ := state.onInlineRevealText(event)
		return result, nil
	}
	if rich.input == nil {
		return vivaapp.TextState{}, nil
	}
	// Visible-text typing keeps the upstream non-breaking leading spaces.
	// Explicit source-prefix reveal still edits literal source spaces.
	if !rich.virtual && (event.Kind == vivaapp.TextInsert || event.Kind == vivaapp.TextPaste) && strings.HasPrefix(event.Text, " ") {
		switch rich.block.Kind {
		case markdownedit.Heading, markdownedit.Paragraph, markdownedit.Quote, markdownedit.ListItem:
			start := rich.input.Selection().Start
			if event.HasReplacement {
				start = event.Replacement.Start
			}
			value := rich.input.String()
			if start >= 0 && start <= rich.input.RuneCount() && strings.Trim(value[:byteOffsetOfRune(value, start)], " \u00a0") == "" {
				leading := len(event.Text) - len(strings.TrimLeft(event.Text, " "))
				event.Text = strings.Repeat("\u00a0", leading) + event.Text[leading:]
			}
		}
	}
	if result, handled := state.pasteRenderedCommand(event, automaticPaste); handled {
		return result, nil
	}

	if _, composing := rich.input.Composition(); !composing && state.slashTextEvent(event) {
		state.invalidator.Invalidate()
		return state.rich.m2TextResult(), nil
	}
	if state.slash.documentID != 0 && event.Kind == vivaapp.TextCommandEvent && event.Command == vivaapp.TextInsertNewline {
		if result := state.onSlashKey(gfx.KeyEvent{Key: gfx.KeyEnter, Target: richInputID}); result.Handled {
			state.focusRequest = result.Focus
			return state.rich.m2TextResult(), nil
		}
	}
	if current := state.session.Current(); current != nil && rich.active && rich.documentID == current.ID && rich.source == current.Text() && !rich.imeState.pendingCross && rich.input.String() != rich.block.Visible {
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
	if event.Kind == vivaapp.TextCommandEvent && event.Command == vivaapp.TextInsertNewline {
		if _, composing := rich.input.Composition(); !composing {
			if result := state.enterM2Marker(); result.Handled {
				state.focusRequest = result.Focus
				state.invalidator.Invalidate()
				return state.rich.m2TextResult(), nil
			}
			if result := state.insertRenderedNewline(); result.Handled {
				state.focusRequest = result.Focus
				state.invalidator.Invalidate()
				return state.rich.m2TextResult(), nil
			}
		}
	}
	if event.Kind == vivaapp.TextCancelComposition {
		// The input method cancelled: CancelComposition restores the text and
		// selection the marked string replaced, so this is not an edit and must
		// leave no composition-only state behind.
		event.Apply(rich.input)
		state.preview.restoreCompositionBaseline(&state.parsed)
		rich.imeState = renderedIMEState{}
		rich.compositionStart = text.Range{}
		state.invalidator.Invalidate()
		return vivaapp.TextStateOf(rich.input), nil
	}
	if rich.linkTail.continuePending {
		selection := rich.input.Selection()
		if event.Kind == vivaapp.TextSetSelection && (event.Selection.Start != selection.Start || event.Selection.End != selection.End) {
			rich.linkTail.continuePending = false
			rich.linkTail.continueSourceEnd = 0
		} else if (event.Kind == vivaapp.TextInsert || event.Kind == vivaapp.TextPaste || event.Kind == vivaapp.TextSetMarked && event.Text != "") && !event.HasReplacement {
			if current := state.session.Current(); current != nil && max(selection.Start, selection.End) == rich.linkTail.continueCaret && rich.source == current.Text() {
				rich.input.MoveTo(rich.linkTail.continueCaret, false)
				rich.linkTail.outside = rich.linkTail.continueSourceEnd > 0 || rich.block.StandaloneLink() && rich.linkTail.continueCaret == rich.input.RuneCount()
			}
			rich.linkTail.continuePending = false
		}
	}
	value := rich.input.String()
	if rich.linkTail.outside {
		boundary := utf8.RuneCountInString(rich.block.Visible)
		if rich.linkTail.continueSourceEnd > 0 {
			boundary = rich.linkTail.continueCaret
		}
		switch event.Kind {
		case vivaapp.TextSetSelection:
			if _, composing := rich.input.Composition(); !composing &&
				(!rich.caretState.fromPointer || event.Selection.Start != boundary || event.Selection.End != boundary) {
				rich.linkTail.outside = false
				rich.linkTail.continueSourceEnd = 0
			}
		case vivaapp.TextInsert, vivaapp.TextPaste:
			if _, composing := rich.input.Composition(); !composing {
				selection := rich.input.Selection()
				start, end := selection.Start, selection.End
				if event.HasReplacement {
					start, end = event.Replacement.Start, event.Replacement.End
				}
				if start != boundary || end != boundary {
					rich.linkTail.outside = false
					rich.linkTail.continueSourceEnd = 0
				}
			}
		case vivaapp.TextCommandEvent:
			rich.linkTail.outside = false
			rich.linkTail.continueSourceEnd = 0
		}
	}
	// A platform may echo a collapsed selection when an IME gains focus.
	// Its visible offset cannot distinguish the two sides of a closing marker.
	if event.Kind == vivaapp.TextSetSelection && (event.Selection.Start != rich.caretState.exitCaret || event.Selection.End != rich.caretState.exitCaret) {
		rich.caretState.inlineExit = 0
	}
	if event.Kind != vivaapp.TextSetSelection || !rich.caretState.fromPointer || rich.caretByte < 0 || rich.caretByte > len(value) ||
		event.Selection.End != utf8.RuneCountInString(value[:rich.caretByte]) {
		rich.caretState.upstream = false
	}
	rich.caretState.fromPointer, rich.wrapCache.goalActive = false, false
	if event.Kind == vivaapp.TextPasteNoText {
		current := state.session.Current()
		sel, ok := state.markdownCommandSelection(vivaapp.TextEvent{})
		if current == nil || !ok {
			return vivaapp.TextStateOf(rich.input), nil
		}
		start, end := sel.Range()
		state.rememberCurrentView(true)
		if err := state.pasteMarkdownClipboardImage(current, start, end, true); err != nil {
			state.message = err.Error()
			return vivaapp.TextStateOf(rich.input), nil
		}
		result := vivaapp.TextStateOf(rich.input)
		result.Redraw = true
		if state.imageHost.paste != nil {
			state.invalidator.Invalidate()
			return result, nil
		}
		state.deactivateRenderedView(current)
		state.parseEditableMarkdown(current.Text())
		state.focusRequest = renderedModeID
		state.invalidator.Invalidate()
		return vivaapp.TextState{Redraw: true}, nil
	}
	if result, handled := (activeSurfaceController{state: state}).unwrapRenderedInline(event); handled {
		state.invalidator.Invalidate()
		return result, nil
	}
	if state.deleteRenderedHeading(event) {
		state.invalidator.Invalidate()
		return state.rich.m2TextResult(), nil
	}
	if event.Kind == vivaapp.TextCommandEvent && event.Command == vivaapp.TextDeleteBackward {
		if result := state.mergeRenderedParagraph(); result.Handled {
			state.focusRequest = result.Focus
			state.invalidator.Invalidate()
			if result.Focus == renderedSelectionID || state.rich.input == nil {
				return vivaapp.TextState{Redraw: true}, nil
			}
			next := renderedInputState(state.rich.input)
			next.Redraw = true
			return next, nil
		}
	}
	if event.Kind == vivaapp.TextCommandEvent && event.Command == vivaapp.TextDeleteForward {
		if result, handled := state.mergeRenderedForward(); handled {
			state.focusRequest = result.Focus
			state.invalidator.Invalidate()
			if result.Focus == renderedSelectionID || state.rich.input == nil {
				return vivaapp.TextState{Redraw: true}, nil
			}
			next := renderedInputState(state.rich.input)
			next.Redraw = true
			return next, nil
		}
	}
	if event.Kind == vivaapp.TextCommandEvent && !state.rich.richComposing() {
		if next, handled := state.handleRichHorizontalTextCommand(event.Command); handled {
			return next, nil
		}
	}
	marked, composing := rich.input.Composition()

	if composing {
		if event.HasReplacement && event.Replacement.Start == marked.Start && event.Replacement.End == marked.End &&
			(event.Kind == vivaapp.TextSetMarked || event.Kind == vivaapp.TextInsert || event.Kind == vivaapp.TextPaste) {
			event.HasReplacement = false
		}
		// IMEs can submit a single opening quote after temporarily replacing
		// a selection with preedit. Restore the original range before the
		// ordinary pair transaction validates it against committed Markdown.
		if event.Kind == vivaapp.TextInsert && !event.HasReplacement && punctuationPairs[event.Text] != "" &&
			state.preferences.AutoPairs && !state.preferences.DisableSelectionWrap &&
			rich.compositionStart.Start != rich.compositionStart.End && rich.input.CancelComposition() {
			rich.input.SetSelection(rich.compositionStart)
			rich.imeState = renderedIMEState{}
			rich.compositionStart = text.Range{}
			composing = false
		}
		if event.Kind == vivaapp.TextPaste {
			event.Kind = vivaapp.TextInsert
		}
	}
	if event.Kind == vivaapp.TextSetMarked && !composing {
		rich.compositionStart = rich.input.Selection()
		if event.HasReplacement {
			rich.compositionStart = text.Range{Start: event.Replacement.Start, End: event.Replacement.End}
		}
		rich.imeState.compositionEdit = false
	}
	if event.Kind == vivaapp.TextCommandEvent && event.Command == vivaapp.TextUndo && composing {
		if rich.imeState.compositionEdit {
			event.Apply(rich.input)
		} else {
			rich.input.SetSelection(rich.compositionStart)
		}
		rich.imeState.pendingCross = false
		rich.imeState.compositionSelection = nil
		rich.imeState.pendingView = nil
		return vivaapp.TextStateOf(rich.input), nil
	}
	if event.Kind == vivaapp.TextCommandEvent && !composing && (event.Command == vivaapp.TextUndo || event.Command == vivaapp.TextRedo) {
		state.historyReveal = true
		current := state.session.Current()
		if current == nil || current.ID != rich.documentID {
			return vivaapp.TextStateOf(rich.input), nil
		}
		return state.stepSourceHistory(event.Command, false), nil
	}
	smartPunctReplaced := false
	if event.Kind == vivaapp.TextInsert && len(event.Text) == 1 && !event.HasReplacement && !composing &&
		state.preferences.SmartPunctuation && !rich.block.IsCard() && !rich.virtualBlock.literal && state.slash.documentID == 0 {
		sel := rich.input.Selection()
		if sel.Start == sel.End {
			curVal := rich.input.String()
			caretByte := byteOffsetOfRune(curVal, sel.Start)
			lineStart := caretByte
			for lineStart > 0 && curVal[lineStart-1] != '\n' && curVal[lineStart-1] != '\r' {
				lineStart--
			}
			lineBefore := curVal[lineStart:caretByte]
			trimmed := strings.TrimLeft(lineBefore, " \t")
			hrPending := event.Text == "-" && (trimmed == "-" || trimmed == "--")
			if !hrPending && !editorcore.SmartPunctBlockedInLine(lineBefore) && !richBlockInsideCode(rich, caretByte) {
				res := editorcore.TransformSmartPunct(lineBefore, event.Text, state.effectiveLocale().Chinese())
				if res.Matched {
					delRunes := utf8.RuneCountInString(lineBefore[len(lineBefore)-res.DeleteBeforeBytes:])
					if delRunes > 0 {
						if current := state.session.Current(); current != nil && rich.active && rich.documentID == current.ID && rich.source == current.Text() && !rich.imeState.pendingCross && rich.input.String() != rich.block.Visible {
							state.syncRendered(current)
							rich = &state.rich
							if !rich.active || rich.input == nil {
								return state.rich.m2TextResult(), nil
							}
							sel = rich.input.Selection()
						}
						event.HasReplacement = true
						event.Replacement = vivaapp.TextRange{Start: sel.Start - delRunes, End: sel.Start}
						smartPunctReplaced = true
					}
					event.Text = res.Insert
				}
			}
		}
	}
	moveInside := false
	if state.preferences.AutoPairs && !composing {
		var handled bool
		handled, moveInside = prepareAutoPair(state, &event)
		if handled {
			state.invalidator.Invalidate()
			return state.rich.m2TextResult(), nil
		}
	}
	if !rich.virtual && !composing && (event.Kind == vivaapp.TextInsert || event.Kind == vivaapp.TextPaste || event.Kind == vivaapp.TextSetMarked || event.Kind == vivaapp.TextCommandEvent && (event.Command == vivaapp.TextDeleteBackward || event.Command == vivaapp.TextDeleteForward)) {
		selection := rich.input.Selection()
		start, end := selection.Start, selection.End
		if event.HasReplacement {
			start, end = event.Replacement.Start, event.Replacement.End
		}
		value := rich.input.String()
		startByte, endByte := byteOffsetOfRune(value, start), byteOffsetOfRune(value, end)
		crossEdit := !markdownedit.EditableRange(rich.block, startByte, endByte)
		if !crossEdit && startByte < endByte && event.Text == "" &&
			(event.Kind == vivaapp.TextPaste || event.Kind == vivaapp.TextCommandEvent) {
			_, err := markdownedit.RemoveInlineToken([]byte(rich.source), rich.block, startByte, endByte)
			crossEdit = err == nil
		}
		outside := rich.atInlineExit() && start == selection.Start && end == selection.End && event.Kind != vivaapp.TextCommandEvent
		if crossEdit || outside {
			replacement := event.Text
			if event.Kind == vivaapp.TextCommandEvent {
				replacement = ""
			}
			var patchErr error
			if !outside {
				_, patchErr = markdownedit.ReplaceSelection([]byte(rich.source), rich.block, startByte, endByte, replacement)
			}
			if outside || patchErr != nil {
				if sel, ok := state.markdownCommandSelection(event); ok {
					if event.Kind == vivaapp.TextSetMarked {
						target := state.captureViewTarget(state.session.Current())
						target.InputSelection = rich.compositionStart
						rich.imeState.pendingView = &target
						rich.imeState.compositionSelection = &sel
						rich.imeState.compositionEdit = true
						event.Apply(rich.input)
						return vivaapp.TextStateOf(rich.input), nil
					}
					r := command.InsertText([]byte(rich.source), sel, replacement, state.session.Current().Newline())
					expected := rich.block.Visible[:startByte] + replacement + rich.block.Visible[endByte:]
					r = state.rich.validateRenderedReplacement(r, expected)
					pair := rich.pair
					if moveInside && r.Err == nil {
						at := r.Sel.Head - len(pair.close)
						r.Sel = editing.TextSelection(at, at)
					}
					applyMarkdownCommandWithSelection(state, sel, r, false)
					if r.Err == nil && event.Kind == vivaapp.TextInsert && state.rich.active && state.rich.input != nil && state.rich.input.String() == expected {
						checkTypedSlash(state)
					}
					if moveInside && r.Err == nil && state.rich.active {
						state.rich.pair = pair
					}
					return renderedInputState(state.rich.input), nil
				}
				return vivaapp.TextStateOf(rich.input), nil
			}
			rich.input.BreakUndoGroup()
			rich.imeState.pendingCross = true
			rich.imeState.crossStart, rich.imeState.crossEnd = startByte, endByte

		}
	}
	if !composing && (event.Kind == vivaapp.TextInsert || event.Kind == vivaapp.TextPaste || event.Kind == vivaapp.TextSetMarked || event.Kind == vivaapp.TextCommandEvent && (event.Command == vivaapp.TextDeleteBackward || event.Command == vivaapp.TextDeleteForward)) {
		target := state.captureViewTarget(state.session.Current())
		if event.HasReplacement && !smartPunctReplaced {
			target.InputSelection = text.Range{Start: event.Replacement.Start, End: event.Replacement.End}
		}
		rich.imeState.pendingView = &target
		rich.imeState.pendingCommand = event.Command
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
	event.Apply(rich.input)
	if !composing && rich.input != nil && (event.Kind == vivaapp.TextSetSelection || event.Kind == vivaapp.TextCommandEvent && liveSelectionMoveCommand(event.Command)) {
		if _, stillComposing := rich.input.Composition(); !stillComposing && (activeSurfaceController{state: state}).maybeEnterLiveMath() {
			return renderedInputState(state.rich.input), nil
		}
	}
	if moveInside {
		rich.input.MoveTo(beforeSelection.End+1, false)
	}
	if rich.imeState.compositionSelection != nil && composing {
		if _, pending := rich.input.Composition(); !pending {
			before := rich.block.Visible
			from, to := byteOffsetOfRune(before, rich.compositionStart.Start), byteOffsetOfRune(before, rich.compositionStart.End)
			value := rich.input.String()
			end := len(value) - (len(before) - to)
			if from <= end && end <= len(value) && strings.HasPrefix(value, before[:from]) && strings.HasSuffix(value, before[to:]) {
				sel := *rich.imeState.compositionSelection
				inserted := value[from:end]
				if rich.caretState.inlineExit > 0 && sel.Head == rich.caretState.inlineExit && markdownedit.MatchesTypedInline(inserted) {
					inserted = markdownedit.LiteralMarkdown(inserted)
				}
				r := state.rich.validateRenderedReplacement(command.InsertText([]byte(rich.source), sel, inserted, state.session.Current().Newline()), value)
				if r.Err != nil {
					state.refuseRenderedInput(before, value)
					state.message = command.ErrorText(state.effectiveLocale(), r.Err)
					return vivaapp.TextStateOf(state.rich.input), nil
				}
				applyMarkdownCommandWithSelection(state, sel, r, false)
				return renderedInputState(state.rich.input), nil
			}
		}
	}

	if previous != rich.input.String() {
		if composing || event.Kind == vivaapp.TextSetMarked {
			rich.imeState.compositionEdit = true
		}
	}
	if event.Kind != vivaapp.TextCommandEvent || event.Command != vivaapp.TextUndo && event.Command != vivaapp.TextRedo {
		if event.Kind == vivaapp.TextInsert && !composing {
			checkTypedSlash(state)
		}
		state.checkWikiLinkTrigger()
		state.aiCtrl().onEditorTypingForGhost()
		if _, pending := rich.input.Composition(); !pending && (previous != rich.input.String() || composing && rich.block.Visible != rich.input.String()) {
			if rich.virtual && rich.block.Kind == markdownedit.Paragraph && rich.block.Visible == "" {
				at := rich.virtualBlock.start
				if r, ok := command.ContinueListBreak(rich.source, at, rich.input.String(), state.session.Current().Newline()); ok {
					applyMarkdownCommandWithSelection(state, editing.TextSelection(at, at), r, false)
					return renderedInputState(state.rich.input), nil
				}
			}
			if !composing && event.Kind == vivaapp.TextInsert && state.updateM2Typing(beforeSelection.End) {
				return state.rich.m2TextResult(), nil
			}
			if composing && commitMarkdownComposition(state, beforeSelection) {
				return state.rich.m2TextResult(), nil
			}
			if state.syncM2Literal(beforeSelection.End) {
				return state.rich.m2TextResult(), nil
			}
		}
		if previous != "" && rich.input.String() == "" {
			if _, pending := rich.input.Composition(); !pending && state.finishRenderedEmptyParagraph(beforeSelection) {
				return renderedInputState(state.rich.input), nil
			}
		}
		return vivaapp.TextStateOf(rich.input), nil
	}
	return state.stepSourceHistory(event.Command, false), nil
}

// Retain heading-delete behavior through the command/ApplyPatches pipeline.
func (state *model) deleteRenderedHeading(event vivaapp.TextEvent) bool {
	rich := &state.rich
	if event.Kind != vivaapp.TextCommandEvent || event.Command != vivaapp.TextDeleteBackward && event.Command != vivaapp.TextDeleteForward || rich.virtual || rich.block.Kind != markdownedit.Heading || rich.input == nil {
		return false
	}
	sel, ok := state.markdownCommandSelection(event)
	if !ok {
		return false
	}
	selection := rich.input.Selection()
	runes := rich.input.RuneCount()
	all := selection.Start == 0 && selection.End == runes
	lastBackward := runes == 1 && selection.Start == 1 && selection.End == 1 && event.Command == vivaapp.TextDeleteBackward
	lastForward := runes == 1 && selection.Start == 0 && selection.End == 0 && event.Command == vivaapp.TextDeleteForward
	atStart := selection.Start == 0 && selection.End == 0 && event.Command == vivaapp.TextDeleteBackward
	if !all && !lastBackward && !lastForward && !atStart {
		return false
	}
	current := state.session.Current()
	r := command.SetBlockKind([]byte(rich.source), sel, markdownedit.Paragraph, 0, current.Newline())
	if all || lastBackward || lastForward {
		delSel := sel
		if lastBackward || lastForward {
			locator := rich.readOnlyLocator(rich.documentID, rich.source)
			if i := locator.BlockAt(rich.block.Start); i >= 0 {
				delSel = editing.TextSelection(locator.VisibleToSource(i, 0), locator.VisibleToSourceUpstream(i, len(rich.block.Visible)))
			}
		}
		deleted := command.DeleteRange([]byte(rich.source), delSel, current.Newline())
		if deleted.Err != nil {
			return false
		}
		next := command.Apply([]byte(rich.source), deleted.Patches)
		r = command.SetBlockKind(next, deleted.Sel, markdownedit.Paragraph, 0, current.Newline())
		if r.Err == nil {
			r.Patches = command.Diff([]byte(rich.source), command.Apply(next, r.Patches))
		}
	}
	if r.Err != nil {
		return false
	}
	applyMarkdownCommandWithSelection(state, sel, r, false)
	if state.rich.active && state.rich.virtual && state.rich.input != nil && state.rich.input.String() == "" {
		state.rich.typed = true
	}
	return true
}

func richBlockInsideCode(rich *renderedEditor, caretByte int) bool {
	if rich == nil || rich.virtual || rich.block.Start < 0 || rich.block.End > len(rich.source) {
		return false
	}
	if rich.source[rich.block.Start:rich.block.End] == rich.block.Visible {
		return false
	}
	locator := rich.readOnlyLocator(rich.documentID, rich.source)
	bi := locator.BlockAt(rich.block.Start)
	if bi < 0 || bi >= len(locator.Blocks) {
		return false
	}
	srcPos := locator.VisibleToSourceUpstream(bi, min(caretByte, len(locator.Blocks[bi].Visible)))
	for _, inl := range locator.Blocks[bi].Inlines {
		if (inl.Kind == "code" || inl.Kind == "code_span" || inl.Kind == "math" || inl.Kind == "html") &&
			srcPos >= inl.Content.Start && srcPos <= inl.Content.End {
			return true
		}
	}
	return false
}

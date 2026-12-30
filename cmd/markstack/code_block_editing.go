package main

import (
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
	"markstack/internal/session"
)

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

func (state *model) insertCodeNewline() {
	code, current := &state.codeBlock, state.session.Current()
	if current == nil || !code.active || code.input == nil || code.source != current.Text() || code.documentID != current.ID ||
		current.Composing() || state.codeBlock.codeBlockComposing() {
		return
	}
	input := code.input
	value := input.String()
	position := byteOffsetOfRune(value, input.Caret())
	start := markdownedit.FormatLineStart(value, position)
	line := value[start:markdownedit.FormatLineEnd(value, start)]
	indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
	prefix := strings.TrimRight(value[start:position], " \t")
	if prefix != "" && strings.ContainsRune("{[(:", rune(prefix[len(prefix)-1])) {
		unit := "\t"
		if strings.HasPrefix(indent, " ") && !strings.ContainsRune(indent, '\t') {
			unit = strings.Repeat(" ", state.preferences.TabWidth())
		}
		indent += unit
	}
	before := directedCodeSelection(input)
	input.Insert("\n" + indent)
	state.syncCodeBlockEdit(current, &before)
}

func (state *model) exitCodeBlockToParagraph() gfx.EventResult {
	if !state.flushCardDraft() {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	if focus := state.pendingFormatCompositionFocus(); !focus.IsZero() {
		return gfx.EventResult{Handled: true, Focus: focus}
	}
	code, current := &state.codeBlock, state.session.Current()
	if current == nil || !code.active || code.source != current.Text() || code.documentID != current.ID {
		return gfx.EventResult{}
	}
	index := code.renderedIndex + 1
	blocks := markdownedit.Parse([]byte(code.source))
	mapping := markdownview.Mapping(&state.parsed, blocks)
	if index < len(mapping) && mapping[index] >= 0 && blocks[mapping[index]].Editable {
		result := state.activateRendered(index)
		if state.rich.active {
			state.rich.input.MoveTo(0, false)
			state.historyReveal = true
		}
		return result
	}
	context := state.formatContext()
	return state.openParagraphAfter(context, context.end, index)
}

func (state *model) openParagraphAfter(context formatContext, end, index int) gfx.EventResult {
	newline := codeBoundaryNewline(context.source, end, context.document.Newline())
	position := end
	for count := 0; count < 2 && strings.HasPrefix(context.source[position:], newline); count++ {
		position += len(newline)
	}
	before := strings.Repeat(newline, 2-(position-end)/len(newline))
	at := position + len(before)
	after := formatBlockSuffix(context.source[position:], newline)
	if before+after != "" {
		state.commitFormat(context, position, position, before+after, at, at, markdownedit.Paragraph, -1)
	} else {
		state.openVirtualParagraph(index, at)
	}
	return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
}

func codeBoundaryNewline(source string, at int, fallback string) string {
	switch {
	case strings.HasPrefix(source[at:], "\r\n"):
		return "\r\n"
	case strings.HasPrefix(source[at:], "\n"):
		return "\n"
	default:
		return fallback
	}
}

func (code *codeBlockEditor) isTechnical(parsed *markdown.Document, displayMath map[int]bool) bool {
	if !code.active || code.renderedIndex < 0 || code.renderedIndex >= len(parsed.Blocks) {
		return false
	}
	math := code.block.Code.Math || displayMath[code.renderedIndex]
	return technicalBlock(&parsed.Blocks[code.renderedIndex], math)
}

func (state *model) deleteCodeBlockOnDelete() gfx.EventResult {
	code := &state.codeBlock
	if !code.active || code.input == nil {
		return gfx.EventResult{}
	}
	if code.input.String() == "" {
		return state.deleteCodeBlock(true)
	}
	if state.codeBlock.isTechnical(&state.parsed, state.preview.displayMath) && code.input.Selection() == (text.Range{Start: 0, End: code.input.RuneCount()}) {
		return state.deleteCodeBlock(false)
	}
	return gfx.EventResult{}
}

func (state *model) deleteCodeBlock(requireEmpty bool) gfx.EventResult {
	if !state.flushCardDraft() {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	code, current := &state.codeBlock, state.session.Current()
	if current == nil || !code.active || code.input == nil || code.source != current.Text() || code.documentID != current.ID ||
		(requireEmpty && code.input.String() != "") || !state.pendingFormatCompositionFocus().IsZero() {
		return gfx.EventResult{}
	}
	context := state.formatContext()
	newline := codeBoundaryNewline(context.source, context.end, current.Newline())
	var before, after string
	if context.start > 0 && strings.TrimSpace(context.source[markdownedit.FormatLineStart(context.source, context.start-1):context.start]) != "" {
		before = newline
	}
	if rest := context.source[context.end:]; rest != "" && !strings.HasPrefix(rest, newline+newline) {
		after = newline
	}
	at := context.start + len(before)
	state.commitFormat(context, context.start, context.end, before+after, at, at, markdownedit.Paragraph, -1)
	target := state.captureViewTarget(current)
	target.BackspaceUndo = false
	current.RememberViewTarget(target, false)
	return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
}

func (state *model) indentFencedCode(outdent bool) {
	code, current := &state.codeBlock, state.session.Current()
	if current == nil || code.input == nil || code.documentID != current.ID || code.source != current.Text() ||
		code.block.Code.Visible != code.input.String() || current.Composing() || state.codeBlock.codeBlockComposing() {
		return
	}
	before := directedCodeSelection(code.input)
	if before.Start != before.End {
		state.codeBlock.indentSelectedCodeLines(outdent, state.preferences.TabWidth())
	} else if outdent {
		state.codeBlock.unindentCodeLine(state.preferences.TabWidth())
	} else {
		code.input.Insert("\t")
	}
	state.syncCodeBlockEdit(current, &before)
}

func directedCodeSelection(input *text.Editor) text.Range {
	selection := input.Selection()
	if input.Caret() == selection.Start {
		selection.Start, selection.End = selection.End, selection.Start
	}
	return selection
}

func (state *codeBlockEditor) unindentCodeLine(tabSize int) {
	input := state.input
	if input == nil || input.Selection().Start != input.Selection().End {
		return
	}
	value := input.String()
	caret := input.Caret()
	position := byteOffsetOfRune(value, caret)
	start := strings.LastIndexByte(value[:position], '\n') + 1
	indent := codeLineIndent(value, start, tabSize)
	if indent == 0 {
		return
	}
	startRune := utf8.RuneCountInString(value[:start])
	input.SetSelection(text.Range{Start: startRune, End: startRune + indent})
	input.Insert("")
	input.MoveTo(max(startRune, caret-indent), false)
}

func codeLineIndent(value string, start, tabSize int) int {
	if start < len(value) && value[start] == '\t' {
		return 1
	}
	indent := 0
	for start+indent < len(value) && indent < tabSize && value[start+indent] == ' ' {
		indent++
	}
	return indent
}

func (state *codeBlockEditor) indentSelectedCodeLines(backward bool, tabSize int) {
	input := state.input
	selection := input.Selection()
	if selection.Start == selection.End {
		return
	}
	value := input.String()
	start := byteOffsetOfRune(value, selection.Start)
	end := byteOffsetOfRune(value, selection.End)
	lineStart := strings.LastIndexByte(value[:start], '\n') + 1
	var lines []int
	for lineStart < end {
		lines = append(lines, lineStart)
		next := strings.IndexByte(value[lineStart:], '\n')
		if next < 0 {
			break
		}
		lineStart += next + 1
	}
	if len(lines) == 0 {
		return
	}
	var next strings.Builder
	next.Grow(len(value) + len(lines))
	cursor, startRemoved, endRemoved := 0, 0, 0
	for _, position := range lines {
		next.WriteString(value[cursor:position])
		if backward {
			removed := codeLineIndent(value, position, tabSize)
			startRemoved += max(0, min(start-position, removed))
			endRemoved += max(0, min(end-position, removed))
			cursor = position + removed
		} else {
			next.WriteByte('\t')
			cursor = position
		}
	}
	next.WriteString(value[cursor:])
	if next.String() == value {
		return
	}
	newStart, newEnd := selection.Start+1, selection.End+len(lines)
	if backward {
		newStart, newEnd = selection.Start-startRemoved, selection.End-endRemoved
	}
	if input.Caret() == selection.Start {
		newStart, newEnd = newEnd, newStart
	}
	input.SetSelection(text.Range{Start: 0, End: input.RuneCount()})
	input.Insert(next.String())
	input.SetSelection(text.Range{Start: newStart, End: newEnd})
}

func (state *model) stepCodeBlockHistory(command vivaapp.TextCommand) vivaapp.TextState {
	current := state.session.Current()
	if current == nil || state.codeBlock.documentID != current.ID || state.codeBlock.source != current.Text() {
		return renderedInputState(state.codeBlock.input)
	}
	if !state.flushCardDraft() {
		return renderedInputState(state.codeBlock.input)
	}
	return state.stepSourceHistory(command, false)
}

func (state *model) syncCodeBlockEdit(current *session.Document, beforeSelection *text.Range) {
	code := &state.codeBlock
	if !code.active {
		return
	}
	if code.documentID != current.ID || code.source != current.Text() || code.input == nil {
		state.codeBlock = codeBlockEditor{}
		return
	}
	defer state.rich.syncInactiveViewSource(current, current.Text())
	if _, composing := code.input.Composition(); composing || code.input.String() == code.block.Code.Visible {
		return
	}
	value := code.input.String()
	next, err := markdownedit.ReplaceCode([]byte(code.source), code.block, value)
	if err != nil {
		state.refuseCodeBlockInput(beforeSelection)
		return
	}
	body := code.block.Code
	newline := current.Newline()
	if beforeSelection != nil {
		newline = "\n"
		if body.Start >= 2 && code.source[body.Start-2] == '\r' {
			newline = "\r\n"
		}
		if value == "" && body.Start < body.End && !body.SingleLine {
			next = []byte(code.source[:body.Start] + newline + code.source[body.End:])
		}
	}
	end := len(next) - (len(code.source) - body.End)
	replacement := string(next[body.Start:end])
	previousBody := code.source[body.Start:body.End]
	var patchEnd int
	if beforeSelection == nil {
		patchEnd = len(strings.ReplaceAll(value[:byteOffsetOfRune(value, code.input.Caret())], "\n", newline))
	} else {
		patchEnd = fencedIndentPatchEnd(previousBody, replacement)
	}
	start, endBefore, inserted := renderedInputSourceEdit(previousBody, replacement, patchEnd)
	if code.source[:body.Start+start]+inserted+code.source[body.Start+endBefore:] != string(next) {
		state.refuseCodeBlockInput(beforeSelection)
		return
	}
	// Validate the entire candidate before committing: failed validation cannot
	// create an Undo entry or destroy a previously available Redo branch.
	blocks := markdownedit.Parse(next)
	if code.sourceIndex >= len(blocks) || !blocks[code.sourceIndex].Code.Editable || blocks[code.sourceIndex].Code.Visible != value {
		state.refuseCodeBlockInput(beforeSelection)
		return
	}
	before := text.Range{Start: utf8.RuneCountInString(code.block.Code.Visible[:min(start, len(code.block.Code.Visible))]), End: utf8.RuneCountInString(code.block.Code.Visible[:min(endBefore, len(code.block.Code.Visible))])}
	if code.pendingBefore != nil {
		before = *code.pendingBefore
	}
	if beforeSelection != nil {
		before = *beforeSelection
	}
	beforeRange := codeSelectionInSource(code.source, body.Start, body.Visible, before)
	afterRange := codeSelectionInSource(string(next), body.Start, value, directedCodeSelection(code.input))
	beforeSel := editing.TextSelection(byteOffsetOfRune(code.source, beforeRange.Start), byteOffsetOfRune(code.source, beforeRange.End))
	afterSel := editing.TextSelection(byteOffsetOfRune(string(next), afterRange.Start), byteOffsetOfRune(string(next), afterRange.End))
	beforeTarget := state.captureViewTarget(current)
	beforeTarget.Selection = beforeSel
	beforeTarget.InputSelection = before
	current.RememberViewTarget(beforeTarget, true)
	current.RememberViewSelection(beforeSel)
	err = current.ApplyPatches([]session.Patch{{Start: body.Start + start, End: body.Start + endBefore, Text: inserted}}, beforeRange, afterRange)
	if err != nil {
		state.message = err.Error()
		return
	}
	current.RememberViewSelection(afterSel)
	code.pendingBefore = nil
	code.block, code.source = blocks[code.sourceIndex], current.Text()
	state.rememberCurrentView(false)
	state.message = ""
}

func fencedIndentPatchEnd(before, after string) int {
	for len(before) > 0 && len(after) > 0 {
		previous, beforeWidth := utf8.DecodeLastRuneInString(before)
		current, afterWidth := utf8.DecodeLastRuneInString(after)
		if previous != current || beforeWidth != afterWidth {
			break
		}
		before = before[:len(before)-beforeWidth]
		after = after[:len(after)-afterWidth]
	}
	return len(after)
}

func (state *model) paintCodeBlock(canvas *gfx.Canvas, theme ui.Theme, palette colors, bounds ui.Rect) {
	appearance := state.markdownAppearance(palette)
	palette = appearance.palette
	code := &state.codeBlock
	value := code.input.String()
	selection := code.input.Selection()
	focused := canvas.Focused() == codeInputID
	snapshot := components.CodeEditorSnapshot{
		ID: codeInputID, Label: state.local("围栏代码编辑器", "Fenced code editor"), Value: value,
		TabWidth: state.preferences.TabWidth(),
		Focused:  focused, ShowCaret: focused, Wrap: state.codeWrapEnabled(code.renderedIndex),
		LineNumbers: !state.preferences.HideCodeLineNumbers, CurrentLine: true, MatchBrackets: true,
		Placeholder: state.local("输入代码…", "Type code…"),
		FontSize:    state.preferences.CodeFontSize(), MonoFace: state.codeFace(), Language: code.block.Code.Info,
		Caret:          byteOffsetOfRune(value, code.input.Caret()),
		SelectionStart: byteOffsetOfRune(value, selection.Start),
		SelectionEnd:   byteOffsetOfRune(value, selection.End),
	}
	if marked, composing := code.input.Composition(); composing {
		snapshot.CompositionStart = byteOffsetOfRune(value, marked.Start)
		snapshot.CompositionEnd = byteOffsetOfRune(value, marked.End)
	}
	var look components.MarkdownLook
	dark := effectiveDarkMode(state)
	appearance.applyCodeLook(&look, dark)
	code.highlights.prepare(code.renderedIndex, snapshot.Language, value, dark)
	snapshot.Highlight = func(_ string, line string, dst []components.CodeEditorRun) []components.CodeEditorRun {
		dst = dst[:0]
		for _, run := range code.highlights.runs(line) {
			dst = append(dst, components.CodeEditorRun{Start: run.Start, End: run.End, Color: look.Code[run.Class]})
		}
		return dst
	}
	codeTheme := theme
	codeTheme.Foreground, codeTheme.CardForeground = palette.ink, palette.ink
	codeTheme.Background, codeTheme.Card = appearance.codeFill, appearance.codeFill
	codeTheme.Border, codeTheme.Ring, codeTheme.Primary, codeTheme.Input = appearance.codeFill, appearance.codeFill, appearance.codeFill, ui.Color{}
	composingConfirmation := state.confirmationCompositionFocus() == codeInputID
	if composingConfirmation {
		canvas.PushFocusScope(confirmScope)
	}
	canvas.Clip(bounds)
	code.view.Paint(canvas, codeTheme, bounds, snapshot)
	canvas.Unclip()
	if composingConfirmation {
		canvas.PopFocusScope()
	}
}

func (state *model) onCodeBlockTextEvent(event vivaapp.TextEvent) (vivaapp.TextState, error) {
	state.viewport.Stop()
	if event.Kind == vivaapp.TextPaste {
		event.Text = normalizeRenderedClipboard(event.Text)
	}
	input := state.codeBlock.input
	if input == nil {
		return vivaapp.TextState{}, nil
	}
	if state.codeBlock.codeBlockComposing() && textSelectionEvent(event) {
		return vivaapp.TextStateOf(input), nil
	}
	if event.Kind == vivaapp.TextCommandEvent && event.Command == vivaapp.TextSelectAll {
		state.selectFencedCode()
		return vivaapp.TextStateOf(input), nil
	}
	state.codeBlock.emptySelected = false
	if event.Kind == vivaapp.TextCommandEvent && (event.Command == vivaapp.TextUndo || event.Command == vivaapp.TextRedo) {
		if _, composing := input.Composition(); composing {
			return vivaapp.TextStateOf(input), nil
		}
		state.historyReveal = true
		return state.stepCodeBlockHistory(event.Command), nil
	}
	if event.Kind == vivaapp.TextCommandEvent && !state.codeBlock.codeBlockComposing() {
		if next, handled := state.handleCodeBlockHorizontalTextCommand(event.Command); handled {
			return next, nil
		}
		switch event.Command {
		case vivaapp.TextInsertNewline:
			state.insertCodeNewline()
			return renderedInputState(state.codeBlock.input), nil
		case vivaapp.TextDeleteBackward, vivaapp.TextDeleteForward,
			vivaapp.TextDeleteWordBackward, vivaapp.TextDeleteWordForward,
			vivaapp.TextDeleteToLineStart, vivaapp.TextDeleteToLineEnd:
			if result := state.deleteCodeBlockOnDelete(); result.Handled {
				next := renderedInputState(state.codeBlock.input)
				next.Redraw = result.Repaint
				return next, nil
			}
		}
	}
	if _, composing := input.Composition(); !composing && input.CommittedString() == state.codeBlock.block.Code.Visible {
		before := directedCodeSelection(input)
		if event.HasReplacement && event.Replacement != (vivaapp.TextRange{Start: input.Selection().Start, End: input.Selection().End}) {
			before = text.Range{Start: event.Replacement.Start, End: event.Replacement.End}
		}
		state.codeBlock.pendingBefore = &before
	}
	event.Apply(input)
	return vivaapp.TextStateOf(input), nil
}

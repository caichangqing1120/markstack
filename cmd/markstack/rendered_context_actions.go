package main

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"markstack/internal/markdownview"
	"markstack/internal/workspace"
)

func renderedContextActions(state *model, target gfx.ID) (canCopy, canCut, canPaste bool) {
	current := state.session.Current()
	if current == nil || !state.pendingCompositionFocus().IsZero() {
		return false, false, false
	}
	if target == sourceID {
		selection := current.Editor.Selection()
		selected := selection.Start != selection.End
		return selected, selected, true
	}
	if row, ok := target.In(renderedRows); ok {
		_, atomic := renderedAtomicRange(state, row)
		known := false
		if sel, ok := contextBlockCommandSelection(state, state.renderedContext); ok {
			known = command.DeleteRange([]byte(current.Text()), sel, current.Newline()).Err == nil
		}
		return state.renderedContext.value != "", (atomic || known) && !current.ReadOnly(), false
	}
	if _, cell := target.In(renderedTableCells); cell {
		return state.renderedContext.value != "", false, false
	}
	if current.ReadOnly() {
		return target == renderedSelectionID && state.selection.visible != "", false, false
	}
	if target == renderedSelectionID {
		return state.selection.visible != "", state.renderedSelectionEditSafe(state.selection, ""), state.selection.editable
	}
	if target == tableInputID || target == codeInputID {
		menu := state.renderedContext
		selected := menu.selection.Start != menu.selection.End
		candidate, safe := specialContextReplacement(state, menu, "")
		return selected, selected && safe && candidate != menu.source, true
	}
	if target == richInputID && state.rich.input != nil {
		if _, composing := state.rich.input.Composition(); composing {
			return false, false, false
		}
		selection := state.rich.input.Selection()
		return selection.Start != selection.End, renderedContextCanCut(state, state.renderedContext), state.rich.block.Editable || state.rich.virtual
	}
	return false, false, false
}

func renderedContextCanCut(state *model, menu renderedContextMenu) bool {
	if !state.renderedContextMatches(menu) || menu.target != richInputID || menu.owner == nil || menu.selection.Start == menu.selection.End {
		return false
	}
	sel, ok := state.markdownCommandSelection(vivaapp.TextEvent{})
	if !ok {
		return false
	}
	r := command.DeleteRange([]byte(menu.source), sel, state.session.Current().Newline())
	return r.Err == nil
}

func performRenderedContextAction(state *model, context renderedContextMenu, action int) gfx.EventResult {
	if !state.renderedContextMatches(context) {
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if action == renderedContextCopyPlain {
		if _, row := context.target.In(renderedRows); row {
			return copyPlain(state, context.value)
		}
		if _, cell := context.target.In(renderedTableCells); cell {
			return copyPlain(state, context.value)
		}
		return copyPlain(state, documentPlainText(state))
	}
	switch action {
	case renderedContextSentence:
		state.writing.sentence = !state.writing.sentence
		return gfx.EventResult{Handled: true, Repaint: true, Focus: context.target}
	case renderedContextProof, renderedContextProofApply:
		return runWritingProof(state, action == renderedContextProofApply)
	case renderedContextDictionary:
		if state.pendingCompositionFocus().IsZero() {
			if _, err := writingDictionary(state, true); err != nil {
				state.message = err.Error()
			}
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}

	if action == renderedContextPasteSafe || action == renderedContextPasteMatch {
		return pasteWritingClipboard(state, action == renderedContextPasteMatch)
	}
	if context.target == sourceID {
		return performSourceContextAction(state, context, action)
	}
	if action == renderedContextPastePlain {
		return pasteClipboardPlain(state)
	}
	if action == renderedContextCopyMarkdown {
		result := gfx.EventResult{Handled: true, Repaint: true, Focus: context.target}
		if !state.pendingCompositionFocus().IsZero() {
			return result
		}
		fragment, ok := renderedContextMarkdown(state, context)
		if ok && fragment == context.markdown {
			result.ClipboardText = fragment
		}
		return result
	}
	if action == renderedContextCopyRichHTML {
		result := gfx.EventResult{Handled: true, Repaint: true, Focus: context.target}
		if !state.pendingCompositionFocus().IsZero() {
			return result
		}
		fragment, ok := renderedContextMarkdown(state, context)
		if ok && fragment == context.markdown {
			state.copyMarkdownAsRichHTML(fragment)
		}
		return result
	}
	if action == renderedContextPasteMarkdown {
		if !state.pendingCompositionFocus().IsZero() {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: context.target}
		}
		return state.pasteClipboardAsMarkdown()
	}
	rowIndex, row := context.target.In(renderedRows)
	_, cell := context.target.In(renderedTableCells)
	if row || cell {
		switch action {
		case renderedContextCut:
			if row && !state.session.Current().ReadOnly() {
				if _, selected := selectRenderedCard(state, rowIndex); selected {
					return renderedSelectionClipboard(state, "x")
				}
				if sel, ok := contextBlockCommandSelection(state, context); ok {
					before := state.session.Current().Text()
					result := applyMarkdownCommandWithSelection(state, sel, command.DeleteRange([]byte(before), sel, state.session.Current().Newline()), false)
					if state.session.Current().Text() != before {
						result.ClipboardText = context.value
					}
					return result
				}
			}
		case renderedContextCopy:
			return gfx.EventResult{Handled: true, ClipboardText: context.value, Focus: state.formatFocus()}
		case renderedContextSelectAll:
			state.deactivateRenderedView(state.session.Current())
			result := selectAllRenderedFromContext(state)

			return result
		}
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.formatFocus()}
	}
	if context.target == renderedSelectionID {
		if action == renderedContextSelectAll {
			return selectAllRenderedFromContext(state)
		}
		key := [...]string{"c", "x", "v"}
		if action >= renderedContextCopy && action <= renderedContextPaste {
			return renderedSelectionClipboard(state, key[action])
		}
		return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedSelectionID}
	}
	if context.target == tableInputID || context.target == codeInputID {
		return performSpecialContextAction(state, context, action)
	}
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
	if context.target != richInputID || state.rich.input == nil || state.mode != renderedMode {
		return result
	}
	if action < renderedContextCopy || action > renderedContextClear {
		return result
	}
	input := state.rich.input
	if _, composing := input.Composition(); composing {
		return result
	}
	if !state.rich.block.Editable && !state.rich.virtual && action != renderedContextCopy && action != renderedContextSelectAll {
		state.explainMarkdownRawBlock(state.rich.block.Start, state.rich.block.End)
		return result
	}
	if action >= renderedContextBold && action <= renderedContextClear {
		index := action - renderedContextBold
		command := renderedContextFormats[index]
		if state.renderedContextCanFormatCommand(context, command) {
			state.runFormat(command)
			if !state.focusRequest.IsZero() {
				result.Focus = state.focusRequest
			}
		} else if context.safeInline[index] {
			return state.performSafeRenderedContextInline(context, command)
		}
		return result
	}
	if action == renderedContextSelectAll {
		if !selectAllRenderedDocument(state) {
			_, err := state.onRenderedTextEvent(vivaapp.TextEvent{Kind: vivaapp.TextCommandEvent, Command: vivaapp.TextSelectAll})
			if err != nil {
				state.message = err.Error()
			}
		}
		if state.selection.active {
			result.Focus = renderedSelectionID
		}
		return result
	}

	value := input.String()
	selection := input.Selection()
	start, end := byteOffsetOfRune(value, selection.Start), byteOffsetOfRune(value, selection.End)
	if action == renderedContextCopy || action == renderedContextCut {
		if start == end {
			return result
		}
		result.ClipboardText = value[start:end]
		if action == renderedContextCopy {
			return result
		}
	}
	event := vivaapp.TextEvent{Kind: vivaapp.TextPaste}
	if action == renderedContextPaste {
		clipboard, err := vivaapp.ClipboardText()
		if err != nil {
			state.message = err.Error()
			return result
		}
		if clipboard == "" {
			event.Kind = vivaapp.TextPasteNoText
		} else {
			event.Text = clipboard
		}
	}
	if _, err := state.onRenderedTextEvent(event); err != nil {
		state.message = err.Error()
	}
	if state.selection.active {
		result.Focus = renderedSelectionID
	}
	return result
}

func performSourceContextAction(state *model, menu renderedContextMenu, action int) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: sourceID}
	var event vivaapp.TextEvent
	switch action {
	case renderedContextCopy, renderedContextCopyMarkdown:
		result.ClipboardText = menu.markdown
		return result
	case renderedContextCopyRichHTML:
		state.copyMarkdownAsRichHTML(menu.markdown)
		return result
	case renderedContextPasteMarkdown:
		return state.pasteClipboardAsMarkdown()
	case renderedContextPastePlain:
		return pasteClipboardPlain(state)
	case renderedContextCut:
		result.ClipboardText = menu.markdown
		event = vivaapp.TextEvent{Kind: vivaapp.TextCommandEvent, Command: vivaapp.TextDeleteBackward}
	case renderedContextPaste:
		clipboard, err := vivaapp.ClipboardText()
		if err != nil {
			state.message = err.Error()
			return result
		}
		event = vivaapp.TextEvent{Kind: vivaapp.TextPaste, Text: clipboard}
		if clipboard == "" {
			event.Kind = vivaapp.TextPasteNoText
		}
	case renderedContextSelectAll:
		event = vivaapp.TextEvent{Kind: vivaapp.TextCommandEvent, Command: vivaapp.TextSelectAll}
	default:
		return result
	}
	var err error
	if current := state.session.Current(); current != nil && current.Kind == workspace.MarkdownKind {
		_, err = state.onMarkdownSourceTextEvent(event)
	} else {
		_, err = handlePlainSourceTextEvent(state, event)
	}
	if err != nil {
		state.message = err.Error()
	}
	return result
}

func specialContextReplacement(state *model, context renderedContextMenu, inserted string) (string, bool) {
	if !state.renderedContextMatches(context) || context.owner == nil {
		return "", false
	}
	start, end := byteOffsetOfRune(context.value, context.selection.Start), byteOffsetOfRune(context.value, context.selection.End)
	if start < 0 || end < start || end > len(context.value) {
		return "", false
	}
	value := context.value[:start] + inserted + context.value[end:]
	var next []byte
	var err error
	switch context.target {
	case tableInputID:
		table := &state.table
		if !table.cell.Editable {
			return "", false
		}
		if grid, ok := state.csvGridFor(state.session.Current()); ok {
			field := grid.FieldText(table.cell, value, state.session.Current().Newline())
			return grid.Source[:table.cell.Start] + field + grid.Source[table.cell.End:], true
		}
		r := command.ReplaceTableTextRange([]byte(context.source), table.block, markdownedit.TablePoint{Row: table.row, Column: table.column, Offset: start}, markdownedit.TablePoint{Row: table.row, Column: table.column, Offset: end}, inserted, state.session.Current().Newline())
		next, err = command.Apply([]byte(context.source), r.Patches), r.Err
	case codeInputID:
		code := &state.codeBlock
		if !code.block.Code.Editable {
			return "", false
		}
		next, err = markdownedit.ReplaceCode([]byte(context.source), code.block, value)
	default:
		return "", false
	}
	return string(next), err == nil
}

func performSpecialContextAction(state *model, context renderedContextMenu, action int) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: context.target}
	if !state.renderedContextMatches(context) || context.owner == nil {
		return result
	}
	if action == renderedContextSelectAll {
		command := vivaapp.TextEvent{Kind: vivaapp.TextCommandEvent, Command: vivaapp.TextSelectAll}
		if context.target == tableInputID {
			if !selectAllRenderedDocument(state) {
				_, _ = state.onTableCellTextEvent(command)
			}
			if state.selection.active {
				result.Focus = renderedSelectionID
			}
		} else {
			_, _ = state.onCodeBlockTextEvent(command)
			if state.selection.active {
				result.Focus = renderedSelectionID
			}
		}
		return result
	}
	if action != renderedContextCopy && action != renderedContextCut && action != renderedContextPaste {
		return result
	}
	start, end := byteOffsetOfRune(context.value, context.selection.Start), byteOffsetOfRune(context.value, context.selection.End)
	if action == renderedContextCopy || action == renderedContextCut {
		if start == end {
			return result
		}
		if action == renderedContextCopy {
			result.ClipboardText = context.value[start:end]
			return result
		}
	}
	current := state.session.Current()
	if current == nil || current.ReadOnly() {
		return result
	}
	inserted := ""
	if action == renderedContextPaste {
		var err error
		inserted, err = vivaapp.ClipboardText()
		if err != nil {
			state.message = err.Error()
			return result
		}
		if inserted == "" {
			return result
		}
	}
	before := current.Text()
	if context.target == tableInputID {
		_, _ = state.onTableCellTextEvent(vivaapp.TextEvent{Kind: vivaapp.TextPaste, Text: inserted})
		syncTableCell(state, current)
	} else {
		_, _ = state.onCodeBlockTextEvent(vivaapp.TextEvent{Kind: vivaapp.TextPaste, Text: inserted})
		state.syncCodeBlockEdit(current, nil)
	}
	if current.Text() != before && state.mode == renderedMode && action == renderedContextCut {
		result.ClipboardText = context.value[start:end]
	}
	return result
}

// selectAllRenderedDocument turns a native "select all" from a single block
// editor into a whole-document rendered selection. It reports false when the
// command must stay with the block editor, such as during IME composition.
func selectAllRenderedDocument(state *model) bool {
	return selectAllRenderedDocumentIf(state, true)
}

// expandSelectAllRendered is the keyboard path: the first Select All selects
// the current block through the native editor, and the next one, issued while
// that block is already fully selected, widens to the whole document.
func expandSelectAllRendered(state *model, input *text.Editor) bool {
	if input == nil {
		return false
	}
	count := input.RuneCount()
	whole := input.Selection() == (text.Range{End: count})
	return selectAllRenderedDocumentIf(state, whole && (count > 0 || len(state.parsed.Blocks) > 1))
}

func selectAllRenderedDocumentIf(state *model, expand bool) bool {
	if !expand {
		return false
	}
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind || state.mode != renderedMode || !state.pendingCompositionFocus().IsZero() {
		return false
	}
	if !state.flushCardDraft() {
		return true
	}
	state.deactivateRenderedView(current)
	state.table = tableEditor{}
	selectAllRenderedFromContext(state)
	state.focusRequest = renderedSelectionID
	state.invalidator.Invalidate()
	return true
}

func selectAllRenderedFromContext(state *model) gfx.EventResult {
	if !state.flushCardDraft() {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: renderedSelectionID}
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind {
		return result
	}
	state.parseEditableMarkdown(current.Text())
	if len(state.parsed.Blocks) == 0 {
		return result
	}
	last := len(state.parsed.Blocks) - 1
	selection := renderedSelection{
		active: true, wholeDocument: true, documentID: current.ID, source: current.Text(),
		first: 0, last: last, firstOffset: 0, lastOffset: len(markdownview.Plain(&state.parsed, last)),
		anchorIndex: 0, anchorOffset: 0, extentIndex: last,
	}
	blocks := markdownedit.Parse([]byte(selection.source))
	selection.refresh(&state.parsed, blocks, markdownview.Mapping(&state.parsed, blocks))
	state.selection = selection
	return result
}

func renderedSelectionClipboard(state *model, key string) gfx.EventResult {
	selection := state.selection
	current := state.session.Current()
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: renderedSelectionID}
	if !selection.active || state.mode != renderedMode || current == nil || current.ID != selection.documentID || current.Text() != selection.source {
		return result
	}
	if !state.pendingCompositionFocus().IsZero() {
		state.message = state.local("输入法选词尚未上屏，无法操作选区", "Finish composing text before editing the selection")
		return result
	}
	if key == "c" {
		result.ClipboardText = selection.visible
		return result
	}
	if current.ReadOnly() {
		state.message = state.local("当前文件是只读预览，无法修改", "This file is a read-only preview")
		return result
	}
	switch key {
	case "x":
		result = state.applyRenderedSelectionCommand("", false)
		if current.Text() != selection.source {
			result.ClipboardText = selection.visible
		}
		return result
	case "v":
		value, err := vivaapp.ClipboardText()
		if err != nil {
			state.message = err.Error()
			return result
		}
		if value != "" {
			return state.applyRenderedSelectionCommand(value, false)
		}
	}
	return result
}

// Read-only text projections can still run structural commands using their
// parser-proven source range. Raw/unknown payloads stay atomic.
func contextBlockCommandSelection(state *model, menu renderedContextMenu) (editing.Selection, bool) {
	if menu.target == richInputID {
		return state.markdownCommandSelection(vivaapp.TextEvent{})
	}
	if menu.target == renderedSelectionID && state.selection.active && state.selection.editable {
		return editing.TextSelection(state.selection.start, state.selection.end), true
	}
	row, ok := menu.target.In(renderedRows)
	current := state.session.Current()
	if !ok || current == nil || row < 0 || row >= len(state.parsed.Blocks) {
		return editing.Selection{}, false
	}
	rendered := state.parsed.Blocks[row]
	for _, b := range markdownedit.Parse([]byte(current.Text())) {
		if b.Start < rendered.Start || b.End > rendered.End+len(current.Newline()) {
			continue
		}
		switch b.Kind {
		case markdownedit.Paragraph, markdownedit.Heading, markdownedit.Quote, markdownedit.ListItem:
			return editing.TextSelection(b.Start, b.End), true
		}
	}
	return editing.Selection{}, false
}

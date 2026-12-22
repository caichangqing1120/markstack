package main

import (
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
	"markstack/internal/session"
)

func (state *model) commitFormat(context formatContext, start, end int, value string, caret, targetByte int, kind markdownedit.Kind, cell int) {
	if start < 0 || end < start || end > len(context.source) || context.document != state.session.Current() || context.document.Text() != context.source {
		return
	}
	if context.source[start:end] == value {
		return
	}
	next := context.source[:start] + value + context.source[end:]
	selection := markdownedit.FormatCaretRange(next, caret)
	if state.mode != renderedMode {
		if err := applyMarkdownPatch(context.document, markdownedit.SourcePatch{Start: start, End: end, Text: value}, context.selected, selection); err != nil {
			state.message = err.Error()
		}
		state.focusRequest = sourceID
		state.invalidator.Invalidate()
		return
	}
	var parsed markdown.Document
	formulas, display := markdownview.Parse(&parsed, next, true)
	blocks := markdownedit.Parse([]byte(next))
	markdownview.NormalizeTasks(&parsed, blocks)
	target := markdownview.FormatTargetAt(&parsed, blocks, next, targetByte, caret, kind, cell)
	if (kind == markdownedit.FencedCode || kind == markdownedit.Table) && target.Index < 0 {
		state.message = state.local("无法安全创建此块；原文未修改", "Could not create this block safely; source is unchanged")
		return
	}
	if target.Index < 0 && context.block.Editable && (end <= context.block.Start || start >= context.block.End) {
		anchor := context.block.Start
		if end <= anchor {
			anchor += len(value) - (end - start)
		}
		target = markdownview.FormatTargetAt(&parsed, blocks, next, anchor, anchor, context.block.Kind, -1)
		if target.Index >= 0 {
			target.Selection = context.view.Selection
		}
	}
	if target.Index >= 0 && target.Virtual == nil && target.Cell < 0 && context.view.Index >= 0 && context.view.Virtual == nil && context.block.Editable && kind != "" {
		mapping := markdownview.Mapping(&parsed, blocks)
		if index := mapping[target.Index]; index >= 0 && blocks[index].Visible == context.block.Visible {
			target.Selection = context.view.Selection
		}
	}
	if context.continueLink && target.Index >= 0 && target.Cell < 0 && target.Virtual == nil && target.Selection.Start != target.Selection.End {
		target.ContinueLink = true
	}
	current := context.document
	beforeTarget := state.captureViewTarget(current)
	beforeTarget.Index, beforeTarget.Cell, beforeTarget.InputSelection = context.view.Index, context.view.Cell, context.view.Selection
	if v := context.view.Virtual; v != nil {
		beforeTarget.Virtual = &session.VirtualSelection{Kind: string(v.Kind), Start: v.Start, End: v.End, Depth: v.Depth, SuffixBytes: len(v.Suffix), Insert: v.Insert, Literal: v.Literal}
	}
	current.RememberViewTarget(beforeTarget, true)
	if err := applyMarkdownPatch(current, markdownedit.SourcePatch{Start: start, End: end, Text: value}, context.selected, selection); err != nil {
		state.message = err.Error()
		return
	}
	state.parsed, state.preview.formulas, state.preview.displayMath = parsed, formulas, display
	state.preview.layoutKey = previewLayoutKey{}
	state.restoreFormatTarget(target)
	state.rememberCurrentView(false)
	state.invalidator.Invalidate()
}

func (state *model) restoreFormatTarget(target markdownview.FormatTarget) {
	current := state.session.Current()
	state.deactivateRenderedView(current)
	state.codeBlock, state.table = codeBlockEditor{}, tableEditor{}
	state.focusRequest = gfx.ID{}
	if target.Index < 0 {
		return
	}
	if target.Cell > 0 && target.Index < len(state.parsed.Blocks) && state.parsed.Blocks[target.Index].Kind == markdown.Table {
		hit := target.Cell
		for index := range target.Index {
			if block := &state.parsed.Blocks[index]; block.Kind == markdown.Table {
				hit += len(state.parsed.Cells(block))
			}
		}
		state.focusRequest = activateTableCell(state, hit).Focus
	} else {
		state.restoreRenderedStructureView(target.Index, 0, target.Virtual)
	}
	if _, input := state.renderedStructureInput(); input != nil && state.mode == renderedMode {
		input.SetSelection(target.Selection)
		if target.ContinueLink && state.rich.active {
			state.rich.linkTail.continuePending = true
			state.rich.linkTail.continueCaret = max(target.Selection.Start, target.Selection.End)
		}
		state.historyReveal = true
		return
	}
	state.mode, state.focusRequest = renderedMode, gfx.ID{}
}

func (state *model) formatHistory(undo bool) {
	if state.mode == renderedMode {
		modifiers := primaryModifier()
		if !undo {
			modifiers |= gfx.ModifierShift
		}
		state.onRenderedDocumentHistoryShortcut(gfx.KeyEvent{Text: "z", Modifiers: modifiers})
	} else {
		state.stepMarkdownEdit(state.session.Current(), undo)
		state.focusRequest = sourceID
	}
	state.invalidator.Invalidate()
}

func (state *model) formatInline(command formatCommand) {
	if state.runRenderedInline(command) {
		return
	}
	if runSourceInlineCommand(state, command) {
		return
	}
	if state.mode == renderedMode && state.rich.active && state.rich.block.IsCard() {
		return
	}
	context := state.formatContext()
	source := context.source
	start, end := byteOffsetOfRune(source, min(context.selected.Start, context.selected.End)), byteOffsetOfRune(source, max(context.selected.Start, context.selected.End))
	if state.mode == renderedMode {
		if state.selection.active && state.selection.editable {
			start, end = state.selection.start, state.selection.end
		} else if state.rich.active && !state.rich.virtual && state.rich.block.Editable {
			input, block := state.rich.input, state.rich.block
			selected := input.Selection()
			from, to := byteOffsetOfRune(block.Visible, selected.Start), byteOffsetOfRune(block.Visible, selected.End)
			if command == cmdLink && block.Kind == markdownedit.Paragraph {
				state.openLinkShortcut()
				return
			}
			if from == to || from == 0 && to == len(block.Visible) {
				start, end = block.Start, block.End
			} else {
				var startErr, endErr error
				start, startErr = markdownedit.CrossBlockBoundary([]byte(source), block, from, false)
				end, endErr = markdownedit.CrossBlockBoundary([]byte(source), block, to, true)
				if startErr != nil || endErr != nil || end < start {
					state.message = state.local("选区跨越格式边界", "Selection crosses a formatting boundary")
					return
				}
			}
		} else if command == cmdLink && state.rich.active && state.rich.virtual && state.rich.input.String() == "" {
			state.openLinkEditor()
			return
		} else if state.codeBlock.active {
			if command == cmdClear {
				return
			}
			state.message = state.local("此编辑区域不支持行内格式", "Inline formatting is not available inside this editor")
			return
		} else if state.table.active {
			current := context.document
			table := &state.table
			if current == nil || current.ReadOnly() || table.input == nil || table.documentID != current.ID {
				return
			}
			if _, isCSV := state.csvGridFor(current); isCSV {
				if command != cmdClear {
					state.message = state.local("此编辑区域不支持行内格式", "Inline formatting is not available inside this editor")
				}
				return
			}
			if table.tableComposing() || !state.pendingFormatCompositionFocus().IsZero() {
				state.message = session.ErrCompositionPending.Error()
				state.focusRequest = tableInputID
				state.invalidator.Invalidate()
				return
			}
			if table.input.String() != table.cell.Visible {
				syncTableCell(state, current)
				if !table.active || table.input == nil || table.source != current.Text() || table.input.String() != table.cell.Visible {
					state.focusRequest = tableInputID
					state.invalidator.Invalidate()
					return
				}
			}
			visible := table.input.String()
			rawSel := directedCodeSelection(table.input)
			loRune, hiRune := min(rawSel.Start, rawSel.End), max(rawSel.Start, rawSel.End)
			startByte, endByte := byteOffsetOfRune(visible, loRune), byteOffsetOfRune(visible, hiRune)
			if startByte == endByte {
				if command == cmdClear && len(visible) > 0 {
					startByte, endByte = 0, len(visible)
				} else {
					state.focusRequest = tableInputID
					return
				}
			}
			if command == cmdLink {
				// Pre-validate that selection does not cross <br> or atomic formula/image before opening link editor.
				if _, probeErr := markdownedit.PatchCellInlineLink([]byte(table.source), table.block, table.row, table.column, startByte, endByte, "https://example.com"); probeErr != nil {
					state.message = state.local("选区跨越格式边界", "Selection crosses a formatting boundary")
					state.focusRequest = tableInputID
					state.invalidator.Invalidate()
					return
				}
				linkCtx := &tableCellLinkContext{
					row:       table.row,
					column:    table.column,
					start:     startByte,
					end:       endByte,
					selection: rawSel,
				}
				linkFormatCtx := state.formatContext()
				state.openLinkEditor()
				state.sourceLink = sourceLinkSelection{
					document:  current,
					source:    table.source,
					selection: rawSel,
					context:   &linkFormatCtx,
					tableCell: linkCtx,
				}
				if clipVal, err := vivaapp.ClipboardText(); err == nil {
					dest := strings.TrimSpace(clipVal)
					lower := strings.ToLower(dest)
					if (strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")) && markdownedit.SafeLinkURL(dest) {
						state.chrome.linkInput.Editor = text.NewEditor(dest)
						state.applyLinkBlock()
					}
				}
				return
			}
			cellFormat, supported := tableCellFormatForCommand(command)
			if !supported {
				state.message = state.local("此编辑区域不支持行内格式", "Inline formatting is not available inside this editor")
				state.focusRequest = tableInputID
				state.invalidator.Invalidate()
				return
			}
			patch, err := markdownedit.PatchCellInlineFormat([]byte(table.source), table.block, table.row, table.column, startByte, endByte, cellFormat)
			if err != nil {
				state.message = state.local("选区跨越格式边界", "Selection crosses a formatting boundary")
				state.focusRequest = tableInputID
				state.invalidator.Invalidate()
				return
			}
			beforeSel := tableSourceSelection(table.source, table.cell, rawSel)
			beforeTarget := state.captureViewTarget(current)
			beforeTarget.Selection = beforeSel
			beforeTarget.InputSelection = rawSel
			current.RememberViewTarget(beforeTarget, true)
			if err := table.commitCellPatch(current, patch, beforeSel, rawSel); err != nil {
				state.message = err.Error()
				state.focusRequest = tableInputID
				state.invalidator.Invalidate()
				return
			}
			state.parseEditableMarkdown(current.Text())
			state.preview.layoutKey = previewLayoutKey{}
			state.rememberCurrentView(false)
			state.message = ""
			state.focusRequest = tableInputID
			state.invalidator.Invalidate()
			return
		}
	}
	if command == cmdImage {
		if state.mode == renderedMode && state.rich.active {
			start, end = context.caret, context.caret
		}
		value, err := pickMarkdownImageMarkup(state, context.document, start, end, "", "", state.mode == renderedMode)
		if err != nil && !errors.Is(err, vivaapp.ErrCanceled) {
			state.message = err.Error()
		}
		if err == nil && value != "" {
			state.commitFormat(context, start, end, value, start+len(value), context.start, "", -1)
		}
		return
	}
	if start == end && command == cmdClear {
		lineStart, lineEnd := markdownedit.FormatLineStart(source, context.caret), markdownedit.FormatLineEnd(source, context.caret)
		indent, prefix, _ := markdownedit.SplitFormatPrefix(source[lineStart:lineEnd])
		start, end = lineStart+len(indent+prefix), lineEnd
	}
	if command == cmdLink {
		if start == end {
			lineStart, lineEnd := markdownedit.FormatLineStart(source, context.caret), markdownedit.FormatLineEnd(source, context.caret)
			indent, prefix, _ := markdownedit.SplitFormatPrefix(source[lineStart:lineEnd])
			start, end = lineStart+len(indent+prefix), lineEnd
		}
		state.openLinkEditor()
		selection := text.Range{Start: markdownedit.FormatCaretRange(source, start).Start, End: markdownedit.FormatCaretRange(source, end).Start}
		state.sourceLink = sourceLinkSelection{document: context.document, source: source, selection: selection, context: &context}
		return
	}
	if command == cmdClear {
		start, end = markdownedit.EnclosingInlineFormat(source, start, end)
		cleared := markdownedit.ClearFormatText(source[start:end])
		state.commitFormat(context, start, end, cleared, start+len(cleared), context.start, context.block.Kind, -1)
		return
	}
	value := source[start:end]
	open, close := formatWrappers[command][0], formatWrappers[command][1]
	if strings.ContainsAny(value, "\r\n") {
		return
	}
	trimmed := strings.TrimSpace(value)
	if trimmed != "" {
		start += strings.Index(value, trimmed)
		end, value = start+len(trimmed), trimmed
	}
	var replacement string
	if len(value) >= len(open)+len(close) && strings.HasPrefix(value, open) && strings.HasSuffix(value, close) && !(command == cmdItalic && strings.HasPrefix(value, "**")) {
		replacement = value[len(open) : len(value)-len(close)]
	} else if start >= len(open) && end+len(close) <= len(source) && source[start-len(open):start] == open && source[end:end+len(close)] == close && !insideBolderFormat(source, start, end, command) {
		start, end, replacement = start-len(open), end+len(close), value
	} else {
		if command == cmdInlineCode {
			for strings.Contains(value, open) {
				open += "`"
			}
			close = open
			if strings.HasPrefix(value, "`") || strings.HasSuffix(value, "`") {
				open, close = open+" ", " "+close
			}
		}
		replacement = open + value + close
	}
	caret := start + len(replacement)
	if value == "" {
		caret = start + len(open)
	} else if context.view.Index >= 0 {
		caret = min(caret, context.caret+len(replacement)-(end-start))
	}
	if state.mode != renderedMode && start != end && context.selected.Start != context.selected.End {
		next := source[:start] + replacement + source[end:]
		inner := strings.Index(replacement, value)
		if inner < 0 {
			inner, value = 0, replacement
		}
		selection := text.Range{Start: markdownedit.FormatCaretRange(next, start+inner).Start, End: markdownedit.FormatCaretRange(next, start+inner+len(value)).Start}
		if context.selected.Start > context.selected.End {
			selection.Start, selection.End = selection.End, selection.Start
		}
		if err := applyMarkdownPatch(context.document, markdownedit.SourcePatch{Start: start, End: end, Text: replacement}, context.selected, selection); err != nil {
			state.message = err.Error()
		}
		state.focusRequest = sourceID
		state.invalidator.Invalidate()
		return
	}
	state.commitFormat(context, start, end, replacement, caret, context.start, context.block.Kind, -1)
}

func tableCellFormatForCommand(command formatCommand) (markdownedit.CellInlineFormat, bool) {
	switch command {
	case cmdBold:
		return markdownedit.CellFormatBold, true
	case cmdItalic:
		return markdownedit.CellFormatItalic, true
	case cmdStrike:
		return markdownedit.CellFormatStrike, true
	case cmdInlineCode:
		return markdownedit.CellFormatInlineCode, true
	case cmdHighlight:
		return markdownedit.CellFormatHighlight, true
	case cmdUnderline:
		return markdownedit.CellFormatUnderline, true
	case cmdClear:
		return markdownedit.CellFormatClear, true
	default:
		return 0, false
	}
}

func (table *tableEditor) commitCellPatch(current *session.Document, patch markdownedit.TablePatch, beforeSel editing.Selection, beforeInputSel text.Range) error {
	beforeSource := table.source
	next := beforeSource[:patch.Start] + patch.Text + beforeSource[patch.End:]
	maxRune := utf8.RuneCountInString(patch.Cell.Visible)
	afterInputSel := text.Range{
		Start: max(0, min(beforeInputSel.Start, maxRune)),
		End:   max(0, min(beforeInputSel.End, maxRune)),
	}
	beforeRange := editing.SourceRuneRange(beforeSource, beforeSel)
	afterSel := tableSourceSelection(next, patch.Cell, afterInputSel)
	afterRange := editing.SourceRuneRange(next, afterSel)
	current.RememberViewSelection(beforeSel)
	if err := current.EditRange(patch.Start, patch.End, patch.Text, session.RangeEditSelection{Before: beforeRange, After: afterRange}); err != nil {
		return err
	}
	current.RememberViewSelection(afterSel)

	updatedText := current.Text()
	updatedIndex := table.sourceIndex
	updatedBlock := table.block
	updatedCell := patch.Cell
	for idx, blk := range markdownedit.Parse([]byte(updatedText)) {
		if blk.Kind != markdownedit.Table || blk.Start != table.block.Start {
			continue
		}
		for _, c := range blk.Cells {
			if c.Row == table.row && c.Column == table.column {
				updatedIndex, updatedBlock, updatedCell = idx, blk, c
				break
			}
		}
		break
	}
	table.block = updatedBlock
	table.cell = updatedCell
	table.source = updatedText
	table.sourceIndex = updatedIndex
	table.input = text.NewEditor(updatedCell.Visible)
	restoreRenderedInputSelection(table.input, text.Range{
		Start: min(afterInputSel.Start, afterInputSel.End),
		End:   max(afterInputSel.Start, afterInputSel.End),
	}, afterInputSel.Start > afterInputSel.End)
	return nil
}

func insideBolderFormat(source string, start, end int, command formatCommand) bool {
	return command == cmdItalic && start >= 2 && end+2 <= len(source) && source[start-2:start] == "**" && source[end:end+2] == "**"
}

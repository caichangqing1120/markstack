package main

import (
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"

	"markstack/internal/editing"
	"markstack/internal/icons"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	htmlcommand "markstack/internal/richedit/command"
	"markstack/internal/session"
)

func (state *model) pendingFormatCompositionFocus() gfx.ID {
	if focus := state.pendingCompositionFocus(); focus != (gfx.ID{}) {
		return focus
	}
	if state.chrome.linkOpen && state.chrome.linkInput.Editor != nil {
		if link := state.sourceLink.inline; link != nil {
			if _, composing := link.input.Editor.Composition(); composing {
				return linkLabelID
			}
		}
		if _, composing := state.chrome.linkInput.Editor.Composition(); composing {
			return linkInputID
		}
	}
	return gfx.ID{}
}

func (state *model) refuseComposingFormat() bool {
	if focus := state.pendingFormatCompositionFocus(); focus != (gfx.ID{}) {
		state.message = session.ErrCompositionPending.Error()
		state.focusRequest = focus
		state.invalidator.Invalidate()
		return true
	}
	return false
}

func (state *model) formatControlCompositionFocus(target gfx.ID) gfx.ID {
	if target == paragraphMenuID || target == formatMenuID || target == viewMenuID || target == themeMenuID || target == helpMenuID || target == markdownMenuBackdropID {
		return state.pendingFormatCompositionFocus()
	}
	switch target {
	case boldBlockID, italicBlockID, strikeBlockID, linkBlockID, headingMenuID, linkApplyID, gutterMenuBackdrop:
		return state.pendingFormatCompositionFocus()
	}
	_, heading := target.In(headingLevels)
	_, structure := target.In(blockFormats)
	_, table := target.In(tableActions)
	_, task := target.In(taskChecks)
	_, codeLanguage := target.In(codeLanguageButtons)
	_, codeSuggestion := target.In(codeLanguageSuggestions)
	_, codeCopy := target.In(codeCopyButtons)
	_, diagramJump := target.In(mermaidJumpButtons)
	_, diagramRepair := target.In(mermaidRepairButtons)
	_, codeExit := target.In(codeExitButtons)
	_, codeLines := target.In(codeLineNumberButtons)
	_, codeWrap := target.In(codeWrapButtons)
	_, selFormat := target.In(selectionFormatButtons)
	_, selHeading := target.In(selectionHeadingButtons)
	_, gutterAdd := target.In(gutterAddHandleIDs)
	_, gutterHandle := target.In(gutterHandleIDs)
	_, gutterAction := target.In(gutterMenuActionIDs)
	if heading || structure || table || task || codeLanguage || codeSuggestion || codeCopy || diagramJump || diagramRepair || codeExit || codeLines || codeWrap || selFormat || selHeading || gutterAdd || gutterHandle || gutterAction {
		return state.pendingFormatCompositionFocus()
	}
	return gfx.ID{}
}

func applyMarkdownPatch(current *session.Document, patch markdownedit.SourcePatch, before, after text.Range) error {
	return current.EditRange(patch.Start, patch.End, patch.Text, session.RangeEditSelection{Before: before, After: after})
}

func (state *model) paintHeadingToolbar(canvas *gfx.Canvas, theme ui.Theme, palette colors, bounds ui.Rect) {
	state.chrome.linkRect = ui.Rect{}
	if state.chrome.linkOpen && state.sourceLink.inline != nil {
		if !state.rich.active || state.session.Current() != state.sourceLink.document || state.sourceLink.source != state.session.Current().Text() {
			state.dismissLinkEditor()
			return
		}
		state.paintLinkInput(canvas, theme, palette, floatingLinkAnchorBounds(state, bounds))
		return
	}
	if !state.chrome.linkOpen {
		paintInlineLinkBar(state, canvas, palette, bounds)
	}
	if state.formatBarVisible() {
		if state.chrome.linkOpen {
			anchor := state.chrome.formatLinkAnchor
			width := min(float32(310), state.chrome.formatBarRect.Width-16)
			x := min(anchor.X, state.chrome.formatBarRect.X+state.chrome.formatBarRect.Width-width-12)
			state.paintLinkInput(canvas, theme, palette, ui.Rect{X: x, Y: state.chrome.formatBarRect.Y + state.chrome.formatBarRect.Height, Width: width + 12})
		}
		return
	}
	if state.chrome.linkOpen && state.sourceLink.context != nil {
		state.paintLinkInput(canvas, theme, palette, floatingLinkAnchorBounds(state, bounds))
		return
	}
	if state.chrome.linkOpen && state.sourceLink.document != nil {
		if state.sourceLink.document == state.session.Current() && state.sourceRect.Width > 0 {
			state.paintLinkInput(canvas, theme, palette, floatingLinkAnchorBounds(state, state.sourceRect))
		} else {
			state.chrome.linkOpen, state.sourceLink = false, sourceLinkSelection{}
		}
		return
	}
	if state.mode != renderedMode || !state.rich.active || state.rich.virtual && state.rich.input.String() != "" || state.find.open || state.rich.block.Kind != markdownedit.Heading && state.rich.block.Kind != markdownedit.Paragraph && state.rich.block.Kind != markdownedit.Quote && state.rich.block.Kind != markdownedit.ListItem {
		state.chrome.headingMenuOpen = false
		state.chrome.linkOpen = false
		return
	}
	state.chrome.headingMenuOpen = false
	if state.chrome.linkOpen {
		state.paintLinkInput(canvas, theme, palette, floatingLinkAnchorBounds(state, bounds))
	}
}

func floatingLinkAnchorBounds(state *model, bounds ui.Rect) ui.Rect {
	width := min(float32(328), bounds.Width-16)
	if width <= 0 {
		return bounds
	}
	var caret ui.Rect
	var hasCaret bool
	if state.mode == renderedMode && state.table.active && state.table.textBounds.Width > 0 {
		caret = ui.Rect{
			X:      state.table.textBounds.X + state.table.textBounds.Width/2,
			Y:      state.table.textBounds.Y,
			Width:  1,
			Height: state.table.textBounds.Height,
		}
		hasCaret = true
	} else if state.mode == renderedMode && state.rich.active {
		if c, ok := state.rich.CaretBounds(); ok && contains(bounds, ui.Point{X: c.X, Y: c.Y}) {
			caret, hasCaret = c, true
		} else if state.rich.rect.Width > 0 {
			caret = ui.Rect{
				X:      state.rich.rect.X + min(120, state.rich.rect.Width/2),
				Y:      state.rich.rect.Y,
				Width:  1,
				Height: min(28, state.rich.rect.Height),
			}
			hasCaret = true
		}
	} else if (state.mode == editMode || state.mode == splitMode) && state.sourceRect.Width > 0 {
		if c, ok := state.source.CaretBounds(); ok && contains(state.sourceRect, ui.Point{X: c.X, Y: c.Y}) {
			caret, hasCaret = c, true
		}
	}
	if !hasCaret {
		out := bounds
		out.Y += 12
		return out
	}
	boxX := max(bounds.X+8, min(caret.X-width/2, bounds.X+bounds.Width-width-12))
	boxY := caret.Y + caret.Height + 8
	height := float32(44)
	if state.sourceLink.inline != nil {
		height += 34
	}
	if boxY+height > bounds.Y+bounds.Height-6 {
		boxY = max(bounds.Y+6, caret.Y-height-8)
	}
	return ui.Rect{X: boxX + 12 - 16, Y: boxY - 6, Width: width + 16, Height: height + 6}
}

func (state *model) applyBlockFormat(option int) {
	commands := [...]formatCommand{cmdQuote, cmdBullet, cmdOrdered, cmdTask, cmdCodeBlock, cmdLegacyTable}
	if option >= 0 && option < len(commands) {
		state.runFormat(commands[option])
	}
}

func (state *model) openLinkEditor() {
	if state.refuseComposingFormat() {
		return
	}
	state.chrome.linkOpen = true
	state.sourceLink = sourceLinkSelection{}
	state.chrome.headingMenuOpen = false
	state.chrome.linkInput.Editor = text.NewEditor("")
	state.focusRequest = linkInputID
	state.invalidator.Invalidate()
}

func (state *model) openLinkShortcut() gfx.ID {
	value, _ := vivaapp.ClipboardText()
	destination := strings.TrimSpace(value)
	lower := strings.ToLower(destination)
	if (strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")) && markdownedit.SafeLinkURL(destination) {
		state.chrome.linkInput.Editor = text.NewEditor(destination)
		before := state.session.Current().Text()
		state.applyLinkBlock()
		if before != state.session.Current().Text() {
			return state.focusRequest
		}
	}
	state.openLinkEditor()
	return state.focusRequest
}

func (state *model) prepareInlineShortcut() {
	rich := &state.rich
	if !rich.virtual || rich.virtualBlock.literal || rich.block.Kind != markdownedit.Paragraph || rich.block.Visible == "" || rich.input.String() != rich.block.Visible {
		return
	}
	current := state.session.Current()
	candidate, ok := buildRenderedTarget(current, rich.index, nil)
	if !ok || candidate.block.Visible != rich.block.Visible || candidate.block.Start != rich.virtualBlock.start {
		return
	}
	selection := rich.input.Selection()
	restoreRenderedInputSelection(candidate.input, selection, rich.input.Caret() == selection.Start)
	state.rich = candidate
}

func (state *model) paintLinkInput(canvas *gfx.Canvas, theme ui.Theme, palette colors, bounds ui.Rect) {
	width := min(float32(328), bounds.Width-16)
	box := ui.Rect{X: bounds.X + bounds.Width - width - 12, Y: bounds.Y + 6, Width: width, Height: 44}
	if state.sourceLink.inline != nil {
		box.Height += 34
	}
	state.chrome.linkRect = box
	canvas.PushLayer(layerInlinePopover)
	paintPopoverSurface(canvas, palette, box)
	field := ui.Rect{X: box.X + 8, Y: box.Y + 8, Width: width - 78, Height: 28}
	inputTheme := theme
	inputTheme.Metrics.FontSizeM = palette.textSize(12)
	if target := state.sourceLink.inline; target != nil {
		label := target.input.Editor.String()
		focus := canvas.Focused() == linkLabelID
		components.PaintInput(canvas, inputTheme, ui.Rect{X: field.X, Y: field.Y, Width: width - 16, Height: field.Height}, components.InputSnapshot{
			ID: linkLabelID, Label: state.local("显示文字", "Display text"), Value: label, Placeholder: state.local("显示文字", "Display text"),
			Focused: focus, PlatformEditing: focus && label != "", ShowCaret: focus && label == "",
		})
		field.Y += 34
	}
	value := state.chrome.linkInput.Editor.String()
	focused := canvas.Focused() == linkInputID
	components.PaintInput(canvas, inputTheme, field, components.InputSnapshot{
		ID: linkInputID, Label: state.local("链接地址", "Link address"), Value: value, Placeholder: "https://",
		Focused: focused, PlatformEditing: focused && value != "", ShowCaret: focused && value == "",
	})
	labeledButton(canvas, linkCancelID, "×", state.local("取消链接", "Cancel link"), ui.Rect{X: field.X + field.Width + 6, Y: field.Y + 1, Width: 26, Height: 26}, false, palette, func() {
		state.dismissLinkEditor()
	})
	paintStyledButton(canvas, linkApplyID, "", state.local("应用链接", "Apply link"), icons.Check, ui.Rect{X: field.X + field.Width + 36, Y: field.Y + 1, Width: 26, Height: 26}, btnPrimary, false, false, palette, state.applyLinkBlock)
	canvas.PopLayer()
}

func (state *model) linkReturnFocus() gfx.ID {
	if state.sourceLink.inline != nil {
		return richInputID
	}
	if state.sourceLink.html {
		return htmlInputID
	}
	if state.sourceLink.context != nil {
		return state.formatFocus()
	}
	if state.sourceLink.document != nil {
		return sourceID
	}
	return richInputID
}

func (state *model) dismissLinkEditor() {
	state.focusRequest = state.linkReturnFocus()
	state.chrome.linkOpen, state.sourceLink = false, sourceLinkSelection{}
	state.invalidator.Invalidate()
}

func (state *model) applyLinkBlock() {
	if state.refuseComposingFormat() {
		return
	}
	current := state.session.Current()
	destination := strings.TrimSpace(state.chrome.linkInput.Editor.String())
	if edit := state.sourceLink.inline; edit != nil {
		applyInlineLinkEdit(state, edit, destination)
		return
	}
	if !markdownedit.SafeLinkURL(destination) {
		state.message = state.local("仅支持安全的 http(s) 或 mailto 链接", "Only safe http(s) or mailto links are supported")
		return
	}
	if link := state.sourceLink; link.document != nil {
		if link.html {
			if link.document != current || link.source != current.Text() {
				state.message = state.local("HTML 原文已变化；请重新选择链接", "The HTML source changed; select the link again")
				return
			}
			if e := state.applyHTMLCommand(htmlcommand.SetHTMLLink([]byte(link.source), link.htmlBlock, link.selection.Start, link.selection.End, destination, current.Newline())); e != nil {
				state.message = e.Error()
				return
			}
			state.dismissLinkEditor()
			return
		}

		if link.safeContext != nil {
			state.applySafeRenderedContextLink(link, destination)
			return
		}
		if link.tableCell != nil {
			table := &state.table
			if link.document != current || current.Text() != link.source || state.mode != renderedMode || !table.active || table.input == nil ||
				table.row != link.tableCell.row || table.column != link.tableCell.column || table.tableComposing() {
				state.message = state.local("链接目标已变化；原文未修改", "Link target changed; source is unchanged")
				state.dismissLinkEditor()
				return
			}
			patch, err := markdownedit.PatchCellInlineLink([]byte(table.source), table.block, link.tableCell.row, link.tableCell.column, link.tableCell.start, link.tableCell.end, destination)
			if err != nil {
				state.message = state.local("选区跨越格式边界", "Selection crosses a formatting boundary")
				state.dismissLinkEditor()
				return
			}
			beforeSel := tableSourceSelection(table.source, table.cell, link.tableCell.selection)
			beforeTarget := state.captureViewTarget(current)
			beforeTarget.Selection = beforeSel
			beforeTarget.InputSelection = link.tableCell.selection
			current.RememberViewTarget(beforeTarget, true)
			if err := table.commitCellPatch(current, patch, beforeSel, link.tableCell.selection); err != nil {
				state.message = err.Error()
				state.dismissLinkEditor()
				return
			}
			state.parseEditableMarkdown(current.Text())
			state.preview.layoutKey = previewLayoutKey{}
			state.rememberCurrentView(false)
			state.message = ""
			state.dismissLinkEditor()
			return
		}
		if link.document == current && current.Text() == link.source {
			if link.context != nil && state.mode == renderedMode {
				sel := editing.TextSelection(byteOffsetOfRune(link.source, link.selection.Start), byteOffsetOfRune(link.source, link.selection.End))
				state.commitRenderedInline(sel, command.SetLink([]byte(link.source), sel, destination, current.Newline()), true)
				state.dismissLinkEditor()
				return
			}
			if (state.mode == editMode || state.mode == splitMode) && link.selection.Start != link.selection.End {
				sel := editing.TextSelection(byteOffsetOfRune(link.source, link.selection.Start), byteOffsetOfRune(link.source, link.selection.End))
				result := command.SetLink([]byte(link.source), sel, destination, current.Newline())
				state.dismissLinkEditor()
				commitInlineSelectionResult(state, sel, sourceID, result)
				return
			}
			if link.context != nil {
				start, end := byteOffsetOfRune(link.source, link.selection.Start), byteOffsetOfRune(link.source, link.selection.End)
				value := link.source[start:end]
				if strings.ContainsAny(value, "\r\n") {
					return
				}
				if value == "" {
					value = state.local("链接", "Link")
				}
				value = "[" + strings.NewReplacer(`\`, `\\`, `[`, `\[`, `]`, `\]`).Replace(value) + "](" + destination + ")"
				context := *link.context
				context.continueLink = state.mode == renderedMode
				state.dismissLinkEditor()
				state.commitFormat(context, start, end, value, start+len(value), context.start, context.block.Kind, -1)
				return
			}
			wrapSourceSelection(state, current, link.selection, "", destination)
		}
		state.dismissLinkEditor()
		return
	}
	if current == nil || !state.rich.active || state.rich.block.Kind != markdownedit.Paragraph {
		return
	}
	if state.rich.virtual {
		if start, end, ok := state.m2ParagraphRange(); ok && state.rich.input.String() == "" {
			if state.applyM2Patch(start, end, "[链接]("+destination+")", state.rich.index, 0, 0, nil) {
				state.rich.input.SetSelection(text.Range{End: state.rich.input.RuneCount()})
				state.chrome.linkOpen = false
			}
		}
		return
	}
	sel, ok := state.renderedInlineSelection(true)
	if !ok {
		return
	}
	state.commitRenderedInline(sel, command.SetLink([]byte(current.Text()), sel, destination, current.Newline()), true)
	state.chrome.linkOpen = false
}

func (state *model) applyBoldBlock() {
	state.applyWholeBlockStyle("**")
}

func (state *model) applyItalicBlock() {
	state.applyWholeBlockStyle("*")
}

func (state *model) applyStrikeBlock() {
	state.applyWholeBlockStyle("~~")
}

func (state *model) applyWholeBlockStyle(marker string) {
	if state.refuseComposingFormat() {
		return
	}
	for cmd, pair := range formatWrappers {
		if pair[0] == marker {
			state.runRenderedInline(cmd)
			return
		}
	}
}

func (state *renderedEditor) resetRenderedInputHistory() {
	selection := state.input.Selection()
	if state.input.Caret() == selection.Start {
		selection.Start, selection.End = selection.End, selection.Start
	}
	state.input = text.NewEditor(state.block.Visible)
	state.input.SetSelection(selection)
	state.typed = false
	state.imeState.pendingCross = false
}

func (state *model) resetRenderedFormatHistory(before string) {
	state.resetRenderedFormatHistoryWithContinuation(before, false)
}

func (state *model) resetRenderedFormatHistoryWithContinuation(before string, continueLink bool) {
	rich := &state.rich
	if !continueLink {
		rich.linkTail.continueSourceEnd = 0
	}
	selection := directedCodeSelection(rich.input)
	state.rich.resetRenderedInputHistory()
	rich.linkTail.continuePending = continueLink
	if continueLink {
		rich.linkTail.continueCaret = max(selection.Start, selection.End)
	}
	state.rememberCurrentView(false)
}

func (state *model) applyHeadingLevel(level int) {
	if level >= 0 && level <= 6 {
		state.runFormat(cmdParagraph + formatCommand(level))
	}
}

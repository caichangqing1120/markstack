package main

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownsyntax"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

const (
	selectionBubbleHeight = float32(38)
	selectionBubbleRadius = float32(10)
)

var (
	selectionFormatButtons  = controlTree.Sub(page, controlTree.Name("selection-format"))
	selectionHeadingButtons = controlTree.Sub(page, controlTree.Name("selection-heading"))
)

var selectionHeadingOptions = [...]struct {
	level  int
	zh, en string
	icon   gfx.Icon
}{
	{1, "一级标题", "Heading 1", icons.Heading1},
	{2, "二级标题", "Heading 2", icons.Heading2},
	{3, "三级标题", "Heading 3", icons.Heading3},
}

var selectionFormatOptions = [...]struct {
	zh, en  string
	icon    gfx.Icon
	command formatCommand
}{
	{"加粗", "Bold", icons.Bold, cmdBold},
	{"斜体", "Italic", icons.Italic, cmdItalic},
	{"下划线", "Underline", icons.Underline, cmdUnderline},
	{"删除线", "Strikethrough", icons.Strikethrough, cmdStrike},
	{"行内代码", "Inline Code", icons.Code, cmdInlineCode},
	{"高亮", "Highlight", icons.Highlighter, cmdHighlight},
	{"链接", "Link", icons.Link2, cmdLink},
	{"清除格式", "Clear formatting", icons.Eraser, cmdClear},
}

type tableCellLinkContext struct {
	row, column int
	start, end  int
	selection   text.Range
}

type sourceLinkSelection struct {
	inline      *linkEdit
	html        bool
	htmlBlock   int
	document    *session.Document
	selection   text.Range
	source      string
	context     *formatContext
	safeContext *safeRenderedInlineLinkContext
	tableCell   *tableCellLinkContext
}

func selectionCommandActive(cmd formatCommand, active activeFormatState, linkActive bool) bool {
	switch cmd {
	case cmdBold:
		return active.bold
	case cmdItalic:
		return active.italic
	case cmdUnderline:
		return active.underline
	case cmdStrike:
		return active.strike
	case cmdInlineCode:
		return active.inlineCode
	case cmdHighlight:
		return active.highlight
	case cmdLink:
		return linkActive
	default:
		return false
	}
}

func selectionHasActiveLink(state *model, focus gfx.ID) bool {
	if state.chrome.linkOpen {
		return true
	}
	current := state.session.Current()
	if current == nil {
		return false
	}
	source := current.Text()
	var probe int
	switch focus {
	case richInputID:
		if !state.rich.active || state.rich.virtual || state.rich.input == nil {
			return false
		}
		if draft := state.rich.revealState.live; draft != nil {
			return draft.Span.Kind == "link"
		}
		if state.rich.revealState.active != nil {
			mapped := revealSelection(state.rich.revealState.active, state.rich.input)
			if mapped.Validate(source) != nil {
				return false
			}
			probe = (mapped.Anchor + mapped.Head) / 2
		} else {
			sel := state.rich.input.Selection()
			if mapped, ok := inlineSourceSelection(source, state.rich.block, sel); ok {
				probe = (mapped.Anchor + mapped.Head) / 2
			} else {
				return false
			}
		}
	case sourceID:
		sel := current.Editor.Selection()
		probe = (byteOffsetOfRune(source, sel.Start) + byteOffsetOfRune(source, sel.End)) / 2
	case tableInputID:
		if !state.table.active || state.table.input == nil || state.table.source != source {
			return false
		}
		sel := state.table.input.Selection()
		value := state.table.input.String()
		lo, hi := byteOffsetOfRune(value, min(sel.Start, sel.End)), byteOffsetOfRune(value, max(sel.Start, sel.End))
		from, to, _ := markdownedit.CellEditRange(source, state.table.cell, lo, hi)
		probe = (from + to) / 2
	default:
		return false
	}
	for _, in := range state.parseMarkdownInlines(source) {
		if in.Kind == "link" && probe >= in.Span.Start && probe <= in.Span.End {
			return true
		}
	}
	return false
}

func paintSelectionCapsuleSurface(canvas *gfx.Canvas, palette colors, box ui.Rect) {
	canvas.Elevate(box, selectionBubbleRadius, gfx.ShadowMD)
	canvas.RoundedBorder(box, selectionBubbleRadius, 1, palette.borderControl, palette.elevated)
	canvas.Block(box)
}

func paintSelectionFormat(state *model, canvas *gfx.Canvas, palette colors) {
	if state.mode == readMode {
		paintReadingSelectionBubble(state, canvas, palette)
		return
	}
	if paintSelectionColor(state, canvas, palette) {
		return
	}
	bubbleShown := false
	defer func() {
		if !bubbleShown {
			state.viewport.Motion.PulseAlpha(time.Now(), canvas.ReduceMotion(), canvas.RequestFrame, "selection-bubble", false, 0, 0)
		}
	}()

	focus := canvas.Focused()
	state.previewRichFocused = focus == richInputID
	if !focus.IsZero() && focus != richInputID {
		state.richScrollFocus = nil
	}
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind || current.ReadOnly() || hasBlockingOverlay(state) ||
		state.find.open || state.chrome.headingMenuOpen || state.chrome.linkOpen || state.slash.documentID != 0 ||
		state.tree.fileAction != fileActionNone || !state.pendingFormatCompositionFocus().IsZero() {
		state.richScrollFocus = nil
		return
	}
	if state.richScrollFocus != nil {
		rich := &state.rich
		if state.mode == renderedMode && !state.selection.active && rich.active && rich.input == state.richScrollFocus &&
			rich.documentID == current.ID && rich.documentID == state.richScrollDocument && rich.rect.Width > 0 && focus.IsZero() {
			canvas.RequestFocus(richInputID)
			return
		}
		// A glide can carry the editor offscreen several frames after the notch.
		if (focus == richInputID && rich.rect.Width > 0 && !state.viewport.Active) || state.mode != renderedMode || state.selection.active || !rich.active || rich.input != state.richScrollFocus || rich.documentID != current.ID || rich.documentID != state.richScrollDocument {
			state.richScrollFocus = nil
		}
	}
	if pressed := canvas.Pressed(); state.aiCtrl().proposalCardVisible() || state.aiCtrl().visibleAIBar() != nil || pressed == sourceID || pressed == richInputID || pressed == tableInputID {
		return
	}
	var selection text.Range
	var anchor, clip ui.Rect
	var selTop, selBottom float32
	firstRow, lastRow := -1, -1
	var ok bool
	switch focus {
	case sourceID:
		if state.mode != editMode && state.mode != splitMode {
			return
		}
		selection = current.Editor.Selection()
		if selection.Start == selection.End {
			return
		}
		value := current.Text()
		selected := strings.TrimSpace(value[byteOffsetOfRune(value, selection.Start):byteOffsetOfRune(value, selection.End)])
		if selected == "" {
			return
		}
		clip = state.sourceRect
		anchor, ok = state.source.CaretBounds()
		selTop, selBottom = anchor.Y, anchor.Y+anchor.Height
	case richInputID:
		rich := &state.rich
		allowedKind := rich.block.Kind == markdownedit.Paragraph ||
			rich.block.Kind == markdownedit.ListItem ||
			rich.block.Kind == markdownedit.Quote ||
			rich.block.Kind == markdownedit.Heading
		if state.mode != renderedMode || !rich.active || rich.input == nil || state.selection.active || !allowedKind || rich.virtualBlock.literal {
			return
		}
		selection = rich.input.Selection()
		if selection.Start == selection.End {
			return
		}
		clip = state.previewRect
		firstRow, lastRow = rich.index, rich.index
		value := rich.input.String()
		loRune, hiRune := min(selection.Start, selection.End), max(selection.Start, selection.End)
		startCaret, startOK := rich.caretBoundsAt(byteOffsetOfRune(value, loRune), false)
		endCaret, endOK := rich.caretBoundsAt(byteOffsetOfRune(value, hiRune), true)
		if !endOK {
			endCaret, endOK = rich.CaretBounds()
		}
		switch {
		case startOK && endOK:
			ok = true
			selTop = min(startCaret.Y, endCaret.Y)
			selBottom = max(startCaret.Y+startCaret.Height, endCaret.Y+endCaret.Height)
			startVisible := contains(clip, ui.Point{X: startCaret.X, Y: startCaret.Y})
			if !startVisible {
				anchor = endCaret
			} else if startCaret.Y == endCaret.Y {
				anchor = startCaret
				anchor.X = (startCaret.X + endCaret.X) / 2
			} else {
				anchor = startCaret
				leftX := max(clip.X, min(startCaret.X, endCaret.X))
				rightX := min(clip.X+clip.Width, max(startCaret.X, endCaret.X))
				anchor.X = (leftX + rightX) / 2
			}
		case startOK:
			anchor, ok = startCaret, true
			selTop, selBottom = anchor.Y, anchor.Y+anchor.Height
		case endOK:
			anchor, ok = endCaret, true
			selTop, selBottom = anchor.Y, anchor.Y+anchor.Height
		}
	case renderedSelectionID:
		if state.mode != renderedMode || !state.selection.active || state.selection.tableText != nil {
			return
		}
		if _, _, supported := selectionColorSourceSelection(state); !supported {
			return
		}
		clip = state.previewRect
		anchor, ok = renderedFormatSelectionAnchor(state, canvas)
		selTop, selBottom = anchor.Y, anchor.Y+anchor.Height
		firstRow, lastRow = state.selection.first, state.selection.last
		if lastRow >= 0 && lastRow < len(state.preview.blocks) {
			if caret, valid := state.preview.blocks[lastRow].view.CaretAt(state.selection.lastOffset); valid {
				selBottom = max(selBottom, caret.Y+caret.Height)
			}
		}
	case tableInputID:
		if state.mode != renderedMode || !state.table.active || state.table.input == nil || state.table.tableComposing() {
			return
		}
		selection = state.table.input.Selection()
		if selection.Start == selection.End {
			return
		}
		clip = state.previewRect
		anchor = state.table.textBounds
		if anchor.Width <= 0 || !contains(clip, ui.Point{X: anchor.X, Y: anchor.Y}) {
			return
		}
		anchor.X += anchor.Width / 2
		if _, isCSV := state.csvGridFor(current); isCSV {
			if !state.ai.aiEnabled() {
				return
			}
			if _, _, selected := state.aiCtrl().aiSelectionRange(tableInputID); !selected {
				return
			}
			bubbleShown = state.paintFloatingAIOnly(canvas, palette, clip, anchor, focus)
			return
		}
		value := state.table.input.String()
		loRune, hiRune := min(selection.Start, selection.End), max(selection.Start, selection.End)
		startByte, endByte := byteOffsetOfRune(value, loRune), byteOffsetOfRune(value, hiRune)
		if strings.TrimSpace(value[startByte:endByte]) == "" || strings.ContainsAny(value[startByte:endByte], "\r\n") {
			return
		}
		if value == state.table.cell.Visible && (!markdownedit.CellTextBoundary(state.table.cell, startByte) || !markdownedit.CellTextBoundary(state.table.cell, endByte)) {
			return
		}
		selTop, selBottom = anchor.Y, anchor.Y+anchor.Height
		ok = true
	case codeInputID:
		if state.mode != renderedMode || !state.codeBlock.active || state.codeBlock.input == nil || !state.ai.aiEnabled() {
			return
		}
		selection = state.codeBlock.input.Selection()
		if selection.Start == selection.End {
			return
		}
		if _, _, selected := state.aiCtrl().aiSelectionRange(codeInputID); !selected {
			return
		}
		clip = state.previewRect
		caret, ok := state.codeBlock.view.CaretBounds()
		if !ok || !contains(clip, ui.Point{X: caret.X, Y: caret.Y}) {
			return
		}
		bubbleShown = state.paintFloatingAIOnly(canvas, palette, clip, caret, focus)
		return
	default:
		return
	}

	const height = selectionBubbleHeight
	const padX = float32(5)
	const btnH = float32(28)
	const idealBtnW = float32(28)
	const btnGap = float32(2)
	const dividerW = float32(9)

	showHeadings := focus == richInputID && !state.rich.block.IsCard() &&
		(state.rich.block.Kind == markdownedit.Paragraph || state.rich.block.Kind == markdownedit.Heading) &&
		clip.Width >= 292
	showAI := false
	if state.ai.aiEnabled() {
		if _, _, selected := state.aiCtrl().aiSelectionRange(focus); selected {
			showAI = true
		}
	}

	_, _, colorsSupported := selectionColorSourceSelection(state)
	colorCount := 0
	if colorsSupported {
		colorCount = 2
	}
	inlineCount := len(selectionFormatOptions) + colorCount
	headingCount := 0
	if showHeadings {
		headingCount = len(selectionHeadingOptions)
	}
	idealInlineW := float32(inlineCount)*idealBtnW + float32(inlineCount-1)*btnGap
	idealHeadingW := float32(0)
	if showHeadings {
		idealHeadingW = float32(headingCount)*idealBtnW + float32(headingCount-1)*btnGap + dividerW
	}
	idealAIW := float32(0)
	if showAI {
		idealAIW = dividerW + 52
	}
	idealTotalW := 2*padX + idealHeadingW + idealInlineW + idealAIW
	maxW := clip.Width - 8
	if !ok || maxW < 180 || !contains(clip, ui.Point{X: anchor.X, Y: anchor.Y}) {
		return
	}
	scale := float32(1)
	if idealTotalW > maxW && idealTotalW > 0 {
		scale = maxW / idealTotalW
	}
	totalW := min(idealTotalW, maxW)

	x := max(clip.X+4, min(anchor.X-totalW/2, clip.X+clip.Width-totalW-4))
	baseY := selTop - height - 6
	coveringEditor := false
	if firstRow > 0 && firstRow < len(state.preview.blocks) {
		previous := &state.preview.blocks[firstRow-1]
		bottom := clip.Y + previewTopInset - state.previewScroll + previous.top + previous.height
		coveringEditor = baseY < bottom && (previous.kind == markdown.Code || previous.kind == markdown.Table || previous.card.label != "")
	}
	flippedBelow := baseY < clip.Y+2 || coveringEditor
	if flippedBelow {
		baseY = selBottom + 6
	}
	if baseY+height > clip.Y+clip.Height {
		return
	}
	if lastRow >= 0 && lastRow+1 < len(state.preview.blocks) {
		next := &state.preview.blocks[lastRow+1]
		nextTop := clip.Y + previewTopInset - state.previewScroll + next.top
		if baseY+height > nextTop && (next.kind == markdown.Code || next.kind == markdown.Table || next.card.label != "") {
			return
		}
	}

	bubbleShown = true
	progress := state.viewport.Motion.PulseAlpha(time.Now(), canvas.ReduceMotion(), canvas.RequestFrame, "selection-bubble", true, 0, 115*time.Millisecond)
	entryOffset := (1 - progress) * 4
	y := baseY + min(3, entryOffset)
	if flippedBelow {
		y = baseY - min(2, entryOffset*0.5)
	}

	box := ui.Rect{X: x, Y: y, Width: totalW, Height: height}
	canvas.PushLayer(layerSelectionToolbar)
	defer canvas.PopLayer()
	paintSelectionCapsuleSurface(canvas, palette, box)

	headingLevel, activeFmt := state.cachedToolbarFormatState()
	if focus == tableInputID && state.table.active && state.table.input != nil && state.table.source == current.Text() {
		sel := state.table.input.Selection()
		val := state.table.input.String()
		lo, hi := byteOffsetOfRune(val, min(sel.Start, sel.End)), byteOffsetOfRune(val, max(sel.Start, sel.End))
		from, to, _ := markdownedit.CellEditRange(state.table.source, state.table.cell, lo, hi)
		inline := markdownsyntax.DetectInlineState(state.table.source, (from+to)/2)
		activeFmt = activeFormatState{
			bold:       inline.Bold,
			italic:     inline.Italic,
			underline:  inline.Underline,
			strike:     inline.Strike,
			inlineCode: inline.Code,
			highlight:  inline.Highlight,
		}
	}
	linkActive := selectionHasActiveLink(state, focus)

	cursorX := x + padX*scale
	btnY := y + (height-btnH)/2
	btnW := idealBtnW * scale
	gapW := btnGap * scale
	divW := dividerW * scale

	if showHeadings {
		for idx, opt := range selectionHeadingOptions {
			if idx > 0 {
				cursorX += gapW
			}
			bounds := ui.Rect{X: cursorX, Y: btnY, Width: btnW, Height: btnH}
			cursorX += btnW
			id := selectionHeadingButtons.At(idx)
			active := headingLevel == opt.level
			ink := palette.inkSecondary
			if active {
				canvas.Rounded(bounds, radiusSM, palette.selected)
				ink = palette.accent
			} else if canvas.Pressed() == id {
				canvas.Rounded(bounds, radiusSM, palette.pressed)
				ink = palette.ink
			} else if canvas.Hovered() == id {
				canvas.Rounded(bounds, radiusSM, palette.hover)
				ink = palette.ink
			}
			name := state.local(opt.zh, opt.en)
			hint := name
			if action := formatCommandAction(cmdParagraph + formatCommand(opt.level)); action != 0 {
				hint = state.preferences.Shortcuts.Hint(name, action)
			}
			const iconSize = float32(15)
			canvas.DrawIcon(opt.icon, ui.Rect{X: bounds.X + (bounds.Width-iconSize)/2, Y: bounds.Y + (bounds.Height-iconSize)/2, Width: iconSize, Height: iconSize}, ink)
			canvas.HitWithOptions(id, bounds, name, gfx.HitOptions{Role: gfx.RoleButton, Hint: hint, SkipFocus: true, Selected: active})
			if canvas.Clicked(id) {
				lvl := opt.level
				toggleOff := active
				canvas.AfterPaint(func() {
					if toggleOff {
						state.runFormat(cmdParagraph)
					} else {
						state.runFormat(cmdParagraph + formatCommand(lvl))
					}
				})
			}
		}
		canvas.Fill(ui.Rect{X: cursorX + (divW-1)/2, Y: y + 10, Width: 1, Height: 18}, palette.border)
		cursorX += divW
	}

	for index, option := range selectionFormatOptions {
		if index > 0 {
			cursorX += gapW
		}
		bounds := ui.Rect{X: cursorX, Y: btnY, Width: btnW, Height: btnH}
		cursorX += btnW
		id := selectionFormatButtons.At(index)
		active := selectionCommandActive(option.command, activeFmt, linkActive)
		ink := palette.inkSecondary
		if active {
			canvas.Rounded(bounds, radiusSM, palette.selected)
			ink = palette.accent
		} else if canvas.Pressed() == id {
			canvas.Rounded(bounds, radiusSM, palette.pressed)
			ink = palette.ink
		} else if canvas.Hovered() == id {
			canvas.Rounded(bounds, radiusSM, palette.hover)
			ink = palette.ink
		}
		name := state.local(option.zh, option.en)
		hint := name
		if option.command == cmdClear {
			if shortcut := state.preferences.Shortcuts.Label(keybindings.FormatClear); shortcut != "" {
				hint += " (" + shortcut + ")"
			}
		} else if action := formatCommandAction(option.command); action != 0 {
			hint = state.preferences.Shortcuts.Hint(name, action)
		}
		const iconSize = float32(14.5)
		canvas.DrawIcon(option.icon, ui.Rect{X: bounds.X + (bounds.Width-iconSize)/2, Y: bounds.Y + (bounds.Height-iconSize)/2, Width: iconSize, Height: iconSize}, ink)
		canvas.HitWithOptions(id, bounds, name, gfx.HitOptions{Role: gfx.RoleButton, Hint: hint, SkipFocus: true, Selected: active})
		if canvas.Clicked(id) {
			cmd := option.command
			canvas.AfterPaint(func() { state.runFormat(cmd) })
		}
	}
	for index := 0; index < colorCount; index++ {
		cursorX += gapW
		bounds := ui.Rect{X: cursorX, Y: btnY, Width: btnW, Height: btnH}
		cursorX += btnW
		label, icon := state.local("文字颜色", "Text color"), icons.Type
		if index == 1 {
			label, icon = state.local("背景颜色", "Background color"), icons.Highlighter
		}
		id := selectionColorButtons.At(index)
		if canvas.Hovered() == id {
			canvas.Rounded(bounds, radiusSM, palette.hover)
		}
		canvas.DrawIcon(icon, ui.Rect{X: bounds.X + (bounds.Width-15)/2, Y: bounds.Y + (bounds.Height-15)/2, Width: 15, Height: 15}, palette.inkSecondary)
		canvas.Fill(ui.Rect{X: bounds.X + 6, Y: bounds.Y + bounds.Height - 3, Width: max(1, bounds.Width-12), Height: 2}, palette.accent)
		canvas.HitWithOptions(id, bounds, label, gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
		if canvas.Clicked(id) {
			background := index == 1
			canvas.AfterPaint(func() {
				if background {
					openBackgroundColor(state)
				} else {
					openForegroundColor(state)
				}
			})
		}
	}

	if showAI {
		canvas.Fill(ui.Rect{X: cursorX + (divW-1)/2, Y: y + 10, Width: 1, Height: 18}, palette.border)
		cursorX += divW
		aiTriggerW := max(28, x+totalW-padX*scale-cursorX)
		state.paintAISelectionMenu(canvas, palette, clip, ui.Rect{X: cursorX, Y: btnY, Width: aiTriggerW, Height: btnH}, focus)
	}
}

func (state *model) paintFloatingAIOnly(canvas *gfx.Canvas, palette colors, clip, anchor ui.Rect, focus gfx.ID) bool {
	const width, height = float32(58), selectionBubbleHeight
	if clip.Width < width+8 || clip.Height < height+4 {
		return false
	}
	x := max(clip.X+4, min(anchor.X-width/2, clip.X+clip.Width-width-4))
	baseY := anchor.Y - height - 10
	flippedBelow := baseY < clip.Y+2
	if flippedBelow {
		baseY = anchor.Y + anchor.Height + 8
	}
	if baseY+height > clip.Y+clip.Height {
		return false
	}
	progress := state.viewport.Motion.PulseAlpha(time.Now(), canvas.ReduceMotion(), canvas.RequestFrame, "selection-bubble", true, 0, 115*time.Millisecond)
	y := baseY + (1-progress)*4
	if flippedBelow {
		y = baseY - (1-progress)*2
	}
	box := ui.Rect{X: x, Y: y, Width: width, Height: height}
	canvas.PushLayer(layerSelectionToolbar)
	defer canvas.PopLayer()
	paintSelectionCapsuleSurface(canvas, palette, box)
	state.paintAISelectionMenu(canvas, palette, clip, ui.Rect{X: x + 5, Y: y + 5, Width: width - 10, Height: 28}, focus)
	return true
}

func (state *model) paintAISelectionMenu(canvas *gfx.Canvas, palette colors, clip, trigger ui.Rect, focus gfx.ID) {
	button := selectionFormatButtons.At(len(selectionFormatOptions))
	ink := palette.inkSecondary
	if state.ai.selectionMenu {
		canvas.Rounded(trigger, radiusSM, palette.selected)
		ink = palette.accent
	} else if canvas.Pressed() == button {
		canvas.Rounded(trigger, radiusSM, palette.pressed)
		ink = palette.ink
	} else if canvas.Hovered() == button {
		canvas.Rounded(trigger, radiusSM, palette.hover)
		ink = palette.ink
	} else {
		ink = palette.accent
	}
	const iconSize = float32(13.5)
	if trigger.Width >= 42 {
		textSize := palette.textSize(11.5)
		label := "AI"
		textW := canvas.TextWidthWeight(label, textSize, gfx.WeightSemibold)
		total := iconSize + 3.5 + textW
		startX := trigger.X + (trigger.Width-total)/2
		canvas.DrawIcon(icons.Sparkles, ui.Rect{X: startX, Y: trigger.Y + (trigger.Height-iconSize)/2, Width: iconSize, Height: iconSize}, ink)
		canvas.Label(label, ui.Rect{X: startX + iconSize + 3.5, Y: trigger.Y, Width: textW + 4, Height: trigger.Height}, gfx.TextStyle{Size: textSize, Weight: gfx.WeightSemibold, Color: ink})
	} else {
		canvas.DrawIcon(icons.Sparkles, ui.Rect{X: trigger.X + (trigger.Width-iconSize)/2, Y: trigger.Y + (trigger.Height-iconSize)/2, Width: iconSize, Height: iconSize}, ink)
	}
	canvas.HitWithOptions(button, trigger, state.local("AI 助手", "AI assistant"), gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true, Selected: state.ai.selectionMenu})
	if canvas.Clicked(button) {
		canvas.AfterPaint(func() { state.ai.selectionMenu = !state.ai.selectionMenu })
	}
	if !state.ai.selectionMenu {
		return
	}
	const rowHeight = 28
	width, height := float32(188), float32(rowHeight*len(aiSelectionActions)+8)
	y := trigger.Y + trigger.Height + 8
	if y+height > clip.Y+clip.Height {
		y = max(clip.Y, trigger.Y-height-8)
	}
	box := ui.Rect{X: max(clip.X+4, min(trigger.X+trigger.Width-width, clip.X+clip.Width-width-4)), Y: y, Width: width, Height: height}
	canvas.PushLayer(layerInlinePopover)
	defer canvas.PopLayer()
	paintPopoverSurface(canvas, palette, box)
	for index, item := range aiSelectionActions {
		id, label := aiSelectionActionIDs.At(index), state.local(item.zh, item.en)
		row := ui.Rect{X: box.X + 4, Y: box.Y + 4 + float32(index*rowHeight), Width: width - 8, Height: rowHeight}
		if canvas.Hovered() == id {
			canvas.Rounded(row, radiusSM, palette.hover)
		}
		proposalLabel(canvas, palette, row.Inset(gfx.Insets{Left: 8}), label, palette.ink, 12)
		canvas.HitWithOptions(id, row, label, gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
		if canvas.Clicked(id) {
			canvas.AfterPaint(func() { state.aiCtrl().runAISelectionAction(focus, index) })
		}
	}
}

func wrapSourceSelection(state *model, current *session.Document, selection text.Range, marker, destination string) bool {
	source := current.Text()
	start, end := byteOffsetOfRune(source, selection.Start), byteOffsetOfRune(source, selection.End)
	selected := source[start:end]
	left := strings.TrimLeftFunc(selected, unicode.IsSpace)
	value := strings.TrimRightFunc(left, unicode.IsSpace)
	if value == "" || strings.ContainsAny(value, "\r\n") {
		return false
	}
	start += len(selected) - len(left)
	end = start + len(value)
	prefix, suffix := marker, marker
	if marker == "`" {
		if start > 0 && source[start-1] == '`' || end < len(source) && source[end] == '`' {
			return false
		}
		for strings.Contains(value, prefix) {
			prefix += "`"
		}
		suffix = prefix
		if strings.HasPrefix(value, "`") || strings.HasSuffix(value, "`") {
			prefix += " "
			suffix = " " + suffix
		}
	} else if destination != "" {
		prefix, suffix = "[", "]("+destination+")"
		value = strings.NewReplacer(`\`, `\\`, `[`, `\[`, `]`, `\]`).Replace(value)
	}
	from := utf8.RuneCountInString(source[:start]) + len(prefix)
	before, after := selection, text.Range{Start: from, End: from + utf8.RuneCountInString(value)}
	if current.Editor.Caret() == selection.Start {
		before.Start, before.End = before.End, before.Start
		after.Start, after.End = after.End, after.Start
	}
	if err := current.EditRange(start, end, prefix+value+suffix, session.RangeEditSelection{Before: before, After: after}); err != nil {
		state.message = err.Error()
		return false
	}
	state.focusRequest = sourceID
	state.invalidator.Invalidate()
	return true
}

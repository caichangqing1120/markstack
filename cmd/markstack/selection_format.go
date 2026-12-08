package main

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

var selectionFormatButtons = controlTree.Sub(page, controlTree.Name("selection-format"))

var selectionFormatOptions = [...]struct {
	zh, en  string
	icon    gfx.Icon
	command formatCommand
}{
	{"加粗", "Bold", icons.Bold, cmdBold},
	{"斜体", "Italic", icons.Italic, cmdItalic},
	{"下划线", "Underline", icons.Underline, cmdUnderline},
	{"删除线", "Strikethrough", icons.Strikethrough, cmdStrike},
	{"高亮", "Highlight", icons.Highlighter, cmdHighlight},
	{"行内代码", "Inline Code", icons.Code, cmdInlineCode},
	{"链接", "Link", icons.Link2, cmdLink},
	{"清除格式", "Clear formatting", icons.Eraser, cmdClear},
}

type sourceLinkSelection struct {
	html        bool
	htmlBlock   int
	document    *session.Document
	selection   text.Range
	source      string
	context     *formatContext
	safeContext *safeRenderedInlineLinkContext
}

func (state *model) paintSelectionFormat(canvas *gfx.Canvas, palette colors) {
	focus := canvas.Focused()
	state.previewRichFocused = focus == richInputID
	if !focus.IsZero() && focus != richInputID {
		state.richScrollFocus = nil
	}
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind || current.ReadOnly() ||
		state.palette.query != nil || state.chrome.fileMenuOpen || !state.chrome.formatMenu.trigger.IsZero() || state.persistence.recentOpen || state.settingsOpen || state.session.Pending() != nil ||
		state.find.open || state.chrome.headingMenuOpen || state.chrome.linkOpen || state.slash.documentID != 0 || state.media.imageInspector.open ||
		state.tree.fileAction != fileActionNone || state.media.manager.open || state.persistence.diskWatch.confirm != nil || !state.pendingFormatCompositionFocus().IsZero() {
		state.richScrollFocus = nil
		return
	}
	if state.richScrollFocus != nil {
		rich := &state.rich
		if state.mode == renderedMode && !state.selection.active && rich.active && rich.input == state.richScrollFocus &&
			rich.documentID == current.ID && rich.documentID == state.richScrollDocument && rich.rect.Width > 0 && focus.IsZero() {
			state.richScrollFocus = nil
			canvas.RequestFocus(richInputID)
			return
		}
		if (focus == richInputID && rich.rect.Width > 0) || state.mode != renderedMode || state.selection.active || !rich.active || rich.input != state.richScrollFocus || rich.documentID != current.ID || rich.documentID != state.richScrollDocument {
			state.richScrollFocus = nil
		}
	}
	if pressed := canvas.Pressed(); state.aiCtrl().proposalCardVisible() || state.aiCtrl().visibleAIBar() != nil || pressed == sourceID || pressed == richInputID {
		return
	}
	var selection text.Range
	var anchor, clip ui.Rect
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
		if selected == "" || strings.ContainsAny(selected, "\r\n") {
			return
		}
		clip = state.sourceRect
		anchor, ok = state.source.CaretBounds()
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
		value := rich.input.String()
		anchor, ok = rich.caretBoundsAt(byteOffsetOfRune(value, selection.Start), false)
		if end, exists := rich.CaretBounds(); exists && (!contains(clip, ui.Point{X: anchor.X, Y: anchor.Y}) || end.Y == anchor.Y) {
			if end.Y == anchor.Y {
				anchor.X = (anchor.X + end.X) / 2
			} else {
				anchor, ok = end, true
			}
		}
	case tableInputID:
		if state.mode != renderedMode || !state.table.active || state.table.input == nil || !state.ai.aiEnabled() {
			return
		}
		selection = state.table.input.Selection()
		if selection.Start == selection.End {
			return
		}
		if _, _, selected := state.aiCtrl().aiSelectionRange(tableInputID); !selected {
			return
		}
		clip = state.previewRect
		anchor = state.table.textBounds
		if anchor.Width <= 0 || !contains(clip, ui.Point{X: anchor.X, Y: anchor.Y}) {
			return
		}
		anchor.X += anchor.Width / 2
		state.paintFloatingAIOnly(canvas, palette, clip, anchor, focus)
		return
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
		state.paintFloatingAIOnly(canvas, palette, clip, caret, focus)
		return
	default:
		return
	}
	const height = float32(34)
	width := min(float32(268), clip.Width-8)
	aiWidth := float32(0)
	if state.ai.aiEnabled() {
		if _, _, selected := state.aiCtrl().aiSelectionRange(focus); selected {
			aiWidth = min(43, max(0, clip.Width-8-width))
			if aiWidth < 32 {
				aiWidth = 38
				width = min(width, clip.Width-8-aiWidth)
			}
		}
	}
	if !ok || width < 180 || !contains(clip, ui.Point{X: anchor.X, Y: anchor.Y}) {
		return
	}
	x := max(clip.X+4, min(anchor.X-(width+aiWidth)/2, clip.X+clip.Width-width-aiWidth-4))
	y := anchor.Y - height - 8
	coveringEditor := false
	if focus == richInputID && state.rich.index > 0 && state.rich.index < len(state.preview.blocks) {
		previous := &state.preview.blocks[state.rich.index-1]
		bottom := clip.Y + previewTopInset - state.previewScroll + previous.top + previous.height
		coveringEditor = y < bottom && (previous.kind == markdown.Code || previous.kind == markdown.Table || previous.card.label != "")
	}
	if y < clip.Y+2 || coveringEditor {
		y = anchor.Y + anchor.Height + 8
	}
	if y+height > clip.Y+clip.Height {
		return
	}
	if focus == richInputID && state.rich.index+1 < len(state.preview.blocks) {
		next := &state.preview.blocks[state.rich.index+1]
		nextTop := clip.Y + previewTopInset - state.previewScroll + next.top
		if y+height > nextTop {
			return
		}
	}
	box := ui.Rect{X: x, Y: y, Width: width + aiWidth, Height: height}
	canvas.PushLayer(layerSelectionToolbar)
	defer canvas.PopLayer()
	paintPopoverSurface(canvas, palette, box)
	buttonWidth := (width - 10) / float32(len(selectionFormatOptions))
	for index, option := range selectionFormatOptions {
		bounds := ui.Rect{X: x + 5 + float32(index)*buttonWidth, Y: y + 4, Width: buttonWidth, Height: 26}
		id := selectionFormatButtons.At(index)
		ink := palette.inkSecondary
		if canvas.Pressed() == id {
			canvas.Rounded(bounds, radiusSM, palette.pressed)
			ink = palette.ink
		} else if canvas.Hovered() == id {
			canvas.Rounded(bounds, radiusSM, palette.hover)
			ink = palette.ink
		}
		name := state.local(option.zh, option.en)
		hint := name
		if option.command == cmdClear {
			if shortcut := state.keybindingLabel(keybindings.FormatClear); shortcut != "" {
				hint += " (" + shortcut + ")"
			}
		} else if action := formatCommandAction(option.command); action != 0 {
			hint = state.keybindingHint(name, action)
		}
		const iconSize = float32(14)
		canvas.DrawIcon(option.icon, ui.Rect{X: bounds.X + (bounds.Width-iconSize)/2, Y: bounds.Y + (bounds.Height-iconSize)/2, Width: iconSize, Height: iconSize}, ink)
		canvas.HitWithOptions(id, bounds, name, gfx.HitOptions{Role: gfx.RoleButton, Hint: hint, SkipFocus: true})
		if canvas.Clicked(id) {
			cmd := option.command
			canvas.AfterPaint(func() { state.runFormat(cmd) })
		}
	}
	if aiWidth > 0 {
		state.paintAISelectionMenu(canvas, palette, clip, ui.Rect{X: x + width - 2, Y: y + 4, Width: aiWidth - 2, Height: 26}, focus)
	}
}

func (state *model) paintFloatingAIOnly(canvas *gfx.Canvas, palette colors, clip, anchor ui.Rect, focus gfx.ID) {
	const width, height = float32(52), float32(34)
	if clip.Width < width+8 || clip.Height < height+4 {
		return
	}
	x := max(clip.X+4, min(anchor.X-width/2, clip.X+clip.Width-width-4))
	y := anchor.Y - height - 8
	if y < clip.Y+2 {
		y = anchor.Y + anchor.Height + 8
	}
	if y+height > clip.Y+clip.Height {
		return
	}
	box := ui.Rect{X: x, Y: y, Width: width, Height: height}
	canvas.PushLayer(layerSelectionToolbar)
	defer canvas.PopLayer()
	paintPopoverSurface(canvas, palette, box)
	state.paintAISelectionMenu(canvas, palette, clip, ui.Rect{X: x + 4, Y: y + 4, Width: width - 8, Height: 26}, focus)
}

func (state *model) paintAISelectionMenu(canvas *gfx.Canvas, palette colors, clip, trigger ui.Rect, focus gfx.ID) {
	button := selectionFormatButtons.At(len(selectionFormatOptions))
	if canvas.Hovered() == button || state.ai.selectionMenu {
		canvas.Rounded(trigger, radiusSM, palette.hover)
	}
	canvas.LabelCenter("AI ▸", trigger, gfx.TextStyle{Size: palette.textSize(12), Color: palette.ink})
	canvas.HitWithOptions(button, trigger, state.local("AI 助手", "AI assistant"), gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
	if canvas.Clicked(button) {
		canvas.AfterPaint(func() { state.ai.selectionMenu = !state.ai.selectionMenu })
	}
	if !state.ai.selectionMenu {
		return
	}
	const rowHeight = 26
	width, height := float32(184), float32(rowHeight*len(aiSelectionActions)+8)
	y := trigger.Y + trigger.Height + 6
	if y+height > clip.Y+clip.Height {
		y = max(clip.Y, trigger.Y-height-6)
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

func (state *model) wrapSourceSelection(current *session.Document, selection text.Range, marker, destination string) bool {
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

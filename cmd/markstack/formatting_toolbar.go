package main

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"github.com/vivaui/viva/text"
	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
	"markstack/internal/session"
)

const formatBarHeight = 36

var (
	formatBoldID           = boldBlockID
	formatItalicID         = italicBlockID
	formatStrikeID         = strikeBlockID
	formatHeadingTriggerID = headingMenuID
	formatLinkID           = linkBlockID
	formatUnderlineID      = controlTree.ID(page, "format-underline")
	formatSubscriptID      = controlTree.ID(page, "format-subscript")
	formatSuperscriptID    = controlTree.ID(page, "format-superscript")
	formatHighlightID      = controlTree.ID(page, "format-highlight")
	formatMoreInlineID     = controlTree.ID(page, "format-more-inline")
	formatQuoteID          = controlTree.ID(page, "format-quote")
	formatBulletListID     = controlTree.ID(page, "format-bullet-list")
	formatOrderedListID    = controlTree.ID(page, "format-ordered-list")
	formatTaskListID       = controlTree.ID(page, "format-task-list")
	formatCalloutTriggerID = controlTree.ID(page, "format-callout-menu")
	formatInlineCodeID     = controlTree.ID(page, "format-inline-code")
	formatCodeBlockID      = controlTree.ID(page, "format-code-block")
	formatImageID          = controlTree.ID(page, "format-image")
	formatTableTriggerID   = controlTree.ID(page, "format-table-grid")
	formatDiagramTriggerID = controlTree.ID(page, "format-diagram-menu")
	formatInsertMenuID     = controlTree.ID(page, "format-insert-menu")
	formatAIID             = controlTree.ID(page, "format-ai-assistant")
	formatMathBlockID      = controlTree.ID(page, "format-math-block")
	formatRuleID           = controlTree.ID(page, "format-rule")
	formatTOCID            = controlTree.ID(page, "format-toc")
	formatUndoID           = controlTree.ID(page, "format-undo")
	formatRedoID           = controlTree.ID(page, "format-redo")
	formatSaveID           = controlTree.ID(page, "format-save")
	formatCollapseID       = controlTree.ID(page, "format-collapse")
	formatZenID            = controlTree.ID(page, "format-zen")
	insertGridItems        = controlTree.Sub(page, controlTree.Name("insert-grid-item"))
)

type zenView struct {
	active, sidebar, outline bool
}

func (state *model) toggleZen() {
	if state.aiChatComposing() {
		return
	}
	if state.zen.active {
		state.sidebar, state.outline = state.zen.sidebar, state.zen.outline
		state.zen = zenView{}
		if state.outline && state.aiChat.selected {
			state.focusRequest = aiChatInputID
		}
		state.syncBacklinks()
		return
	}
	if state.outline && state.aiChat.selected {
		state.restoreAIChatFocus()
	}
	state.zen = zenView{active: true, sidebar: state.sidebar, outline: state.outline}
	state.sidebar, state.outline = false, false
	state.syncBacklinks()
}

func (state *model) formatBarVisible() bool {
	return (state.canFormatMarkdown() || state.htmlFormatBarVisible()) && !state.preferences.HideFormatBar
}

type formatTool struct {
	id              gfx.ID
	caption, zh, en string
	key             string
	command         formatCommand
	icon            gfx.Icon
	dropdown        bool
}

var formatGroups = [][]formatTool{
	{
		{id: formatHeadingTriggerID, zh: "标题级别", en: "Heading level", dropdown: true},
	},
	{
		{id: formatBoldID, zh: "加粗", en: "Bold", command: cmdBold, icon: icons.Bold},
		{id: formatItalicID, zh: "斜体", en: "Italic", command: cmdItalic, icon: icons.Italic},
		{id: formatUnderlineID, zh: "下划线", en: "Underline", command: cmdUnderline, icon: icons.Underline},
		{id: formatStrikeID, zh: "删除线", en: "Strikethrough", command: cmdStrike, icon: icons.Strikethrough},
		{id: formatInlineCodeID, zh: "行内代码", en: "Inline code", command: cmdInlineCode, icon: icons.Code},
		{id: formatHighlightID, zh: "高亮", en: "Highlight", command: cmdHighlight, icon: icons.Highlighter},
		{id: formatMoreInlineID, zh: "更多行内格式", en: "More inline formatting", icon: icons.Ellipsis},
	},
	{
		{id: formatBulletListID, zh: "无序列表", en: "Bullet list", command: cmdBullet, icon: icons.List},
		{id: formatOrderedListID, zh: "有序列表", en: "Ordered list", command: cmdOrdered, icon: icons.ListOrdered},
		{id: formatTaskListID, zh: "任务列表", en: "Task list", command: cmdTask, icon: icons.ListTodo},
		{id: formatQuoteID, zh: "引用", en: "Block quote", command: cmdQuote, icon: icons.Quote},
	},
	{
		{id: formatLinkID, zh: "超链接", en: "Link", command: cmdLink, icon: icons.Link2},
		{id: formatInsertMenuID, zh: "插入块元素", en: "Insert block", icon: icons.Plus, dropdown: true},
	},
	{
		{id: formatAIID, zh: "AI 助手", en: "AI Assistant", icon: icons.NotebookPen},
	},
}

type activeFormatState struct {
	bold, italic, underline, strike, inlineCode, highlight bool
	bullet, ordered, task, quote                           bool
}

type formatBarCache struct {
	valid            bool
	docID            int
	mode             viewMode
	source           string
	caret            int
	selStart, selEnd int
	richActive       bool
	richIndex        int
	richCaret        int
	richSel          text.Range
	richValue        string
	codeActive       bool
	codeIndex        int
	tableActive      bool
	tableIndex       int
	selActive        bool
	selByteStart     int
	selByteEnd       int
	heading          int
	active           activeFormatState
}

func (state *model) cachedToolbarFormatState() (int, activeFormatState) {
	current := state.session.Current()
	if !state.canFormatMarkdown() || current == nil {
		state.formatCache = formatBarCache{valid: true, mode: state.mode}
		return 0, activeFormatState{}
	}
	source := current.Text()
	edSel := current.Editor.Selection()
	richVal := ""
	richCaret := 0
	var richSel text.Range
	if state.rich.active && state.rich.input != nil {
		richVal = state.rich.input.String()
		richCaret = state.rich.input.Caret()
		richSel = state.rich.input.Selection()
	}
	cache := &state.formatCache
	if cache.valid &&
		cache.docID == current.ID &&
		cache.mode == state.mode &&
		cache.source == source &&
		cache.caret == current.Editor.Caret() &&
		cache.selStart == edSel.Start &&
		cache.selEnd == edSel.End &&
		cache.richActive == state.rich.active &&
		cache.richIndex == state.rich.index &&
		cache.richCaret == richCaret &&
		cache.richSel == richSel &&
		cache.richValue == richVal &&
		cache.codeActive == state.codeBlock.active &&
		cache.codeIndex == state.codeBlock.renderedIndex &&
		cache.tableActive == state.table.active &&
		cache.tableIndex == state.table.renderedIndex &&
		cache.selActive == state.selection.active &&
		cache.selByteStart == state.selection.start &&
		cache.selByteEnd == state.selection.end {
		return cache.heading, cache.active
	}

	var heading int
	var out activeFormatState
	var start, end int
	if state.mode == renderedMode {
		switch {
		case state.rich.active:
			block := state.rich.block
			if block.Kind == markdownedit.Heading && state.rich.index >= 0 && state.rich.index < len(state.parsed.Blocks) {
				heading = state.parsed.Blocks[state.rich.index].Level
			}
			switch block.Kind {
			case markdownedit.Quote:
				out.quote = true
			case markdownedit.ListItem:
				if block.Task {
					out.task = true
				} else if block.List != nil && block.List.Start >= 0 && block.List.Start < len(source) && source[block.List.Start] >= '0' && source[block.List.Start] <= '9' {
					out.ordered = true
				} else {
					out.bullet = true
				}
			}
			if virtual := state.rich.virtualState(); virtual != nil {
				start, end = formatLineStart(source, virtual.start), virtual.end-len(virtual.suffix)
			} else if block.Start <= block.End && block.End <= len(source) {
				start, end = formatLineStart(source, block.Start), formatLineEnd(source, block.End)
			}
		case state.codeBlock.active:
			start, end = formatLineStart(source, max(0, state.codeBlock.block.Code.Start-1)), formatLineEnd(source, state.codeBlock.block.Code.End)
		case state.table.active:
			start, end = formatLineStart(source, state.table.block.Start), formatLineEnd(source, state.table.block.End)
		case state.selection.active && state.selection.editable:
			start, end = formatLineStart(source, state.selection.start), formatLineEnd(source, state.selection.start)
		}
	} else {
		state.stats.updateSummary(source)
		caret := state.stats.byteAt(current.Editor.Caret())
		start, end = formatLineStart(source, caret), formatLineEnd(source, caret)
		if start <= end && end <= len(source) {
			_, prefix, _ := splitFormatPrefix(source[start:end])
			heading = formatHeadingLevel(prefix)
			if heading == 0 && prefix != "" {
				switch {
				case strings.HasPrefix(prefix, ">"):
					out.quote = true
				case strings.Contains(prefix, "[ ]") || strings.Contains(prefix, "[x]") || strings.Contains(prefix, "[X]"):
					out.task = true
				case prefix[0] >= '0' && prefix[0] <= '9':
					out.ordered = true
				default:
					out.bullet = true
				}
			}
		}
	}
	if start >= 0 && start <= end && end <= len(source) {
		slice := source[start:end]
		if len(slice) >= 4 && strings.HasPrefix(slice, "**") && strings.HasSuffix(slice, "**") {
			out.bold = true
		}
		if len(slice) >= 2 && strings.HasPrefix(slice, "*") && strings.HasSuffix(slice, "*") && !strings.HasPrefix(slice, "**") {
			out.italic = true
		}
		if len(slice) >= 7 && strings.HasPrefix(slice, "<u>") && strings.HasSuffix(slice, "</u>") {
			out.underline = true
		}
		if len(slice) >= 4 && strings.HasPrefix(slice, "~~") && strings.HasSuffix(slice, "~~") {
			out.strike = true
		}
		if len(slice) >= 2 && strings.HasPrefix(slice, "`") && strings.HasSuffix(slice, "`") {
			out.inlineCode = true
		}
		if len(slice) >= 4 && strings.HasPrefix(slice, "==") && strings.HasSuffix(slice, "==") {
			out.highlight = true
		}
	}

	*cache = formatBarCache{
		valid:        true,
		docID:        current.ID,
		mode:         state.mode,
		source:       source,
		caret:        current.Editor.Caret(),
		selStart:     edSel.Start,
		selEnd:       edSel.End,
		richActive:   state.rich.active,
		richIndex:    state.rich.index,
		richCaret:    richCaret,
		richSel:      richSel,
		richValue:    richVal,
		codeActive:   state.codeBlock.active,
		codeIndex:    state.codeBlock.renderedIndex,
		tableActive:  state.table.active,
		tableIndex:   state.table.renderedIndex,
		selActive:    state.selection.active,
		selByteStart: state.selection.start,
		selByteEnd:   state.selection.end,
		heading:      heading,
		active:       out,
	}
	return heading, out
}

func (state *model) detectActiveFormats() activeFormatState {
	_, active := state.cachedToolbarFormatState()
	return active
}

func (state *model) paintFormattingToolbar(canvas *gfx.Canvas, palette colors, bounds ui.Rect) {
	state.formatBarRect = bounds
	// Blend toolbar seamlessly with the document paper surface + subtle bottom hairline
	barFill := palette.background
	if state.mode == renderedMode || state.mode == splitMode {
		barFill = state.markdownAppearance(palette).palette.background
	}
	canvas.Fill(bounds, barFill)
	canvas.Fill(ui.Rect{X: bounds.X, Y: bounds.Y + bounds.Height - 1, Width: bounds.Width, Height: 1}, palette.border)

	const padX = float32(12)
	const btnH = float32(26)
	const iconBtnW = float32(28)
	btnY := bounds.Y + (bounds.Height-btnH)/2

	// Right-side utility cluster: Undo, Redo | Collapse, Zen
	const rightBtnGap = float32(2)
	const rightSepW = float32(13)
	const rightW = 4*iconBtnW + 2*rightBtnGap + rightSepW
	rightStart := bounds.X + bounds.Width - padX - rightW

	// Compute visible main tools & widths so we can center them gracefully over the editor canvas
	headingLevel, activeFmt := state.cachedToolbarFormatState()
	headingLabel := state.local("正文", "Text")
	if headingLevel > 0 {
		headingLabel = fmt.Sprintf("H%d", headingLevel)
	}
	insertLabel := state.local("插入", "Insert")
	compact := bounds.Width < 700
	btnGap, sepW := float32(2), float32(13)
	headingW := float32(68)
	if compact {
		btnGap, sepW = 1, 8
		headingW = 54
	}
	insertW := float32(76)
	aiW := float32(52)
	if compact {
		insertW = 30
		aiW = iconBtnW
	}

	type placedTool struct {
		group int
		tool  formatTool
		width float32
	}
	var placed []placedTool
	totalW := float32(0)
	prevGroup := -1
	for g, group := range formatGroups {
		for _, tool := range group {
			if state.htmlFormatBarVisible() && tool.command != 0 && !htmlFormatSupported(tool.command) {
				continue
			}
			if state.htmlFormatBarVisible() && (tool.id == formatMoreInlineID || tool.id == formatInsertMenuID) {
				continue
			}
			w := iconBtnW
			switch tool.id {
			case formatHeadingTriggerID:
				w = headingW
				tool.caption = headingLabel
			case formatInsertMenuID:
				w = insertW
				if !compact {
					tool.caption = insertLabel
				}
			case formatAIID:
				w = aiW
				if !compact {
					tool.caption = "AI"
				}
			}
			if prevGroup >= 0 {
				if prevGroup != g {
					totalW += sepW
				} else {
					totalW += btnGap
				}
			}
			placed = append(placed, placedTool{group: g, tool: tool, width: w})
			totalW += w
			prevGroup = g
		}
	}

	availableW := max(0, rightStart-bounds.X-padX-8)
	scale := float32(1)
	if totalW > availableW && totalW > 0 {
		scale = availableW / totalW
	}
	scaledTotal := totalW * scale
	left := bounds.X + max(padX, (bounds.Width-scaledTotal)/2)
	if left+scaledTotal > rightStart-8 {
		left = max(bounds.X+padX, rightStart-8-scaledTotal)
	}

	prevGroup = -1
	for _, item := range placed {
		if prevGroup >= 0 {
			if prevGroup != item.group {
				sepX := left + (sepW*scale-1)/2
				canvas.Fill(ui.Rect{X: sepX, Y: bounds.Y + 10, Width: 1, Height: 16}, palette.border)
				left += sepW * scale
			} else {
				left += btnGap * scale
			}
		}
		w := item.width * scale
		rect := ui.Rect{X: left, Y: btnY, Width: w, Height: btnH}
		left += w
		prevGroup = item.group

		tool := item.tool
		if tool.id == formatLinkID {
			state.formatLinkAnchor = rect
		}
		active := state.formatMenu.trigger == tool.id ||
			tool.id == formatInsertMenuID && (state.formatMenu.trigger == formatTableTriggerID || state.formatMenu.trigger == formatCalloutTriggerID || state.formatMenu.trigger == formatDiagramTriggerID) ||
			tool.id == formatLinkID && state.linkOpen ||
			tool.id == formatAIID && state.visibleAIBar() != nil ||
			tool.id == formatBoldID && activeFmt.bold ||
			tool.id == formatItalicID && activeFmt.italic ||
			tool.id == formatUnderlineID && activeFmt.underline ||
			tool.id == formatStrikeID && activeFmt.strike ||
			tool.id == formatInlineCodeID && activeFmt.inlineCode ||
			tool.id == formatHighlightID && activeFmt.highlight ||
			tool.id == formatBulletListID && activeFmt.bullet ||
			tool.id == formatOrderedListID && activeFmt.ordered ||
			tool.id == formatTaskListID && activeFmt.task ||
			tool.id == formatQuoteID && activeFmt.quote

		state.paintFormatTool(canvas, palette, tool, rect, active)
	}

	// Right cluster: Undo, Redo | Collapse toolbar, Zen mode
	rx := rightStart
	state.paintFormatTool(canvas, palette, formatTool{id: formatUndoID, zh: "撤销", en: "Undo", key: "Z", command: cmdUndo, icon: icons.Undo2}, ui.Rect{X: rx, Y: btnY, Width: iconBtnW, Height: btnH}, false)
	rx += iconBtnW + btnGap
	state.paintFormatTool(canvas, palette, formatTool{id: formatRedoID, zh: "重做", en: "Redo", key: "⇧Z", command: cmdRedo, icon: icons.Redo2}, ui.Rect{X: rx, Y: btnY, Width: iconBtnW, Height: btnH}, false)
	rx += iconBtnW
	canvas.Fill(ui.Rect{X: rx + (sepW-1)/2, Y: bounds.Y + 10, Width: 1, Height: 16}, palette.border)
	rx += sepW
	state.paintFormatTool(canvas, palette, formatTool{id: formatCollapseID, zh: "收起格式工具栏", en: "Hide formatting toolbar", icon: icons.ChevronUp}, ui.Rect{X: rx, Y: btnY, Width: iconBtnW, Height: btnH}, false)
	rx += iconBtnW + btnGap
	zenIcon := icons.Maximize2
	if state.zen.active {
		zenIcon = icons.Minimize2
	}
	state.paintFormatTool(canvas, palette, formatTool{id: formatZenID, zh: "沉浸写作", en: "Distraction-free writing", icon: zenIcon}, ui.Rect{X: rx, Y: btnY, Width: iconBtnW, Height: btnH}, state.zen.active)
}

func (state *model) paintFormatTool(canvas *gfx.Canvas, palette colors, tool formatTool, bounds ui.Rect, active bool) {
	label := state.local(tool.zh, tool.en)
	if tool.id == formatAIID {
		label = state.keybindingHint(label, keybindings.AIQuickPrompt)
	} else if action := formatCommandAction(tool.command); action != 0 && tool.command != cmdParagraph {
		label = state.keybindingHint(label, action)
	} else if tool.key != "" {
		label += " · " + shortcutLabel(tool.key)
	}
	hovered := canvas.Hovered() == tool.id
	pressed := canvas.Pressed() == tool.id
	ink := palette.inkSecondary
	if tool.dropdown {
		fill, border := palette.bar, palette.border
		if active {
			fill, border, ink = palette.selected, palette.accent.WithAlpha(0.3), palette.accent
		} else if pressed {
			fill, ink = palette.pressed, palette.ink
		} else if hovered {
			fill, border, ink = palette.hover, palette.borderControl, palette.ink
		} else {
			ink = palette.ink
		}
		canvas.Rounded(bounds, radiusSM, fill)
		canvas.RoundedBorder(bounds, radiusSM, 1, border, ui.Color{})
		if tool.caption != "" {
			textSize := palette.textSize(12)
			leftPad := float32(8)
			if len(tool.icon.Commands) > 0 {
				canvas.DrawIcon(tool.icon, ui.Rect{X: bounds.X + 7, Y: bounds.Y + (bounds.Height-13)/2, Width: 13, Height: 13}, ink)
				leftPad = 23
			}
			chevRect := ui.Rect{X: bounds.X + bounds.Width - 17, Y: bounds.Y + (bounds.Height-12)/2, Width: 12, Height: 12}
			canvas.DrawIcon(icons.ChevronDown, chevRect, palette.muted)
			textRect := ui.Rect{X: bounds.X + leftPad, Y: bounds.Y, Width: max(0, chevRect.X-bounds.X-leftPad-2), Height: bounds.Height}
			canvas.Label(ellipsizeWeight(canvas, tool.caption, textRect.Width, textSize, gfx.WeightMedium), textRect, gfx.TextStyle{Size: textSize, Weight: gfx.WeightMedium, Color: ink})
		} else if len(tool.icon.Commands) > 0 {
			canvas.DrawIcon(tool.icon, ui.Rect{X: bounds.X + (bounds.Width-15)/2, Y: bounds.Y + (bounds.Height-15)/2, Width: 15, Height: 15}, ink)
		}
	} else {
		if active {
			canvas.Rounded(bounds, radiusSM, palette.selected)
			ink = palette.accent
		} else if pressed {
			canvas.Rounded(bounds, radiusSM, palette.pressed)
			ink = palette.ink
		} else if hovered {
			canvas.Rounded(bounds, radiusSM, palette.hover)
			ink = palette.ink
		}
		if len(tool.icon.Commands) > 0 && tool.caption != "" {
			const iconSize = float32(13)
			textSize := palette.textSize(12)
			textW := canvas.TextWidthWeight(tool.caption, textSize, gfx.WeightMedium)
			totalW := iconSize + 4 + textW
			startX := bounds.X + (bounds.Width-totalW)/2
			canvas.DrawIcon(tool.icon, ui.Rect{X: startX, Y: bounds.Y + (bounds.Height-iconSize)/2, Width: iconSize, Height: iconSize}, ink)
			canvas.Label(tool.caption, ui.Rect{X: startX + iconSize + 4, Y: bounds.Y, Width: textW + 2, Height: bounds.Height}, gfx.TextStyle{Size: textSize, Weight: gfx.WeightMedium, Color: ink})
		} else if len(tool.icon.Commands) > 0 {
			const iconSize = float32(15)
			canvas.DrawIcon(tool.icon, ui.Rect{X: bounds.X + (bounds.Width-iconSize)/2, Y: bounds.Y + (bounds.Height-iconSize)/2, Width: iconSize, Height: iconSize}, ink)
		} else if tool.caption != "" {
			canvas.LabelCenter(tool.caption, bounds, gfx.TextStyle{Size: palette.textSize(12), Weight: gfx.WeightMedium, Color: ink})
		}
	}

	canvas.HitWithOptions(tool.id, bounds, label, gfx.HitOptions{Role: gfx.RoleButton, Hint: label, SkipFocus: true, Selected: active})
	if canvas.Clicked(tool.id) {
		canvas.AfterPaint(func() {
			if state.refuseComposingFormat() {
				return
			}
			switch tool.id {
			case formatHeadingTriggerID, formatMoreInlineID, formatInsertMenuID, formatCalloutTriggerID, formatTableTriggerID, formatDiagramTriggerID:
				state.toggleMarkdownMenu(tool.id, bounds)
			case formatAIID:
				state.openAIQuickPrompt()
			case formatCollapseID:
				state.changeFormatPreference(func(next *session.Preferences) { next.HideFormatBar = true })
			case formatZenID:
				state.toggleZen()
			default:
				state.runFormat(tool.command)
			}
		})
	}
}

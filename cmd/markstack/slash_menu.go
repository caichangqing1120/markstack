package main

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/markdownedit"
)

var (
	slashItems = controlTree.Sub(page, controlTree.Name("slash-items"))
	slashSize  = controlTree.Sub(page, controlTree.Name("slash-table-size"))
)

type slashMenu struct {
	documentID, index, start int
	selected, rows, columns  int
	query                    string
	typed                    bool
}

var slashCommands = [...]struct {
	label, en, keywords, syntax string
	icon                        gfx.Icon
}{
	{"表格", "Table", "table grid", "| |", icons.Table},
	{"代码块", "Code Block", "code fence", "```", icons.SquareCode},
	{"引用", "Quote", "quote blockquote", ">", icons.Quote},
	{"任务列表", "Task List", "task todo checklist", "- [ ]", icons.ListTodo},
	{"水平分割线", "Horizontal Rule", "rule horizontal divider hr", "---", icons.SeparatorHorizontal},
	{"本地图片", "Local Image", "image picture photo img", "![]()", icons.Image},
	{"一级标题", "Heading 1", "h1 heading title #", "#", icons.Type},
	{"二级标题", "Heading 2", "h2 heading ##", "##", icons.Type},
	{"三级标题", "Heading 3", "h3 heading ###", "###", icons.Type},
	{"公式块", "Math Block", "math latex formula equation $$", "$$", icons.Sigma},
	{"提示框", "Callout", "callout note tip alert warning", "[!NOTE]", icons.Info},
	{"Mermaid 流程图", "Flowchart", "mermaid flowchart graph diagram", "mermaid", icons.Workflow},
	{"Mermaid 时序图", "Sequence Diagram", "mermaid sequence diagram", "sequence", icons.Workflow},
	{"无序列表", "Bullet List", "bullet list ul", "- ", icons.List},
	{"有序列表", "Ordered List", "ordered list ol 1.", "1.", icons.ListOrdered},
	{"内容目录", "Contents [TOC]", "toc contents outline directory", "[TOC]", icons.ListTree},
}

const slashCommandAI = len(slashCommands)

func (state *model) startSlashMenu(shortcut bool) gfx.EventResult {
	start, _, ok := state.m2ParagraphRange()
	if !ok || state.pendingCompositionFocus() != (gfx.ID{}) {
		return gfx.EventResult{}
	}
	value := state.rich.input.String()
	if !shortcut && value != "/" {
		return gfx.EventResult{}
	}
	state.slash = slashMenu{documentID: state.rich.documentID, index: state.rich.index, start: start, rows: 2, columns: 2, typed: value == "/"}
	state.headingMenuOpen = false
	state.invalidator.Invalidate()
	return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
}

func (state *model) slashMatches() []int {
	menu := &state.slash
	start, _, ok := state.m2ParagraphRange()
	if menu.documentID == 0 || !ok || menu.documentID != state.rich.documentID || menu.index != state.rich.index || menu.start != start {
		state.slash = slashMenu{}
		return nil
	}
	query := menu.query
	if menu.typed {
		var found bool
		query, found = strings.CutPrefix(state.rich.input.CommittedString(), "/")
		if !found {
			state.slash = slashMenu{}
			return nil
		}
	}
	query = strings.ToLower(strings.TrimSpace(query))
	queryChanged := query != menu.query && menu.typed
	if queryChanged {
		menu.selected, menu.query = 0, query
	}
	var matches []int
	for index, command := range slashCommands {
		if strings.Contains(command.label, query) || strings.Contains(strings.ToLower(command.en), query) || strings.Contains(command.keywords, query) {
			matches = append(matches, index)
		}
	}
	if state.aiEnabled() && (menu.typed || state.rich.input.CommittedString() == "") && (query == "" || strings.Contains("ai", query) || strings.Contains("助手", query)) {
		matches = append(matches, slashCommandAI)
		if queryChanged && query != "" {
			menu.selected = len(matches) - 1
		}
	}
	menu.selected = min(menu.selected, max(0, len(matches)-1))
	return matches
}

func (state *model) onSlashKey(event gfx.KeyEvent) gfx.EventResult {
	matches := state.slashMatches()
	menu := &state.slash
	if menu.documentID == 0 || event.Target != richInputID || state.pendingCompositionFocus() != (gfx.ID{}) {
		return gfx.EventResult{}
	}
	switch event.Key {
	case gfx.KeyTab:
		state.slash = slashMenu{}
		return gfx.EventResult{Repaint: true}
	case gfx.KeyEscape:
		state.slash = slashMenu{}
	case gfx.KeyEnter:
		if len(matches) > 0 {
			return state.insertSlashCommand(matches[menu.selected])
		}
	case gfx.KeyUp, gfx.KeyDown, gfx.KeyLeft, gfx.KeyRight:
		if len(matches) == 0 {
			break
		}
		delta := 1
		if event.Key == gfx.KeyUp || event.Key == gfx.KeyLeft {
			delta = -1
		}
		if matches[menu.selected] == 0 && (event.Key == gfx.KeyLeft || event.Key == gfx.KeyRight) {
			menu.columns = min(12, max(1, menu.columns+delta))
		} else if matches[menu.selected] == 0 && event.Modifiers == gfx.ModifierShift {
			menu.rows = min(20, max(1, menu.rows+delta))
		} else if event.Key == gfx.KeyUp || event.Key == gfx.KeyDown {
			menu.selected = (menu.selected + delta + len(matches)) % len(matches)
		}
	default:
		return gfx.EventResult{}
	}
	return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
}

func (state *model) slashTextEvent(event app.TextEvent) bool {
	if state.slash.documentID == 0 || state.slash.typed {
		return false
	}
	menu := &state.slash
	if event.Kind == app.TextInsert && !event.HasReplacement {
		if !strings.ContainsAny(event.Text, "\r\n") && len(menu.query)+len(event.Text) <= 120 {
			menu.query += event.Text
			menu.selected = 0
		}
		return true
	}
	if event.Kind == app.TextCommandEvent && event.Command == app.TextDeleteBackward {
		_, size := utf8.DecodeLastRuneInString(menu.query)
		menu.query = menu.query[:len(menu.query)-size]
		menu.selected = 0
		return true
	}
	return false
}

func (state *model) insertSlashCommand(command int) gfx.EventResult {
	if command == slashCommandAI {
		return state.openAISlash()
	}
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
	start, end, ok := state.m2ParagraphRange()
	if !ok || state.pendingCompositionFocus() != (gfx.ID{}) {
		return result
	}
	current, menu := state.session.Current(), state.slash
	newline := current.Newline()
	prefix := ""
	index := state.rich.index
	if !menu.typed && state.rich.input.String() != "" {
		start, prefix, index = end, newline+newline, index+1
	}
	var replacement string
	var target *renderedVirtualState
	caret := 0
	switch command {
	case 0:
		replacement = slashTable(menu.rows, menu.columns, newline)
	case 1:
		replacement = "```" + newline + newline + "```"
	case 2, 3:
		kind := markdownedit.Quote
		replacement = "> "
		if command == 3 {
			kind, replacement = markdownedit.ListItem, "- [ ] "
		}
		position := start + len(prefix) + len(replacement)
		target = &renderedVirtualState{kind: kind, start: position, end: position, insert: replacement}
	case 4, 5:
		replacement = "---"
		if command == 5 {
			path, err := state.pickMarkdownImage(current)
			if err != nil {
				state.message = err.Error()
				return result
			}
			if path == "" {
				return result
			}
			replacement = "![图片](" + path + ")"
		}
		replacement += newline + newline
		position := start + len(prefix) + len(replacement)
		target = &renderedVirtualState{kind: markdownedit.Paragraph, start: position, end: position, insert: newline + newline}
		index++
	case 6, 7, 8:
		replacement = strings.Repeat("#", command-5) + " "
		position := start + len(prefix) + len(replacement)
		target = &renderedVirtualState{kind: markdownedit.Heading, start: position, end: position, insert: replacement}
	case 9:
		replacement = "$$" + newline + "E = mc^2" + newline + "$$"
	case 10:
		replacement = "> [!NOTE]" + newline + "> "
	case 11:
		replacement = "```mermaid" + newline + "flowchart TD" + newline + "    A[开始] --> B[结束]" + newline + "```"
	case 12:
		replacement = "```mermaid" + newline + "sequenceDiagram" + newline + "    Alice->>Bob: 你好" + newline + "```"
	case 13, 14:
		replacement = "- "
		if command == 14 {
			replacement = "1. "
		}
		position := start + len(prefix) + len(replacement)
		target = &renderedVirtualState{kind: markdownedit.ListItem, start: position, end: position, insert: replacement}
	case 15:
		replacement = "[TOC]" + newline + newline
		position := start + len(prefix) + len(replacement)
		target = &renderedVirtualState{kind: markdownedit.Paragraph, start: position, end: position, insert: newline + newline}
		index++
	default:
		return result
	}
	state.slash = slashMenu{}
	if state.applyM2Patch(start, end, prefix+replacement, index, caret, state.rich.input.Caret(), target) {
		result.Focus = state.focusRequest
	}
	return result
}

func slashTable(rows, columns int, newline string) string {
	var table strings.Builder
	for row := 0; row < rows+1; row++ {
		if row > 0 {
			table.WriteString(newline)
		}
		table.WriteByte('|')
		for column := range columns {
			switch row {
			case 0:
				fmt.Fprintf(&table, " 列 %d |", column+1)
			case 1:
				table.WriteString(" --- |")
			default:
				table.WriteString("   |")
			}
		}
	}
	return table.String()
}

func (state *model) paintSlashMenu(canvas *gfx.Canvas, palette colors, bounds ui.Rect) {
	if state.slash.documentID == 0 {
		return
	}
	matches := state.slashMatches()
	if state.slash.documentID == 0 || state.rich.rect.Width <= 0 {
		state.slash = slashMenu{}
		return
	}
	menu := &state.slash
	const rowH = float32(32)
	const maxVisibleRows = 8
	visibleCount := min(max(1, len(matches)), maxVisibleRows)
	width, height := min(float32(268), bounds.Width-12), float32(visibleCount)*rowH+12
	tableSelected := len(matches) > 0 && matches[menu.selected] == 0
	if tableSelected {
		height += 36
	}
	y := state.rich.rect.Y + state.rich.rect.Height + 6
	if y+height > bounds.Y+bounds.Height {
		y = max(bounds.Y, state.rich.rect.Y-height-6)
	}
	box := ui.Rect{X: min(state.rich.rect.X, bounds.X+bounds.Width-width-8), Y: y, Width: width, Height: height}
	canvas.PushLayer(8)
	defer canvas.PopLayer()
	paintPopoverSurface(canvas, palette, box)
	if len(matches) == 0 {
		canvas.Label(state.local("无匹配块类型", "No matching blocks"), ui.Rect{X: box.X + 12, Y: box.Y + 6, Width: width - 24, Height: rowH}, gfx.TextStyle{Size: palette.textSize(12.5), Color: palette.muted})
	}
	windowStart := 0
	if len(matches) > maxVisibleRows {
		windowStart = min(max(0, menu.selected-maxVisibleRows/2), len(matches)-maxVisibleRows)
	}
	windowEnd := min(len(matches), windowStart+maxVisibleRows)
	for slot, command := range matches[windowStart:windowEnd] {
		row := windowStart + slot
		label, syntax, icon := state.local("AI 助手", "AI assistant"), "/ai", icons.Workflow
		if command != slashCommandAI {
			cmd := slashCommands[command]
			label, syntax, icon = state.local(cmd.label, cmd.en), cmd.syntax, cmd.icon
		}
		id := slashItems.At(command)
		rect := ui.Rect{X: box.X + 6, Y: box.Y + 6 + float32(slot)*rowH, Width: width - 12, Height: rowH - 2}
		selected := row == menu.selected
		ink := palette.ink
		iconColor := palette.inkSecondary
		if selected {
			canvas.Rounded(rect, radiusSM, palette.selected)
			ink, iconColor = palette.accent, palette.accent
		} else if canvas.Hovered() == id {
			canvas.Rounded(rect, radiusSM, palette.hover)
			iconColor = palette.ink
		}
		canvas.DrawIcon(icon, ui.Rect{X: rect.X + 9, Y: rect.Y + (rect.Height-14)/2, Width: 14, Height: 14}, iconColor)
		syntaxW := canvas.TextWidth(syntax, palette.textSize(11)) + 8
		canvas.Label(label, ui.Rect{X: rect.X + 30, Y: rect.Y, Width: max(0, rect.Width-38-syntaxW), Height: rect.Height}, gfx.TextStyle{Size: palette.textSize(12.5), Weight: gfx.WeightMedium, Color: ink})
		canvas.Label(syntax, ui.Rect{X: rect.X + rect.Width - syntaxW - 4, Y: rect.Y, Width: syntaxW, Height: rect.Height}, gfx.TextStyle{Size: palette.textSize(11), Color: palette.muted})
		canvas.HitWithOptions(id, rect, label, gfx.HitOptions{Role: gfx.RoleButton, Selected: selected, SkipFocus: true})
		if canvas.Clicked(id) {
			chosen := command
			canvas.AfterPaint(func() { state.insertSlashCommand(chosen) })
		}
	}
	if tableSelected {
		divY := box.Y + height - 38
		canvas.Fill(ui.Rect{X: box.X + 10, Y: divY, Width: width - 20, Height: 1}, palette.border)
		line := divY + 6
		for axis, field := range []*int{&menu.rows, &menu.columns} {
			left := box.X + 8 + float32(axis)*(width-16)/2
			slotW := (width - 16) / 2
			label, limit := "行", 20
			if axis == 1 {
				label, limit = "列", 12
			}
			canvas.LabelCenter(strconv.Itoa(*field)+label, ui.Rect{X: left + 26, Y: line, Width: slotW - 56, Height: 26}, gfx.TextStyle{Size: palette.textSize(12), Weight: gfx.WeightMedium, Color: palette.ink})
			iconButton(canvas, slashSize.At(2*axis), icons.Minus, "", "减少"+label, ui.Rect{X: left, Y: line, Width: 24, Height: 26}, false, *field <= 1, palette, func() {
				*field = max(1, *field-1)
				state.focusRequest = richInputID
			})
			iconButton(canvas, slashSize.At(2*axis+1), icons.Plus, "", "增加"+label, ui.Rect{X: left + slotW - 28, Y: line, Width: 24, Height: 26}, false, *field >= limit, palette, func() {
				*field = min(limit, *field+1)
				state.focusRequest = richInputID
			})
		}
	}
}

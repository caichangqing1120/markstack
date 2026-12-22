package main

import (
	"fmt"

	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/markdownview"
)

const slashGridRows, slashGridColumns = 6, 8

func slashGridPoint(target gfx.ID) (rows, columns int, ok bool) {
	index, in := target.In(slashSize)
	index -= 4
	if !in || index < 0 || index >= slashGridRows*slashGridColumns {
		return 0, 0, false
	}
	return index/slashGridColumns + 1, index%slashGridColumns + 1, true
}

func onSlashGridPointer(state *model, event gfx.PointerEvent) gfx.EventResult {
	menu := &state.slash
	if menu.documentID == 0 || !state.pendingCompositionFocus().IsZero() {
		return gfx.EventResult{}
	}
	rows, columns, grid := slashGridPoint(event.Target)
	if menu.gridDragging {
		rows, columns, grid = slashGridPointAt(menu.previewRect, gfx.Point{X: event.X, Y: event.Y})
	}
	if !grid && !menu.gridDragging {
		return gfx.EventResult{}
	}
	if grid && (event.Kind == gfx.PointerMove || event.Kind == gfx.PointerDown || event.Kind == gfx.PointerUp) {
		menu.rows, menu.columns = rows, columns
	}
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonPrimary && grid {
		menu.gridDragging = true
	}
	if event.Kind == gfx.PointerUp && menu.gridDragging {
		menu.gridDragging = false
		if grid {
			matches := state.slashMatches()
			if len(matches) > 0 && isTableSlashCommand(matches[menu.selected]) {
				return state.insertSlashCommand(matches[menu.selected])
			}
		}
	}
	return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
}

func slashGridGeometry(box ui.Rect) (left, top, cell float32) {
	const gap = float32(4)
	cell = min((box.Width-24-float32(slashGridColumns-1)*gap)/slashGridColumns, (box.Height-44-float32(slashGridRows-1)*gap)/slashGridRows)
	return box.X + (box.Width-(cell+gap)*slashGridColumns+gap)/2, box.Y + 36, cell
}

func slashGridPointAt(box ui.Rect, point gfx.Point) (rows, columns int, ok bool) {
	left, top, cell := slashGridGeometry(box)
	const gap = float32(4)
	if cell <= 0 || point.X < left || point.Y < top || point.X >= left+(cell+gap)*slashGridColumns-gap || point.Y >= top+(cell+gap)*slashGridRows-gap {
		return 0, 0, false
	}
	return min(slashGridRows, int((point.Y-top)/(cell+gap))+1), min(slashGridColumns, int((point.X-left)/(cell+gap))+1), true
}

func slashPreviewMarkdown(state *model, command int) string {
	if command == slashCommandAI {
		return state.local("选择文字，让 AI 帮你改写与续写。", "Select text to rewrite or continue with AI.")
	}
	if command < 0 || command >= len(slashCommands) {
		return ""
	}
	if body, ok := mermaidTemplateForSlashID(slashCommands[command].id, "\n"); ok {
		return "```mermaid\n" + body + "\n```"
	}
	title := state.local("标题示例", "Sample heading")
	body := state.local("在这里开始写作，保留你的思路。", "Start writing here and keep your ideas flowing.")
	item := state.local("列表项目", "List item")
	switch slashCommands[command].id {
	case "h1":
		return "# " + title
	case "h2":
		return "## " + title
	case "h3":
		return "### " + title
	case "code":
		return "```go\nfmt.Println(\"Hello\")\n```"
	case "bullet":
		return "- " + item + "\n- " + item
	case "ordered":
		return "1. " + item + "\n2. " + item
	case "task":
		return "- [ ] " + item + "\n- [x] " + item
	case "quote":
		return "> " + body
	case "callout":
		return "> [!NOTE]\n> " + body
	case "rule":
		return body + "\n\n---\n\n" + body
	case "toc":
		return "# " + title + "\n\n[TOC]"
	case "frontmatter":
		return "---\ntitle: " + title + "\ntags: []\n---"
	case "math":
		return "$$\nE = mc^2\n$$"
	case "footnote":
		return body + "[^1]\n\n[^1]: " + state.local("补充说明。", "Additional detail.")
	case "image":
		return state.local("选择一张本地图片后，图片会显示在文档中。", "Choose a local image to show it in your document.")
	}
	return body
}

func paintSlashPreview(state *model, canvas *gfx.Canvas, palette colors, box ui.Rect, command int) {
	paintPopoverSurface(canvas, palette, box)
	if isTableSlashCommand(command) {
		paintSlashTableGrid(state, canvas, palette, box)
		return
	}
	proposalLabel(canvas, palette, ui.Rect{X: box.X + 12, Y: box.Y + 7, Width: box.Width - 24, Height: 22}, state.local("插入预览", "Insert preview"), palette.muted, 11)
	area := box.Inset(gfx.Insets{Left: 12, Right: 12, Top: 36, Bottom: 12})
	menu := &state.slash
	source := slashPreviewMarkdown(state, command)
	if source != menu.previewSource {
		menu.preview = previewView{}
		menu.preview.formulas, menu.preview.displayMath = markdownview.ParseProjection(&menu.previewDoc, source, true, false)
		menu.previewSource = source
	}
	view := &menu.preview
	view.source, view.appearance, view.night, view.mode = source, state.preview.appearance, state.dark, readMode
	view.passiveImages, view.technicalInteractive = true, false
	view.hooks.local, view.hooks.locale = state.local, state.preview.hooks.locale
	view.codeTabSize, view.equalTableColumns = state.preferences.TabWidth(), !state.preferences.TableAutoWidth
	view.Layout(canvas, state.markdownStyle(12.5, 20), &menu.previewDoc, max(1, area.Width), nil, nil, nil)
	// Auxiliary previews fit the complete chart, independently of the main
	// document's interactive technical viewport and its horizontal scrolling.
	if len(view.blocks) == 1 && view.blocks[0].vector.Height > 0 {
		block := &view.blocks[0]
		block.vectorScale = min(vectorFit(block.vector, area.Width-20), max(float32(0.01), (area.Height-16)/float32(block.vector.Height)))
		block.height = float32(block.vector.Height)*block.vectorScale + 16
		view.height = block.height
	}
	theme, _ := state.look()
	look := components.MarkdownLookFor(theme)
	look.Text, look.Muted, look.Line = palette.ink, palette.muted, palette.border
	view.paint(canvas, components.MarkdownPaint{X: area.X, Y: area.Y, Clip: area, Look: look}, -1, -1, base.TextRange{}, nil, -1, -1)
}

func paintSlashTableGrid(state *model, canvas *gfx.Canvas, palette colors, box ui.Rect) {
	menu := &state.slash
	label := fmt.Sprintf(state.local("表格 %d 行 × %d 列", "Table: %d rows × %d columns"), menu.rows, menu.columns)
	proposalLabel(canvas, palette, ui.Rect{X: box.X + 12, Y: box.Y + 7, Width: box.Width - 24, Height: 24}, label, palette.ink, 12)
	const gap = float32(4)
	left, top, cell := slashGridGeometry(box)
	for row := 0; row < slashGridRows; row++ {
		for column := 0; column < slashGridColumns; column++ {
			bounds := ui.Rect{X: left + float32(column)*(cell+gap), Y: top + float32(row)*(cell+gap), Width: cell, Height: cell}
			fill, border := palette.well, palette.borderControl
			selected := row < menu.rows && column < menu.columns
			if selected {
				fill, border = palette.selected, palette.accent
			}
			canvas.RoundedBorder(bounds, 3, 1, border, fill)
			id := slashSize.At(4 + row*slashGridColumns + column)
			caption := fmt.Sprintf(state.local("%d 行 %d 列", "%d rows, %d columns"), row+1, column+1)
			canvas.HitWithOptions(id, bounds, caption, gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true, Selected: selected})
		}
	}
}

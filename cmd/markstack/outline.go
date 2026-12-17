package main

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"markstack/internal/icons"

	"markstack/internal/workspace"
)

var (
	outlineFilterID    = controlTree.ID(page, "outline-filter")
	outlineClearID     = controlTree.ID(page, "outline-filter-clear")
	outlineFolds       = controlTree.Sub(page, controlTree.Name("outline-folds"))
	outlineMoveUpIDs   = controlTree.Sub(page, controlTree.Name("outline-move-up"))
	outlineMoveDownIDs = controlTree.Sub(page, controlTree.Name("outline-move-down"))
)

type outlinePanel struct {
	documentID                    int
	source                        string
	entries                       []outlineEntry
	headingEnds                   []int
	parsed                        markdown.Document
	anchors                       map[string]int
	filter                        *text.Editor
	input                         app.TextInput
	filterRect, rowsRect          ui.Rect
	query                         string
	rows                          []int
	indexDirty                    bool
	folded                        map[string]bool
	scroll                        float32
	active                        int
	caret                         outlineCaret
	followViewport, followPreview bool
	peek                          sectionPreview
	recent                        bool
}

type outlineCaret struct {
	mode                   viewMode
	block, caret, position int
}

func outlineOf(source string) []outlineEntry {
	var parsed markdown.Document
	parseTechnicalMarkdown(&parsed, source, false)
	return outlineFrom(source, &parsed)
}

func outlineFrom(source string, parsed *markdown.Document) []outlineEntry {
	var entries []outlineEntry
	used := make(map[string]int)
	byteOffset, runeOffset := 0, 0
	for index := range parsed.Blocks {
		block := &parsed.Blocks[index]
		if block.Kind != markdown.Heading {
			continue
		}
		runeOffset += utf8.RuneCountInString(source[byteOffset:block.Start])
		byteOffset = block.Start
		var title strings.Builder
		for _, span := range parsed.Spans(block) {
			title.WriteString(span.Text)
		}
		base := headingSlug(title.String())
		anchor := base
		if suffix, exists := used[base]; exists {
			for {
				suffix++
				anchor = base + "-" + strconv.Itoa(suffix)
				if _, taken := used[anchor]; !taken {
					break
				}
			}
			used[base] = suffix
		}
		used[anchor] = 0
		entries = append(entries, outlineEntry{Title: title.String(), Level: block.Level, Rune: runeOffset, start: block.Start, anchor: anchor})
	}
	return entries
}

func headingSlug(title string) string {
	var slug strings.Builder
	for _, character := range strings.TrimSpace(title) {
		switch {
		case unicode.IsSpace(character):
			slug.WriteByte('-')
		case character == '-' || character == '_' || unicode.IsLetter(character) || unicode.IsNumber(character) || unicode.IsMark(character):
			slug.WriteRune(unicode.ToLower(character))
		}
	}
	return slug.String()
}

func (panel *outlinePanel) index(documentID int, source string) {
	panel.indexParsed(documentID, source, nil)
}

func (panel *outlinePanel) indexParsed(documentID int, source string, parsed *markdown.Document) {
	if panel.documentID == documentID && panel.source == source {
		return
	}
	if panel.documentID != documentID {
		panel.folded, panel.scroll = make(map[string]bool), 0
		panel.recent = false
		panel.active = -1
		panel.followViewport = false
	}
	panel.documentID, panel.source = documentID, source
	panel.peek = sectionPreview{}
	panel.followViewport = false
	if parsed == nil {
		parseTechnicalMarkdown(&panel.parsed, source, false)
		parsed = &panel.parsed
	}
	panel.entries = outlineFrom(source, parsed)
	panel.headingEnds = panel.headingEnds[:0]
	for _, block := range parsed.Blocks {
		if block.Kind == markdown.Heading {
			panel.headingEnds = append(panel.headingEnds, block.End)
		}
	}
	panel.anchors = make(map[string]int, len(panel.entries))
	for index, entry := range panel.entries {
		panel.anchors[entry.anchor] = index
	}
	panel.indexDirty = true
}

func (panel *outlinePanel) visibleRows(query string) []int {
	query = strings.ToLower(strings.TrimSpace(query))
	if panel.query == query && !panel.indexDirty {
		return panel.rows
	}
	panel.query, panel.indexDirty = query, false
	panel.rows = panel.rows[:0]
	hiddenBelow := 7
	for index, entry := range panel.entries {
		if query != "" {
			if strings.Contains(strings.ToLower(entry.Title), query) {
				panel.rows = append(panel.rows, index)
			}
			continue
		}
		if entry.Level > hiddenBelow {
			continue
		}
		hiddenBelow = 7
		panel.rows = append(panel.rows, index)
		if panel.folded[entry.anchor] {
			hiddenBelow = entry.Level
		}
	}
	return panel.rows
}

func (state *model) outlinePosition() int {
	panel := &state.outlinePanel
	current := state.session.Current()
	state.stats.updateSummary(current.Editor.CommittedString())
	caret := outlineCaret{mode: state.mode, block: -1, caret: current.Editor.Caret()}
	caret.position = state.stats.byteAt(caret.caret)
	if state.mode == renderedMode {
		switch {
		case state.rich.active:
			caret.block, caret.caret = state.rich.index, state.rich.input.Caret()
			if state.virtualParagraphNeedsPlaceholder() {
				caret.position = state.rich.virtualBlock.start
			}
		case state.codeBlock.active:
			caret.block, caret.caret = state.codeBlock.renderedIndex, state.codeBlock.input.Caret()
		case state.table.active:
			caret.block, caret.caret = state.table.renderedIndex, state.table.input.Caret()
		case state.selection.active:
			caret.block, caret.caret = state.selection.extentIndex, state.selection.lastOffset
		}
		if caret.block >= 0 && caret.block < len(state.parsed.Blocks) && !state.virtualParagraphNeedsPlaceholder() {
			caret.position = state.parsed.Blocks[caret.block].Start
		}
	}
	if caret != panel.caret {
		panel.caret = caret
		panel.followViewport = false
	}
	if state.mode == readMode || panel.followViewport && panel.followPreview {
		if len(state.preview.blocks) > 0 {
			top := state.previewScroll + 8
			index := sort.Search(len(state.preview.blocks), func(index int) bool { return state.preview.blocks[index].top > top }) - 1
			if index >= 0 && index < len(state.parsed.Blocks) {
				at, _ := state.preview.embeds.SourceOffset(state.parsed.Blocks[index].Start)
				return at
			}
			if state.parsed.Blocks[0].Kind == markdown.Heading && state.preview.blocks[0].top < state.previewRect.Height-46 {
				at, _ := state.preview.embeds.SourceOffset(state.parsed.Blocks[0].Start)
				return at
			}
			return -1
		}
	} else if panel.followViewport {
		if offset, ok := state.source.OffsetAtY(state.sourceWritingScroll() + 8); ok {
			return offset
		}
	}
	return caret.position
}

func (state *model) paintOutline(canvas *gfx.Canvas, theme ui.Theme, palette colors, bounds ui.Rect) {
	current := state.session.Current()
	if current == nil {
		state.outlines = nil
		return
	}
	if current.ReadOnly() {
		state.outlines = nil
		msg := state.local("只读大文件暂不生成大纲", "Outline unavailable for large preview")
		canvas.LabelCenter(ellipsize(canvas, msg, max(0, bounds.Width-24), palette.textSize(12)), ui.Rect{X: bounds.X + 12, Y: bounds.Y + 56, Width: max(0, bounds.Width-24), Height: 24}, gfx.TextStyle{Size: palette.textSize(12), Color: palette.muted})
		return
	}
	panel := &state.outlinePanel
	active := -1
	var rows []int
	top := bounds.Y + 40
	switch current.Kind {
	case workspace.MarkdownKind:
		v := syncLongDocument(state)
		committed := current.Editor.CommittedString()
		var parsed *markdown.Document
		if state.mode != editMode && state.preview.layoutKey.source == committed && len(state.parsed.Blocks) > 0 {
			parsed = &state.parsed
		}
		panel.indexParsed(current.ID, committed, parsed)
		state.outlines = panel.entries
		position := state.outlinePosition()
		active = sort.Search(len(panel.entries), func(index int) bool { return panel.entries[index].start > position }) - 1
		query := panel.filter.String()
		filterWidth := bounds.Width - 20
		if v != nil && len(v.position.Edits) > 0 {
			filterWidth -= 30
			history := ui.Rect{X: bounds.Right() - 34, Y: bounds.Y + 36, Width: 24, Height: 27}
			label, icon := state.local("最近修改", "Recent edits"), icons.History
			if panel.recent {
				label, icon = state.local("返回大纲", "Back to outline"), icons.ListTree
			}
			iconButton(canvas, outlineRecentID, icon, "", label, history, panel.recent, false, palette, panel.toggleRecent)
			if panel.recent {
				panel.filterRect = ui.Rect{}
				canvas.Label(state.local("最近修改", "Recent edits"), ui.Rect{X: bounds.X + 12, Y: bounds.Y + 36, Width: filterWidth, Height: 27}, gfx.TextStyle{Size: palette.textSize(12), Weight: gfx.WeightMedium, Color: palette.ink})
				paintRecentParagraphs(state, canvas, palette, bounds, v)
				return
			}
		}
		if query != "" {
			filterWidth -= 26
		}
		panel.filterRect = ui.Rect{X: bounds.X + 10, Y: bounds.Y + 36, Width: max(40, filterWidth), Height: 27}
		focused := canvas.Focused() == outlineFilterID
		theme.Metrics.FontSizeM = 12
		components.PaintInput(canvas, theme, panel.filterRect, components.InputSnapshot{
			ID: outlineFilterID, Label: state.local("筛选大纲标题", "Filter outline headings"), Value: query, Placeholder: state.local("筛选标题", "Filter headings"), Focused: focused,
			PlatformEditing: focused && query != "", ShowCaret: false,
		})
		if query != "" {
			iconButton(canvas, outlineClearID, icons.X, "", state.local("清空标题筛选", "Clear heading filter"), ui.Rect{X: panel.filterRect.Right() + 2, Y: bounds.Y + 36, Width: 24, Height: 27}, false, false, palette, func() {
				panel.filter = text.NewEditor("")
				panel.scroll = 0
				state.focusRequest = outlineFilterID
			})
		}
		if strings.ToLower(strings.TrimSpace(query)) != panel.query {
			panel.scroll = 0
		}
		rows = panel.visibleRows(query)
		top = bounds.Y + 71
	case workspace.RichHTMLKind:
		state.outlines = state.html.richHTMLHeadingEntries()
		const richRowH = float32(30)
		panel.rowsRect = ui.Rect{X: bounds.X + 6, Y: top, Width: max(0, bounds.Width-12), Height: max(0, bounds.Height-40)}
		panel.scroll = max(0, min(panel.scroll, max(0, float32(len(state.outlines))*richRowH+5-panel.rowsRect.Height)))
		if len(state.outlines) == 0 {
			msg := state.local("当前文档暂无标题", "No headings in this document")
			canvas.LabelCenter(ellipsize(canvas, msg, max(0, bounds.Width-24), palette.textSize(12)), ui.Rect{X: bounds.X + 12, Y: top + 20, Width: max(0, bounds.Width-24), Height: 24}, gfx.TextStyle{Size: palette.textSize(12), Color: palette.muted})
			return
		}
		canvas.Clip(panel.rowsRect)
		firstIdx := max(0, int(panel.scroll/richRowH))
		for index := firstIdx; index < len(state.outlines); index++ {
			row := ui.Rect{X: bounds.X + 7, Y: top + 5 + float32(index)*richRowH - panel.scroll, Width: max(0, bounds.Width-14), Height: 27}
			if row.Y >= panel.rowsRect.Y+panel.rowsRect.Height {
				break
			}
			if row.Y+row.Height < panel.rowsRect.Y {
				continue
			}
			state.paintOutlineRow(canvas, palette, row, index, state.outlines[index], false, false)
		}
		canvas.Unclip()
		return
	default:
		state.outlines = nil
		msg := state.local("仅支持 Markdown / .mh 大纲", "Outline available for Markdown / .mh")
		canvas.LabelCenter(ellipsize(canvas, msg, max(0, bounds.Width-24), palette.textSize(12)), ui.Rect{X: bounds.X + 12, Y: top + 20, Width: max(0, bounds.Width-24), Height: 24}, gfx.TextStyle{Size: palette.textSize(12), Color: palette.muted})
		return
	}
	const rowHeight = 28
	panel.rowsRect = ui.Rect{X: bounds.X + 6, Y: top, Width: bounds.Width - 12, Height: max(0, bounds.Y+bounds.Height-top)}
	if active != panel.active {
		panel.active = active
		row := sort.SearchInts(rows, active)
		if row < len(rows) && rows[row] == active {
			panel.scroll = min(panel.scroll, float32(row*rowHeight))
			panel.scroll = max(panel.scroll, float32((row+1)*rowHeight)-panel.rowsRect.Height)
		}
	}
	panel.scroll = max(0, min(panel.scroll, float32(len(rows)*rowHeight)-panel.rowsRect.Height))
	marked := sort.SearchInts(rows, active)
	if panel.query == "" && marked > 0 && (marked == len(rows) || rows[marked] != active) {
		active = rows[marked-1]
	}
	canvas.Clip(panel.rowsRect)
	defer func() {
		canvas.Unclip()
		paintSectionPeek(state, canvas, palette, bounds)
	}()
	for rowIndex := int(panel.scroll / rowHeight); rowIndex < len(rows); rowIndex++ {
		index := rows[rowIndex]
		row := ui.Rect{X: panel.rowsRect.X + 1, Y: top + float32(rowIndex*rowHeight) - panel.scroll, Width: panel.rowsRect.Width - 2, Height: rowHeight - 1}
		if row.Y >= top+panel.rowsRect.Height {
			break
		}
		entry := state.outlines[index]
		foldable := panel.query == "" && index+1 < len(state.outlines) && state.outlines[index+1].Level > entry.Level
		state.paintOutlineRow(canvas, palette, row, index, entry, index == active, foldable)
	}
	if len(rows) == 0 && panel.query != "" {
		canvas.LabelCenter(state.local("没有匹配的标题", "No matching headings"), ui.Rect{X: panel.rowsRect.X, Y: panel.rowsRect.Y + 24, Width: panel.rowsRect.Width, Height: 24}, gfx.TextStyle{Size: 12, Color: palette.muted})
	} else if len(rows) == 0 && panel.rowsRect.Height >= 90 {
		centerX := panel.rowsRect.X + panel.rowsRect.Width/2
		emptyY := panel.rowsRect.Y + min(float32(56), panel.rowsRect.Height*0.25)
		canvas.DrawIcon(icons.ListTree, ui.Rect{X: centerX - 11, Y: emptyY, Width: 22, Height: 22}, palette.muted.WithAlpha(0.45))
		canvas.LabelCenter(state.local("暂无大纲", "No headings yet"), ui.Rect{X: panel.rowsRect.X + 8, Y: emptyY + 28, Width: panel.rowsRect.Width - 16, Height: 20}, gfx.TextStyle{Size: 12, Weight: gfx.WeightMedium, Color: palette.muted})
		canvas.LabelCenter(state.local("输入 # 标题 自动生成", "Type # Heading to build"), ui.Rect{X: panel.rowsRect.X + 8, Y: emptyY + 48, Width: panel.rowsRect.Width - 16, Height: 18}, gfx.TextStyle{Size: 11, Color: palette.muted.WithAlpha(0.75)})
	}
}

func (state *model) paintOutlineRow(canvas *gfx.Canvas, palette colors, row ui.Rect, index int, entry outlineEntry, active, foldable bool) {
	left := row.X + 8 + float32(entry.Level-1)*9
	if state.session.Current().Kind != workspace.MarkdownKind {
		left = row.X + 8 + float32(entry.Level-1)*10
	}
	if active {
		canvas.Rounded(row, radiusSM, palette.selected)
		canvas.Rounded(ui.Rect{X: row.X + 2, Y: row.Y + 6, Width: 2.5, Height: row.Height - 12}, 1.25, palette.accent)
	} else if canvas.Hovered() == outlineRows.At(index) {
		canvas.Rounded(row, radiusSM, palette.hover)
	}
	if foldable {
		panel := &state.outlinePanel
		folded := panel.folded[entry.anchor]
		label, angle := state.local("折叠 ", "Collapse "), float32(math.Pi/2)
		if folded {
			label, angle = state.local("展开 ", "Expand "), 0
		}
		id := outlineFolds.At(index)
		button := ui.Rect{X: left - 4, Y: row.Y + 2, Width: 19, Height: row.Height - 4}
		if canvas.Hovered() == id || canvas.FocusVisible() == id {
			canvas.Rounded(button, radiusSM, palette.hover)
		}
		icon := ui.Rect{X: button.X + 3, Y: button.Y + (button.Height-13)/2, Width: 13, Height: 13}
		canvas.DrawIconTransformed(icons.ChevronRight, icon, palette.muted, gfx.IconTransform{Rotate: angle})
		canvas.HitWithOptions(id, button, label+entry.Title, gfx.HitOptions{Role: gfx.RoleButton, Expanded: !folded})
		if canvas.Clicked(id) {
			panel.folded[entry.anchor] = !folded
			panel.indexDirty = true
			state.invalidator.Invalidate()
		}
	}
	if state.session.Current().Kind == workspace.MarkdownKind {
		left += 18
	}
	canReorder := state.session.Current().Kind == workspace.MarkdownKind && !state.session.Current().ReadOnly() && state.outlinePanel.query == ""
	upID, downID := outlineMoveUpIDs.At(index), outlineMoveDownIDs.At(index)
	showReorder := canReorder && (active || canvas.Hovered() == outlineRows.At(index) || canvas.Hovered() == upID || canvas.Hovered() == downID || canvas.Hovered() == outlineBodyFolds.At(index) || canvas.Focused() == outlineRows.At(index) || canvas.Focused() == outlineBodyFolds.At(index))
	labelRight := row.X + row.Width - 5
	labelRight -= paintSectionDisclosure(state, canvas, palette, row, index, entry, showReorder)
	if showReorder {
		labelRight -= 40
	}
	labelBounds := ui.Rect{X: left, Y: row.Y, Width: max(0, labelRight-left), Height: row.Height}
	weight := float32(gfx.WeightRegular)
	ink := palette.inkSecondary
	if entry.Level <= 2 {
		weight = gfx.WeightMedium
		ink = palette.ink
	}
	if active {
		weight = gfx.WeightSemibold
		ink = palette.accent
	}
	fontSize := palette.textSize(12)
	canvas.Label(ellipsizeWeight(canvas, entry.Title, labelBounds.Width, fontSize, weight), labelBounds, gfx.TextStyle{Size: fontSize, Weight: weight, Color: ink})
	hit := row
	if foldable {
		hit.X, hit.Width = left-2, max(0, row.X+row.Width-left+2)
	}
	hit.Width = max(0, labelRight-hit.X+2)
	options := gfx.HitOptions{Role: gfx.RoleButton, Selected: active}
	if canReorder {
		options.Hint = state.local("按住标题或按空格预览，回车跳转", "Hold the heading or press Space to preview, Enter to jump")
	}
	canvas.HitWithOptions(outlineRows.At(index), hit, entry.Title, options)
	if canvas.Clicked(outlineRows.At(index)) {
		state.navigateOutline(index)
		if state.mode == editMode {
			state.deferEditingFocus()
		}
	}
	if showReorder {
		_, canUp := siblingSectionNeighbor(state.outlines, index, -1)
		_, canDown := siblingSectionNeighbor(state.outlines, index, 1)
		for bi, opt := range []struct {
			id      gfx.ID
			delta   int
			enabled bool
			angle   float32
			label   string
		}{
			{upID, -1, canUp, -float32(math.Pi / 2), state.local("上移章节", "Move section up")},
			{downID, 1, canDown, float32(math.Pi / 2), state.local("下移章节", "Move section down")},
		} {
			bx := row.X + row.Width - 40 + float32(bi)*19
			btn := ui.Rect{X: bx, Y: row.Y + 4, Width: 18, Height: row.Height - 8}
			if opt.enabled && canvas.Hovered() == opt.id {
				canvas.Rounded(btn, radiusSM, palette.hover)
			}
			iconCol := palette.muted
			if !opt.enabled {
				iconCol = palette.muted.WithAlpha(0.3)
			}
			canvas.DrawIconTransformed(icons.ChevronRight, ui.Rect{X: btn.X + 3, Y: btn.Y + (btn.Height-12)/2, Width: 12, Height: 12}, iconCol, gfx.IconTransform{Rotate: opt.angle})
			canvas.HitWithOptions(opt.id, btn, opt.label, gfx.HitOptions{Role: gfx.RoleButton, Disabled: !opt.enabled})
			if opt.enabled && canvas.Clicked(opt.id) {
				idx, delta := index, opt.delta
				canvas.AfterPaint(func() { state.moveOutlineSection(idx, delta) })
			}
		}
	}
}

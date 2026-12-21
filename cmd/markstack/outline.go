package main

import (
	"math"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/icons"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownsyntax"

	"markstack/internal/workspace"
)

var (
	outlineFilterID    = controlTree.ID(page, "outline-filter")
	outlineClearID     = controlTree.ID(page, "outline-filter-clear")
	outlineFolds       = controlTree.Sub(page, controlTree.Name("outline-folds"))
	outlineMoveUpIDs   = controlTree.Sub(page, controlTree.Name("outline-move-up"))
	outlineMoveDownIDs = controlTree.Sub(page, controlTree.Name("outline-move-down"))
	outlinePromoteIDs  = controlTree.Sub(page, controlTree.Name("outline-promote"))
	outlineDemoteIDs   = controlTree.Sub(page, controlTree.Name("outline-demote"))
)

func outlineReorderActionsWidth(rowWidth float32) float32 {
	if rowWidth >= 210 {
		return 64
	}
	if rowWidth >= 150 {
		return 50
	}
	return 36
}

type outlinePanel struct {
	documentID                    int
	source                        string
	entries                       []outlineEntry
	headingEnds                   []int
	parsed                        markdown.Document
	anchors                       map[string]int
	filter                        *text.Editor
	input                         vivaapp.TextInput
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
	drag                          *outlineDrag
	suppressClick                 bool
	recent                        bool
	rev                           uint64
	cachedHeadingRev              uint64
	cachedHeadingIdx              int
	cachedHeadingDigest           string
	cachedHeadingHasKey           bool
	cachedHeadingValid            bool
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

func setextOutlineHeading(source string, parsed *markdown.Document, block *markdown.Block) (string, int, bool) {
	if block.Kind != markdown.Paragraph || block.Info != alignedCardInfo+"left" || block.Start < 0 || block.End <= block.Start || block.End > len(source) {
		return "", 0, false
	}
	raw := source[block.Start:block.End]
	trimmedRaw := strings.TrimLeft(raw, " \t")
	if trimmedRaw == "" || trimmedRaw[0] == '<' || !strings.ContainsRune(raw, '\n') {
		return "", 0, false
	}
	line := strings.TrimSpace(block.Text)
	if line == "" {
		var proj strings.Builder
		for _, span := range parsed.Spans(block) {
			proj.WriteString(span.Text)
		}
		line = strings.TrimSpace(proj.String())
	}
	level := 0
	title := ""
	switch {
	case strings.HasPrefix(line, "## "):
		level = 2
		title = strings.TrimSpace(line[3:])
	case strings.HasPrefix(line, "# "):
		level = 1
		title = strings.TrimSpace(line[2:])
	default:
		return "", 0, false
	}
	withoutTail := strings.TrimRight(raw, "\r\n")
	lastNL := strings.LastIndexByte(withoutTail, '\n')
	if lastNL < 0 {
		return "", 0, false
	}
	underline := strings.TrimSpace(withoutTail[lastNL+1:])
	want := "="
	if level == 2 {
		want = "-"
	}
	if underline == "" || strings.Trim(underline, want) != "" {
		return "", 0, false
	}
	return title, level, true
}

func outlineFrom(source string, parsed *markdown.Document) []outlineEntry {
	var entries []outlineEntry
	used := make(map[string]int)
	byteOffset, runeOffset := 0, 0
	for index := range parsed.Blocks {
		block := &parsed.Blocks[index]
		title := ""
		level := 0
		if block.Kind == markdown.Heading {
			var titleBuilder strings.Builder
			for _, span := range parsed.Spans(block) {
				titleBuilder.WriteString(span.Text)
			}
			title, level = titleBuilder.String(), block.Level
		} else if stTitle, stLevel, ok := setextOutlineHeading(source, parsed, block); ok {
			title, level = stTitle, stLevel
		} else {
			continue
		}
		runeOffset += utf8.RuneCountInString(source[byteOffset:block.Start])
		byteOffset = block.Start
		anchor := markdownsyntax.HeadingAnchor(title, used)
		entries = append(entries, outlineEntry{Title: title, Level: level, Rune: runeOffset, start: block.Start, anchor: anchor})
	}
	return entries
}

func headingSlug(title string) string {
	return markdownsyntax.HeadingSlug(title)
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
	panel.drag = nil
	panel.followViewport = false
	if parsed == nil {
		parseTechnicalMarkdown(&panel.parsed, source, false)
		parsed = &panel.parsed
	}
	panel.entries = outlineFrom(source, parsed)
	panel.headingEnds = panel.headingEnds[:0]
	for index := range parsed.Blocks {
		block := &parsed.Blocks[index]
		if block.Kind == markdown.Heading {
			panel.headingEnds = append(panel.headingEnds, block.End)
		} else if _, _, ok := setextOutlineHeading(source, parsed, block); ok {
			panel.headingEnds = append(panel.headingEnds, block.End)
		}
	}
	panel.anchors = make(map[string]int, len(panel.entries))
	for index, entry := range panel.entries {
		panel.anchors[entry.anchor] = index
	}
	panel.rev++
	panel.cachedHeadingValid = false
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
	state.stats.updateSummary(current.CommittedText())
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
		committed := current.CommittedText()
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
	const rowHeight = outlineRowHeightPx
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
		panel.paintDragOverlay(state, canvas, palette)
		canvas.Unclip()
		paintSectionPeek(state, canvas, palette, bounds)
		if _, clickPass := canvas.ClickTarget(); !clickPass && panel.drag == nil {
			panel.suppressClick = false
		}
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
	panel := &state.outlinePanel
	dragging := panel.drag != nil && panel.drag.active
	if dragging && panel.drag.fromIdx == index {
		canvas.Rounded(row, radiusSM, palette.selected.WithAlpha(0.55))
	} else if active {
		canvas.Rounded(row, radiusSM, palette.selected)
		canvas.Rounded(ui.Rect{X: row.X + 2, Y: row.Y + 6, Width: 2.5, Height: row.Height - 12}, 1.25, palette.accent)
	} else if !dragging && canvas.Hovered() == outlineRows.At(index) {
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
	canReorder := state.session.Current().Kind == workspace.MarkdownKind && !state.session.Current().ReadOnly() && !panel.isFiltered()
	upID, downID := outlineMoveUpIDs.At(index), outlineMoveDownIDs.At(index)
	promoteID, demoteID := outlinePromoteIDs.At(index), outlineDemoteIDs.At(index)
	showReorder := canReorder && !dragging && (active || canvas.Hovered() == outlineRows.At(index) || canvas.Hovered() == upID || canvas.Hovered() == downID || canvas.Hovered() == promoteID || canvas.Hovered() == demoteID || canvas.Hovered() == outlineBodyFolds.At(index) || canvas.Focused() == outlineRows.At(index) || canvas.Focused() == outlineBodyFolds.At(index) || canvas.Focused() == upID || canvas.Focused() == downID || canvas.Focused() == promoteID || canvas.Focused() == demoteID)
	labelRight := row.X + row.Width - 2
	labelRight -= paintSectionDisclosure(state, canvas, palette, row, index, entry, showReorder)
	actionsWidth := outlineReorderActionsWidth(row.Width)
	if showReorder {
		labelRight -= actionsWidth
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
	if dragging && panel.drag.fromIdx == index {
		ink = ink.WithAlpha(0.55)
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
		if panel.suppressClick {
			panel.suppressClick = false
		} else {
			state.navigateOutline(index)
			if state.mode == editMode {
				state.deferEditingFocus()
			}
		}
	}
	if showReorder {
		_, canUp := siblingSectionNeighbor(state.outlines, index, -1)
		_, canDown := siblingSectionNeighbor(state.outlines, index, 1)
		type reorderAction struct {
			id      gfx.ID
			delta   int
			shift   bool
			enabled bool
			angle   float32
			label   string
		}
		var actions []reorderAction
		if actionsWidth >= 50 {
			headings := panel.headings()
			canPromote := markdownedit.CanShiftOutlineSubtree(headings, index, -1)
			canDemote := markdownedit.CanShiftOutlineSubtree(headings, index, 1)
			actions = []reorderAction{
				{promoteID, -1, true, canPromote, float32(math.Pi), state.local("提升标题级别", "Promote Heading")},
				{demoteID, 1, true, canDemote, 0, state.local("降低标题级别", "Demote Heading")},
				{upID, -1, false, canUp, -float32(math.Pi / 2), state.local("上移章节", "Move section up")},
				{downID, 1, false, canDown, float32(math.Pi / 2), state.local("下移章节", "Move section down")},
			}
		} else {
			actions = []reorderAction{
				{upID, -1, false, canUp, -float32(math.Pi / 2), state.local("上移章节", "Move section up")},
				{downID, 1, false, canDown, float32(math.Pi / 2), state.local("下移章节", "Move section down")},
			}
		}
		step := actionsWidth / float32(len(actions))
		btnW := max(float32(12), step-0.5)
		iconSize := float32(10)
		if btnW >= 15 {
			iconSize = 12
		}
		startX := row.X + row.Width - 2 - actionsWidth
		for bi, opt := range actions {
			bx := startX + float32(bi)*step
			btn := ui.Rect{X: bx, Y: row.Y + 4, Width: btnW, Height: row.Height - 8}
			if opt.enabled && (canvas.Hovered() == opt.id || canvas.FocusVisible() == opt.id) {
				canvas.Rounded(btn, radiusSM, palette.hover)
			}
			iconCol := palette.muted
			if !opt.enabled {
				iconCol = palette.muted.WithAlpha(0.3)
			}
			canvas.DrawIconTransformed(icons.ChevronRight, ui.Rect{X: btn.X + (btn.Width-iconSize)/2, Y: btn.Y + (btn.Height-iconSize)/2, Width: iconSize, Height: iconSize}, iconCol, gfx.IconTransform{Rotate: opt.angle})
			canvas.HitWithOptions(opt.id, btn, opt.label, gfx.HitOptions{Role: gfx.RoleButton, Disabled: !opt.enabled})
			if opt.enabled && canvas.Clicked(opt.id) {
				idx, delta, isShift := index, opt.delta, opt.shift
				canvas.AfterPaint(func() {
					if isShift {
						state.outlinePanel.shiftSubtree(state, idx, delta)
					} else {
						state.moveOutlineSection(idx, delta)
					}
				})
			}
		}
	}
}

// applyTypingShift keeps an indexed outline valid across one single-line edit
// that cannot change heading structure. Anything else falls back to a full
// reindex on the next paint, which also re-anchors duplicate heading slugs.
func (panel *outlinePanel) applyTypingShift(before, after string, start, end int, editedHeading bool) bool {
	if editedHeading || panel.source != before || start < 0 || end < start || end > len(before) {
		return false
	}
	insertedLen := len(after) - (len(before) - (end - start))
	if insertedLen < 0 || start+insertedLen > len(after) {
		return false
	}
	inserted, removed := after[start:start+insertedLen], before[start:end]
	lineDelta := strings.Count(inserted, "\n") - strings.Count(removed, "\n")
	if lineDelta != 0 {
		return false
	}
	// Block markers and table pipes can change how this line parses, which may
	// add, remove or retitle headings. Those edits reindex on the next paint.
	if strings.ContainsAny(inserted+removed, "|") {
		return false
	}
	if start == strings.LastIndexByte(before[:start], '\n')+1 && inserted != "" {
		switch first := inserted[0]; {
		case first >= '0' && first <= '9':
			return false
		case strings.IndexByte("#>-*+=`~$:<![", first) >= 0:
			return false
		}
	}
	return panel.shiftAfterNonHeadingEdit(after, end, len(after)-len(before), 0, utf8.RuneCountInString(inserted)-utf8.RuneCountInString(removed))
}

func (panel *outlinePanel) shiftAfterNonHeadingEdit(nextSource string, editEndByte, byteDelta, lineDelta, runeDelta int) bool {
	if panel.source == "" || len(panel.headingEnds) != len(panel.entries) || editEndByte < 0 || editEndByte > len(panel.source) {
		return false
	}
	if len(nextSource) != len(panel.source)+byteDelta {
		return false
	}
	for i := range panel.entries {
		start, end := panel.entries[i].start, panel.headingEnds[i]
		if start < editEndByte && editEndByte < end {
			return false
		}
	}
	for i := range panel.entries {
		if panel.entries[i].start >= editEndByte {
			panel.entries[i].start += byteDelta
			panel.entries[i].Rune += runeDelta
			panel.headingEnds[i] += byteDelta
		}
	}
	panel.source = nextSource
	panel.rev++
	panel.cachedHeadingValid = false
	panel.indexDirty = true
	return true
}

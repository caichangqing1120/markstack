package main

import (
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/markdownsyntax"
	"markstack/internal/richedit"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

const (
	detailsCardInfo    = "markstack:details:"
	htmlTableCardInfo  = "markstack:htmltable"
	alignedCardInfo    = "markstack:align:"
	transcludeCardInfo = "markstack:transclude:"
	codeGroupCardInfo  = "markstack:codegroup"
	maxCodeGroupTabIDs = 64
)

var (
	detailsCardToggles    = controlTree.Sub(page, controlTree.Name("details-card-toggle"))
	transcludeCardOpens   = controlTree.Sub(page, controlTree.Name("transclude-card-open"))
	frontmatterBoolIDs    = controlTree.Sub(page, controlTree.Name("frontmatter-bool-toggle"))
	codeGroupTabButtons   = controlTree.Sub(page, controlTree.Name("code-group-tab"))
	cardSourceEditButtons = controlTree.Sub(page, controlTree.Name("card-source-edit"))
)

func codeGroupTabID(blockIdx, tabIdx int) gfx.ID {
	return codeGroupTabButtons.At(blockIdx*maxCodeGroupTabIDs + tabIdx)
}

func codeGroupSignature(tabs []markdownsyntax.CodeGroupTab) uint64 {
	h := fnv.New64a()
	for _, tab := range tabs {
		_, _ = h.Write([]byte(tab.Label))
		_, _ = h.Write([]byte{0x1f})
		_, _ = h.Write([]byte(tab.BodyMarkdown))
		_, _ = h.Write([]byte{0x1e})
	}
	return h.Sum64()
}

func paintCardEditSourceButton(canvas *gfx.Canvas, view *previewView, blockIdx int, btnRect ui.Rect, label string, blockStart, blockEnd int, appearance markdownAppearance, onEdit func(int, int, string)) {
	if onEdit == nil || blockEnd <= blockStart {
		return
	}
	editID := cardSourceEditButtons.At(blockIdx)
	canvas.PushLayer(layerCardAction)
	if canvas.Hovered() == editID {
		canvas.RoundedBorder(btnRect, radiusSM, 1, appearance.palette.borderControl, appearance.palette.hover)
	} else {
		canvas.RoundedBorder(btnRect, radiusSM, 1, appearance.palette.border, appearance.palette.background.Mix(appearance.palette.sidebar, 0.5))
	}
	canvas.LabelCenter(view.localText("编辑", "Edit"), btnRect, gfx.TextStyle{Size: 11, Weight: gfx.WeightMedium, Color: appearance.palette.inkSecondary})
	canvas.HitWithOptions(editID, btnRect, view.localText("编辑卡片源码 ", "Edit card source ")+label, gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
	if canvas.Clicked(editID) {
		bs, be, lbl := blockStart, blockEnd, label
		canvas.AfterPaint(func() { onEdit(bs, be, lbl) })
	}
	canvas.PopLayer()
}

type htmlTableCellLayout struct {
	text   string
	bold   bool
	header bool
}

type htmlTableGrid struct {
	rows    [][]htmlTableCellLayout
	colW    []float32
	rowH    []float32
	columns int
}

func isExtendedMarkdownCardInfo(info string) bool {
	return strings.HasPrefix(info, detailsCardInfo) ||
		info == htmlTableCardInfo ||
		strings.HasPrefix(info, alignedCardInfo) ||
		strings.HasPrefix(info, transcludeCardInfo) ||
		info == codeGroupCardInfo
}

func parseHTMLTableGrid(raw string, canvas *gfx.Canvas, style components.MarkdownStyle, width float32) htmlTableGrid {
	doc := richedit.Parse([]byte(raw))
	var grid htmlTableGrid
	maxRow, maxCol := -1, -1
	for _, b := range doc.Blocks {
		if b.Kind == richedit.TableCell {
			maxRow = max(maxRow, b.Row)
			maxCol = max(maxCol, b.Column)
		}
	}
	if maxRow < 0 || maxCol < 0 {
		return grid
	}
	rowsCount := maxRow + 1
	colsCount := maxCol + 1
	grid.columns = colsCount
	grid.rows = make([][]htmlTableCellLayout, rowsCount)
	for r := range rowsCount {
		grid.rows[r] = make([]htmlTableCellLayout, colsCount)
	}
	lowerRaw := strings.ToLower(raw)
	hasTH := strings.Contains(lowerRaw, "<th")
	for _, b := range doc.Blocks {
		if b.Kind != richedit.TableCell || b.Row < 0 || b.Column < 0 {
			continue
		}
		bold := b.Row == 0 && hasTH
		for _, leaf := range b.Leaves {
			if leaf.Bold {
				bold = true
			}
		}
		grid.rows[b.Row][b.Column] = htmlTableCellLayout{
			text:   strings.TrimSpace(b.Visible),
			bold:   bold || b.Row == 0,
			header: b.Row == 0,
		}
	}
	colW := make([]float32, colsCount)
	evenW := max(48, width/float32(colsCount))
	for c := range colsCount {
		colW[c] = evenW
	}
	rowH := make([]float32, rowsCount)
	baseH := max(32, style.LineHeight+10)
	for r := range rowsCount {
		h := baseH
		for c := range colsCount {
			txt := grid.rows[r][c].text
			if txt == "" {
				continue
			}
			avail := max(24, colW[c]-16)
			wrapped := canvas.WrapRows(nil, txt, style.Size, gfx.WeightRegular, avail)
			if len(wrapped) > 1 {
				h = max(h, float32(len(wrapped))*style.LineHeight+10)
			}
		}
		rowH[r] = h
	}
	grid.colW = colW
	grid.rowH = rowH
	return grid
}

func (view *previewView) layoutExtendedCard(canvas *gfx.Canvas, index int, layout *previewBlock, style components.MarkdownStyle, document *markdown.Document, block *markdown.Block, width float32) (float32, bool) {
	card := &layout.card
	card.blockIndex = index
	card.blockStart = block.Start
	card.blockEnd = block.End

	switch {
	case block.Info == codeGroupCardInfo:
		tabs := markdownsyntax.DecodeCodeGroupTabs(block.Text)
		if len(tabs) == 0 {
			return 0, false
		}
		sig := codeGroupSignature(tabs)
		occ := 0
		if document != nil {
			for j := 0; j < index && j < len(document.Blocks); j++ {
				if document.Blocks[j].Info == codeGroupCardInfo && document.Blocks[j].Text == block.Text {
					occ++
				}
			}
		}
		groupKey := fmt.Sprintf("%x#%d", sig, occ)
		active := 0
		if view.hooks.activeCodeGroupTab != nil {
			active = view.hooks.activeCodeGroupTab(groupKey)
		}
		if active < 0 || active >= len(tabs) {
			active = 0
		}
		card.kind = "codegroup"
		card.codeGroupKey = groupKey
		card.codeTabs = tabs
		card.activeTab = active
		card.label = tabs[active].Label
		card.accent = view.appearance.palette.accent
		_, contentH := card.layoutNestedMarkdown(view, canvas, style, tabs[active].BodyMarkdown, width-2*markdownCardInset)
		return markdownCardHeader + markdownCardBottom + contentH, true

	case strings.HasPrefix(block.Info, detailsCardInfo):
		rest := strings.TrimPrefix(block.Info, detailsCardInfo)
		openFlag, summary, _ := strings.Cut(rest, ":")
		defaultOpen := openFlag == "1"
		open := defaultOpen
		if view.hooks.isDetailsOpen != nil {
			open = view.hooks.isDetailsOpen(block.Start, defaultOpen)
		}
		card.kind = "details"
		card.detailsOpen = open
		card.label = summary
		if card.label == "" {
			card.label = view.localText("详情", "Details")
		}
		card.glyph = "▸"
		if open {
			card.glyph = "▾"
		}
		card.accent = view.appearance.palette.accent
		if !open {
			return markdownCardHeader + 4, true
		}
		_, contentH := card.layoutNestedMarkdown(view, canvas, style, block.Text, width-2*markdownCardInset)
		return markdownCardHeader + markdownCardBottom + contentH, true

	case block.Info == htmlTableCardInfo:
		card.kind = "htmltable"
		card.label = "HTML Table"
		card.glyph = "⊞"
		card.accent = view.appearance.palette.muted
		card.htmlGrid = parseHTMLTableGrid(block.Text, canvas, style, max(80, width-2))
		totalH := float32(0)
		for _, rh := range card.htmlGrid.rowH {
			totalH += rh
		}
		if totalH <= 0 {
			totalH = style.LineHeight + 16
		}
		return totalH + 4, true

	case strings.HasPrefix(block.Info, alignedCardInfo):
		align := strings.TrimPrefix(block.Info, alignedCardInfo)
		bodyText := block.Text
		if block.Start >= 0 && block.End <= len(view.source) && block.End > block.Start {
			raw := view.source[block.Start:block.End]
			if strings.Contains(strings.ToLower(raw), "<picture") {
				if selectedAlign, selectedBody, ok := markdownsyntax.ParseAlignedHTMLBlockForTheme(raw, view.night); ok {
					align, bodyText = selectedAlign, selectedBody
				}
			}
		}
		card.kind = "align"
		card.alignMode = align
		card.label = align
		card.glyph = "≡"
		if strings.TrimSpace(bodyText) == "" {
			card.content = nil
			return max(8, style.LineHeight*0.5), true
		}
		body, contentH := card.layoutNestedMarkdown(view, canvas, style, bodyText, width)
		for i := range card.content.blocks {
			cb := &card.content.blocks[i]
			plain := renderedPlain(body, i)
			sz := style.Size
			wt := float32(gfx.WeightRegular)
			if body.Blocks[i].Kind == markdown.Heading {
				sz, _ = markdownHeadingGeometry(body.Blocks[i].Level, view.night, style.Size)
				wt = gfx.WeightSemibold
				if body.Blocks[i].Level == 1 {
					wt = gfx.WeightBold
				}
			}
			tw := canvas.TextWidthWeight(plain, sz, wt)
			if tw > 0 && tw < width {
				if align == "right" {
					cb.centerX = max(0, width-tw)
				} else if align == "center" {
					cb.centerX = max(0, (width-tw)/2)
				}
			}
		}
		return max(style.LineHeight, contentH), true

	case strings.HasPrefix(block.Info, transcludeCardInfo):
		spec := strings.TrimPrefix(block.Info, transcludeCardInfo)
		target, section, _ := strings.Cut(spec, "\x1f")
		card.kind = "transclude"
		card.transcludeTarget = target
		card.transcludeSection = section
		card.glyph = "↗"
		card.accent = view.appearance.palette.accent
		headerLabel := target
		bodyMD := ""
		if view.hooks.resolveTransclusion != nil {
			resolvedTitle, resolvedBody, ok := view.hooks.resolveTransclusion(target, section)
			if ok {
				headerLabel = resolvedTitle
				bodyMD = resolvedBody
			} else {
				bodyMD = view.localText("_未找到嵌入目标：", "_Embed target not found: ") + target + "_"
			}
		} else {
			if section != "" {
				headerLabel = target + " › " + section
			}
			bodyMD = block.Text
		}
		card.label = headerLabel
		_, contentH := card.layoutNestedMarkdown(view, canvas, style, bodyMD, width-2*markdownCardInset)
		return markdownCardHeader + markdownCardBottom + contentH, true
	}
	return 0, false
}

func (card *markdownCardLayout) paintExtended(canvas *gfx.Canvas, view *previewView, block *previewBlock, paint components.MarkdownPaint, editing bool, appearance markdownAppearance) bool {
	showEditBtn := view != nil && view.mode == renderedMode && view.hooks.onEditCardSource != nil && !editing && card.blockEnd > card.blockStart

	switch card.kind {
	case "codegroup":
		box := ui.Rect{X: paint.X, Y: paint.Y, Width: block.width, Height: block.height}
		headerFill := appearance.palette.sidebar.Mix(appearance.palette.background, 0.35)
		canvas.RoundedBorder(box, 8, 1, appearance.palette.borderControl, appearance.palette.background)
		canvas.Clip(ui.Rect{X: box.X + 1, Y: box.Y + 1, Width: max(0, box.Width-2), Height: markdownCardHeader - 1})
		canvas.Rounded(box, 8, headerFill)
		canvas.Unclip()
		canvas.Fill(ui.Rect{X: box.X + 1, Y: box.Y + markdownCardHeader - 1, Width: max(0, box.Width-2), Height: 1}, appearance.palette.border)

		rightLimit := box.Right() - 10
		if showEditBtn {
			editRect := ui.Rect{X: box.Right() - 56, Y: box.Y + 6, Width: 46, Height: 22}
			paintCardEditSourceButton(canvas, view, card.blockIndex, editRect, view.localText("代码组 ", "Code group ")+card.label, card.blockStart, card.blockEnd, appearance, view.hooks.onEditCardSource)
			rightLimit = editRect.X - 8
		}

		curX := box.X + 10
		canvas.PushLayer(layerChromeSurface)
		for ti, tab := range card.codeTabs {
			if ti >= maxCodeGroupTabIDs {
				break
			}
			isActive := ti == card.activeTab
			tabStyle := gfx.TextStyle{Size: 12, Weight: gfx.WeightMedium, Color: appearance.palette.muted}
			if isActive {
				tabStyle.Weight = gfx.WeightSemibold
				tabStyle.Color = appearance.palette.accent
			}
			tw := min(140, max(38, canvas.TextWidthStyle(tab.Label, tabStyle)+20))
			if curX+tw > rightLimit {
				break
			}
			pillRect := ui.Rect{X: curX, Y: box.Y + 5, Width: tw, Height: 24}
			tabID := codeGroupTabID(card.blockIndex, ti)
			if isActive {
				canvas.RoundedBorder(pillRect, 5, 1, appearance.palette.accent.WithAlpha(0.35), appearance.palette.background)
				canvas.Fill(ui.Rect{X: pillRect.X + 6, Y: box.Y + markdownCardHeader - 2, Width: max(0, pillRect.Width-12), Height: 2}, appearance.palette.accent)
			} else if canvas.Hovered() == tabID {
				canvas.Rounded(pillRect, 5, appearance.palette.hover)
			}
			canvas.LabelCenter(ellipsizeStyle(canvas, tab.Label, tw-12, tabStyle), pillRect, tabStyle)
			canvas.HitWithOptions(tabID, pillRect, view.localText("切换代码标签 ", "Switch code tab ")+tab.Label, gfx.HitOptions{Role: gfx.RoleTab, Selected: isActive, SkipFocus: true})
			if canvas.Clicked(tabID) && view != nil && view.hooks.onSelectCodeGroup != nil {
				gk, nextIdx := card.codeGroupKey, ti
				canvas.AfterPaint(func() { view.hooks.onSelectCodeGroup(gk, nextIdx) })
			}
			curX += tw + 4
		}
		canvas.PopLayer()

		card.paintNestedBody(canvas, paint, editing, markdownCardInset, markdownCardHeader+4)
		return true

	case "details":
		box := ui.Rect{X: paint.X, Y: paint.Y, Width: block.width, Height: block.height}
		fill := appearance.palette.background.Mix(appearance.palette.sidebar, 0.45)
		border := appearance.palette.borderControl
		canvas.RoundedBorder(box, 8, 1, border, fill)
		toggleW := box.Width
		if showEditBtn {
			toggleW = max(40, box.Width-62)
			paintCardEditSourceButton(canvas, view, card.blockIndex, ui.Rect{X: box.Right() - 56, Y: box.Y + 6, Width: 46, Height: 22}, card.label, card.blockStart, card.blockEnd, appearance, view.hooks.onEditCardSource)
		}
		headerRect := ui.Rect{X: box.X, Y: box.Y, Width: toggleW, Height: markdownCardHeader}
		toggleID := detailsCardToggles.At(card.blockIndex)
		canvas.PushLayer(layerChromeSurface)
		if canvas.Hovered() == toggleID {
			canvas.Rounded(headerRect.Inset(gfx.All(2)), 6, appearance.palette.hover)
		}
		arrowRect := ui.Rect{X: box.X + 12, Y: box.Y + 7, Width: 20, Height: 20}
		canvas.LabelCenter(card.glyph, arrowRect, gfx.TextStyle{Size: 13, Weight: gfx.WeightBold, Color: card.accent})
		titleRect := ui.Rect{X: arrowRect.Right() + 4, Y: box.Y + 6, Width: max(0, toggleW-48), Height: 22}
		canvas.Label(ellipsizeWeight(canvas, card.label, titleRect.Width, block.inlineSize*0.95, gfx.WeightSemibold), titleRect, gfx.TextStyle{Size: block.inlineSize * 0.95, Weight: gfx.WeightSemibold, Color: appearance.palette.ink})
		canvas.HitWithOptions(toggleID, headerRect, view.localText("切换折叠块 ", "Toggle details ")+card.label, gfx.HitOptions{Role: gfx.RoleButton, Expanded: card.detailsOpen, SkipFocus: true})
		if canvas.Clicked(toggleID) && view != nil && view.hooks.onToggleDetails != nil {
			start := card.blockStart
			curOpen := card.detailsOpen
			canvas.AfterPaint(func() { view.hooks.onToggleDetails(start, !curOpen) })
		}
		canvas.PopLayer()
		if card.detailsOpen && !editing && card.content != nil {
			canvas.Fill(ui.Rect{X: box.X + 12, Y: box.Y + markdownCardHeader - 1, Width: max(0, box.Width-24), Height: 1}, appearance.palette.border)
			part := paint
			part.X += markdownCardInset
			part.Y += markdownCardHeader + 4
			part.Selection = components.MarkdownPaint{}.Selection
			card.content.Paint(canvas, part)
		}
		return true

	case "htmltable":
		grid := &card.htmlGrid
		if len(grid.rows) == 0 || len(grid.colW) == 0 {
			return true
		}
		curY := paint.Y + 2
		borderCol := appearance.tableBorder
		headerFill := appearance.palette.sidebar.Mix(appearance.palette.background, 0.5)
		for r, row := range grid.rows {
			rh := grid.rowH[r]
			curX := paint.X
			for c, cell := range row {
				cw := grid.colW[c]
				cellBox := ui.Rect{X: curX, Y: curY, Width: cw, Height: rh}
				if r == 0 {
					canvas.Fill(cellBox, headerFill)
				}
				canvas.RoundedBorder(cellBox, 0, 1, borderCol, ui.Color{})
				wt := float32(gfx.WeightRegular)
				if cell.bold {
					wt = gfx.WeightSemibold
				}
				textBox := cellBox.Inset(gfx.Insets{Left: 8, Right: 8, Top: 5, Bottom: 5})
				wrapped := canvas.WrapRows(nil, cell.text, block.inlineSize*0.94, wt, max(12, textBox.Width))
				for li, wr := range wrapped {
					lineRect := ui.Rect{X: textBox.X, Y: textBox.Y + float32(li)*block.lineHeight, Width: textBox.Width, Height: block.lineHeight}
					canvas.Label(cell.text[wr.Start:wr.End], lineRect, gfx.TextStyle{Size: block.inlineSize * 0.94, Weight: wt, Color: paint.Look.Text})
				}
				curX += cw
			}
			curY += rh
		}
		return true

	case "align":
		card.paintNestedBody(canvas, paint, editing, 0, 0)
		return true

	case "transclude":
		box := ui.Rect{X: paint.X, Y: paint.Y, Width: block.width, Height: block.height}
		fill := appearance.palette.background.Mix(card.accent, 0.045)
		border := appearance.palette.border.Mix(card.accent, 0.25)
		canvas.RoundedBorder(box, 8, 1, border, fill)
		canvas.Clip(ui.Rect{X: box.X, Y: box.Y, Width: 3.5, Height: box.Height})
		canvas.Rounded(box, 8, card.accent)
		canvas.Unclip()
		iconRect := ui.Rect{X: box.X + 12, Y: box.Y + 9, Width: 14, Height: 14}
		canvas.DrawIcon(icons.FileText, iconRect, card.accent)
		openID := transcludeCardOpens.At(card.blockIndex)
		btnW := float32(68)
		openRect := ui.Rect{X: box.Right() - btnW - 8, Y: box.Y + 5, Width: btnW, Height: 22}
		canvas.PushLayer(layerChromeSurface)
		if canvas.Hovered() == openID {
			canvas.Rounded(openRect, radiusSM, appearance.palette.hover)
		}
		canvas.LabelCenter(view.localText("打开原文 ↗", "Open source ↗"), openRect, gfx.TextStyle{Size: 11.5, Weight: gfx.WeightMedium, Color: card.accent})
		canvas.HitWithOptions(openID, openRect, view.localText("打开嵌入源笔记 ", "Open embedded note ")+card.label, gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
		if canvas.Clicked(openID) && view != nil && view.hooks.onOpenTransclusion != nil {
			tgt, sec := card.transcludeTarget, card.transcludeSection
			canvas.AfterPaint(func() { view.hooks.onOpenTransclusion(tgt, sec) })
		}
		canvas.PopLayer()
		titleRect := ui.Rect{X: iconRect.Right() + 6, Y: box.Y + 6, Width: max(0, openRect.X-iconRect.Right()-12), Height: 22}
		canvas.Label(ellipsizeWeight(canvas, card.label, titleRect.Width, 12.5, gfx.WeightSemibold), titleRect, gfx.TextStyle{Size: 12.5, Weight: gfx.WeightSemibold, Color: card.accent})
		card.paintNestedBody(canvas, paint, editing, markdownCardInset, markdownCardHeader)
		return true
	}
	return false
}

func (state *model) resolveTransclusionCard(current *workspace.Snapshot, docPath, target, section string) (title, body string, ok bool) {
	if state.session.Root == "" || strings.TrimSpace(target) == "" {
		return "", "", false
	}
	fromRel := ""
	if docPath != "" {
		if r, err := filepath.Rel(evalPathClean(state.session.Root), evalPathClean(docPath)); err == nil && filepath.IsLocal(r) {
			fromRel = filepath.ToSlash(r)
		}
	}
	resolvedRel, found := workspace.ResolveWikiLinkTarget(state.session.Root, fromRel, target)
	if !found {
		return "", "", false
	}
	fullPath := filepath.Join(state.session.Root, filepath.FromSlash(resolvedRel))
	var rawText string
	for _, tab := range state.session.Tabs {
		if tab != nil && tab.Path != "" && evalPathClean(tab.Path) == evalPathClean(fullPath) {
			rawText = tab.Text()
			break
		}
	}
	spec := "![[" + target
	if section != "" {
		spec += "#" + section
	}
	spec += "]]"
	if rawText == "" {
		if diskBytes, err := os.ReadFile(fullPath); err == nil {
			rawText = string(diskBytes)
		}
	}
	if rawText != "" {
		body = rawText
		if section != "" {
			if secBody, secOK := workspace.ExtractMarkdownSection(rawText, section); secOK {
				body = stripLeadingATXHeadingLine(secBody)
			} else {
				return "", "", false
			}
		}
		baseTitle := strings.TrimSuffix(filepath.Base(resolvedRel), filepath.Ext(resolvedRel))
		if section != "" {
			return fmt.Sprintf("%s › %s", baseTitle, section), trimPreviewLines(strings.TrimSpace(body), 28), true
		}
		return baseTitle, trimPreviewLines(strings.TrimSpace(body), 28), true
	}
	expanded := state.expandPathTransclusions(docPath, spec)
	if strings.TrimSpace(expanded) == "" || strings.TrimSpace(expanded) == spec {
		return "", "", false
	}
	var lines []string
	for line := range strings.SplitSeq(strings.ReplaceAll(expanded, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(line, "> **📄 ") {
			continue
		}
		if strings.HasPrefix(line, "> ") {
			lines = append(lines, line[2:])
		} else if line == ">" {
			lines = append(lines, "")
		} else {
			lines = append(lines, line)
		}
	}
	baseTitle := strings.TrimSuffix(filepath.Base(resolvedRel), filepath.Ext(resolvedRel))
	if section != "" {
		baseTitle += " › " + section
	}
	return baseTitle, trimPreviewLines(strings.TrimSpace(strings.Join(lines, "\n")), 28), true
}

func stripLeadingATXHeadingLine(sec string) string {
	norm := strings.ReplaceAll(sec, "\r\n", "\n")
	trimmed := strings.TrimLeft(norm, " \t\n")
	if !strings.HasPrefix(trimmed, "#") {
		return sec
	}
	if nl := strings.IndexByte(trimmed, '\n'); nl >= 0 {
		return strings.TrimSpace(trimmed[nl+1:])
	}
	return ""
}

func (state *cardViewState) isDetailsBlockOpen(docID, blockStart int, defaultOpen bool) bool {
	if state.detailsOpen == nil {
		return defaultOpen
	}
	key := fmt.Sprintf("%d:%d", docID, blockStart)
	if open, exists := state.detailsOpen[key]; exists {
		return open
	}
	return defaultOpen
}

func (cards *cardViewState) setDetailsBlockOpen(docID, blockStart int, open bool) {
	if cards.detailsOpen == nil {
		cards.detailsOpen = make(map[string]bool)
	}
	cards.detailsOpen[fmt.Sprintf("%d:%d", docID, blockStart)] = open
}

func (cards *cardViewState) activeCodeGroupTab(docID int, groupKey string) int {
	if cards.codeGroupTabs == nil {
		return 0
	}
	return cards.codeGroupTabs[fmt.Sprintf("%d:%s", docID, groupKey)]
}

func (cards *cardViewState) setActiveCodeGroupTab(docID int, groupKey string, tabIdx int) {
	if cards.codeGroupTabs == nil {
		cards.codeGroupTabs = make(map[string]int)
	}
	cards.codeGroupTabs[fmt.Sprintf("%d:%s", docID, groupKey)] = tabIdx
}

func (cards *cardViewState) pruneCodeGroupTabs(docID int, document *markdown.Document, openTabs []*session.Document) {
	if len(cards.codeGroupTabs) == 0 {
		return
	}
	openPrefixes := make(map[string]struct{}, len(openTabs)+1)
	for _, tab := range openTabs {
		if tab != nil {
			openPrefixes[strconv.Itoa(tab.ID)+":"] = struct{}{}
		}
	}
	docPrefix := strconv.Itoa(docID) + ":"
	openPrefixes[docPrefix] = struct{}{}

	var activeDocKeys map[string]struct{}
	if document != nil {
		seenText := make(map[string]int)
		for i := range document.Blocks {
			blk := &document.Blocks[i]
			if blk.Info != codeGroupCardInfo {
				continue
			}
			tabs := markdownsyntax.DecodeCodeGroupTabs(blk.Text)
			if len(tabs) == 0 {
				continue
			}
			occ := seenText[blk.Text]
			seenText[blk.Text] = occ + 1
			if activeDocKeys == nil {
				activeDocKeys = make(map[string]struct{})
			}
			activeDocKeys[fmt.Sprintf("%d:%x#%d", docID, codeGroupSignature(tabs), occ)] = struct{}{}
		}
	}
	for key := range cards.codeGroupTabs {
		if strings.HasPrefix(key, docPrefix) {
			if _, ok := activeDocKeys[key]; !ok {
				delete(cards.codeGroupTabs, key)
			}
			continue
		}
		colon := strings.IndexByte(key, ':')
		if colon < 0 {
			delete(cards.codeGroupTabs, key)
			continue
		}
		if _, ok := openPrefixes[key[:colon+1]]; !ok {
			delete(cards.codeGroupTabs, key)
		}
	}
}

func (state *model) openTranscludedTarget(target, section string) {
	state.followMarkdownLink(wikiLinkDestString(target, section))
}

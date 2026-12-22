package main

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/editorcore"
	"markstack/internal/icons"
	"markstack/internal/markdownsyntax"
	"markstack/internal/workspace"
)

func (state *model) openManuscriptBinderModal() {
	if state.session.Root == "" {
		msg := state.local("请先打开工作区文件夹再使用多章合订导出", "Open a workspace folder before compiling a multi-chapter manuscript")
		state.message = msg
		state.showToast(msg, msg)
		return
	}
	info, err := workspace.DiscoverBinderChaptersWithInfo(state.session.Root)
	if err != nil {
		state.message = err.Error()
		return
	}
	mb := &state.panels.manuscriptBinder
	if buffers := mb.collectOpenBuffers(state); len(buffers) > 0 {
		for i := range info.Chapters {
			if committed, ok := buffers[info.Chapters[i].RelSlash]; ok {
				body := markdownsyntax.StripMetadata([]byte(strings.TrimPrefix(committed, "\ufeff")))
				stats := editorcore.CountStats(string(body))
				info.Chapters[i].WordCount = stats.TotalWords
				info.Chapters[i].CJKCount = stats.CJKChars
			}
		}
	}
	state.settingsOpen = false
	mb.manifestFile = info.ManifestFile
	mb.chapters = info.Chapters
	mb.scroll = 0
	mb.status = ""
	mb.stopAudit()
	state.panels.manuscriptBinder.ensureTitle(state.session.Root, state.effectiveLocale())
	mb.open = true
	state.focusRequest = manuscriptBinderCloseID
	state.invalidator.Invalidate()
}
func (state *model) closeManuscriptBinderModal() {
	state.panels.manuscriptBinder.stopAudit()
	state.panels.manuscriptBinder.open = false
	state.panels.manuscriptBinder.titleRect = ui.Rect{}
	state.panels.manuscriptBinder.rowsRect = ui.Rect{}
	state.invalidator.Invalidate()
}
func (state *model) paintManuscriptBinderModal(canvas *gfx.Canvas, theme ui.Theme, palette colors, viewport ui.Rect) {
	mb := &state.panels.manuscriptBinder
	if !mb.open {
		mb.titleRect = ui.Rect{}
		mb.rowsRect = ui.Rect{}
		mb.auditRect = ui.Rect{}
		return
	}
	auditEnabled := state.labEnabled(labManuscriptAudit)
	if auditEnabled {
		mb.drainAudit(state)
	} else if mb.auditRunning || mb.auditHasReport || mb.auditErr != "" {
		mb.stopAudit()
	}
	local := state.local
	titleEd := state.panels.manuscriptBinder.ensureTitle(state.session.Root, state.effectiveLocale())

	canvas.PushLayer(layerManuscriptBinder)
	defer canvas.PopLayer()
	canvas.PushFocusScope(manuscriptBinderScope)
	defer func() {
		canvas.SetEscapeTarget(manuscriptBinderCloseID)
		canvas.TrapFocus(manuscriptBinderScope)
		canvas.PopFocusScope()
	}()

	w := min(float32(780), max(float32(560), viewport.Width-48))
	h := min(float32(560), max(float32(380), viewport.Height-48))
	dialog, clickedBackdrop := paintModalSurface(canvas, palette, viewport, manuscriptBinderBackdropID, local("关闭多章合订窗口", "Close manuscript binder"), true, w, h, palette.elevated)
	if clickedBackdrop {
		state.closeManuscriptBinderModal()
		return
	}

	selCount, totalWords, _, readingMins := mb.selectedStats()
	header := ui.Rect{X: dialog.X, Y: dialog.Y, Width: dialog.Width, Height: 46}
	closeRect := ui.Rect{X: dialog.Right() - 38, Y: dialog.Y + 9, Width: 28, Height: 28}
	iconButton(canvas, manuscriptBinderCloseID, icons.X, "", local("关闭", "Close"), closeRect, false, false, palette, state.closeManuscriptBinderModal)

	readLabel := local("0 分钟", "0 min")
	if totalWords > 0 {
		if readingMins <= 1 {
			readLabel = local("< 1 分钟", "< 1 min")
		} else {
			readLabel = fmt.Sprintf(local("约 %d 分钟", "~%d min"), readingMins)
		}
	}
	summaryText := fmt.Sprintf(local("%d 字", "%d words"), totalWords) + " · " + readLabel
	summaryW := min(float32(210), canvas.TextWidth(summaryText, 12)+8)
	summaryRect := ui.Rect{X: closeRect.X - 10 - summaryW, Y: header.Y + 13, Width: summaryW, Height: 20}
	canvas.Label(ellipsize(canvas, summaryText, summaryRect.Width, 12), summaryRect, gfx.TextStyle{Size: 12, Color: palette.muted})

	hdrTitle := fmt.Sprintf(local("多章成书合订导出 · 已选 %d / %d 章", "Manuscript Binder · %d / %d chapters"), selCount, len(mb.chapters))
	hdrMaxW := max(80, summaryRect.X-(header.X+18)-8)
	canvas.Label(ellipsizeWeight(canvas, hdrTitle, hdrMaxW, 14, gfx.WeightSemibold), ui.Rect{
		X: header.X + 18, Y: header.Y + 12, Width: hdrMaxW, Height: 22,
	}, gfx.TextStyle{Size: 14, Weight: gfx.WeightSemibold, Color: palette.ink})
	canvas.Fill(ui.Rect{X: dialog.X, Y: header.Bottom(), Width: dialog.Width, Height: 1}, palette.border)

	// Book title + Select All / Clear All
	barY := header.Bottom() + 10
	clearRect := ui.Rect{X: dialog.Right() - 16 - 58, Y: barY, Width: 58, Height: 26}
	selAllRect := ui.Rect{X: clearRect.X - 6 - 58, Y: barY, Width: 58, Height: 26}
	button(canvas, manuscriptBinderClearAllID, local("清空", "None"), clearRect, false, palette, func() {
		for i := range mb.chapters {
			mb.chapters[i].Included = false
		}
	})
	button(canvas, manuscriptBinderSelectAllID, local("全选", "All"), selAllRect, false, palette, func() {
		for i := range mb.chapters {
			mb.chapters[i].Included = true
		}
	})

	lblW := float32(64)
	canvas.Label(local("书稿标题", "Book Title"), ui.Rect{X: dialog.X + 18, Y: barY + 3, Width: lblW, Height: 20}, gfx.TextStyle{Size: 12, Color: palette.inkSecondary})
	mb.titleRect = ui.Rect{X: dialog.X + 18 + lblW + 6, Y: barY, Width: max(120, selAllRect.X-(dialog.X+18+lblW+6)-10), Height: 26}
	tVal := titleEd.String()
	focused := canvas.Focused() == manuscriptBinderTitleID
	inTheme := theme
	inTheme.Metrics.FontSizeM = 12
	components.PaintInput(canvas, inTheme, mb.titleRect, components.InputSnapshot{
		ID:              manuscriptBinderTitleID,
		Label:           local("书稿标题", "Book title"),
		Value:           tVal,
		Placeholder:     local("输入导出封面标题…", "Enter manuscript title…"),
		Focused:         focused,
		PlatformEditing: focused && tVal != "",
		ShowCaret:       focused && tVal == "",
	})

	// Chapter list (and optional Labs manuscript audit findings pane)
	const rowH = float32(36)
	listTop := barY + 36
	footerH := float32(74)
	availListH := max(60, dialog.Bottom()-listTop-footerH)
	showAuditPane := auditEnabled && (mb.auditHasReport || mb.auditErr != "") && availListH >= 170
	auditPaneH := float32(0)
	if showAuditPane {
		auditPaneH = min(float32(148), availListH*0.42)
	}
	chapListH := availListH
	if showAuditPane {
		chapListH = max(72, availListH-auditPaneH-8)
	}
	listBox := ui.Rect{X: dialog.X + 16, Y: listTop, Width: dialog.Width - 32, Height: chapListH}
	mb.rowsRect = listBox
	canvas.RoundedBorder(listBox, radiusMD, 1, palette.border, palette.background)

	totalH := float32(len(mb.chapters)) * rowH
	mb.extent = max(0, totalH-(listBox.Height-8))
	mb.scroll = max(0, min(mb.scroll, mb.extent))

	inner := listBox.Inset(gfx.All(4))
	canvas.Clip(inner)
	y := inner.Y - mb.scroll
	for i := range mb.chapters {
		ch := mb.chapters[i]
		row := ui.Rect{X: inner.X, Y: y, Width: inner.Width, Height: rowH}
		y += rowH
		if row.Y >= inner.Bottom() {
			break
		}
		if row.Bottom() <= inner.Y {
			continue
		}
		idx := i
		upRect := ui.Rect{X: row.Right() - 56, Y: row.Y + 6, Width: 24, Height: 24}
		dnRect := ui.Rect{X: row.Right() - 28, Y: row.Y + 6, Width: 24, Height: 24}
		iconButton(canvas, manuscriptBinderUpIDs.At(idx), icons.ArrowUp, "", local("上移章节", "Move chapter up"), upRect, false, idx == 0, palette, func() {
			if idx > 0 {
				mb.chapters[idx-1], mb.chapters[idx] = mb.chapters[idx], mb.chapters[idx-1]
			}
		})
		iconButton(canvas, manuscriptBinderDownIDs.At(idx), icons.ArrowDown, "", local("下移章节", "Move chapter down"), dnRect, false, idx+1 >= len(mb.chapters), palette, func() {
			if idx+1 < len(mb.chapters) {
				mb.chapters[idx+1], mb.chapters[idx] = mb.chapters[idx], mb.chapters[idx+1]
			}
		})

		wordBadge := fmt.Sprintf(local("%d 字", "%d words"), ch.WordCount)
		badgeW := min(float32(84), max(float32(48), canvas.TextWidth(wordBadge, 11)+8))
		badgeRect := ui.Rect{X: upRect.X - 8 - badgeW, Y: row.Y + 9, Width: badgeW, Height: 18}
		canvas.Label(ellipsize(canvas, wordBadge, badgeRect.Width, 11), badgeRect, gfx.TextStyle{Size: 11, Color: palette.muted})

		checkBox := ui.Rect{X: row.X + 8, Y: row.Y + 10, Width: 16, Height: 16}
		paintCheckboxVisual(canvas, checkBox, ch.Included, false, palette)
		textRect := ui.Rect{X: row.X + 30, Y: row.Y + 8, Width: max(60, badgeRect.X-(row.X+30)-8), Height: 20}
		caption := fmt.Sprintf("%d. %s  (%s)", idx+1, ch.Title, ch.RelSlash)
		canvas.Label(ellipsize(canvas, caption, textRect.Width, 12), textRect, gfx.TextStyle{Size: 12, Color: palette.ink})
		toggleArea := ui.Rect{X: row.X + 2, Y: row.Y + 2, Width: max(80, upRect.X-row.X-6), Height: rowH - 4}
		canvas.HitWithOptions(manuscriptBinderToggleIDs.At(idx), toggleArea, ch.Title, gfx.HitOptions{Role: gfx.RoleCheckbox, Selected: ch.Included})
		if canvas.Clicked(manuscriptBinderToggleIDs.At(idx)) {
			mb.chapters[idx].Included = !mb.chapters[idx].Included
		}
	}
	canvas.Unclip()

	statusAnchorBottom := listBox.Bottom()
	if showAuditPane {
		auditBox := ui.Rect{X: dialog.X + 16, Y: listBox.Bottom() + 8, Width: dialog.Width - 32, Height: auditPaneH}
		mb.auditRect = auditBox
		statusAnchorBottom = auditBox.Bottom()
		canvas.RoundedBorder(auditBox, radiusMD, 1, palette.border, palette.background)
		auditInner := auditBox.Inset(gfx.All(4))
		const auditRowH = float32(28)
		totalAuditH := float32(len(mb.auditReport.Findings)) * auditRowH
		mb.auditExtent = max(0, totalAuditH-auditInner.Height)
		mb.auditScroll = max(0, min(mb.auditScroll, mb.auditExtent))
		canvas.Clip(auditInner)
		if mb.auditErr != "" {
			canvas.Label(ellipsize(canvas, mb.auditErr, auditInner.Width-12, 11.5), ui.Rect{X: auditInner.X + 6, Y: auditInner.Y + 6, Width: auditInner.Width - 12, Height: 20}, gfx.TextStyle{Size: 11.5, Color: palette.accent})
		} else if len(mb.auditReport.Findings) == 0 {
			okMsg := fmt.Sprintf(local("书稿一致性审计通过：已检 %d 章，未发现异常", "Manuscript audit passed: %d chapters clean"), mb.auditReport.ChaptersScanned)
			canvas.Label(ellipsize(canvas, okMsg, auditInner.Width-12, 11.5), ui.Rect{X: auditInner.X + 6, Y: auditInner.Y + 6, Width: auditInner.Width - 12, Height: 20}, gfx.TextStyle{Size: 11.5, Color: palette.muted})
		} else {
			ay := auditInner.Y - mb.auditScroll
			for fi, finding := range mb.auditReport.Findings {
				row := ui.Rect{X: auditInner.X, Y: ay, Width: auditInner.Width, Height: auditRowH}
				ay += auditRowH
				if row.Y >= auditInner.Bottom() {
					break
				}
				if row.Bottom() <= auditInner.Y {
					continue
				}
				fCopy := finding
				lineText := fmt.Sprintf("[%s] %s:%d — %s", manuscriptAuditKindLabel(local, finding.Kind), finding.Chapter, finding.Line, finding.Detail)
				rowID := manuscriptBinderAuditRows.At(fi)
				if canvas.Hovered() == rowID {
					canvas.Rounded(row, radiusSM, palette.selected)
				}
				canvas.Label(ellipsize(canvas, lineText, row.Width-12, 11.5), ui.Rect{X: row.X + 6, Y: row.Y + 5, Width: row.Width - 12, Height: 18}, gfx.TextStyle{Size: 11.5, Color: palette.ink})
				canvas.HitWithOptions(rowID, row, lineText, gfx.HitOptions{Role: gfx.RoleButton})
				if canvas.Clicked(rowID) {
					canvas.AfterPaint(func() { mb.openAuditFinding(state, fCopy) })
				}
			}
		}
		canvas.Unclip()
	} else {
		mb.auditRect = ui.Rect{}
		mb.auditExtent = 0
	}

	// Status line
	statusY := statusAnchorBottom + 6
	statusText := mb.status
	if statusText == "" {
		statusText = local("自动识别 SUMMARY.md 编排与工作区 .bib 文献尾注", "Auto-reads SUMMARY.md order & workspace .bib citations")
	}
	canvas.Label(ellipsize(canvas, statusText, dialog.Width-36, 11), ui.Rect{X: dialog.X + 18, Y: statusY, Width: dialog.Width - 36, Height: 18}, gfx.TextStyle{Size: 11, Color: palette.muted})

	// Footer actions
	fy := statusY + 24
	busy := mb.exporting || directExports.active(state) != nil
	noSelection := selCount == 0

	saveW := float32(90)
	saveRect := ui.Rect{X: dialog.X + 16, Y: fy, Width: saveW, Height: 30}
	paintStyledButton(canvas, manuscriptBinderSaveOrderID, local("保存编排", "Save Order"), local("保存编排", "Save Order"), gfx.Icon{}, saveRect, btnSecondary, false, false, palette, func() {
		_ = mb.saveOrder(state)
	})
	if auditEnabled {
		auditW := float32(104)
		auditRect := ui.Rect{X: saveRect.Right() + 8, Y: fy, Width: auditW, Height: 30}
		paintStyledButton(canvas, manuscriptBinderAuditID, local("一致性审计", "Consistency Audit"), local("一致性审计", "Consistency Audit"), gfx.Icon{}, auditRect, btnSecondary, false, mb.auditRunning || noSelection, palette, func() {
			_ = mb.startAudit(state)
		})
	}

	docxW := float32(128)
	pdfW := float32(124)
	previewW := float32(142)
	docxRect := ui.Rect{X: dialog.Right() - 16 - docxW, Y: fy, Width: docxW, Height: 30}
	pdfRect := ui.Rect{X: docxRect.X - 8 - pdfW, Y: fy, Width: pdfW, Height: 30}
	previewRect := ui.Rect{X: pdfRect.X - 8 - previewW, Y: fy, Width: previewW, Height: 30}

	paintStyledButton(canvas, manuscriptBinderPreviewID, local("出版预览与检查…", "Publication Preview and Checks…"), local("出版预览与检查…", "Publication Preview and Checks…"), gfx.Icon{}, previewRect, btnSecondary, false, noSelection, palette, func() {
		_ = mb.openPreview(state)
	})
	paintStyledButton(canvas, manuscriptBinderExportPDFID, local("导出合订 PDF…", "Export PDF…"), local("合并所选章节并导出为带总目录的 PDF", "Compile selected chapters to PDF with TOC"), gfx.Icon{}, pdfRect, btnPrimary, false, busy || noSelection, palette, func() {
		_ = mb.startExport(state, false, nil)
	})
	paintStyledButton(canvas, manuscriptBinderExportDocID, local("导出合订 DOCX…", "Export DOCX…"), local("合并所选章节并导出为单个 DOCX", "Compile selected chapters to DOCX"), gfx.Icon{}, docxRect, btnSecondary, false, busy || noSelection, palette, func() {
		_ = mb.startExport(state, true, nil)
	})
}
func (state *model) onManuscriptBinderKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if !state.panels.manuscriptBinder.open {
		return gfx.EventResult{}, false
	}
	if event.Release {
		return gfx.EventResult{Handled: true}, true
	}
	if event.Key == gfx.KeyEscape {
		state.closeManuscriptBinderModal()
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if event.Target == manuscriptBinderTitleID {
		return gfx.EventResult{}, true
	}
	switch event.Key {
	case gfx.KeyTab, gfx.KeyEnter, gfx.KeySpace:
		return gfx.EventResult{}, true
	}
	return gfx.EventResult{Handled: true}, true
}
func (state *studioPanelsState) onManuscriptBinderScroll(event gfx.ScrollEvent) gfx.EventResult {
	mb := &state.manuscriptBinder
	if !mb.open {
		return gfx.EventResult{}
	}
	pt := ui.Point{X: event.X, Y: event.Y}
	if contains(mb.auditRect, pt) && mb.auditExtent > 0 {
		next := max(0, min(mb.auditExtent, mb.auditScroll+event.StepY(28)))
		changed := next != mb.auditScroll
		mb.auditScroll = next
		return gfx.EventResult{Handled: true, Repaint: changed}
	}
	if contains(mb.rowsRect, pt) && mb.extent > 0 {
		next := max(0, min(mb.extent, mb.scroll+event.StepY(32)))
		changed := next != mb.scroll
		mb.scroll = next
		return gfx.EventResult{Handled: true, Repaint: changed}
	}
	return gfx.EventResult{Handled: true}
}

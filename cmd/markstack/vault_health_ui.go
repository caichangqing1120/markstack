package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/workspace"
)

var (
	vaultHealthScope      = controlTree.ID(page, "vault-health-scope")
	vaultHealthBackdropID = controlTree.ID(page, "vault-health-backdrop")
	vaultHealthCloseID    = controlTree.ID(page, "vault-health-close")
	vaultHealthRescanID   = controlTree.ID(page, "vault-health-rescan")
	vaultHealthExportMHID = controlTree.ID(page, "vault-health-export-mh")
	vaultHealthFilterIDs  = controlTree.Sub(page, controlTree.Name("vault-health-filters"))
	vaultHealthRowIDs     = controlTree.Sub(page, controlTree.Name("vault-health-rows"))
)

type vaultHealthState struct {
	open         bool
	filter       string // "", "links", "orphans", "meta"
	report       workspace.VaultHealthReport
	scroll       float32
	extent       float32
	rowsRect     ui.Rect
	statusText   string
	cachedFilter string
	cachedTotal  int
	cachedIssues []workspace.VaultHealthIssue
	cachedValid  bool
}

func (state *model) openVaultHealthModal() {
	if state.session.Root == "" {
		msg := state.local("请先打开工作区文件夹再运行知识库体检", "Open a workspace folder before auditing vault health")
		state.message = msg
		state.showToast(msg, msg)
		return
	}
	state.settingsOpen = false
	state.rescanVaultHealth()
	state.panels.vaultHealth.open = true
	state.panels.vaultHealth.scroll = 0
	state.focusRequest = vaultHealthCloseID
	state.invalidator.Invalidate()
}

func (state *model) rescanVaultHealth() {
	if state.session.Root == "" {
		return
	}
	report, err := workspace.AuditVaultHealth(context.Background(), state.session.Root)
	if err != nil {
		state.panels.vaultHealth.statusText = err.Error()
		return
	}
	state.panels.vaultHealth.report = report
	state.panels.vaultHealth.cachedValid = false
	state.panels.vaultHealth.cachedIssues = nil
	state.panels.vaultHealth.statusText = ""
	state.invalidator.Invalidate()
}

func (state *model) closeVaultHealthModal() {
	state.panels.vaultHealth.open = false
	state.panels.vaultHealth.rowsRect = ui.Rect{}
	state.invalidator.Invalidate()
}

func (state *model) exportVaultRichHTMLToMarkdown() {
	if state.session.Root == "" {
		return
	}
	exported, err := workspace.ConvertWorkspaceRichHTMLToMarkdown(state.session.Root)
	if err != nil {
		state.panels.vaultHealth.statusText = err.Error()
		state.showToast(err.Error(), err.Error())
		return
	}
	state.refresh()
	state.rescanVaultHealth()
	msg := fmt.Sprintf(state.local("已无损转换 %d 个 .mh 文档为标准 .md", "Exported %d .mh files to standard .md"), len(exported))
	state.panels.vaultHealth.statusText = msg
	state.message = msg
	state.showToast(msg, msg)
}

func (state *studioPanelsState) filteredVaultHealthIssues() []workspace.VaultHealthIssue {
	vh := &state.vaultHealth
	all := vh.report.Issues
	f := vh.filter
	if f == "" {
		return all
	}
	if vh.cachedValid && vh.cachedFilter == f && vh.cachedTotal == len(all) {
		return vh.cachedIssues
	}
	out := make([]workspace.VaultHealthIssue, 0, len(all))
	for _, item := range all {
		switch f {
		case "links":
			if item.Kind == "broken_link" || item.Kind == "broken_wikilink" {
				out = append(out, item)
			}
		case "orphans":
			if item.Kind == "orphan_image" {
				out = append(out, item)
			}
		case "meta":
			if item.Kind == "frontmatter" {
				out = append(out, item)
			}
		}
	}
	vh.cachedFilter = f
	vh.cachedTotal = len(all)
	vh.cachedIssues = out
	vh.cachedValid = true
	return out
}

func (state *model) jumpToVaultHealthIssue(issue workspace.VaultHealthIssue) {
	if state.session.Root == "" {
		return
	}
	if issue.Kind == "orphan_image" {
		state.closeVaultHealthModal()
		state.openMediaManager()
		state.media.manager.orphans = true
		return
	}
	absPath := filepath.Join(state.session.Root, filepath.FromSlash(issue.File))
	state.closeVaultHealthModal()
	if state.prepareDocumentNavigation() && state.openFile(absPath) {
		if cur := state.session.Current(); cur != nil && issue.Line > 1 {
			runePos := runeOffsetForLine(cur.Text(), issue.Line)
			cur.Editor.MoveTo(runePos, false)
			state.resetDocumentView()
		}
		state.deferEditingFocus()
	}
}

func runeOffsetForLine(src string, targetLine int) int {
	if targetLine <= 1 {
		return 0
	}
	line := 1
	runeIdx := 0
	for _, ch := range src {
		if line >= targetLine {
			return runeIdx
		}
		if ch == '\n' {
			line++
		}
		runeIdx++
	}
	return runeIdx
}

func (state *model) onVaultHealthKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if !state.panels.vaultHealth.open || event.Release {
		return gfx.EventResult{}, false
	}
	if event.Key == gfx.KeyEscape {
		state.closeVaultHealthModal()
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	return gfx.EventResult{}, false
}

func (state *studioPanelsState) onVaultHealthScroll(event gfx.ScrollEvent) gfx.EventResult {
	vh := &state.vaultHealth
	if !vh.open {
		return gfx.EventResult{}
	}
	if contains(vh.rowsRect, ui.Point{X: event.X, Y: event.Y}) && vh.extent > 0 {
		next := max(0, min(vh.extent, vh.scroll+event.StepY(36)))
		changed := next != vh.scroll
		vh.scroll = next
		return gfx.EventResult{Handled: true, Repaint: changed}
	}
	return gfx.EventResult{Handled: true}
}

func (state *model) paintVaultHealthModal(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	vh := &state.panels.vaultHealth
	if !vh.open {
		vh.rowsRect = ui.Rect{}
		return
	}
	local := state.local
	canvas.PushLayer(layerVaultHealthModal)
	canvas.PushFocusScope(vaultHealthScope)
	defer func() {
		canvas.SetEscapeTarget(vaultHealthCloseID)
		canvas.TrapFocus(vaultHealthScope)
		canvas.PopFocusScope()
		canvas.PopLayer()
	}()

	panelW := min(float32(740), max(460, viewport.Width-48))
	panelH := min(float32(520), max(360, viewport.Height-48))
	panel, clickedBackdrop := paintModalSurface(canvas, palette, viewport, vaultHealthBackdropID, local("关闭知识库体检窗口", "Close vault health"), true, panelW, panelH, palette.elevated)
	if clickedBackdrop {
		state.closeVaultHealthModal()
		return
	}

	headerH := float32(50)
	canvas.Label(local("知识库健康体检与开放格式迁移", "Vault Health & Open-Format Portability"), ui.Rect{
		X: panel.X + 20, Y: panel.Y + 13, Width: panel.Width - 68, Height: 24,
	}, gfx.TextStyle{Size: palette.textSize(15), Weight: gfx.WeightSemibold, Color: palette.ink})
	iconButton(canvas, vaultHealthCloseID, icons.X, "", local("关闭", "Close"), ui.Rect{
		X: panel.Right() - 40, Y: panel.Y + 12, Width: 26, Height: 26,
	}, false, false, palette, state.closeVaultHealthModal)
	canvas.Fill(ui.Rect{X: panel.X, Y: panel.Y + headerH, Width: panel.Width, Height: 1}, palette.border)

	rep := vh.report
	summaryRect := ui.Rect{X: panel.X + 20, Y: panel.Y + headerH + 10, Width: panel.Width - 40, Height: 34}
	canvas.Rounded(summaryRect, radiusMD, palette.bar)
	summary := fmt.Sprintf(
		local("Markdown %d  ·  富文本(.mh) %d  ·  图片 %d  ·  增量缓存 %d  ·  断链 %d  ·  孤立图片 %d",
			"Markdown %d  ·  Rich(.mh) %d  ·  Images %d  ·  Cached %d  ·  Broken Links %d  ·  Orphan Images %d"),
		rep.MarkdownFiles, rep.RichHTMLFiles, rep.ImageFiles, rep.CachedNotes, rep.BrokenLinks, rep.OrphanImages,
	)
	canvas.Label(ellipsize(canvas, summary, summaryRect.Width-24, palette.textSize(11.5)), ui.Rect{
		X: summaryRect.X + 12, Y: summaryRect.Y + 8, Width: summaryRect.Width - 24, Height: 18,
	}, gfx.TextStyle{Size: palette.textSize(11.5), Weight: gfx.WeightMedium, Color: palette.inkSecondary})

	// Filter chips
	filters := []struct {
		key    string
		zh, en string
	}{
		{"", fmt.Sprintf("全部 (%d)", len(rep.Issues)), fmt.Sprintf("All (%d)", len(rep.Issues))},
		{"links", fmt.Sprintf("失效链接 (%d)", rep.BrokenLinks), fmt.Sprintf("Broken Links (%d)", rep.BrokenLinks)},
		{"orphans", fmt.Sprintf("孤立图片 (%d)", rep.OrphanImages), fmt.Sprintf("Orphans (%d)", rep.OrphanImages)},
		{"meta", fmt.Sprintf("元数据 (%d)", rep.FrontmatterIssues), fmt.Sprintf("Metadata (%d)", rep.FrontmatterIssues)},
	}
	chipY := summaryRect.Bottom() + 10
	chipX := panel.X + 20
	for i, f := range filters {
		caption := local(f.zh, f.en)
		w := max(72, canvas.TextWidthWeight(caption, palette.textSize(11.5), gfx.WeightMedium)+22)
		if chipX+w > panel.Right()-20 {
			break
		}
		rect := ui.Rect{X: chipX, Y: chipY, Width: w, Height: 26}
		fKey := f.key
		paintStyledButton(canvas, vaultHealthFilterIDs.At(i), caption, caption, gfx.Icon{}, rect, btnSecondary, vh.filter == fKey, false, palette, func() {
			vh.filter = fKey
			vh.scroll = 0
		})
		chipX += w + 8
	}

	footerH := float32(54)
	listTop := chipY + 34
	listBottom := panel.Bottom() - footerH - 8
	vh.rowsRect = ui.Rect{X: panel.X + 20, Y: listTop, Width: panel.Width - 40, Height: max(40, listBottom-listTop)}
	canvas.RoundedBorder(vh.rowsRect, radiusMD, 1, palette.border, palette.background)

	issues := state.panels.filteredVaultHealthIssues()
	const rowH = float32(44)
	totalH := float32(len(issues)) * rowH
	vh.extent = max(0, totalH-vh.rowsRect.Height)
	vh.scroll = min(vh.scroll, vh.extent)

	canvas.Clip(vh.rowsRect)
	if len(issues) == 0 {
		okLabel := local("当前筛选下无异常问题，知识库链接与资源完整健康", "No issues found — all links and assets look healthy")
		canvas.LabelCenter(okLabel, vh.rowsRect, gfx.TextStyle{Size: palette.textSize(12.5), Color: palette.muted})
	} else {
		startIdx := max(0, int(vh.scroll/rowH))
		for idx := startIdx; idx < len(issues); idx++ {
			issue := issues[idx]
			ry := vh.rowsRect.Y + float32(idx)*rowH - vh.scroll
			if ry+rowH < vh.rowsRect.Y {
				continue
			}
			if ry > vh.rowsRect.Bottom() {
				break
			}
			row := ui.Rect{X: vh.rowsRect.X + 4, Y: ry + 2, Width: vh.rowsRect.Width - 8, Height: rowH - 4}
			id := vaultHealthRowIDs.At(idx)
			if canvas.Hovered() == id {
				canvas.Rounded(row, radiusSM, palette.hover)
			}
			loc := issue.File
			if issue.Line > 0 {
				loc = fmt.Sprintf("%s:%d", issue.File, issue.Line)
			}
			badgeColor := palette.accent
			if strings.HasPrefix(issue.Kind, "broken_") {
				badgeColor = palette.danger
			}
			canvas.Label(ellipsizeWeight(canvas, loc, row.Width*0.42, palette.textSize(12), gfx.WeightMedium), ui.Rect{
				X: row.X + 10, Y: row.Y + 4, Width: row.Width * 0.42, Height: 18,
			}, gfx.TextStyle{Size: palette.textSize(12), Weight: gfx.WeightMedium, Color: badgeColor})
			canvas.Label(ellipsize(canvas, issue.Detail, row.Width*0.54, palette.textSize(11.5)), ui.Rect{
				X: row.X + row.Width*0.44, Y: row.Y + 4, Width: row.Width*0.54 - 10, Height: 18,
			}, gfx.TextStyle{Size: palette.textSize(11.5), Color: palette.ink})
			hint := local("点击定位到对应位置", "Click to locate")
			canvas.Label(hint, ui.Rect{X: row.X + 10, Y: row.Y + 22, Width: row.Width - 20, Height: 15}, gfx.TextStyle{
				Size: palette.textSize(10.5), Color: palette.muted,
			})
			issCopy := issue
			canvas.HitWithOptions(id, row, loc+" "+issue.Detail, gfx.HitOptions{Role: gfx.RoleButton})
			if canvas.Clicked(id) {
				state.jumpToVaultHealthIssue(issCopy)
			}
		}
	}
	canvas.Unclip()

	footerY := panel.Bottom() - footerH
	canvas.Fill(ui.Rect{X: panel.X, Y: footerY, Width: panel.Width, Height: 1}, palette.border)
	btnY := footerY + (footerH-32)/2

	if vh.statusText != "" {
		canvas.Label(ellipsize(canvas, vh.statusText, max(60, panel.Width-370), palette.textSize(11.5)), ui.Rect{
			X: panel.X + 20, Y: btnY + 6, Width: max(60, panel.Width-370), Height: 20,
		}, gfx.TextStyle{Size: palette.textSize(11.5), Color: palette.inkSecondary})
	}

	exportW := float32(156)
	rescanW := float32(92)
	closeW := float32(76)
	paintStyledButton(canvas, vaultHealthExportMHID, local("批量导出 .mh → .md", "Export .mh → .md"), local("将工作区内所有 .mh 富文本文档无损导出为标准 Markdown", "Convert all .mh rich HTML files to standard Markdown"), gfx.Icon{}, ui.Rect{
		X: panel.Right() - closeW - rescanW - exportW - 36, Y: btnY, Width: exportW, Height: 32,
	}, btnSecondary, false, rep.RichHTMLFiles == 0, palette, state.exportVaultRichHTMLToMarkdown)
	paintStyledButton(canvas, vaultHealthRescanID, local("重新扫描", "Rescan"), local("重新扫描工作区健康状态", "Rescan workspace health"), gfx.Icon{}, ui.Rect{
		X: panel.Right() - closeW - rescanW - 28, Y: btnY, Width: rescanW, Height: 32,
	}, btnSecondary, false, false, palette, state.rescanVaultHealth)
	paintStyledButton(canvas, vaultHealthCloseID, local("完成", "Done"), local("关闭窗口", "Close"), gfx.Icon{}, ui.Rect{
		X: panel.Right() - closeW - 20, Y: btnY, Width: closeW, Height: 32,
	}, btnPrimary, false, false, palette, state.closeVaultHealthModal)
}

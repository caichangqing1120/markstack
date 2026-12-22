package main

import (
	"errors"
	"fmt"
	"runtime"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"

	"markstack/internal/buildinfo"
	"markstack/internal/icons"
	"markstack/internal/session"
	"markstack/internal/updatecoord"
	"markstack/internal/updater"
)

func shortCommitHash(commit string) string {
	commit = strings.TrimSpace(commit)
	if commit == "" || commit == "development" {
		return "dev"
	}
	if len(commit) > 10 {
		return commit[:8]
	}
	return commit
}

func shortVivaVersion(version string) string {
	version = strings.TrimSpace(version)
	if version == "" || version == "unknown" {
		return "unknown"
	}
	if idx := strings.Index(version, "-0."); idx > 0 {
		return version[:idx] + "-dev"
	}
	return version
}

func (state *model) activeOfferHighlights(maxItems int) []string {
	if state.updates.offer == nil || state.updates.offer.Notes == "" {
		return nil
	}
	preferEn := !state.effectiveLocale().Chinese()
	return updater.ExtractReleaseHighlights(state.updates.offer.Notes, preferEn, maxItems)
}

func (state *model) onUpdatePromptScroll(event gfx.ScrollEvent) gfx.EventResult {
	panel := &state.updates
	if !panel.prompt || state.session.Pending() != nil || panel.installing {
		return gfx.EventResult{}
	}
	if contains(panel.notesRect, ui.Point{X: event.X, Y: event.Y}) && panel.notesExtent > 0 {
		next := max(0, min(panel.notesExtent, panel.notesScroll+event.StepY(24)))
		changed := next != panel.notesScroll
		panel.notesScroll = next
		return gfx.EventResult{Handled: true, Repaint: changed}
	}
	return gfx.EventResult{Handled: true}
}

func (state *model) paintUpdatePrompt(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	panel := &state.updates
	if !panel.prompt || state.session.Pending() != nil || panel.installing || panel.offer == nil {
		panel.notesRect = ui.Rect{}
		return
	}
	local := state.local
	canvas.PushLayer(layerUpdatePrompt)
	canvas.PushFocusScope(updatePromptScope)
	defer func() {
		canvas.SetInitialFocus(updateLaterID)
		canvas.SetEscapeTarget(updateLaterID)
		canvas.TrapFocus(updatePromptScope)
		canvas.PopFocusScope()
		canvas.PopLayer()
	}()

	highlights := state.activeOfferHighlights(12)
	width := min(float32(488), viewport.Width-40)
	height := float32(196)
	if len(highlights) > 0 {
		height = min(float32(384), max(260, viewport.Height-56))
	}

	box, dismissed := paintModalSurface(canvas, palette, viewport, updatePromptBackID, local("稍后安装", "Install later"), true, width, height, palette.elevated)
	if dismissed {
		state.updates.dismissUpdatePrompt()
		return
	}

	canvas.Label(local("更新已准备好", "Update ready to install"), ui.Rect{
		X: box.X + 24, Y: box.Y + 20, Width: width - 48, Height: 26,
	}, gfx.TextStyle{Size: state.preferences.UISize(16), Weight: gfx.WeightSemibold, Color: palette.ink})

	promptSrc := updatecoord.EffectiveUpdateSource(state.preferences.UpdateSource, !state.effectiveLocale().Chinese())
	promptFallback := false
	if panel.prepared != nil && panel.prepared.SourceUsed != "" {
		promptSrc = panel.prepared.SourceUsed
		promptFallback = panel.prepared.FallbackUsed
	} else if panel.offer.SourceUsed != "" {
		promptSrc = panel.offer.SourceUsed
		promptFallback = panel.offer.FallbackUsed
	}
	_, shortPromptSrc := updatecoord.UpdateSourceLabels(promptSrc, local)
	if promptFallback {
		shortPromptSrc += local("（自动回退）", " (fallback)")
	}
	verLine := local("版本 ", "Version ") + panel.offer.Version + " · " + updatecoord.SelectedUpdateChannel(state.preferences.UpdateChannel, buildinfo.Channel) + " · " + shortPromptSrc
	verW := canvas.TextWidthWeight(verLine, state.preferences.UISize(12), gfx.WeightMedium)
	canvas.Label(verLine, ui.Rect{
		X: box.X + 24, Y: box.Y + 50, Width: min(width-48, verW+8), Height: 22,
	}, gfx.TextStyle{Size: state.preferences.UISize(12), Weight: gfx.WeightMedium, Color: palette.inkSecondary})

	if panel.offer.PatchSize > 0 {
		deltaText := local("增量补丁 ", "Delta ") + updateSize(panel.offer.PatchSize)
		deltaW := canvas.TextWidthWeight(deltaText, state.preferences.UISize(10.5), gfx.WeightMedium) + 14
		pillX := box.X + 24 + verW + 10
		if pillX+deltaW <= box.Right()-24 {
			pill := ui.Rect{X: pillX, Y: box.Y + 52, Width: deltaW, Height: 18}
			canvas.Rounded(pill, radiusSM, palette.selected)
			canvas.LabelCenter(deltaText, pill, gfx.TextStyle{Size: state.preferences.UISize(10.5), Weight: gfx.WeightMedium, Color: palette.accent})
		}
	}

	btnY := box.Bottom() - 52
	msgY := btnY - 28
	if len(highlights) > 0 {
		notesHeaderY := box.Y + 78
		canvas.Label(local("本次更新内容", "What's new"), ui.Rect{
			X: box.X + 24, Y: notesHeaderY, Width: width - 150, Height: 18,
		}, gfx.TextStyle{Size: state.preferences.UISize(11.5), Weight: gfx.WeightSemibold, Color: palette.inkSecondary})

		if panel.offer.NotesURL != "" {
			linkLabel := local("完整说明 ↗", "Full notes ↗")
			linkW := canvas.TextWidthWeight(linkLabel, state.preferences.UISize(11), gfx.WeightMedium) + 12
			linkRect := ui.Rect{X: box.Right() - 24 - linkW, Y: notesHeaderY - 2, Width: linkW, Height: 22}
			if canvas.Hovered() == updateNotesLinkID {
				canvas.Rounded(linkRect, radiusSM, palette.hover)
			}
			canvas.LabelCenter(linkLabel, linkRect, gfx.TextStyle{Size: state.preferences.UISize(11), Weight: gfx.WeightMedium, Color: palette.accent})
			canvas.HitWithOptions(updateNotesLinkID, linkRect, linkLabel, gfx.HitOptions{Role: gfx.RoleButton})
			if canvas.Clicked(updateNotesLinkID) {
				_ = vivaapp.OpenURL(panel.offer.NotesURL)
			}
		}

		notesTop := notesHeaderY + 22
		notesH := max(56, msgY-notesTop-10)
		notesBox := ui.Rect{X: box.X + 24, Y: notesTop, Width: width - 48, Height: notesH}
		panel.notesRect = notesBox
		canvas.RoundedBorder(notesBox, radiusMD, 1, palette.border, palette.bar)

		innerW := max(80, notesBox.Width-24)
		fontSize := state.preferences.UISize(11.5)
		lineH := state.preferences.UISize(17.5)

		type wrappedBullet struct {
			item string
			rows []gfx.TextRow
		}
		wrapped := make([]wrappedBullet, 0, len(highlights))
		totalH := float32(12)
		for _, item := range highlights {
			rows := canvas.WrapRows(nil, item, fontSize, gfx.WeightRegular, innerW-14)
			if len(rows) == 0 {
				continue
			}
			wrapped = append(wrapped, wrappedBullet{item: item, rows: rows})
			totalH += float32(len(rows))*lineH + 5
		}
		panel.notesExtent = max(0, totalH-notesBox.Height)
		panel.notesScroll = min(panel.notesScroll, panel.notesExtent)

		canvas.Clip(notesBox.Inset(gfx.All(2)))
		curY := notesBox.Y + 8 - panel.notesScroll
		for _, wb := range wrapped {
			canvas.Label("•", ui.Rect{X: notesBox.X + 10, Y: curY, Width: 12, Height: lineH}, gfx.TextStyle{
				Size: fontSize, Weight: gfx.WeightSemibold, Color: palette.accent,
			})
			for _, r := range wb.rows {
				if curY+lineH >= notesBox.Y && curY <= notesBox.Bottom() {
					canvas.Label(wb.item[r.Start:r.End], ui.Rect{
						X: notesBox.X + 22, Y: curY, Width: innerW - 12, Height: lineH,
					}, gfx.TextStyle{Size: fontSize, Color: palette.ink})
				}
				curY += lineH
			}
			curY += 5
		}
		canvas.Unclip()
	} else {
		panel.notesRect = ui.Rect{}
		msgY = box.Y + 82
	}

	message := local("保存未完成的文档后安装并重启。", "Save your open documents before installing and restarting.")
	canvas.Label(message, ui.Rect{X: box.X + 24, Y: msgY, Width: width - 48, Height: 20}, gfx.TextStyle{
		Size: state.preferences.UISize(12), Color: palette.muted,
	})
	paintStyledButton(canvas, updateLaterID, local("稍后", "Later"), "", gfx.Icon{}, ui.Rect{
		X: box.X + width - 256, Y: btnY, Width: 96, Height: 32,
	}, btnSecondary, false, false, palette, state.updates.dismissUpdatePrompt)
	paintStyledButton(canvas, updateConfirmID, local("保存并安装", "Save and install"), "", gfx.Icon{}, ui.Rect{
		X: box.X + width - 150, Y: btnY, Width: 126, Height: 32,
	}, btnPrimary, false, false, palette, func() { state.updates.confirmAutomatic(state.requestUpdateInstall) })
}

func (view settingsView) aboutUpdateNotesPreviewH() float32 {
	items := view.state.activeOfferHighlights(5)
	if len(items) == 0 {
		return 0
	}
	return view.palette.scaled(float32(len(items))*20 + 34)
}

func (view settingsView) paintAbout(bounds ui.Rect) {
	state := view.state
	panel := &state.updates
	local := state.local

	// 1. Unified Literary Colophon Signature Folio
	colophon := ui.Rect{X: bounds.X, Y: bounds.Y, Width: bounds.Width, Height: view.aboutColophonH()}
	view.canvas.Elevate(colophon, radiusCard, gfx.ShadowXS)
	view.canvas.RoundedBorder(colophon, radiusCard, 1, view.palette.border, view.palette.elevated)

	upperH := view.palette.scaled(84)
	badge := ui.Rect{X: colophon.X + settingsInset, Y: colophon.Y + (upperH-46)/2, Width: 46, Height: 46}
	view.canvas.Elevate(badge, radiusLG, gfx.ShadowXS)
	view.canvas.Rounded(badge, radiusLG, view.palette.primaryFill)
	view.canvas.DrawIcon(icons.MarkstackMark, badge.Inset(gfx.All(10)), view.palette.primaryInk)

	copyLabel, copyIcon := local("复制诊断信息", "Copy diagnostics"), icons.Copy
	if panel.copied {
		copyLabel, copyIcon = local("已复制", "Copied"), icons.Check
	}
	copyBtnW := float32(132)
	copyRect := ui.Rect{X: colophon.X + colophon.Width - settingsInset - copyBtnW, Y: colophon.Y + (upperH-view.btnH())/2, Width: copyBtnW, Height: view.btnH()}
	view.buttonVariant(copyDiagnosticsID, copyLabel, copyIcon, copyRect, btnSecondary, !panel.installing, state.copyDiagnostics)

	textX := badge.X + badge.Width + 16
	textW := max(0, copyRect.X-textX-14)
	titleTop := colophon.Y + (upperH-view.palette.scaled(42))/2
	verText := "v" + strings.TrimPrefix(buildinfo.Version, "v") + " · " + buildinfo.Channel
	titleStr := "墨栈 MarkStack"
	titleW := min(textW, view.canvas.TextWidthWeight(titleStr, state.preferences.UISize(16.5), gfx.WeightSemibold)+2)
	view.label(titleStr, ui.Rect{X: textX, Y: titleTop, Width: titleW, Height: view.palette.scaled(22)}, 16.5, gfx.WeightSemibold, view.palette.ink)
	verSize := state.preferences.UISize(11)
	verStyle := gfx.TextStyle{Size: verSize, Weight: gfx.WeightSemibold, Color: view.palette.inkSecondary, Mono: true}
	verX := textX + titleW + 10
	if availVer := textX + textW - verX; availVer > 40 {
		verW := min(availVer, view.canvas.TextWidthStyle(verText, verStyle)+18)
		verPill := ui.Rect{X: verX, Y: titleTop + view.palette.scaled(2), Width: verW, Height: view.palette.scaled(19)}
		view.canvas.RoundedBorder(verPill, radiusPill, 1, view.palette.border, view.palette.bar)
		view.canvas.LabelCenter(ellipsizeStyle(view.canvas, verText, verW-8, verStyle), verPill, verStyle)
	}
	view.label(local("本地优先、原文无损的跨平台 Markdown 写作工作室", "Local-first, lossless cross-platform Markdown writing studio"), ui.Rect{X: textX, Y: titleTop + view.palette.scaled(24), Width: textW, Height: view.palette.scaled(18)}, 12, gfx.WeightRegular, view.palette.muted)

	divY := colophon.Y + upperH
	view.canvas.Fill(ui.Rect{X: colophon.X + settingsInset, Y: divY, Width: colophon.Width - 2*settingsInset, Height: 1}, view.palette.border)

	stripY := divY + 1
	stripH := colophon.Y + colophon.Height - stripY
	innerX := colophon.X + settingsInset
	innerW := max(80, colophon.Width-2*settingsInset)
	weights := [4]float32{0.18, 0.24, 0.16, 0.42}
	cols := [...]struct {
		label, val string
	}{
		{local("发行版本", "Edition"), "v" + strings.TrimPrefix(buildinfo.Version, "v")},
		{local("运行平台", "Platform"), runtime.GOOS + " / " + runtime.GOARCH},
		{local("修订构建", "Build"), shortCommitHash(buildinfo.Commit)},
		{local("排版引擎", "Engine"), runtime.Version() + " · Viva " + shortVivaVersion(buildinfo.VivaVersion())},
	}
	cx := innerX
	for idx, col := range cols {
		colW := innerW * weights[idx]
		if idx > 0 {
			view.canvas.Fill(ui.Rect{X: cx, Y: stripY + (stripH-26)/2, Width: 1, Height: 26}, view.palette.border)
		}
		padLeft := float32(0)
		if idx > 0 {
			padLeft = 14
		}
		cellW := max(30, colW-padLeft-10)
		cellTop := stripY + (stripH-view.palette.scaled(34))/2
		view.label(col.label, ui.Rect{X: cx + padLeft, Y: cellTop, Width: cellW, Height: view.palette.scaled(14)}, 10.5, gfx.WeightMedium, view.palette.muted)
		valStyle := gfx.TextStyle{Size: state.preferences.UISize(12), Weight: gfx.WeightSemibold, Color: view.palette.ink, Mono: true}
		view.canvas.Label(ellipsizeStyle(view.canvas, col.val, cellW, valStyle), ui.Rect{X: cx + padLeft, Y: cellTop + view.palette.scaled(16), Width: cellW, Height: view.palette.scaled(18)}, valStyle)
		cx += colW
	}
	bounds.Y += view.aboutColophonH() + view.groupGap()

	// 2. Software Updates Card (with inline release notes preview & delta-only badge)
	rowH, subRowH, statusH := view.rowH(), view.subRowH(), view.aboutUpdateStatusH()
	notesPreviewH := view.aboutUpdateNotesPreviewH()
	card := view.groupSized(bounds, local("增量更新", "Software updates"), 3*rowH+subRowH+statusH+notesPreviewH)
	y := card.Y
	autoCheck := local("启动时检查更新", "Check on startup")
	if view.switchControl(autoCheckUpdatesID, view.rowAt(card, y, rowH, false, autoCheck, "", 48), autoCheck, state.preferences.AutoCheckUpdates, !panel.installing) {
		view.change(func(next *session.Preferences) { next.AutoCheckUpdates = !next.AutoCheckUpdates })
	}
	y += rowH
	autoUpdate := local("自动下载更新", "Automatic updates")
	if view.switchControl(autoUpdateID, view.rowAt(card, y, subRowH, true, autoUpdate, local("在后台静默下载，就绪后提醒安装", "Download updates in the background and prompt to install"), 48), autoUpdate, state.preferences.AutoUpdate, !panel.installing) {
		view.change(func(next *session.Preferences) { next.AutoUpdate = !next.AutoUpdate })
	}
	y += subRowH
	view.segments(view.rowAt(card, y, rowH, true, local("更新通道", "Update channel"), "", settingsShortControl), updatecoord.SelectedUpdateChannel(state.preferences.UpdateChannel, buildinfo.Channel), []settingOption{
		{updateStableID, "stable", local("正式版", "Stable"), local("使用正式版更新", "Use stable updates")},
		{updateBetaID, "beta", "Beta", local("使用 Beta 更新", "Use beta updates")},
	}, !panel.busy() && panel.refreshCancel == nil, func(value string) {
		view.change(func(next *session.Preferences) { next.UpdateChannel = value })
	})
	y += rowH
	view.segments(view.rowAt(card, y, rowH, true, local("下载源", "Download source"), "", 216), updatecoord.EffectiveUpdateSource(state.preferences.UpdateSource, !state.effectiveLocale().Chinese()), []settingOption{
		{updateSourceCNBID, updater.SourceCNB, local("CNB 国内源", "CNB Mirror"), local("优先走 CNB 国内镜像，失败自动回退 GitHub", "Prefer CNB mirror; auto-fallback to GitHub")},
		{updateSourceGitHubID, updater.SourceGitHub, local("GitHub 官方", "GitHub"), local("优先走 GitHub 官方源，失败自动回退 CNB", "Prefer GitHub; auto-fallback to CNB")},
	}, !panel.busy(), func(value string) {
		view.change(func(next *session.Preferences) { next.UpdateSource = value })
	})
	y += rowH

	statusRow := view.cardRowAt(card, y, statusH, true)
	hasError := panel.err != nil && !errors.Is(panel.err, updater.ErrNotConfigured)
	hasAction := panel.cancel != nil || panel.prepared != nil || panel.offer != nil
	actionBtnW := float32(110)
	if hasAction {
		actionBtnW = 114
	}
	secondaryW := float32(0)
	if hasAction && panel.cancel == nil {
		secondaryW = 74
	}
	rightReserve := actionBtnW + 12
	if secondaryW > 0 {
		rightReserve += secondaryW + 8
	}

	if hasError {
		bannerRect := ui.Rect{X: statusRow.X, Y: statusRow.Y + 10, Width: statusRow.Width, Height: statusRow.Height - 20}
		view.canvas.RoundedBorder(bannerRect, radiusMD, 1, view.palette.elevated.Mix(view.palette.danger, 0.35), view.palette.elevated.Mix(view.palette.danger, 0.09))
		retryW := float32(96)
		retryRect := ui.Rect{X: bannerRect.X + bannerRect.Width - retryW - 10, Y: bannerRect.Y + (bannerRect.Height-view.btnH())/2, Width: retryW, Height: view.btnH()}
		if panel.prepared != nil {
			view.buttonVariant(installUpdateID, local("重试安装", "Retry install"), icons.RefreshCw, retryRect, btnPrimary, !panel.busy() && panel.quit != nil, state.requestUpdateInstall)
		} else if panel.offer != nil {
			view.buttonVariant(downloadUpdateID, local("重试", "Retry"), icons.RefreshCw, retryRect, btnSecondary, !panel.busy() && panel.service != nil, func() {
				state.updates.startDownload(&state.preferences, &state.chrome.locale, state.runtime.delivery.Post, state.invalidator.Invalidate)
			})
		} else {
			view.buttonVariant(checkUpdatesID, local("重试", "Retry"), icons.RefreshCw, retryRect, btnSecondary, !panel.busy() && panel.service != nil, state.startUpdateCheck)
		}
		view.canvas.DrawIcon(icons.TriangleAlert, ui.Rect{X: bannerRect.X + 12, Y: bannerRect.Y + (bannerRect.Height-16)/2, Width: 16, Height: 16}, view.palette.danger)
		errTitle, errDetail := state.updateErrorSummary()
		msgX := bannerRect.X + 36
		msgW := max(0, retryRect.X-msgX-10)
		if errDetail != "" {
			top := bannerRect.Y + (bannerRect.Height-view.palette.scaled(32))/2
			view.label(errTitle, ui.Rect{X: msgX, Y: top, Width: msgW, Height: view.palette.scaled(17)}, 12, gfx.WeightSemibold, view.palette.danger)
			view.label(errDetail, ui.Rect{X: msgX, Y: top + view.palette.scaled(17), Width: msgW, Height: view.palette.scaled(15)}, 11, gfx.WeightRegular, view.palette.inkSecondary)
		} else {
			view.label(errTitle, ui.Rect{X: msgX, Y: bannerRect.Y, Width: msgW, Height: bannerRect.Height}, 12, gfx.WeightSemibold, view.palette.danger)
		}
	} else {
		leftW := max(0, statusRow.Width-rightReserve)
		btnY := statusRow.Y + (statusRow.Height-view.btnH())/2
		switch {
		case panel.phase == updateDownloading:
			top := statusRow.Y + (statusRow.Height-view.palette.scaled(36))/2
			view.label(state.updateStatusText(), ui.Rect{X: statusRow.X, Y: top, Width: leftW, Height: view.palette.scaled(18)}, 12, gfx.WeightMedium, view.palette.ink)
			track := ui.Rect{X: statusRow.X, Y: top + view.palette.scaled(24), Width: max(0, leftW-44), Height: 6}
			view.canvas.Rounded(track, 3, view.palette.well)
			if panel.progress.Total > 0 {
				fraction := min(float32(1), max(float32(0), float32(panel.progress.Done)/float32(panel.progress.Total)))
				fill := track
				fill.Width *= fraction
				view.canvas.Rounded(fill, 3, view.palette.accentFill)
				view.value(ui.Rect{X: statusRow.X + leftW - 40, Y: top + view.palette.scaled(17), Width: 40, Height: 18}, fmt.Sprintf("%.0f%%", fraction*100))
			}
		case panel.offer != nil:
			offer := panel.offer
			if offer.PatchSize > 0 {
				top := statusRow.Y + (statusRow.Height-view.palette.scaled(40))/2
				view.label(state.updateStatusText(), ui.Rect{X: statusRow.X, Y: top, Width: leftW, Height: view.palette.scaled(18)}, 12, gfx.WeightSemibold, view.palette.ink)
				badgeText := local("增量补丁 ", "Delta ") + updateSize(offer.PatchSize)
				badgeW := min(leftW, view.canvas.TextWidthWeight(badgeText, state.preferences.UISize(11), gfx.WeightMedium)+18)
				rect := ui.Rect{X: statusRow.X, Y: top + view.palette.scaled(21), Width: badgeW, Height: view.palette.scaled(18)}
				view.canvas.Rounded(rect, radiusSM, view.palette.selected)
				view.label(badgeText, rect.Inset(gfx.Insets{Left: 7, Right: 7}), 11, gfx.WeightMedium, view.palette.accent)
			} else {
				view.label(state.updateStatusText(), ui.Rect{X: statusRow.X, Y: statusRow.Y, Width: leftW, Height: statusRow.Height}, 12, gfx.WeightSemibold, view.palette.ink)
			}
		default:
			msgX := statusRow.X
			if panel.phase == updateCurrent {
				view.canvas.DrawIcon(icons.CircleCheck, ui.Rect{X: statusRow.X, Y: statusRow.Y + (statusRow.Height-15)/2, Width: 15, Height: 15}, view.palette.success)
				msgX += 21
			}
			view.label(state.updateStatusText(), ui.Rect{X: msgX, Y: statusRow.Y, Width: max(0, statusRow.X+leftW-msgX), Height: statusRow.Height}, 12, gfx.WeightMedium, view.palette.inkSecondary)
		}

		actionRect := ui.Rect{X: statusRow.X + statusRow.Width - actionBtnW, Y: btnY, Width: actionBtnW, Height: view.btnH()}
		if secondaryW > 0 {
			recheckRect := ui.Rect{X: actionRect.X - secondaryW - 8, Y: btnY, Width: secondaryW, Height: view.btnH()}
			view.button(checkUpdatesID, local("重新检查", "Recheck"), recheckRect, false, !panel.busy() && panel.service != nil, state.startUpdateCheck)
		}
		switch {
		case panel.cancel != nil:
			view.button(cancelUpdateID, local("取消", "Cancel"), actionRect, false, true, panel.cancel)
		case panel.prepared != nil:
			view.button(installUpdateID, local("安装并重启", "Install & restart"), actionRect, true, !panel.busy() && panel.quit != nil, state.requestUpdateInstall)
		case panel.offer != nil:
			view.button(downloadUpdateID, local("下载更新", "Download"), actionRect, true, !panel.busy(), func() {
				state.updates.startDownload(&state.preferences, &state.chrome.locale, state.runtime.delivery.Post, state.invalidator.Invalidate)
			})
		default:
			view.button(checkUpdatesID, local("检查更新", "Check updates"), actionRect, true, !panel.busy() && panel.service != nil, state.startUpdateCheck)
		}
	}

	if notesPreviewH > 0 {
		items := state.activeOfferHighlights(5)
		notesArea := ui.Rect{
			X:      card.X + settingsInset,
			Y:      y + statusH + 2,
			Width:  card.Width - 2*settingsInset,
			Height: notesPreviewH - 12,
		}
		view.canvas.RoundedBorder(notesArea, radiusMD, 1, view.palette.border, view.palette.bar)
		ny := notesArea.Y + 6
		view.label(local("版本更新内容", "Release highlights"), ui.Rect{
			X: notesArea.X + 12, Y: ny, Width: notesArea.Width - 24, Height: view.palette.scaled(16),
		}, 11, gfx.WeightSemibold, view.palette.inkSecondary)
		ny += view.palette.scaled(18)
		itemH := view.palette.scaled(19)
		for _, item := range items {
			line := "• " + item
			view.label(ellipsize(view.canvas, line, notesArea.Width-24, state.preferences.UISize(11.5)), ui.Rect{
				X: notesArea.X + 12, Y: ny, Width: notesArea.Width - 24, Height: itemH,
			}, 11.5, gfx.WeightRegular, view.palette.ink)
			ny += itemH
		}
	}

	bounds.Y += view.headingH() + 3*rowH + subRowH + statusH + notesPreviewH + view.groupGap()
	paintReleaseHistory(view, bounds)
	bounds.Y += releaseHistoryHeight(view) + view.groupGap()

	// 3. Open Source & Feedback Two-Column Brand Icon Card Grid
	linksCard := view.groupSized(bounds, local("开源与反馈", "Open Source & Feedback"), view.aboutLinksH())
	colGap, rowGap := float32(12), float32(12)
	tileW := max(80, (linksCard.Width-2*settingsInset-colGap)/2)
	tileH := max(48, (linksCard.Height-28-rowGap)/2)
	tileFillBase := ui.RGB(241, 242, 244)
	whiteBadge := ui.RGB(255, 255, 255)
	if state.dark {
		tileFillBase = ui.RGB(38, 40, 47)
		whiteBadge = ui.RGB(245, 246, 248)
	}

	type aboutTile struct {
		id              gfx.ID
		label, sub, url string
		badgeKind       string
		run             func()
	}
	tiles := []aboutTile{
		{projectRepoID, local("开源仓库", "GitHub Repository"), local("源码、路线图与贡献指南", "Source code, roadmap & contributions"), projectURL, "github", nil},
		{projectIssuesID, local("问题反馈", "Issues & Ideas"), local("报告问题或提交功能建议", "Report issues or share feature ideas"), projectURL + "/issues", "feedback", nil},
		{projectVivaID, "Viva", local("跨平台原生 GPU 界面引擎", "Cross-platform native GPU UI engine"), "https://github.com/vivaui/viva", "viva", nil},
		{exportDiagnosticsAboutID, local("导出诊断报告", "Export Diagnostic Report"), local("生成纯本地脱敏诊断文件", "Save redacted local diagnostic report"), "", "diag", func() {
			state.cmdReg().execute(cmdIDHelpDiagnostics)
		}},
	}
	for index, link := range tiles {
		col, row := index%2, index/2
		cardRect := ui.Rect{
			X:     linksCard.X + settingsInset + float32(col)*(tileW+colGap),
			Y:     linksCard.Y + 14 + float32(row)*(tileH+rowGap),
			Width: tileW, Height: tileH,
		}
		fill := tileFillBase
		if !panel.installing && view.canvas.Hovered() == link.id {
			fill = view.palette.hover
		}
		view.canvas.Rounded(cardRect, radiusLG, fill)

		badgeRect := ui.Rect{X: cardRect.X + 14, Y: cardRect.Y + (cardRect.Height-34)/2, Width: 34, Height: 34}
		view.canvas.RoundedBorder(badgeRect, radiusMD, 1, view.palette.border, whiteBadge)
		switch link.badgeKind {
		case "github":
			view.canvas.DrawIcon(icons.GitHubMark, badgeRect.Inset(gfx.All(5)), ui.RGB(24, 23, 23))
		case "feedback":
			view.canvas.DrawIcon(icons.FeedbackMark, badgeRect.Inset(gfx.All(5.5)), ui.RGB(37, 99, 235))
		case "viva":
			view.canvas.DrawIcon(icons.VivaMark, badgeRect.Inset(gfx.All(6)), ui.RGB(220, 42, 62))
		case "diag":
			view.canvas.DrawIcon(icons.FileText, badgeRect.Inset(gfx.All(7)), ui.RGB(20, 118, 92))
		}

		txtX := badgeRect.Right() + 12
		txtW := max(24, cardRect.Right()-34-txtX)
		txtTop := cardRect.Y + (cardRect.Height-view.palette.scaled(35))/2
		view.label(link.label, ui.Rect{X: txtX, Y: txtTop, Width: txtW, Height: view.palette.scaled(18)}, 13, gfx.WeightSemibold, view.palette.ink)
		view.label(link.sub, ui.Rect{X: txtX, Y: txtTop + view.palette.scaled(19), Width: txtW, Height: view.palette.scaled(16)}, 11, gfx.WeightRegular, view.palette.muted)

		trailIcon := icons.Link2
		if link.run != nil {
			trailIcon = icons.FileDown
		}
		view.canvas.DrawIcon(trailIcon, ui.Rect{X: cardRect.Right() - 26, Y: cardRect.Y + (cardRect.Height-15)/2, Width: 15, Height: 15}, view.palette.muted)
		linkCopy := link
		view.control(linkCopy.id, linkCopy.label, cardRect, radiusLG, false, !panel.installing, func() {
			if linkCopy.run != nil {
				linkCopy.run()
				return
			}
			if err := vivaapp.OpenURL(linkCopy.url); err != nil {
				state.settings.feedback = local("无法打开链接：", "Couldn't open link: ") + err.Error()
			}
		})
	}
}

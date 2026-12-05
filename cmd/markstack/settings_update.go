package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/update"
	"markstack/internal/buildinfo"
	"markstack/internal/icons"
	"markstack/internal/session"
	"markstack/internal/updater"
)

var (
	menuCheckUpdatesID = controlTree.ID(page, "menu-check-updates")
	autoCheckUpdatesID = controlTree.ID(page, "auto-check-updates")
	autoUpdateID       = controlTree.ID(page, "auto-update")
	updateStableID     = controlTree.ID(page, "update-channel-stable")
	updateBetaID       = controlTree.ID(page, "update-channel-beta")
	checkUpdatesID     = controlTree.ID(page, "check-updates")
	downloadUpdateID   = controlTree.ID(page, "download-update")
	cancelUpdateID     = controlTree.ID(page, "cancel-update")
	installUpdateID    = controlTree.ID(page, "install-update")
	copyDiagnosticsID  = controlTree.ID(page, "copy-diagnostics")
	projectRepoID      = controlTree.ID(page, "project-repository")
	projectIssuesID    = controlTree.ID(page, "project-issues")
	projectVivaID      = controlTree.ID(page, "project-viva")
	updatePromptScope  = controlTree.ID(page, "update-prompt")
	updatePromptBackID = controlTree.ID(page, "update-prompt-backdrop")
	updateLaterID      = controlTree.ID(page, "update-later")
	updateConfirmID    = controlTree.ID(page, "update-confirm")
)

const projectURL = "https://github.com/caichangqing1120/markstack"
const autoUpdateInitialDelay = 5 * time.Second
const autoUpdateInterval = time.Hour

type updateService interface {
	Check(context.Context) (*updater.Offer, error)
	Prepare(context.Context, *updater.Offer, func(updater.Progress)) (*updater.Prepared, error)
	Install(*updater.Prepared, func()) error
}

type updatePhase uint8

const (
	updateIdle updatePhase = iota
	updateChecking
	updateCurrent
	updateAvailable
	updateDownloading
	updateReady
	updateCanceled
	updateFailed
)

type updatePanel struct {
	service                updateService
	quit                   func()
	phase                  updatePhase
	err                    error
	offer                  *updater.Offer
	prepared               *updater.Prepared
	progress               updater.Progress
	cancel                 context.CancelFunc
	refreshCancel          context.CancelFunc
	download               *updateDownload
	quitPending            bool
	installing             bool
	copied                 bool
	automatic              bool
	autoInstall            bool
	prompt                 bool
	timer                  *time.Timer
	generation             uint64
	closed                 bool
	initialDelay, interval time.Duration
}

type updateDownload struct {
	done     chan struct{}
	prepared *updater.Prepared
}

func (panel *updatePanel) busy() bool {
	return panel.cancel != nil || panel.installing || panel.quitPending
}

func (panel *updatePanel) close() {
	panel.closed = true
	panel.stopAutomaticTimer()
	if panel.cancel != nil {
		panel.cancel()
	}
	if panel.refreshCancel != nil {
		panel.refreshCancel()
		panel.refreshCancel = nil
	}
	if panel.download != nil {
		<-panel.download.done
		panel.download.prepared.Close()
	}
	if !panel.installing {
		panel.prepared.Close()
	}
}

func (state *model) startUpdateCheckOnLaunch() {
	if state.preferences.AutoUpdate {
		state.armAutomaticUpdate(state.updates.firstDelay())
	} else if state.preferences.AutoCheckUpdates {
		state.startUpdateCheck()
	}
}

func (panel *updatePanel) firstDelay() time.Duration {
	if panel.initialDelay > 0 {
		return panel.initialDelay
	}
	return autoUpdateInitialDelay
}

func (panel *updatePanel) checkInterval() time.Duration {
	if panel.interval > 0 {
		return panel.interval
	}
	return autoUpdateInterval
}

func (panel *updatePanel) stopAutomaticTimer() {
	panel.generation++
	if panel.timer != nil {
		panel.timer.Stop()
		panel.timer = nil
	}
}

func (state *model) stopAutomaticUpdates() {
	panel := &state.updates
	panel.stopAutomaticTimer()
	panel.prompt = false
	if panel.automatic && panel.cancel != nil {
		panel.cancel()
	}
	if panel.refreshCancel != nil {
		panel.refreshCancel()
		panel.refreshCancel = nil
	}
	panel.automatic = false
}

func (state *model) armAutomaticUpdate(delay time.Duration) {
	panel := &state.updates
	panel.stopAutomaticTimer()
	if !state.preferences.AutoUpdate || panel.service == nil || panel.closed {
		return
	}
	generation := panel.generation
	panel.timer = time.AfterFunc(delay, func() {
		state.invalidator.Post(func() {
			if panel.generation != generation || !state.preferences.AutoUpdate || panel.closed {
				return
			}
			panel.timer = nil
			state.armAutomaticUpdate(panel.checkInterval())
			if panel.busy() {
				return
			}
			if panel.offer != nil {
				state.refreshPendingUpdate()
			} else {
				state.startUpdateCheckWithMode(true)
			}
		})
	})
}

func (state *model) refreshPendingUpdate() {
	panel := &state.updates
	if panel.refreshCancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	panel.refreshCancel = cancel
	service := panel.service
	go func() {
		offer, err := service.Check(ctx)
		state.invalidator.Post(func() {
			canceled := ctx.Err() != nil
			if !canceled {
				panel.refreshCancel = nil
			}
			cancel()
			if canceled || err != nil || offer == nil || !state.preferences.AutoUpdate || panel.prompt || panel.busy() {
				return
			}
			if panel.offer != nil && offer.Version == panel.offer.Version {
				if panel.prepared == nil {
					panel.automatic = true
					state.startUpdateDownload()
				}
				return
			}
			panel.prepared.Close()
			panel.prepared = nil
			panel.offer = offer
			panel.prompt = false
			panel.automatic = true
			panel.phase, panel.err = updateAvailable, nil
			state.startUpdateDownload()
		})
	}()
}

func (state *model) configureUpdates() {
	store := state.settingsStore
	var err error
	if store == nil {
		if !preferencesEnabled() {
			return
		}
		var fallback session.PreferencesStore
		fallback, err = defaultPreferencesStore()
		store = &fallback
	}
	if err == nil {
		channel := selectedUpdateChannel(state.preferences.UpdateChannel, buildinfo.Channel)
		state.updates.service, err = updater.New(updater.Config{
			Version: buildinfo.Version, Channel: channel, InstalledChannel: buildinfo.Channel,
			FeedURL: updateFeedURL(channel, buildinfo.Channel, buildinfo.FeedURL, buildinfo.BetaFeedURL, buildinfo.StableFeedURL), PublicKey: buildinfo.PublicKey,
			Directory: filepath.Join(filepath.Dir(store.Path), "updates"),
		})
	}
	if err != nil {
		state.updates.service = nil
		state.updates.err = err
	}
}

func selectedUpdateChannel(preferred, installed string) string {
	if preferred == "beta" || preferred == "stable" {
		return preferred
	}
	if installed == "beta" {
		return "beta"
	}
	return "stable"
}

func updateFeedURL(channel, installed, own, beta, stable string) string {
	switch channel {
	case "beta":
		if beta != "" {
			return beta
		}
	case "stable":
		if stable != "" {
			return stable
		}
	}
	if channel == installed {
		return own
	}
	return ""
}

func (state *model) switchUpdateChannel() {
	panel := &state.updates
	panel.stopAutomaticTimer()
	panel.prepared.Close()
	panel.prepared, panel.offer, panel.err = nil, nil, nil
	panel.phase, panel.prompt, panel.automatic = updateIdle, false, false
	state.configureUpdates()
	if state.preferences.AutoUpdate {
		state.armAutomaticUpdate(panel.checkInterval())
		state.startUpdateCheckWithMode(true)
	} else {
		state.startUpdateCheck()
	}
}

func (state *model) startUpdateCheck() {
	state.startUpdateCheckWithMode(false)
}

func (state *model) startUpdateCheckWithMode(automatic bool) {
	panel := &state.updates
	if panel.busy() || panel.service == nil {
		return
	}
	if panel.refreshCancel != nil {
		panel.refreshCancel()
		panel.refreshCancel = nil
	}
	panel.prepared.Close()
	panel.prepared, panel.offer, panel.err = nil, nil, nil
	panel.automatic, panel.prompt = automatic, false
	panel.phase = updateChecking
	ctx, cancel := context.WithCancel(context.Background())
	panel.cancel = cancel
	service := panel.service
	go func() {
		offer, err := service.Check(ctx)
		state.invalidator.Post(func() {
			panel.cancel = nil
			switch {
			case ctx.Err() != nil:
				panel.phase = updateCanceled
			case err != nil:
				panel.phase, panel.err = updateFailed, err
			case offer == nil:
				panel.phase = updateCurrent
			default:
				panel.phase, panel.offer = updateAvailable, offer
			}
			cancel()
			if panel.phase == updateAvailable && panel.automatic && state.preferences.AutoUpdate {
				state.startUpdateDownload()
			}
		})
	}()
}

func (state *model) startUpdateDownload() {
	panel := &state.updates
	if panel.busy() || panel.offer == nil || panel.prepared != nil {
		return
	}
	panel.phase, panel.err, panel.progress = updateDownloading, nil, updater.Progress{}
	ctx, cancel := context.WithCancel(context.Background())
	panel.cancel = cancel
	service, offer := panel.service, panel.offer
	download := &updateDownload{done: make(chan struct{})}
	panel.download = download
	go func() {
		defer close(download.done)
		var last time.Time
		var previous updater.Progress
		prepared, err := service.Prepare(ctx, offer, func(progress updater.Progress) {
			if progress.Delta != previous.Delta || progress.Applying || progress.Done == progress.Total || time.Since(last) >= 70*time.Millisecond {
				last, previous = time.Now(), progress
				state.invalidator.Post(func() { panel.progress = progress })
			}
		})
		download.prepared = prepared
		if !state.invalidator.Post(func() {
			panel.cancel, panel.download = nil, nil
			switch {
			case ctx.Err() != nil:
				prepared.Close()
				panel.phase = updateCanceled
			case err != nil:
				panel.phase, panel.err = updateFailed, err
			default:
				panel.phase, panel.prepared = updateReady, prepared
				panel.prompt = panel.automatic && state.preferences.AutoUpdate
			}
			cancel()
		}) {
			prepared.Close()
			cancel()
		}
	}()
}

func (state *model) requestUpdateInstall() {
	panel := &state.updates
	if panel.busy() || panel.prepared == nil || panel.quit == nil || state.session.Pending() != nil || !state.flushCardDraft() {
		return
	}
	panel.quitPending = true
	state.requestClose(func() {
		panel.quitPending, panel.installing = false, true
		state.openSettingsSection(settingsAbout)
		service, prepared := panel.service, panel.prepared
		go func() {
			approved := false
			err := service.Install(prepared, func() { approved = true })
			state.invalidator.Post(func() {
				panel.installing = false
				panel.autoInstall = false
				if approved {
					panel.prepared = nil
					prepared.Close()
					state.finishQuitRecovery()
					panel.quit()
					return
				}
				state.quitDiscarded = false
				if err == nil {
					err = errors.New("installer did not confirm restart")
				}
				panel.phase, panel.err = updateFailed, err
			})
		}()
	})
}

func (state *model) dismissUpdatePrompt() {
	state.updates.prompt = false
}

func (state *model) confirmAutomaticUpdate() {
	panel := &state.updates
	if !panel.prompt || panel.prepared == nil || panel.busy() {
		return
	}
	panel.prompt = false
	panel.autoInstall = true
	state.requestUpdateInstall()
	if !panel.quitPending && !panel.installing {
		panel.autoInstall = false
		panel.prompt = true
	}
}

func (state *model) paintUpdatePrompt(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	if !state.updates.prompt || state.session.Pending() != nil || state.updates.installing {
		return
	}
	canvas.PushLayer(21)
	canvas.PushFocusScope(updatePromptScope)
	width := min(float32(440), viewport.Width-40)
	box, dismissed := paintModalSurface(canvas, palette, viewport, updatePromptBackID, state.local("稍后安装", "Install later"), true, width, 192, palette.elevated)
	if dismissed {
		state.dismissUpdatePrompt()
	}
	canvas.Label(state.local("更新已准备好", "Update ready to install"), ui.Rect{X: box.X + 24, Y: box.Y + 20, Width: width - 48, Height: 28}, gfx.TextStyle{Size: state.uiSize(16), Weight: gfx.WeightSemibold, Color: palette.ink})
	version := state.local("版本 ", "Version ") + state.updates.offer.Version + " · " + selectedUpdateChannel(state.preferences.UpdateChannel, buildinfo.Channel)
	canvas.Label(version, ui.Rect{X: box.X + 24, Y: box.Y + 54, Width: width - 48, Height: 22}, gfx.TextStyle{Size: state.uiSize(12), Weight: gfx.WeightMedium, Color: palette.inkSecondary})
	message := state.local("保存未完成的文档后安装并重启。", "Save your open documents before installing and restarting.")
	canvas.Label(message, ui.Rect{X: box.X + 24, Y: box.Y + 80, Width: width - 48, Height: 22}, gfx.TextStyle{Size: state.uiSize(12), Color: palette.muted})
	paintStyledButton(canvas, updateLaterID, state.local("稍后", "Later"), "", gfx.Icon{}, ui.Rect{X: box.X + width - 256, Y: box.Y + 136, Width: 96, Height: 32}, btnSecondary, false, false, palette, state.dismissUpdatePrompt)
	paintStyledButton(canvas, updateConfirmID, state.local("保存并安装", "Save and install"), "", gfx.Icon{}, ui.Rect{X: box.X + width - 150, Y: box.Y + 136, Width: 126, Height: 32}, btnPrimary, false, false, palette, state.confirmAutomaticUpdate)
	canvas.SetInitialFocus(updateLaterID)
	canvas.SetEscapeTarget(updateLaterID)
	canvas.TrapFocus(updatePromptScope)
	canvas.PopFocusScope()
	canvas.PopLayer()
}

func (state *model) updateStatusText() string {
	panel := &state.updates
	local := state.local
	switch {
	case panel.installing:
		return local("正在准备安装并重启…", "Preparing to install and restart…")
	case errors.Is(panel.err, update.ErrManagedExternally):
		return local("此版本由系统管理；请通过包管理器升级。", "Installed by your system. Update it with your package manager.")
	case errors.Is(panel.err, update.ErrNotWritable):
		return local("应用目录不可写；请手动安装新版。", "The app location is not writable. Install the new version manually.")
	case errors.Is(panel.err, update.ErrSignature):
		return local("更新签名无法验证，已拒绝。", "Couldn't verify the update signature. Update rejected.")
	case errors.Is(panel.err, updater.ErrNoRelease):
		return local("所选通道尚未发布版本。", "No releases in this update channel yet.")
	case panel.service == nil && (panel.err == nil || errors.Is(panel.err, updater.ErrNotConfigured)):
		return local("此构建未配置自动升级。", "Updates are not configured for this build.")
	case panel.err != nil:
		return local("更新失败：", "Update failed: ") + panel.err.Error()
	}
	switch panel.phase {
	case updateChecking:
		return local("正在检查更新…", "Checking for updates…")
	case updateCurrent:
		if selectedUpdateChannel(state.preferences.UpdateChannel, buildinfo.Channel) != buildinfo.Channel {
			return local("所选通道暂无不低于当前版本的发布。", "No release in this channel at or above your version.")
		}
		return local("已是最新版本", "You're up to date")
	case updateAvailable:
		return local("发现新版本 ", "Update available: ") + panel.offer.Version
	case updateDownloading:
		if panel.progress.Applying {
			return local("正在应用增量补丁…", "Applying delta patch…")
		}
		if panel.progress.Delta {
			return local("正在下载增量补丁…", "Downloading delta patch…")
		}
		return local("正在下载全量包…", "Downloading full package…")
	case updateReady:
		return local("下载并校验完成，可以安装", "Verified and ready to install")
	case updateCanceled:
		return local("已取消更新", "Update canceled")
	default:
		return local("尚未检查更新", "Not checked yet")
	}
}

func (state *model) updateErrorSummary() (title, detail string) {
	panel := &state.updates
	local := state.local
	switch {
	case errors.Is(panel.err, update.ErrManagedExternally):
		return local("此版本由系统包管理器维护", "Managed by system package manager"), local("请使用系统包管理器更新", "Update with your package manager")
	case errors.Is(panel.err, update.ErrNotWritable):
		return local("应用安装目录不可写", "App location is not writable"), local("请下载新版手动替换安装", "Please install the new version manually")
	case errors.Is(panel.err, update.ErrSignature):
		return local("更新签名校验未通过，已拒绝安装", "Update signature verification failed"), local("可能存在网络劫持或签名不匹配", "Rejected for security")
	case errors.Is(panel.err, updater.ErrNoRelease):
		return local("当前更新通道暂无发布版本", "No releases in this channel yet"), ""
	case panel.err != nil:
		raw := panel.err.Error()
		lower := strings.ToLower(raw)
		switch {
		case strings.Contains(lower, "timeout"), strings.Contains(lower, "deadline exceeded"):
			return local("连接更新服务器超时", "Update server timed out"), local("请检查网络或代理设置后重试", "Check your network or proxy and try again")
		case strings.Contains(lower, "no such host"), strings.Contains(lower, "connection refused"), strings.Contains(lower, "eof"), strings.Contains(lower, "get \"http"), strings.Contains(lower, "dial "):
			return local("无法连接更新服务器", "Couldn't reach update server"), local("请检查网络连接或代理配置后重试", "Check your internet connection or proxy and retry")
		default:
			return local("检查或下载更新失败", "Update failed"), raw
		}
	}
	return "", ""
}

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

func (view settingsView) paintAbout(bounds ui.Rect) {
	state := view.state
	panel := &state.updates
	local := state.local

	// 1. Unified Literary Colophon Signature Folio (Signature + Borderless 4-Column Edition Strip)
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
	titleW := min(textW, view.canvas.TextWidthWeight(titleStr, state.uiSize(16.5), gfx.WeightSemibold)+2)
	view.label(titleStr, ui.Rect{X: textX, Y: titleTop, Width: titleW, Height: view.palette.scaled(22)}, 16.5, gfx.WeightSemibold, view.palette.ink)
	verSize := state.uiSize(11)
	verStyle := gfx.TextStyle{Size: verSize, Weight: gfx.WeightSemibold, Color: view.palette.inkSecondary, Mono: true}
	verX := textX + titleW + 10
	if availVer := textX + textW - verX; availVer > 40 {
		verW := min(availVer, view.canvas.TextWidthStyle(verText, verStyle)+18)
		verPill := ui.Rect{X: verX, Y: titleTop + view.palette.scaled(2), Width: verW, Height: view.palette.scaled(19)}
		view.canvas.RoundedBorder(verPill, radiusPill, 1, view.palette.border, view.palette.bar)
		view.canvas.LabelCenter(ellipsizeStyle(view.canvas, verText, verW-8, verStyle), verPill, verStyle)
	}
	view.label(local("本地优先、原文无损的跨平台 Markdown 写作工作室", "Local-first, lossless cross-platform Markdown writing studio"), ui.Rect{X: textX, Y: titleTop + view.palette.scaled(24), Width: textW, Height: view.palette.scaled(18)}, 12, gfx.WeightRegular, view.palette.muted)

	// Hairline divider separating signature from the 4-column borderless Colophon footer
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
		valStyle := gfx.TextStyle{Size: state.uiSize(12), Weight: gfx.WeightSemibold, Color: view.palette.ink, Mono: true}
		view.canvas.Label(ellipsizeStyle(view.canvas, col.val, cellW, valStyle), ui.Rect{X: cx + padLeft, Y: cellTop + view.palette.scaled(16), Width: cellW, Height: view.palette.scaled(18)}, valStyle)
		cx += colW
	}
	bounds.Y += view.aboutColophonH() + view.groupGap()

	// 3. Software Updates Card (Integrated status + action row, friendly error banner)
	rowH, subRowH, statusH := view.rowH(), view.subRowH(), view.aboutUpdateStatusH()
	card := view.groupSized(bounds, local("增量更新", "Software updates"), 2*rowH+subRowH+statusH)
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
	view.segments(view.rowAt(card, y, rowH, true, local("更新通道", "Update channel"), "", settingsShortControl), selectedUpdateChannel(state.preferences.UpdateChannel, buildinfo.Channel), []settingOption{
		{updateStableID, "stable", local("正式版", "Stable"), local("使用正式版更新", "Use stable updates")},
		{updateBetaID, "beta", "Beta", local("使用 Beta 更新", "Use beta updates")},
	}, !panel.busy() && panel.refreshCancel == nil, func(value string) {
		view.change(func(next *session.Preferences) { next.UpdateChannel = value })
	})
	y += rowH

	// Integrated Status & Action Row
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
			top := statusRow.Y + (statusRow.Height-view.palette.scaled(40))/2
			view.label(state.updateStatusText(), ui.Rect{X: statusRow.X, Y: top, Width: leftW, Height: view.palette.scaled(18)}, 12, gfx.WeightSemibold, view.palette.ink)
			offer := panel.offer
			badgeText := local("全量包 ", "Full ") + updateSize(offer.FullSize)
			if offer.PatchSize > 0 {
				badgeText = local("增量补丁 ", "Delta ") + updateSize(offer.PatchSize) + " / " + badgeText
			}
			badgeW := min(leftW, view.canvas.TextWidthWeight(badgeText, state.uiSize(11), gfx.WeightMedium)+18)
			rect := ui.Rect{X: statusRow.X, Y: top + view.palette.scaled(21), Width: badgeW, Height: view.palette.scaled(18)}
			view.canvas.Rounded(rect, radiusSM, view.palette.selected)
			view.label(badgeText, rect.Inset(gfx.Insets{Left: 7, Right: 7}), 11, gfx.WeightMedium, view.palette.accent)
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
			view.button(downloadUpdateID, local("下载更新", "Download"), actionRect, true, !panel.busy(), state.startUpdateDownload)
		default:
			view.button(checkUpdatesID, local("检查更新", "Check updates"), actionRect, true, !panel.busy() && panel.service != nil, state.startUpdateCheck)
		}
	}

	bounds.Y += view.headingH() + 2*rowH + subRowH + statusH + view.groupGap()

	// 4. Open Source & Feedback Two-Column Brand Icon Card Grid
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
	}
	tiles := []aboutTile{
		{projectRepoID, local("开源仓库", "GitHub Repository"), local("源码、路线图与贡献指南", "Source code, roadmap & contributions"), projectURL, "github"},
		{projectIssuesID, local("问题反馈", "Issues & Ideas"), local("报告问题或提交功能建议", "Report issues or share feature ideas"), projectURL + "/issues", "feedback"},
		{projectVivaID, "Viva", local("跨平台原生 GPU 界面引擎", "Cross-platform native GPU UI engine"), "https://github.com/vivaui/viva", "viva"},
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
		}

		txtX := badgeRect.Right() + 12
		txtW := max(24, cardRect.Right()-34-txtX)
		txtTop := cardRect.Y + (cardRect.Height-view.palette.scaled(35))/2
		view.label(link.label, ui.Rect{X: txtX, Y: txtTop, Width: txtW, Height: view.palette.scaled(18)}, 13, gfx.WeightSemibold, view.palette.ink)
		view.label(link.sub, ui.Rect{X: txtX, Y: txtTop + view.palette.scaled(19), Width: txtW, Height: view.palette.scaled(16)}, 11, gfx.WeightRegular, view.palette.muted)

		view.canvas.DrawIcon(icons.Link2, ui.Rect{X: cardRect.Right() - 26, Y: cardRect.Y + (cardRect.Height-15)/2, Width: 15, Height: 15}, view.palette.muted)
		view.control(link.id, link.label, cardRect, radiusLG, false, !panel.installing, func() {
			if err := app.OpenURL(link.url); err != nil {
				state.settings.feedback = local("无法打开链接：", "Couldn't open link: ") + err.Error()
			}
		})
	}
}

func updateSize(bytes int64) string {
	if bytes >= 1<<20 {
		return fmt.Sprintf("%.1f MiB", float64(bytes)/(1<<20))
	}
	if bytes >= 1<<10 {
		return fmt.Sprintf("%.1f KiB", float64(bytes)/(1<<10))
	}
	return fmt.Sprintf("%d B", bytes)
}

func (state *model) copyDiagnostics() {
	value := strings.Join([]string{
		"MarkStack: " + buildinfo.Version, "Channel: " + buildinfo.Channel, "Commit: " + buildinfo.Commit,
		"Update channel: " + selectedUpdateChannel(state.preferences.UpdateChannel, buildinfo.Channel),
		"Platform: " + runtime.GOOS + "/" + runtime.GOARCH, "Go: " + runtime.Version(), "Viva: " + buildinfo.VivaVersion(),
	}, "\n")
	if err := app.SetClipboardText(value); err != nil {
		state.settings.feedback = state.local("复制失败：", "Couldn't copy diagnostics: ") + err.Error()
		return
	}
	state.updates.copied = true
	state.settings.feedback = ""
}

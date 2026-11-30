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
	canvas.Fill(viewport, ui.RGBA(15, 19, 22, 0.45))
	canvas.HitWithOptions(updatePromptBackID, viewport, state.local("稍后安装", "Install later"), gfx.HitOptions{Role: gfx.RoleButton, Backdrop: true})
	if canvas.Clicked(updatePromptBackID) {
		state.dismissUpdatePrompt()
	}
	width := min(float32(440), viewport.Width-40)
	box := ui.Rect{X: (viewport.Width - width) / 2, Y: (viewport.Height - 190) / 2, Width: width, Height: 190}
	canvas.RoundedBorder(box, 7, 1, palette.border, palette.background)
	canvas.Block(box)
	canvas.Label(state.local("更新已准备好", "Update ready to install"), ui.Rect{X: box.X + 22, Y: box.Y + 18, Width: width - 44, Height: 30}, gfx.TextStyle{Size: state.uiSize(17), Weight: gfx.WeightSemibold, Color: palette.ink})
	version := state.local("版本 ", "Version ") + state.updates.offer.Version + " · " + selectedUpdateChannel(state.preferences.UpdateChannel, buildinfo.Channel)
	canvas.Label(version, ui.Rect{X: box.X + 22, Y: box.Y + 53, Width: width - 44, Height: 22}, gfx.TextStyle{Size: state.uiSize(12), Color: palette.ink})
	message := state.local("保存未完成的文档后安装并重启。", "Save your open documents before installing and restarting.")
	canvas.Label(message, ui.Rect{X: box.X + 22, Y: box.Y + 83, Width: width - 44, Height: 24}, gfx.TextStyle{Size: state.uiSize(12), Color: palette.muted})
	button(canvas, updateLaterID, state.local("稍后", "Later"), ui.Rect{X: box.X + width - 252, Y: box.Y + 135, Width: 96, Height: 32}, false, palette, state.dismissUpdatePrompt)
	button(canvas, updateConfirmID, state.local("保存并安装", "Save and install"), ui.Rect{X: box.X + width - 145, Y: box.Y + 135, Width: 123, Height: 32}, true, palette, state.confirmAutomaticUpdate)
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
		return local("已是最新版本。", "You're up to date.")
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
		return local("下载并校验完成，可以安装。", "Verified and ready to install.")
	case updateCanceled:
		return local("已取消更新", "Update canceled")
	default:
		return local("尚未检查更新。", "Not checked yet.")
	}
}

func (view settingsView) paintAbout(bounds ui.Rect) {
	state := view.state
	panel := &state.updates
	local := state.local
	card := view.group(bounds, local("构建信息", "Build information"), 3)
	platform := runtime.GOOS + "/" + runtime.GOARCH
	view.value(view.row(card, 0, local("版本", "Version"), card.Width-122), buildinfo.Version+" · "+platform+" · "+buildinfo.Channel)
	view.value(view.row(card, 1, local("运行环境", "Runtime"), card.Width-122), runtime.Version()+" · Viva "+buildinfo.VivaVersion())
	copyLabel := local("复制诊断信息", "Copy diagnostics")
	if panel.copied {
		copyLabel = local("已复制", "Copied")
	}
	view.button(copyDiagnosticsID, copyLabel, view.row(card, 2, "Commit: "+buildinfo.Commit, 144), false, !panel.installing, state.copyDiagnostics)
	bounds.Y += settingsGroupHeight(3) + settingsGroupGap
	card = view.group(bounds, local("增量更新", "Software updates"), 5)
	auto := local("启动时检查更新", "Check on startup")
	if view.switchControl(autoCheckUpdatesID, view.row(card, 0, auto, 44), auto, state.preferences.AutoCheckUpdates, !panel.installing) {
		view.change(func(next *session.Preferences) { next.AutoCheckUpdates = !next.AutoCheckUpdates })
	}
	auto = local("自动更新", "Automatic updates")
	if view.switchControl(autoUpdateID, view.row(card, 1, auto, 44), auto, state.preferences.AutoUpdate, !panel.installing) {
		view.change(func(next *session.Preferences) { next.AutoUpdate = !next.AutoUpdate })
	}
	view.segments(view.row(card, 2, local("更新通道", "Update channel"), 246), selectedUpdateChannel(state.preferences.UpdateChannel, buildinfo.Channel), []settingOption{
		{updateStableID, "stable", local("正式版", "Stable"), local("使用正式版更新", "Use stable updates")},
		{updateBetaID, "beta", "Beta", local("使用 Beta 更新", "Use beta updates")},
	}, !panel.busy() && panel.refreshCancel == nil, func(value string) {
		view.change(func(next *session.Preferences) { next.UpdateChannel = value })
	})
	status := view.cardRow(card, 3)
	if panel.phase == updateDownloading || panel.offer != nil {
		status.Height = 21
	}
	view.label(state.updateStatusText(), status, 12, gfx.WeightMedium, view.palette.ink)
	if panel.phase == updateDownloading {
		track := ui.Rect{X: status.X, Y: status.Y + 29, Width: status.Width - 56, Height: 5}
		view.canvas.Rounded(track, 2.5, view.palette.sidebar)
		if panel.progress.Total > 0 {
			fraction := min(float32(1), max(float32(0), float32(panel.progress.Done)/float32(panel.progress.Total)))
			track.Width *= fraction
			view.canvas.Rounded(track, 2.5, view.palette.accent)
			view.value(ui.Rect{X: status.X + status.Width - 49, Y: status.Y + 21, Width: 49, Height: 20}, fmt.Sprintf("%.0f%%", fraction*100))
		}
	} else if panel.offer != nil {
		offer := panel.offer
		badge := local("全量包 ", "Full ") + updateSize(offer.FullSize)
		if offer.PatchSize > 0 {
			badge = local("增量补丁 ", "Delta ") + updateSize(offer.PatchSize) + " / " + badge
		}
		rect := ui.Rect{X: status.X, Y: status.Y + 21, Width: min(status.Width, view.canvas.TextWidth(badge, state.uiSize(11))+16), Height: 18}
		view.canvas.Rounded(rect, 5, view.palette.selected)
		view.label(badge, rect.Inset(gfx.Insets{Left: 7, Right: 7}), 11, gfx.WeightRegular, view.palette.accent)
	}
	check := local("立即检查更新", "Check for updates")
	hasAction := panel.cancel != nil || panel.prepared != nil || panel.offer != nil
	controlWidth := float32(154)
	if hasAction {
		controlWidth += 178
	}
	buttons := view.row(card, 4, "", controlWidth)
	checkRect := ui.Rect{X: buttons.X, Y: buttons.Y, Width: 154, Height: buttons.Height}
	view.button(checkUpdatesID, check, checkRect, !hasAction, !panel.busy() && panel.service != nil, state.startUpdateCheck)
	actionRect := ui.Rect{X: buttons.X + 162, Y: buttons.Y, Width: 170, Height: buttons.Height}
	switch {
	case panel.cancel != nil:
		label := local("取消", "Cancel")
		view.button(cancelUpdateID, label, actionRect, false, true, panel.cancel)
	case panel.prepared != nil:
		label := local("安装并重启", "Install and restart")
		view.button(installUpdateID, label, actionRect, true, !panel.busy() && panel.quit != nil, state.requestUpdateInstall)
	case panel.offer != nil:
		label := local("下载更新", "Download update")
		view.button(downloadUpdateID, label, actionRect, true, !panel.busy(), state.startUpdateDownload)
	}
	bounds.Y += settingsGroupHeight(5) + settingsGroupGap
	card = view.group(bounds, local("项目链接", "Project links"), 1)
	buttons = view.row(card, 0, "MarkStack", 246)
	for index, link := range []struct {
		id         gfx.ID
		label, url string
	}{
		{projectRepoID, local("项目仓库", "Repository"), projectURL},
		{projectIssuesID, local("问题反馈", "Issues"), projectURL + "/issues"},
	} {
		view.button(link.id, link.label, ui.Rect{X: buttons.X + float32(index)*127, Y: buttons.Y, Width: 119, Height: buttons.Height}, false, !panel.installing, func() {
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

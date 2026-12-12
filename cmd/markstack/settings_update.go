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
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/update"
	"markstack/internal/buildinfo"
	"markstack/internal/session"
	"markstack/internal/updater"
)

var (
	menuCheckUpdatesID       = controlTree.ID(page, "menu-check-updates")
	autoCheckUpdatesID       = controlTree.ID(page, "auto-check-updates")
	autoUpdateID             = controlTree.ID(page, "auto-update")
	updateStableID           = controlTree.ID(page, "update-channel-stable")
	updateBetaID             = controlTree.ID(page, "update-channel-beta")
	updateSourceCNBID        = controlTree.ID(page, "update-source-cnb")
	updateSourceGitHubID     = controlTree.ID(page, "update-source-github")
	checkUpdatesID           = controlTree.ID(page, "check-updates")
	downloadUpdateID         = controlTree.ID(page, "download-update")
	cancelUpdateID           = controlTree.ID(page, "cancel-update")
	installUpdateID          = controlTree.ID(page, "install-update")
	copyDiagnosticsID        = controlTree.ID(page, "copy-diagnostics")
	projectRepoID            = controlTree.ID(page, "project-repository")
	projectIssuesID          = controlTree.ID(page, "project-issues")
	projectVivaID            = controlTree.ID(page, "project-viva")
	exportDiagnosticsAboutID = controlTree.ID(page, "about-export-diagnostics")
	updatePromptScope        = controlTree.ID(page, "update-prompt")
	updatePromptBackID       = controlTree.ID(page, "update-prompt-backdrop")
	updateLaterID            = controlTree.ID(page, "update-later")
	updateConfirmID          = controlTree.ID(page, "update-confirm")
	updateNotesLinkID        = controlTree.ID(page, "update-notes-link")
)

const projectURL = "https://github.com/caichangqing1120/markstack"
const autoUpdateInitialDelay = 5 * time.Second
const autoUpdateInterval = time.Hour

type updateService interface {
	Check(context.Context) (*updater.Offer, error)
	Prepare(context.Context, *updater.Offer, func(updater.Progress)) (*updater.Prepared, error)
	Install(*updater.Prepared, func()) error
}

type updateSourceSetter interface {
	SetSource(string)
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
	notesScroll            float32
	notesExtent            float32
	notesRect              ui.Rect
	timer                  *time.Timer
	generation             uint64
	closed                 bool
	initialDelay, interval time.Duration
	history                releaseHistoryState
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
	resetUpdateHistory(panel)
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

func (state *updatePanel) stopAutomaticUpdates() {
	panel := state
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
		state.runtime.delivery.Post(func() {
			defer state.invalidator.Invalidate()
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
		state.runtime.delivery.Post(func() {
			defer state.invalidator.Invalidate()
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
			panel.notesScroll = 0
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
			Source:    effectiveUpdateSource(state),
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

func selectedUpdateSource(preferred string, englishUI bool) string {
	if preferred == updater.SourceCNB || preferred == updater.SourceGitHub {
		return preferred
	}
	if englishUI {
		return updater.SourceGitHub
	}
	return updater.SourceCNB
}

func effectiveUpdateSource(state *model) string {
	return selectedUpdateSource(state.preferences.UpdateSource, !state.chineseUI())
}

func updateSourceLabels(source string, local func(string, string) string) (fullLabel, shortLabel string) {
	if updater.NormalizeSource(source) == updater.SourceCNB {
		return local("CNB 国内源", "CNB"), local("CNB 国内源", "CNB")
	}
	return local("GitHub 官方源", "GitHub"), local("GitHub 官方", "GitHub")
}

func syncUpdateServiceSource(state *model) {
	panel := &state.updates
	resetUpdateHistory(panel)
	target := effectiveUpdateSource(state)
	if setter, ok := panel.service.(updateSourceSetter); ok {
		setter.SetSource(target)
		return
	}
	if !panel.busy() && panel.refreshCancel == nil && panel.offer == nil && panel.prepared == nil {
		state.configureUpdates()
	}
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
	resetUpdateHistory(panel)
	panel.stopAutomaticTimer()
	panel.prepared.Close()
	panel.prepared, panel.offer, panel.err = nil, nil, nil
	panel.notesScroll = 0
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
	panel.notesScroll = 0
	panel.automatic, panel.prompt = automatic, false
	panel.phase = updateChecking
	ctx, cancel := context.WithCancel(context.Background())
	panel.cancel = cancel
	service := panel.service
	go func() {
		offer, err := service.Check(ctx)
		state.runtime.delivery.Post(func() {
			defer state.invalidator.Invalidate()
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
				panel.notesScroll = 0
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
	if setter, ok := service.(updateSourceSetter); ok {
		setter.SetSource(effectiveUpdateSource(state))
	}
	download := &updateDownload{done: make(chan struct{})}
	panel.download = download
	go func() {
		defer close(download.done)
		var last time.Time
		var previous updater.Progress
		prepared, err := service.Prepare(ctx, offer, func(progress updater.Progress) {
			if progress.Delta != previous.Delta || progress.Source != previous.Source || progress.Fallback != previous.Fallback || progress.Applying || progress.Done == progress.Total || time.Since(last) >= 70*time.Millisecond {
				last, previous = time.Now(), progress
				state.runtime.delivery.Post(func() {
					panel.progress = progress
					state.invalidator.Invalidate()
				})
			}
		})
		download.prepared = prepared
		if !state.runtime.delivery.Post(func() {
			defer state.invalidator.Invalidate()
			panel.cancel, panel.download = nil, nil
			switch {
			case ctx.Err() != nil:
				prepared.Close()
				panel.phase = updateCanceled
			case err != nil:
				panel.phase, panel.err = updateFailed, err
			default:
				panel.phase, panel.prepared = updateReady, prepared
				panel.notesScroll = 0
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
			state.runtime.delivery.Post(func() {
				defer state.invalidator.Invalidate()
				panel.installing = false
				panel.autoInstall = false
				if approved {
					panel.prepared = nil
					prepared.Close()
					state.finishQuitRecovery()
					panel.quit()
					return
				}
				state.persistence.quitDiscarded = false
				if err == nil {
					err = errors.New("installer did not confirm restart")
				}
				panel.phase, panel.err = updateFailed, err
			})
		}()
	})
}

func (state *updatePanel) dismissUpdatePrompt() {
	state.prompt = false
	state.notesRect = ui.Rect{}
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
	case errors.Is(panel.err, update.ErrChecksum):
		return local("更新包校验和不一致，已拒绝。", "Update checksum verification failed. Update rejected.")
	case errors.Is(panel.err, updater.ErrNoRelease):
		return local("所选通道尚未发布版本。", "No releases in this update channel yet.")
	case errors.Is(panel.err, updater.ErrAllSourcesFailed):
		return local("CNB 与 GitHub 双源均连接失败，请检查网络后重试", "Both CNB and GitHub update sources failed")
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
		verTag := "v" + strings.TrimPrefix(panel.offer.Version, "v")
		_, shortSrc := updateSourceLabels(effectiveUpdateSource(state), local)
		return local("发现新版本 ", "Update available: ") + verTag + " · " + shortSrc
	case updateDownloading:
		if panel.progress.Applying {
			return local("正在应用增量补丁…", "Applying delta patch…")
		}
		verTag := ""
		if panel.offer != nil && panel.offer.Version != "" {
			verTag = "v" + strings.TrimPrefix(panel.offer.Version, "v")
		}
		activeSrc := panel.progress.Source
		if activeSrc == "" {
			activeSrc = effectiveUpdateSource(state)
		}
		fullSrc, _ := updateSourceLabels(activeSrc, local)
		if panel.progress.Fallback {
			if verTag != "" {
				return fmt.Sprintf(local("主源不可用，已自动切换至 %[1]s下载 %[2]s…", "Primary unreachable; downloading %[2]s via fallback (%[1]s)…"), fullSrc, verTag)
			}
			return fmt.Sprintf(local("主源不可用，已自动切换至 %s下载…", "Primary unreachable; downloading via fallback (%s)…"), fullSrc)
		}
		if verTag != "" {
			if panel.progress.Delta {
				return fmt.Sprintf(local("正在从 %[1]s下载 %[2]s 增量补丁…", "Downloading %[2]s delta via %[1]s…"), fullSrc, verTag)
			}
			return fmt.Sprintf(local("正在从 %[1]s下载 %[2]s…", "Downloading %[2]s via %[1]s…"), fullSrc, verTag)
		}
		if panel.progress.Delta {
			return fmt.Sprintf(local("正在从 %s下载增量补丁…", "Downloading delta patch via %s…"), fullSrc)
		}
		return fmt.Sprintf(local("正在从 %s下载更新包…", "Downloading update via %s…"), fullSrc)
	case updateReady:
		if panel.prepared != nil && panel.prepared.SourceUsed != "" {
			_, shortSrc := updateSourceLabels(panel.prepared.SourceUsed, local)
			if panel.prepared.FallbackUsed {
				return fmt.Sprintf(local("已通过备用源（%s）下载并校验完成，可以安装", "Verified via fallback (%s), ready to install"), shortSrc)
			}
			return fmt.Sprintf(local("已从 %s 下载并校验完成，可以安装", "Verified via %s and ready to install"), shortSrc)
		}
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
	case errors.Is(panel.err, update.ErrChecksum):
		return local("更新包完整性校验未通过，已拒绝安装", "Update checksum verification failed"), local("下载内容与官方签名清单不一致", "Rejected for security")
	case errors.Is(panel.err, updater.ErrNoRelease):
		return local("当前更新通道暂无发布版本", "No releases in this channel yet"), ""
	case errors.Is(panel.err, updater.ErrAllSourcesFailed):
		lower := strings.ToLower(panel.err.Error())
		switch {
		case strings.Contains(lower, "proxyconnect") || strings.Contains(lower, "socks"):
			return local("代理连接更新源失败，请检查系统代理状态", "Update failed through proxy"), local("CNB 与 GitHub 双源均未通过代理连通，请检查代理软件是否正常运行", "Both CNB and GitHub failed via the configured proxy")
		case strings.Contains(lower, "lookup ") || strings.Contains(lower, "no such host"):
			return local("更新源域名解析失败，请检查网络或代理", "Couldn't resolve update hosts"), local("CNB 与 GitHub 双源均无法解析域名，请检查 DNS 或系统代理设置", "DNS lookup failed for both CNB and GitHub; check network or system proxy")
		case strings.Contains(lower, "timeout") || strings.Contains(lower, "deadline exceeded"):
			return local("连接 CNB 与 GitHub 更新源均超时", "Both CNB and GitHub update sources timed out"), local("请检查网络连接或系统代理配置后重试", "Check your internet connection or system proxy and retry")
		default:
			return local("CNB 与 GitHub 双源均连接失败，请检查网络后重试", "Both CNB and GitHub update sources failed"), local("请检查网络连接或系统代理配置后重试", "Check your internet connection or system proxy and retry")
		}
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
		"Update source: " + effectiveUpdateSource(state),
		"Platform: " + runtime.GOOS + "/" + runtime.GOARCH, "Go: " + runtime.Version(), "Viva: " + buildinfo.VivaVersion(),
	}, "\n")
	if err := app.SetClipboardText(value); err != nil {
		state.settings.feedback = state.local("复制失败：", "Couldn't copy diagnostics: ") + err.Error()
		return
	}
	state.updates.copied = true
	state.settings.feedback = ""
}

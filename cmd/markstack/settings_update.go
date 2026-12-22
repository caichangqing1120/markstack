package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/update"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/buildinfo"
	"markstack/internal/i18n"
	"markstack/internal/session"
	"markstack/internal/updatecoord"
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
	updatecoord.Service
	Install(*updater.Prepared, func()) error
}

type updateSourceSetter = updatecoord.SourceSetter

type updatePhase = updatecoord.Phase

const (
	updateIdle        = updatecoord.Idle
	updateChecking    = updatecoord.Checking
	updateCurrent     = updatecoord.Current
	updateAvailable   = updatecoord.Available
	updateDownloading = updatecoord.Downloading
	updateReady       = updatecoord.Ready
	updateCanceled    = updatecoord.Canceled
	updateFailed      = updatecoord.Failed
)

type updatePanel struct {
	service                updateService
	quit                   func()
	phase                  updatePhase
	err                    error
	offer                  *updater.Offer
	prepared               *updater.Prepared
	progress               updater.Progress
	cancel                 func()
	refreshCancel          func()
	quitPending            bool
	installing             bool
	copied                 bool
	automatic              bool
	autoInstall            bool
	prompt                 bool
	notesScroll            float32
	notesExtent            float32
	notesRect              ui.Rect
	coord                  updatecoord.Coordinator
	controller             updatecoord.Controller
	closed                 bool
	initialDelay, interval time.Duration
	history                releaseHistoryState
}

func (panel *updatePanel) busy() bool {
	return panel.cancel != nil || panel.installing || panel.quitPending
}

func (panel *updatePanel) bindController() {
	panel.controller.Bind(func(state updatecoord.State) { panel.applyState(state) }, panel.busy)
}

func (panel *updatePanel) applyState(state updatecoord.State) {
	if state.Offer != panel.offer || state.Phase == updateReady && panel.phase != updateReady {
		panel.notesScroll = 0
	}
	panel.phase = state.Phase
	panel.err = state.Err
	panel.offer = state.Offer
	panel.prepared = state.Prepared
	panel.progress = state.Progress
	panel.automatic = state.Automatic
	panel.prompt = state.Prompt
	panel.cancel = state.Cancel
	panel.refreshCancel = state.RefreshCancel
}

func (panel *updatePanel) close() {
	panel.bindController()
	panel.closed = true
	panel.coord.Close()
	resetUpdateHistory(panel)
	panel.controller.Close(panel.installing)
	if !panel.installing {
		panel.prepared.Close()
	}
}

func (state *model) startUpdateCheckOnLaunch() {
	if state.preferences.AutoUpdate {
		state.updates.arm(state.updates.firstDelay(), &state.preferences, &state.chrome.locale, state.runtime.delivery.Post, state.invalidator.Invalidate)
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
	panel.coord.StopTimer()
}

func (panel *updatePanel) stopAutomaticUpdates() {
	panel.stopAutomaticTimer()
	panel.bindController()
	panel.controller.StopAutomatic()
}

func (panel *updatePanel) arm(delay time.Duration, prefs *session.Preferences, locale *i18n.LocaleResolver, post func(func()) bool, invalidate func()) {
	panel.stopAutomaticTimer()
	if !prefs.AutoUpdate || panel.service == nil || panel.closed {
		return
	}
	panel.coord.Arm(delay, func(generation uint64) {
		post(func() {
			defer invalidate()
			if !panel.coord.IsCurrent(generation) || !prefs.AutoUpdate || panel.closed {
				return
			}
			panel.arm(panel.checkInterval(), prefs, locale, post, invalidate)
			if panel.busy() {
				return
			}
			if panel.offer != nil {
				panel.refreshPending(prefs, locale, post, invalidate)
			} else {
				panel.startCheck(true, prefs, locale, post, invalidate)
			}
		})
	})
}

func (panel *updatePanel) refreshPending(prefs *session.Preferences, locale *i18n.LocaleResolver, post func(func()) bool, invalidate func()) {
	panel.bindController()
	panel.controller.RefreshPending(panel.service, updatecoord.RefreshOptions{
		AutoUpdate: prefs.AutoUpdate,
		Source: func() string {
			return updatecoord.EffectiveUpdateSource(prefs.UpdateSource, updatecoord.UpdateEnglishUI(prefs.Language, locale))
		},
		Delivery: updatecoord.Delivery{Post: post, Invalidate: invalidate},
	})
}

func (panel *updatePanel) configure(storePath string, prefs *session.Preferences, englishUI bool) {
	channel := updatecoord.SelectedUpdateChannel(prefs.UpdateChannel, buildinfo.Channel)
	service, err := updater.New(updater.Config{
		Version: buildinfo.Version, Channel: channel, InstalledChannel: buildinfo.Channel,
		FeedURL: updatecoord.UpdateFeedURL(channel, buildinfo.Channel, buildinfo.FeedURL, buildinfo.BetaFeedURL, buildinfo.StableFeedURL), PublicKey: buildinfo.PublicKey,
		Source:    updatecoord.EffectiveUpdateSource(prefs.UpdateSource, englishUI),
		Directory: filepath.Join(filepath.Dir(storePath), "updates"),
	})
	if err != nil {
		panel.service = nil
		panel.err = err
		return
	}
	panel.service = service
}

func configureUpdatePanel(panel *updatePanel, store *session.PreferencesStore, prefs *session.Preferences, englishUI bool) {
	if store == nil {
		if !preferencesEnabled() {
			return
		}
		fallback, err := session.DefaultPreferencesStore()
		if err != nil {
			panel.service, panel.err = nil, err
			return
		}
		store = &fallback
	}
	panel.configure(store.Path, prefs, englishUI)
}

func (panel *updatePanel) syncSource(prefs *session.Preferences, englishUI bool) bool {
	resetUpdateHistory(panel)
	target := updatecoord.EffectiveUpdateSource(prefs.UpdateSource, englishUI)
	if setter, ok := panel.service.(updateSourceSetter); ok {
		setter.SetSource(target)
		return false
	}
	return !panel.busy() && panel.refreshCancel == nil && panel.offer == nil && panel.prepared == nil
}

func (panel *updatePanel) switchChannel() {
	panel.bindController()
	resetUpdateHistory(panel)
	panel.stopAutomaticTimer()
	panel.prepared.Close()
	panel.notesScroll = 0
	panel.controller.Reset()
}

func (state *model) startUpdateCheck() {
	state.updates.startCheck(false, &state.preferences, &state.chrome.locale, state.runtime.delivery.Post, state.invalidator.Invalidate)
}

func (panel *updatePanel) startCheck(automatic bool, prefs *session.Preferences, locale *i18n.LocaleResolver, post func(func()) bool, invalidate func()) {
	panel.bindController()
	panel.controller.StartCheck(panel.service, updatecoord.CheckOptions{
		Automatic:  automatic,
		AutoUpdate: prefs.AutoUpdate,
		Source: func() string {
			return updatecoord.EffectiveUpdateSource(prefs.UpdateSource, updatecoord.UpdateEnglishUI(prefs.Language, locale))
		},
		Delivery: updatecoord.Delivery{Post: post, Invalidate: invalidate},
	})
}

func (panel *updatePanel) startDownload(prefs *session.Preferences, locale *i18n.LocaleResolver, post func(func()) bool, invalidate func()) {
	panel.bindController()
	panel.controller.StartDownload(panel.service, updatecoord.DownloadOptions{
		Automatic:  panel.automatic,
		AutoUpdate: prefs.AutoUpdate,
		Source:     updatecoord.EffectiveUpdateSource(prefs.UpdateSource, updatecoord.UpdateEnglishUI(prefs.Language, locale)),
		Delivery:   updatecoord.Delivery{Post: post, Invalidate: invalidate},
	})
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

func (panel *updatePanel) setPrompt(visible bool) {
	panel.controller.SetPrompt(visible)
	panel.prompt = visible
}

func (panel *updatePanel) dismissUpdatePrompt() {
	panel.setPrompt(false)
	panel.notesRect = ui.Rect{}
}

func (panel *updatePanel) confirmAutomatic(requestInstall func()) {
	if !panel.prompt || panel.prepared == nil || panel.busy() {
		return
	}
	panel.setPrompt(false)
	panel.autoInstall = true
	requestInstall()
	if !panel.quitPending && !panel.installing {
		panel.autoInstall = false
		panel.setPrompt(true)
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
		if updatecoord.SelectedUpdateChannel(state.preferences.UpdateChannel, buildinfo.Channel) != buildinfo.Channel {
			return local("所选通道暂无不低于当前版本的发布。", "No release in this channel at or above your version.")
		}
		return local("已是最新版本", "You're up to date")
	case updateAvailable:
		verTag := "v" + strings.TrimPrefix(panel.offer.Version, "v")
		_, shortSrc := updatecoord.UpdateSourceLabels(updatecoord.EffectiveUpdateSource(state.preferences.UpdateSource, !state.effectiveLocale().Chinese()), local)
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
			activeSrc = updatecoord.EffectiveUpdateSource(state.preferences.UpdateSource, !state.effectiveLocale().Chinese())
		}
		fullSrc, _ := updatecoord.UpdateSourceLabels(activeSrc, local)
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
			_, shortSrc := updatecoord.UpdateSourceLabels(panel.prepared.SourceUsed, local)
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
	value := updatecoord.FormatDiagnostics(updatecoord.Diagnostics{
		Version: buildinfo.Version, Channel: buildinfo.Channel, Commit: buildinfo.Commit,
		UpdateChannel: state.preferences.UpdateChannel, UpdateSource: state.preferences.UpdateSource,
		EnglishUI: !state.effectiveLocale().Chinese(), Platform: runtime.GOOS + "/" + runtime.GOARCH,
		GoVersion: runtime.Version(), VivaVersion: buildinfo.VivaVersion(), InstalledChannel: buildinfo.Channel,
	})
	if err := vivaapp.SetClipboardText(value); err != nil {
		state.settings.feedback = state.local("复制失败：", "Couldn't copy diagnostics: ") + err.Error()
		return
	}
	state.updates.copied = true
	state.settings.feedback = ""
}

package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"time"

	"github.com/vivaui/viva/ui"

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
	updatecoord.State
	service                updateService
	quit                   func()
	quitPending            bool
	installing             bool
	copied                 bool
	autoInstall            bool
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
	return panel.Cancel != nil || panel.installing || panel.quitPending
}

func (panel *updatePanel) bindController() {
	panel.controller.Bind(panel.applyState, panel.busy)
}

func (panel *updatePanel) applyState(state updatecoord.State) {
	if state.Offer != panel.Offer || state.Phase == updateReady && panel.Phase != updateReady {
		panel.notesScroll = 0
	}
	panel.State = state
}

func (panel *updatePanel) close() {
	panel.bindController()
	panel.closed = true
	panel.coord.Close()
	resetUpdateHistory(panel)
	panel.controller.Close(panel.installing)
	if !panel.installing {
		panel.Prepared.Close()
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
			if panel.Offer != nil {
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
		panel.Err = err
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
			panel.service, panel.Err = nil, err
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
	return !panel.busy() && panel.RefreshCancel == nil && panel.Offer == nil && panel.Prepared == nil
}

func (panel *updatePanel) switchChannel() {
	panel.bindController()
	resetUpdateHistory(panel)
	panel.stopAutomaticTimer()
	panel.Prepared.Close()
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
		Automatic:  panel.Automatic,
		AutoUpdate: prefs.AutoUpdate,
		Source:     updatecoord.EffectiveUpdateSource(prefs.UpdateSource, updatecoord.UpdateEnglishUI(prefs.Language, locale)),
		Delivery:   updatecoord.Delivery{Post: post, Invalidate: invalidate},
	})
}

func (state *model) requestUpdateInstall() {
	panel := &state.updates
	if panel.busy() || panel.Prepared == nil || panel.quit == nil || state.session.Pending() != nil || !state.flushCardDraft() {
		return
	}
	panel.quitPending = true
	state.requestClose(func() {
		panel.quitPending, panel.installing = false, true
		state.openSettingsSection(settingsAbout)
		service, prepared := panel.service, panel.Prepared
		go func() {
			approved := false
			err := service.Install(prepared, func() { approved = true })
			state.runtime.delivery.Post(func() {
				defer state.invalidator.Invalidate()
				panel.installing = false
				panel.autoInstall = false
				if approved {
					panel.Prepared = nil
					prepared.Close()
					state.finishQuitRecovery()
					panel.quit()
					return
				}
				state.persistence.quitDiscarded = false
				if err == nil {
					err = errors.New("installer did not confirm restart")
				}
				panel.Phase, panel.Err = updateFailed, err
			})
		}()
	})
}

func (panel *updatePanel) setPrompt(visible bool) {
	panel.controller.SetPrompt(visible)
	panel.Prompt = visible
}

func (panel *updatePanel) dismissUpdatePrompt() {
	panel.setPrompt(false)
	panel.notesRect = ui.Rect{}
}

func (panel *updatePanel) confirmAutomatic(requestInstall func()) {
	if !panel.Prompt || panel.Prepared == nil || panel.busy() {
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

func (panel *updatePanel) statusText(locale i18n.Locale, prefs *session.Preferences) string {
	return panel.StatusText(locale, prefs.UpdateChannel, prefs.UpdateSource, panel.service != nil, panel.installing)
}

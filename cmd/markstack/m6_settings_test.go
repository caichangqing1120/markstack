package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/update"

	"markstack/internal/session"
	"markstack/internal/updatecoord"
	"markstack/internal/updater"
)

func TestM6DriverSettingsAndAbout(t *testing.T) {
	state, driver := testDriver(t)
	store := session.PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	if err := state.enablePreferences(store); err != nil {
		t.Fatal(err)
	}
	state.newDocument()
	clickID(t, driver, fileMenuID)
	clickID(t, driver, menuSettingsID)
	clickID(t, driver, languageEnglishID)
	if !hasText(driver, "General") || !hasText(driver, "Language") {
		t.Fatal("language not applied to settings")
	}
	clickID(t, driver, textLargeID)
	clickID(t, driver, tabNumbersID)
	scrollSettings(t, driver, 1000)
	clickID(t, driver, configDirectoryID)
	if opened, ok := driver.LastRevealedPath(); !ok || opened != store.Path {
		t.Fatalf("config directory: %q, %t", opened, ok)
	}
	clickID(t, driver, settingsWritingID)
	clickID(t, driver, sourceSizeIncreaseID)
	clickID(t, driver, settingsAboutID)
	clickID(t, driver, autoCheckUpdatesID)
	clickID(t, driver, autoUpdateID)
	clickID(t, driver, copyDiagnosticsID)
	if !hasText(driver, "Copied") {
		t.Fatal("clipboard confirmation missing")
	}
	if diagnostics := driver.Clipboard(); !strings.Contains(diagnostics, "Platform:") || !strings.Contains(diagnostics, "Viva:") || strings.Contains(diagnostics, store.Path) {
		t.Fatalf("diagnostics copy = %q", diagnostics)
	}
	scrollSettings(t, driver, 1000)
	clickID(t, driver, projectIssuesID)
	if opened, ok := driver.LastOpenedURL(); !ok || opened != projectURL+"/issues" {
		t.Fatalf("issues link = %q, %t", opened, ok)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if !hasText(driver, "1. "+state.session.Tabs[0].Title) {
		t.Fatal("tab number not shown")
	}
	if handled, err := driver.ShortcutChord(gfx.ModifierAlt, '1'); err != nil || !handled || state.session.Active != 0 {
		t.Fatalf("tab shortcut: handled=%t active=%d err=%v", handled, state.session.Active, err)
	}
	stored, err := store.Load()
	if err != nil || stored.Language != "en" || stored.UITextSize != "large" || !stored.ShowTabNumbers || !stored.AutoCheckUpdates || !stored.AutoUpdate || stored.SourceSize != 18 || stored.ReadingSize != 16 {
		t.Fatalf("persisted settings %+v, %v", stored, err)
	}
	clickID(t, driver, fileMenuID)
	clickID(t, driver, menuSettingsID)
	scrollSettings(t, driver, 1000)
	clickID(t, driver, resetPreferencesID)
	if err := driver.Key(gfx.KeyEscape, 0); err != nil || !state.settingsOpen || state.preferences != stored {
		t.Fatal("reset confirmation did not cancel safely")
	}
	clickID(t, driver, resetPreferencesID)
	clickID(t, driver, confirmResetPreferencesID)
	if defaults, err := store.Load(); err != nil || defaults != session.DefaultPreferences() {
		t.Fatalf("reset failed: %+v, %v", defaults, err)
	}
}

func TestM6DriverUpdateChannelSelection(t *testing.T) {
	state, driver := testDriver(t)
	store := session.PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	if err := state.enablePreferences(store); err != nil {
		t.Fatal(err)
	}
	if selected := updatecoord.SelectedUpdateChannel(state.preferences.UpdateChannel, "beta"); selected != "beta" {
		t.Fatalf("beta build default channel = %q", selected)
	}
	if selected := updatecoord.SelectedUpdateChannel(state.preferences.UpdateChannel, "stable"); selected != "stable" {
		t.Fatalf("stable build default channel = %q", selected)
	}
	if got := updatecoord.UpdateFeedURL("stable", "beta", "own", "beta-feed", "stable-feed"); got != "stable-feed" {
		t.Fatalf("selected stable feed = %q", got)
	}
	if got := updatecoord.UpdateFeedURL("beta", "stable", "own", "beta-feed", "stable-feed"); got != "beta-feed" {
		t.Fatalf("selected beta feed = %q", got)
	}
	clickID(t, driver, fileMenuID)
	clickID(t, driver, menuSettingsID)
	clickID(t, driver, settingsAboutID)
	clickID(t, driver, updateBetaID)
	if stored, err := store.Load(); err != nil || stored.UpdateChannel != "beta" || !hasText(driver, "Beta") {
		t.Fatalf("beta channel was not saved: %+v, %v", stored, err)
	}
	clickID(t, driver, updateStableID)
	if stored, err := store.Load(); err != nil || stored.UpdateChannel != "stable" {
		t.Fatalf("stable channel was not saved: %+v, %v", stored, err)
	}
}

func TestM6DriverUpdateChannelSwitchClearsPendingPackage(t *testing.T) {
	state, _ := testDriver(t)
	store := session.PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	if err := state.enablePreferences(store); err != nil {
		t.Fatal(err)
	}
	state.updates.Offer = &updater.Offer{Version: "0.2.0"}
	state.updates.Prepared = &updater.Prepared{}
	state.updates.Phase = updateReady
	state.updates.setPrompt(true)
	next := state.preferences
	next.UpdateChannel = "beta"
	if err := state.applyPreferences(next); err != nil {
		t.Fatal(err)
	}
	if state.updates.Offer != nil || state.updates.Prepared != nil || state.updates.Prompt || state.updates.Phase != updateIdle {
		t.Fatal("switching update channels retained the previous channel's package")
	}
	state.updates.Cancel = func() {}
	next.UpdateChannel = "stable"
	if err := state.applyPreferences(next); err == nil {
		t.Fatal("changed update channel while an update was running")
	}
	if stored, err := store.Load(); err != nil || stored.UpdateChannel != "beta" {
		t.Fatalf("busy channel change was persisted: %+v, %v", stored, err)
	}
	state.updates.Cancel = nil
}

func TestM6DriverMissingUpdateChannelStatus(t *testing.T) {
	state, _ := testDriver(t)
	state.preferences.Language = "en"
	state.updates.Err = updater.ErrNoRelease
	if status := state.updates.statusText(state.effectiveLocale(), &state.preferences); status != "No releases in this update channel yet." {
		t.Fatalf("missing update channel status = %q", status)
	}
	state.updates.Err = nil
	state.updates.service = &driverUpdateService{}
	state.updates.Phase = updateCurrent
	state.preferences.UpdateChannel = "beta"
	if status := state.updates.statusText(state.effectiveLocale(), &state.preferences); status != "No release in this channel at or above your version." {
		t.Fatalf("older cross-channel status = %q", status)
	}
}

func TestPDFSettingsPersistAndApplyAtExport(t *testing.T) {
	requirePDFFont(t)
	state, driver := testDriver(t)
	root := t.TempDir()
	store := session.PreferencesStore{Path: filepath.Join(root, "private", "settings.json")}
	if err := state.enablePreferences(store); err != nil {
		t.Fatal(err)
	}
	if err := driver.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, fileMenuID)
	clickID(t, driver, menuSettingsID)
	clickID(t, driver, languageEnglishID)
	clickID(t, driver, settingsWritingID)
	for range 50 {
		if hasText(driver, "PDF Export") && hasText(driver, "Running header") && hasText(driver, "Page numbers") && hasText(driver, "Layout preset") {
			break
		}
		scrollSettings(t, driver, 72)
	}
	if !hasText(driver, "PDF Export") || !hasText(driver, "Running header") || !hasText(driver, "Page numbers") || !hasText(driver, "Layout preset") {
		t.Fatal("English PDF settings labels are missing")
	}
	clickID(t, driver, pdfHeaderID)
	clickID(t, driver, pdfFooterID)
	clickID(t, driver, pdfCompactID)
	if stored, err := store.Load(); err != nil || !stored.PDFHeader || !stored.PDFFooter || stored.PDFPreset != "compact" {
		t.Fatalf("PDF settings were not saved: %+v, %v", stored, err)
	}
	clickID(t, driver, settingsCloseID)
	state.newDocument()
	current := state.session.Current()
	current.Replace("# Body\n\n" + strings.Repeat("One line of body text.\n\n", 62))
	target := filepath.Join(root, "export.pdf")
	state.exportPDFWithPicker(func(app.SaveFileOptions) (string, error) { return target, nil })
	waitForDirectExport(t, state, driver)
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("PDF was not exported: %v (%s)", err, state.message)
	}
	pages := inspectExportedPDF(t, data).pageTexts
	if len(pages) != 2 || !slices.Contains(pages[0], "1 / 2") || !slices.Contains(pages[1], "2 / 2") || !slices.Contains(pages[1], current.Title) {
		t.Fatalf("PDF settings not applied: %q", pages)
	}
}

type driverUpdateService struct {
	checked           chan struct{}
	started           chan struct{}
	waitForCancel     bool
	checkWait         bool
	noUpdate          bool
	installErr        error
	installed         int
	failPrepareOnce   atomic.Bool
	prepareAttempts   atomic.Int32
	source            atomic.Value
	lastPrepareSource atomic.Value
}

func (service *driverUpdateService) SetSource(source string) {
	service.source.Store(source)
}

func (service *driverUpdateService) currentSource() string {
	if v, ok := service.source.Load().(string); ok && v != "" {
		return v
	}
	return updater.SourceGitHub
}

func (service *driverUpdateService) Check(ctx context.Context) (*updater.Offer, error) {
	if service.checked != nil {
		service.checked <- struct{}{}
	}
	if service.checkWait {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if service.noUpdate {
		return nil, nil
	}
	return &updater.Offer{Version: "0.2.0", PatchSize: 1468006, FullSize: 20237517}, nil
}

func TestM6DriverStartupCheckIsOptIn(t *testing.T) {
	state, _ := testDriver(t)
	service := &driverUpdateService{checked: make(chan struct{}, 1)}
	state.updates.service = service
	state.startUpdateCheckOnLaunch()
	if state.updates.busy() {
		t.Fatal("startup check was scheduled without opt-in")
	}
	state.preferences.AutoCheckUpdates = true
	state.startUpdateCheckOnLaunch()
	select {
	case <-service.checked:
	case <-time.After(3 * time.Second):
		t.Fatal("startup check was not scheduled after opt-in")
	}
}

func TestM6DriverAutomaticUpdateSchedule(t *testing.T) {
	state, driver := testDriver(t)
	service := &driverUpdateService{checked: make(chan struct{}, 8), noUpdate: true}
	state.updates.service = service
	state.updates.initialDelay = 15 * time.Millisecond
	state.updates.interval = 30 * time.Millisecond
	t.Cleanup(state.updates.close)
	state.preferences.AutoCheckUpdates = true
	state.preferences.AutoUpdate = true
	state.startUpdateCheckOnLaunch()
	if len(service.checked) != 0 || !state.updates.coord.Armed() {
		t.Fatal("automatic check ran before startup delay")
	}
	advanceUntil := func(count int) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for (len(service.checked) < count || state.updates.Phase != updateCurrent) && time.Now().Before(deadline) {
			if err := driver.Advance(time.Millisecond); err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Millisecond)
		}
		if len(service.checked) < count || state.updates.Phase != updateCurrent {
			t.Fatalf("checks=%d phase=%d, want %d completed checks", len(service.checked), state.updates.Phase, count)
		}
	}
	advanceUntil(1)
	advanceUntil(2)
	next := state.preferences
	next.AutoUpdate = false
	if err := state.applyPreferences(next); err != nil {
		t.Fatal(err)
	}
	if state.updates.coord.Armed() {
		t.Fatal("turning off automatic updates left a timer")
	}
	time.Sleep(50 * time.Millisecond)
	if err := driver.Advance(time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if len(service.checked) != 2 {
		t.Fatalf("automatic check continued after disabling: %d", len(service.checked))
	}
}

func TestM6DriverDisablingAutomaticUpdateCancelsActiveCheck(t *testing.T) {
	state, driver := testDriver(t)
	service := &driverUpdateService{checked: make(chan struct{}, 1), checkWait: true}
	state.updates.service = service
	state.updates.initialDelay = 5 * time.Millisecond
	t.Cleanup(state.updates.close)
	state.preferences.AutoUpdate = true
	state.startUpdateCheckOnLaunch()
	deadline := time.Now().Add(2 * time.Second)
	for len(service.checked) == 0 && time.Now().Before(deadline) {
		if err := driver.Advance(time.Millisecond); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
	if len(service.checked) == 0 || state.updates.Cancel == nil {
		t.Fatal("automatic check did not start")
	}
	next := state.preferences
	next.AutoUpdate = false
	if err := state.applyPreferences(next); err != nil {
		t.Fatal(err)
	}
	for state.updates.Cancel != nil && time.Now().Before(deadline) {
		if err := driver.Advance(time.Millisecond); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
	if state.updates.Cancel != nil || state.updates.Phase != updateCanceled || state.updates.Prepared != nil || state.updates.Prompt {
		t.Fatalf("disabled automatic update still active: %+v", &state.updates)
	}
}

func TestM6DriverEnablingAutomaticUpdateDownloadsAvailableOffer(t *testing.T) {
	state, driver := testDriver(t)
	state.updates.service = &driverUpdateService{}
	t.Cleanup(state.updates.close)
	state.startUpdateCheck()
	deadline := time.Now().Add(2 * time.Second)
	for state.updates.Offer == nil && time.Now().Before(deadline) {
		if err := driver.Advance(time.Millisecond); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
	if state.updates.Offer == nil || state.updates.Prepared != nil {
		t.Fatal("manual check did not leave an available update")
	}
	next := state.preferences
	next.AutoUpdate = true
	if err := state.applyPreferences(next); err != nil {
		t.Fatal(err)
	}
	for !state.updates.Prompt && time.Now().Before(deadline) {
		if err := driver.Advance(time.Millisecond); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
	if state.updates.Prepared == nil || !state.updates.Prompt {
		t.Fatal("automatic update did not download the already-available offer")
	}
}

func TestM6DriverAutomaticDownloadRetriesAfterFailure(t *testing.T) {
	state, driver := testDriver(t)
	service := &driverUpdateService{checked: make(chan struct{}, 8)}
	service.failPrepareOnce.Store(true)
	state.updates.service = service
	state.updates.initialDelay = 5 * time.Millisecond
	state.updates.interval = 30 * time.Millisecond
	state.preferences.AutoUpdate = true
	t.Cleanup(state.updates.close)
	state.startUpdateCheckOnLaunch()
	deadline := time.Now().Add(2 * time.Second)
	for state.updates.Phase != updateFailed && time.Now().Before(deadline) {
		if err := driver.Advance(time.Millisecond); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
	if state.updates.Phase != updateFailed || service.prepareAttempts.Load() != 1 || state.updates.Offer == nil {
		t.Fatal("first automatic download did not fail with a retained offer")
	}
	for !state.updates.Prompt && time.Now().Before(deadline) {
		if err := driver.Advance(time.Millisecond); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
	if service.prepareAttempts.Load() != 2 || state.updates.Prepared == nil || !state.updates.Prompt {
		t.Fatalf("automatic update did not retry the same release: attempts=%d phase=%d", service.prepareAttempts.Load(), state.updates.Phase)
	}
	for len(service.checked) < 3 && time.Now().Before(deadline) {
		if err := driver.Advance(time.Millisecond); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
	if len(service.checked) < 3 || service.prepareAttempts.Load() != 2 {
		t.Fatal("hourly check downloaded an already prepared release again")
	}
}

func TestM6DriverAutomaticInstallWaitsForSavedDocuments(t *testing.T) {
	state, driver := testDriver(t)
	state.preferences.Language = "en"
	root := t.TempDir()
	for index := range 2 {
		if index > 0 {
			state.newDocument()
		}
		path := filepath.Join(root, fmt.Sprintf("draft-%d.md", index))
		if err := state.session.Save(state.session.Active, path); err != nil {
			t.Fatal(err)
		}
		state.session.Current().Replace(fmt.Sprintf("unsaved %d", index))
	}
	service := &driverUpdateService{checked: make(chan struct{}, 8)}
	state.updates.service = service
	state.updates.quit = func() {}
	state.preferences.AutoUpdate = true
	state.updates.initialDelay = 5 * time.Millisecond
	state.updates.interval = 30 * time.Millisecond
	t.Cleanup(state.updates.close)
	state.startUpdateCheckOnLaunch()
	deadline := time.Now().Add(2 * time.Second)
	for !state.updates.Prompt && time.Now().Before(deadline) {
		if err := driver.Advance(time.Millisecond); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
	if !state.updates.Prompt || service.installed != 0 || !hasText(driver, "Save your open documents") || !hasText(driver, "Version 0.2.0") {
		t.Fatal("automatic download did not wait for an explicit install decision")
	}
	for len(service.checked) < 2 && time.Now().Before(deadline) {
		if err := driver.Advance(time.Millisecond); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
	if len(service.checked) < 2 || !state.updates.Prompt || state.updates.Prepared == nil {
		t.Fatal("hourly check disrupted a pending install prompt")
	}
	if err := driver.Key(gfx.KeyTab, 0); err != nil {
		t.Fatal(err)
	}
	if driver.Snapshot().Focused != updateConfirmID {
		t.Fatalf("keyboard focus did not reach update confirmation: %v", driver.Snapshot().Focused)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil || state.updates.Prompt {
		t.Fatalf("Escape did not defer the update: %v", err)
	}
	state.updates.setPrompt(true)
	state.invalidator.Invalidate()
	if err := driver.Advance(time.Millisecond); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, updateLaterID)
	if state.updates.Prompt || service.installed != 0 || state.updates.Prepared == nil {
		t.Fatal("Later unexpectedly installed or discarded the verified update")
	}
	state.updates.setPrompt(true)
	state.invalidator.Invalidate()
	if err := driver.Advance(time.Millisecond); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, updateConfirmID)
	if state.session.Pending() == nil || service.installed != 0 {
		t.Fatal("automatic install bypassed the first unsaved document")
	}
	clickID(t, driver, cancelConfirmID)
	if state.session.Pending() != nil || service.installed != 0 || !state.session.Tabs[0].Dirty() || !state.session.Tabs[1].Dirty() {
		t.Fatal("canceled automatic install changed unsaved documents")
	}
	state.updates.setPrompt(true)
	state.invalidator.Invalidate()
	if err := driver.Advance(time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyTab, 0); err != nil {
		t.Fatal(err)
	}
	if driver.Snapshot().Focused != updateConfirmID {
		t.Fatalf("keyboard focus did not reach install button: %v", driver.Snapshot().Focused)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	want := make(map[string]string)
	for index := range 2 {
		want[filepath.Join(root, fmt.Sprintf("draft-%d.md", index))] = fmt.Sprintf("unsaved %d", index)
	}
	for range 2 {
		if state.session.Pending() == nil || service.installed != 0 || !hasText(driver, "Save this document before updating") {
			t.Fatal("install bypassed an unsaved document")
		}
		for _, hit := range driver.Snapshot().Hits {
			if hit.ID == discardConfirmID {
				t.Fatal("automatic install offered to discard unsaved work")
			}
		}
		path := state.session.Pending().Document.Path
		clickID(t, driver, saveConfirmID)
		body, err := os.ReadFile(path)
		if err != nil || string(body) != want[path] {
			t.Fatalf("draft %s was not saved: %q, %v", path, body, err)
		}
	}
	deadline = time.Now().Add(2 * time.Second)
	for state.updates.installing && time.Now().Before(deadline) {
		if err := driver.Advance(time.Millisecond); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
	if service.installed != 1 {
		t.Fatal("installation did not start after all documents were saved")
	}
}

func (service *driverUpdateService) Prepare(ctx context.Context, _ *updater.Offer, progress func(updater.Progress)) (*updater.Prepared, error) {
	service.prepareAttempts.Add(1)
	src := service.currentSource()
	service.lastPrepareSource.Store(src)
	if service.failPrepareOnce.Swap(false) {
		return nil, errors.New("temporary download failure")
	}
	progress(updater.Progress{Done: 50, Total: 100, Delta: true, Source: src})
	if service.waitForCancel {
		close(service.started)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return &updater.Prepared{SourceUsed: src}, nil
}

func (service *driverUpdateService) Install(_ *updater.Prepared, quit func()) error {
	service.installed++
	if service.installErr != nil {
		return service.installErr
	}
	quit()
	return nil
}

func TestM6DriverUpdateFlowAndQuitGate(t *testing.T) {
	state, driver := testDriver(t)
	state.preferences.Language = "en"
	service := &driverUpdateService{started: make(chan struct{}), waitForCancel: true, installErr: fmt.Errorf("dpkg: %w", update.ErrManagedExternally)}
	state.updates.service = service
	quit := false
	state.updates.quit = func() { quit = true }
	advanceUntil := func(condition func() bool) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for !condition() && time.Now().Before(deadline) {
			if err := driver.Advance(time.Millisecond); err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Millisecond)
		}
		if !condition() {
			t.Fatal("update UI did not reach expected state")
		}
	}
	draft := state.session.Current()
	draft.Editor.Insert("unsaved draft")
	clickID(t, driver, settingsToggleID)
	clickID(t, driver, settingsAboutID)
	if !hasText(driver, "About & Updates") {
		t.Fatal("settings did not open About & Updates")
	}
	clickID(t, driver, checkUpdatesID)
	advanceUntil(func() bool { return state.updates.Offer != nil })
	if !hasText(driver, "Delta 1.4 MiB") || hasText(driver, "Full 19.3 MiB") {
		t.Fatal("update size badge should display delta size without full package size")
	}
	clickID(t, driver, downloadUpdateID)
	select {
	case <-service.started:
	case <-time.After(3 * time.Second):
		t.Fatal("download not started")
	}
	advanceUntil(func() bool { return hasText(driver, "50%") })
	clickID(t, driver, cancelUpdateID)
	advanceUntil(func() bool { return !state.updates.busy() })
	if !hasText(driver, "Update canceled") {
		t.Fatal("cancel feedback missing")
	}
	service.waitForCancel = false
	clickID(t, driver, downloadUpdateID)
	advanceUntil(func() bool { return state.updates.Prepared != nil })
	clickID(t, driver, installUpdateID)
	if state.session.Pending() == nil || service.installed != 0 {
		t.Fatal("installed before resolving dirty draft")
	}
	clickID(t, driver, cancelConfirmID)
	if !state.settingsOpen || service.installed != 0 || quit || !draft.Dirty() {
		t.Fatal("cancel lost draft or started install")
	}
	clickID(t, driver, installUpdateID)
	clickID(t, driver, discardConfirmID)
	advanceUntil(func() bool { return !state.updates.installing })
	if service.installed != 1 || quit || state.persistence.recovery.Discarded() || !draft.Dirty() || !strings.Contains(state.updates.statusText(state.effectiveLocale(), &state.preferences), "package manager") {
		t.Fatalf("managed install: %q, draft=%v quit=%v", state.updates.statusText(state.effectiveLocale(), &state.preferences), draft.Dirty(), quit)
	}
	service.installErr = nil
	clickID(t, driver, installUpdateID)
	clickID(t, driver, discardConfirmID)
	advanceUntil(func() bool { return quit })
	if service.installed != 2 || !state.persistence.recovery.Discarded() {
		t.Fatal("approved install did not finish shutdown")
	}
}

func TestM6DriverUpdateSourceSelectionAndFallbackStatus(t *testing.T) {
	if got := updatecoord.SelectedUpdateSource("", false); got != updater.SourceCNB {
		t.Fatalf("Chinese auto source = %q, want cnb", got)
	}
	if got := updatecoord.SelectedUpdateSource("", true); got != updater.SourceGitHub {
		t.Fatalf("English auto source = %q, want github", got)
	}
	if got := updatecoord.SelectedUpdateSource(updater.SourceCNB, true); got != updater.SourceCNB {
		t.Fatalf("explicit CNB source = %q", got)
	}
	if got := updatecoord.SelectedUpdateSource(updater.SourceGitHub, false); got != updater.SourceGitHub {
		t.Fatalf("explicit GitHub source = %q", got)
	}

	state, driver := testDriver(t)
	store := session.PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	if err := state.enablePreferences(store); err != nil {
		t.Fatal(err)
	}
	state.preferences.Language = "zh-CN"
	service := &driverUpdateService{checked: make(chan struct{}, 8)}
	state.updates.service = service
	if err := driver.Resize(1200, 800); err != nil {
		t.Fatal(err)
	}

	// 1. Searching "CNB" in Settings Search navigates directly to About & Updates.
	state.openSettingsSection(settingsGeneral)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, settingsSearchID)
	if err := driver.Type("CNB"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, settingsSearchHits.At(0))
	if state.settings.section != settingsAbout {
		t.Fatalf("CNB search navigated to %v, want settingsAbout", state.settings.section)
	}

	advanceUntil := func(condition func() bool) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for !condition() && time.Now().Before(deadline) {
			if err := driver.Advance(time.Millisecond); err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Millisecond)
		}
		if !condition() {
			t.Fatal("update UI did not reach expected state")
		}
	}

	// 2. Discover an offer, then toggle CNB <-> GitHub WITHOUT discarding panel.offer before clicking Download.
	clickID(t, driver, checkUpdatesID)
	advanceUntil(func() bool { return state.updates.Phase == updateAvailable && state.updates.Offer != nil })
	discoveredOffer := state.updates.Offer
	if !hasText(driver, "CNB 国内源") {
		t.Fatalf("expected default CNB source label in zh-CN About view, status=%q", state.updates.statusText(state.effectiveLocale(), &state.preferences))
	}

	clickID(t, driver, updateSourceGitHubID)
	if stored, err := store.Load(); err != nil || stored.UpdateSource != updater.SourceGitHub {
		t.Fatalf("persisted UpdateSource = %q, err=%v", stored.UpdateSource, err)
	}
	if state.updates.Offer != discoveredOffer || state.updates.Phase != updateAvailable {
		t.Fatalf("toggling download source discarded offer: phase=%v offer=%+v", state.updates.Phase, state.updates.Offer)
	}
	if service.currentSource() != updater.SourceGitHub || !strings.Contains(state.updates.statusText(state.effectiveLocale(), &state.preferences), "GitHub 官方") {
		t.Fatalf("source not updated in-place: service=%q status=%q", service.currentSource(), state.updates.statusText(state.effectiveLocale(), &state.preferences))
	}

	// Simulate failed Prepare on GitHub, then toggle to CNB and click Retry (downloadUpdateID) without re-checking.
	checksBefore := len(service.checked)
	service.failPrepareOnce.Store(true)
	clickID(t, driver, downloadUpdateID)
	advanceUntil(func() bool { return state.updates.Phase == updateFailed })
	if state.updates.Offer != discoveredOffer {
		t.Fatal("failed Prepare lost offer")
	}
	clickID(t, driver, updateSourceCNBID)
	if stored, err := store.Load(); err != nil || stored.UpdateSource != updater.SourceCNB {
		t.Fatalf("persisted UpdateSource = %q, err=%v", stored.UpdateSource, err)
	}
	if state.updates.Offer != discoveredOffer || service.currentSource() != updater.SourceCNB {
		t.Fatalf("toggling source in updateFailed lost offer or did not set CNB: offer=%+v src=%q", state.updates.Offer, service.currentSource())
	}
	clickID(t, driver, downloadUpdateID)
	advanceUntil(func() bool { return state.updates.Phase == updateReady && state.updates.Prepared != nil })
	if len(service.checked) != checksBefore {
		t.Fatalf("Retry after Prepare failure re-ran Check (%d -> %d) instead of downloading existing offer", checksBefore, len(service.checked))
	}
	if got, _ := service.lastPrepareSource.Load().(string); got != updater.SourceCNB {
		t.Fatalf("Prepare used source %q, want cnb", got)
	}

	// 3. Verify localized downloading, fallback, and dual-source failure status texts (zh-CN & en).
	state.updates.Err = nil
	state.updates.Phase = updateDownloading
	state.updates.Progress = updater.Progress{Done: 20, Total: 100, Source: updater.SourceCNB, Fallback: false}
	if got := state.updates.statusText(state.effectiveLocale(), &state.preferences); got != "正在从 CNB 国内源下载 v0.2.0…" {
		t.Fatalf("zh normal download status = %q", got)
	}
	state.updates.Progress = updater.Progress{Done: 40, Total: 100, Source: updater.SourceGitHub, Fallback: true}
	if got := state.updates.statusText(state.effectiveLocale(), &state.preferences); got != "主源不可用，已自动切换至 GitHub 官方源下载 v0.2.0…" {
		t.Fatalf("zh fallback download status = %q", got)
	}
	state.preferences.Language = "en"
	if got := state.updates.statusText(state.effectiveLocale(), &state.preferences); got != "Primary unreachable; downloading v0.2.0 via fallback (GitHub)…" {
		t.Fatalf("en fallback download status = %q", got)
	}
	state.updates.Progress = updater.Progress{Done: 40, Total: 100, Source: updater.SourceCNB, Fallback: false}
	if got := state.updates.statusText(state.effectiveLocale(), &state.preferences); got != "Downloading v0.2.0 via CNB…" {
		t.Fatalf("en normal download status = %q", got)
	}

	state.updates.Phase = updateFailed
	state.updates.Err = fmt.Errorf("%w (cnb: 502; github: 503)", updater.ErrAllSourcesFailed)
	if title, _ := state.updates.ErrorSummary(state.effectiveLocale()); title != "Both CNB and GitHub update sources failed" {
		t.Fatalf("en dual-source failure summary = %q", title)
	}
	state.preferences.Language = "zh-CN"
	if title, _ := state.updates.ErrorSummary(state.effectiveLocale()); title != "CNB 与 GitHub 双源均连接失败，请检查网络后重试" {
		t.Fatalf("zh dual-source failure summary = %q", title)
	}
}

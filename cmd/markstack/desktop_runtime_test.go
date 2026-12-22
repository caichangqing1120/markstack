package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"markstack/internal/session"
	"markstack/internal/workspace"
)

type desktopTestHost struct {
	windows     []*desktopTestWindow
	dock        []app.MenuBarItem
	jump        app.JumpList
	openFile    func(string)
	reopen      func()
	quitRequest func()
	quits       int
}

type desktopTestWindow struct {
	driver      *app.Driver
	config      app.Config
	closed      func()
	isClosed    bool
	title       string
	document    app.DocumentIdentity
	minimizes   int
	shows       int
	minimizeErr error
}

func (host *desktopTestHost) OpenWindow(config app.Config, canvas *gfx.Canvas, closed func()) (app.WindowControl, error) {
	driver, err := app.NewDriver(config, canvas)
	if err != nil {
		return nil, err
	}
	window := &desktopTestWindow{driver: driver, config: config, closed: closed, title: config.Title}
	host.windows = append(host.windows, window)
	return window, nil
}

func (*desktopTestHost) AddStatusItem(app.StatusItemConfig) (app.StatusItemControl, error) {
	return nil, app.ErrUnsupported
}
func (*desktopTestHost) SetDockBadge(string)                     {}
func (*desktopTestHost) SetProgress(float32)                     {}
func (host *desktopTestHost) Quit()                              { host.quits++ }
func (*desktopTestHost) Post(fn func())                          { fn() }
func (*desktopTestHost) SetMenuBar([]app.Menu) error             { return nil }
func (host *desktopTestHost) SetOpenFileHandler(fn func(string)) { host.openFile = fn }
func (host *desktopTestHost) SetReopenHandler(fn func())         { host.reopen = fn }
func (host *desktopTestHost) SetQuitRequestHandler(fn func())    { host.quitRequest = fn }
func (host *desktopTestHost) SetDockMenu(items []app.MenuBarItem) error {
	host.dock = items
	return nil
}
func (host *desktopTestHost) SetJumpList(value app.JumpList) error { host.jump = value; return nil }

func (window *desktopTestWindow) Close() {
	if !window.isClosed {
		window.isClosed = true
		window.driver.Close()
		window.closed()
	}
}
func (*desktopTestWindow) Hide() {}
func (window *desktopTestWindow) Show() {
	window.shows++
	window.config.OnMinimize(false)
	window.config.OnActivate()
}
func (*desktopTestWindow) Frame() (gfx.Rect, bool) { return gfx.Rect{}, true }
func (window *desktopTestWindow) SetTitle(value string) error {
	window.title = value
	return nil
}
func (window *desktopTestWindow) SetDocumentIdentity(value app.DocumentIdentity) error {
	window.document = value
	return nil
}
func (window *desktopTestWindow) Minimize() error {
	if window.minimizeErr != nil {
		return window.minimizeErr
	}
	window.minimizes++
	window.config.OnMinimize(true)
	return nil
}

func withDesktopRuntime(t *testing.T, state *model, check func(*desktopTestHost)) {
	t.Helper()
	t.Setenv("VIVA_HEADLESS", "1")
	state.preferences.AutoUpdate = false
	state.preferences.AutoCheckUpdates = false
	state.quickCapture.shortcutInstalled = true
	host := &desktopTestHost{}
	app.UseApplicationRunner(func(start func(app.Host) error) error {
		if err := start(host); err != nil {
			return err
		}
		defer func() {
			for _, window := range host.windows {
				window.Close()
			}
		}()
		check(host)
		return nil
	})
	defer app.UseApplicationRunner(nil)
	if err := runApp(state); err != nil {
		t.Fatal(err)
	}
}

func TestWindowIdentityTracksLiveDirtySaveAsRenameAndUntitled(t *testing.T) {
	root := workspace.CleanResolvedPath(t.TempDir())
	path := filepath.Join(root, "first.md")
	if err := os.WriteFile(path, []byte("# Saved"), 0o600); err != nil {
		t.Fatal(err)
	}
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	withDesktopRuntime(t, state, func(host *desktopTestHost) {
		window := host.windows[0]
		if window.document.Path != path || window.document.Edited || window.title != "first.md — 墨栈 MarkStack" {
			t.Fatalf("opened document identity = %+v, %q", window.document, window.title)
		}
		state.session.Current().Replace("draft")
		if err := window.driver.Paint(); err != nil {
			t.Fatal(err)
		}
		if !window.document.Edited || !strings.Contains(window.title, "*") {
			t.Fatal("native window did not expose an unsaved document")
		}
		saved := filepath.Join(root, "另存 note.md")
		state.saveActiveWithPicker(true, func(app.SaveFileOptions) (string, error) { return saved, nil })
		if err := window.driver.Paint(); err != nil {
			t.Fatal(err)
		}
		if window.document != (app.DocumentIdentity{Path: saved}) || window.title != "另存 note.md — 墨栈 MarkStack" {
			t.Fatalf("Save As retained stale identity = %+v, %q", window.document, window.title)
		}
		_, renamed, err := state.session.RenameDocument(state.session.Active, "renamed.md")
		if err != nil {
			t.Fatal(err)
		}
		if err := window.driver.Paint(); err != nil {
			t.Fatal(err)
		}
		if window.document.Path != renamed || window.title != "renamed.md — 墨栈 MarkStack" {
			t.Fatal("native identity retained the renamed path")
		}
		state.session.NewDocument()
		if err := window.driver.Paint(); err != nil {
			t.Fatal(err)
		}
		if window.document.Path != "" || window.document.Edited || strings.Contains(window.title, "renamed.md") {
			t.Fatal("untitled document retained another file's identity")
		}
	})
}

func TestCloseMinimizeBoundWindowPreservesRecoveryAndExplicitQuit(t *testing.T) {
	state, store := newPrimaryWithRecovery(t)
	state.preferences.CloseBehavior = "minimize"
	state.session.Current().Replace("window stays recoverable")
	if err := state.flushRecovery(); err != nil {
		t.Fatal(err)
	}
	withDesktopRuntime(t, state, func(host *desktopTestHost) {
		window := host.windows[0]
		closed := false
		window.config.OnCloseRequest(func() { closed = true })
		if closed || window.minimizes != 1 || state.session.Pending() != nil || modelIsClosed(state) {
			t.Fatal("close did not minimize its owning live window")
		}
		loaded, err := store.Load()
		if err != nil || len(loaded.Drafts) != 1 || loaded.Drafts[0].Body != "window stays recoverable" {
			t.Fatal("minimizing changed the committed recovery draft")
		}
		window.minimizeErr = errors.New("window manager refused minimize")
		window.config.OnCloseRequest(func() { closed = true })
		if closed || window.minimizes != 1 || !strings.Contains(state.message, "refused minimize") {
			t.Fatal("minimize failure became a close or fake success")
		}
		host.quitRequest()
		if host.quits != 0 || state.session.Pending() == nil || window.minimizes != 1 {
			t.Fatal("explicit system Quit followed minimize instead of the save gate")
		}
		state.resolve(session.Cancel)
	})
}

func TestNativeDesktopActionsUseSurvivingFocusedWindow(t *testing.T) {
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	state.preferences.OpenExternalInReadMode = true
	path := filepath.Join(workspace.CleanResolvedPath(t.TempDir()), "external.md")
	if err := os.WriteFile(path, []byte("# External"), 0o600); err != nil {
		t.Fatal(err)
	}
	withDesktopRuntime(t, state, func(host *desktopTestHost) {
		if err := state.openNewEmptyWindow(); err != nil {
			t.Fatal(err)
		}
		child := state.runtime.detachedWindows[0].state
		host.openFile(path)
		if child.session.Current().Path != path || child.mode != readMode || state.session.Current().Path != "" {
			t.Fatal("OS Open did not use the focused window and external-open policy")
		}
		if host.reopen == nil {
			t.Fatal("system Reopen has no application route")
		}
		host.windows[0].Close()
		before := host.windows[1].shows
		host.reopen()
		if host.windows[1].shows != before+1 {
			t.Fatal("Reopen did not restore the surviving focused window")
		}
		switch runtime.GOOS {
		case "darwin":
			if len(host.dock) != 1 || host.dock[0].OnSelect == nil {
				t.Fatal("Dock menu has no New Window action")
			}
			host.dock[0].OnSelect()
			if len(host.windows) != 3 || activeWindowModel(state).session.Current().Text() != "" {
				t.Fatal("Dock New Window reused the active document")
			}
		case "windows":
			if !host.jump.Recent || len(host.jump.Tasks) != 1 || len(host.jump.Tasks[0].Arguments) != 1 || host.jump.Tasks[0].Arguments[0] != "--new-window" {
				t.Fatal("Jump List lost native Recent or the explicit New Window launch argument")
			}
		}
	})
}

func TestNativeDesktopMenusRefreshAcrossWindowLocales(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("the platform has no Dock menu or Jump List")
	}
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	state.preferences.Language = "en"
	withDesktopRuntime(t, state, func(host *desktopTestHost) {
		title := func() string {
			if runtime.GOOS == "darwin" {
				return host.dock[0].Title
			}
			return host.jump.Tasks[0].Title
		}
		if title() != "New Window" {
			t.Fatal("desktop action did not use its window locale")
		}
		if err := state.openNewEmptyWindow(); err != nil {
			t.Fatal(err)
		}
		child := state.runtime.detachedWindows[0].state
		child.preferences.Language = "zh-CN"
		if err := host.windows[1].driver.Paint(); err != nil {
			t.Fatal(err)
		}
		if title() != "新窗口" {
			t.Fatal("desktop action kept the previous window language")
		}
		host.windows[0].Show()
		if title() != "New Window" {
			t.Fatal("desktop language cache ignored focus returning to another window")
		}
	})
}

func TestNativeQuitProtectsOtherWindowsAndFocusesTheirDrafts(t *testing.T) {
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	state.preferences.CloseBehavior = "minimize"
	withDesktopRuntime(t, state, func(host *desktopTestHost) {
		state.session.Current().Replace("primary draft")
		if err := state.openNewEmptyWindow(); err != nil {
			t.Fatal(err)
		}
		child := state.runtime.detachedWindows[0].state
		host.quitRequest()
		if host.quits != 0 || activeWindowModel(state) != state || state.session.Current().Text() != "primary draft" {
			t.Fatal("Quit ignored or failed to reveal an unsaved peer window")
		}
		state.session.Current().Replace("")
		child.session.Current().Replace("child draft")
		host.windows[1].Show()
		host.quitRequest()
		if host.quits != 0 || child.session.Pending() == nil || host.windows[1].minimizes != 0 {
			t.Fatal("explicit Quit bypassed its focused draft or followed minimize-on-close")
		}
		child.resolve(session.Cancel)
		if child.session.Current().Text() != "child draft" {
			t.Fatal("canceling explicit Quit lost the focused window draft")
		}
	})
}

func TestOSRecentRemoveOnlyUpdatesHistory(t *testing.T) {
	path := filepath.Join(workspace.CleanResolvedPath(t.TempDir()), "recent.md")
	if err := os.WriteFile(path, []byte("keep file bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.recordRecentFiles([]string{path})
	if _, recorded := driver.LastRecentDocument(); recorded {
		t.Fatal("an unbound model wrote to system history")
	}
	driver.Close()
	state = newModel()
	t.Cleanup(state.shutdownBackground)
	withDesktopRuntime(t, state, func(host *desktopTestHost) {
		window := host.windows[0]
		state.recordRecentFiles([]string{path}) // OS history does not depend on the optional app store.
		if got, recorded := window.driver.LastRecentDocument(); !recorded || got != path {
			t.Fatalf("opened file did not reach the driver desktop boundary: %q, %t", got, recorded)
		}
		state.persistence.recentStore = &session.RecentStore{Path: filepath.Join(t.TempDir(), "private", "recent.json")}
		state.recordRecentFiles([]string{path})
		removeRecentWithFeedback(state, path, true)
		if len(state.persistence.recents.Files) != 0 {
			t.Fatal("remove did not update application history")
		}
		state.recordRecentFiles([]string{path})
		state.clearRecents()
		if len(state.persistence.recents.Files) != 0 {
			t.Fatal("clear did not update application history")
		}
		if raw, err := os.ReadFile(path); err != nil || string(raw) != "keep file bytes" {
			t.Fatal("recent removal changed the source file")
		}
	})
}

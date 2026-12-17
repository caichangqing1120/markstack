package main

import (
	"crypto/rand"
	"log"
	"os"
	"os/exec"
	"sync"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"markstack/internal/session"
)

var defaultWindowProcessLauncher = func(exe string, args []string) error {
	cmd := exec.Command(exe, args...)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	return cmd.Start()
}

type detachedWindowEntry struct {
	state  *model
	window *app.Window
}

type nativeMenuWindowGroup struct {
	primary          *model
	focused          *model
	hasLastKey       bool
	lastKey          nativeMenuKey
	desktopLocale    string
	hasDesktopLocale bool
	// shortcuts is the style and user bindings every window of the group
	// uses, so a window's older copy never writes them back.
	shortcuts groupShortcuts
}

var (
	windowGroupMu sync.Mutex
	windowGroups  = make(map[*model]*nativeMenuWindowGroup)
)

func ensureWindowGroupLocked(state *model) *nativeMenuWindowGroup {
	if g := state.runtime.windowGroup; g != nil {
		return g
	}
	g := &nativeMenuWindowGroup{primary: state, focused: state}
	state.runtime.windowGroup = g
	windowGroups[state] = g
	registerWindowGroupCleanup(state)
	return g
}

func registerWindowGroupCleanup(state *model) {
	if state == nil {
		return
	}
	state.runtime.shutdownHooks = append(state.runtime.shutdownHooks, func() {
		var fallback *model
		windowGroupMu.Lock()
		g := windowGroups[state]
		delete(windowGroups, state)
		if g != nil {
			if g.primary == state {
				g.primary = nil
			}
			if g.focused == state {
				g.focused = nil
			}
			if g.primary != nil && !modelIsClosed(g.primary) {
				g.focused = g.primary
				fallback = g.primary
			} else {
				for candidate, cg := range windowGroups {
					if cg == g && candidate != nil && !modelIsClosed(candidate) {
						g.focused = candidate
						fallback = candidate
						break
					}
				}
			}
		}
		windowGroupMu.Unlock()
		if fallback != nil {
			menuBarController{state: fallback}.syncNativeMenuBar()
		}
	})
}

func linkDetachedWindowGroup(parent, child *model) {
	if parent == nil || child == nil {
		return
	}
	windowGroupMu.Lock()
	g := ensureWindowGroupLocked(parent)
	windowGroups[child] = g
	child.runtime.windowGroup = g
	windowGroupMu.Unlock()
	registerWindowGroupCleanup(child)
}

func activateWindowModel(state *model) {
	if state == nil || modelIsClosed(state) {
		return
	}
	windowGroupMu.Lock()
	g := ensureWindowGroupLocked(state)
	g.focused = state
	windowGroupMu.Unlock()
	menuBarController{state: state}.syncNativeMenuBar()
}

func activeWindowModel(state *model) *model {
	if state == nil {
		return nil
	}
	windowGroupMu.Lock()
	defer windowGroupMu.Unlock()
	g := state.runtime.windowGroup
	if g == nil {
		return state
	}
	if g.focused != nil && !modelIsClosed(g.focused) {
		return g.focused
	}
	if g.primary != nil && !modelIsClosed(g.primary) {
		g.focused = g.primary
		return g.primary
	}
	for candidate, cg := range windowGroups {
		if cg == g && candidate != nil && !modelIsClosed(candidate) {
			g.focused = candidate
			return candidate
		}
	}
	return state
}

func recordNativeMenuSync(state *model, key nativeMenuKey, force bool) bool {
	if state == nil {
		return false
	}
	windowGroupMu.Lock()
	g := ensureWindowGroupLocked(state)
	if !force && g.hasLastKey && g.lastKey == key && state.chrome.lastNativeMenu == key {
		windowGroupMu.Unlock()
		return false
	}
	g.hasLastKey = true
	g.lastKey = key
	windowGroupMu.Unlock()
	state.chrome.lastNativeMenu = key
	return true
}

func newDetachedWindowModel(state *model) *model {
	child := newModel()
	child.wheel.enabled = state.wheel.enabled
	child.runtime.isDetachedWindow = true
	child.persistence.recoveryBasePath = state.persistence.recoveryBasePath
	child.systemEnglish = state.systemEnglish
	child.systemLocale = state.systemLocale
	child.dark = state.dark
	child.preferences = state.preferences
	child.session.NewDocumentNewline = state.preferences.NewlineForNewFiles()
	child.session.Current().InitializeEmptyNewline(child.session.NewDocumentNewline)
	child.settingsStore = state.settingsStore
	child.persistence.recentStore = state.persistence.recentStore
	child.persistence.recents = session.RecentState{
		Workspaces: append([]string(nil), state.persistence.recents.Workspaces...),
		Files:      append([]string(nil), state.persistence.recents.Files...),
		LastKind:   state.persistence.recents.LastKind,
	}
	child.persistence.snapshots = state.persistence.snapshots
	child.persistence.autoSave = autoSaveState{
		clock: state.persistence.autoSave.clock,
		delay: state.persistence.autoSave.delay,
	}
	child.runtime.shutdownHooks = append(child.runtime.shutdownHooks, child.persistence.stopAutoSave, func() {
		if err := child.stopRecovery(); err != nil {
			log.Printf("detached recovery journal: %v", err)
		}
	})
	child.imageHost.cfg = state.imageHost.cfg
	child.imageHost.store = state.imageHost.store
	child.sync.syncStateData.Baseline = make(map[string]string, len(state.sync.syncStateData.Baseline))
	for k, v := range state.sync.syncStateData.Baseline {
		child.sync.syncStateData.Baseline[k] = v
	}
	child.ai.config = state.ai.config
	child.chrome.nativeApp = state.chrome.nativeApp
	child.chrome.nativeMenuActive = state.chrome.nativeMenuActive
	child.mode = renderedMode
	child.sidebar = false
	child.outline = false
	linkDetachedWindowGroup(state, child)
	return child
}

func (state *model) buildDetachedWindowModel(targetPath string) *model {
	child := newDetachedWindowModel(state)
	if path := child.persistence.recoveryBasePath; path != "" {
		store := session.RecoveryStore{Path: path + detachedRecoverySuffix + rand.Text() + ".json"}
		child.persistence.recoveryLoadErr = child.enableRecovery(store)
	}
	if state.session.Root != "" {
		if changed, err := child.session.RequestWorkspace(state.session.Root); err == nil && changed {
			resetTreeForWorkspace(child)
		}
	}
	if targetPath != "" {
		child.openFile(targetPath)
		child.mode = renderedMode
	}
	return child
}

func modelIsClosed(state *model) bool {
	if state == nil || state.runtime.uiDone == nil {
		return false
	}
	select {
	case <-state.runtime.uiDone:
		return true
	default:
		return false
	}
}

func detachedWindowHasUnsaved(entries []detachedWindowEntry, seen map[*model]bool) *model {
	for _, entry := range entries {
		child := entry.state
		if child == nil || seen[child] {
			continue
		}
		seen[child] = true
		if !modelIsClosed(child) {
			if child.session.Pending() != nil || child.hasCardDraft() {
				return child
			}
			for _, tab := range child.session.Tabs {
				if tab != nil && (tab.Dirty() || child.documentComposing(tab)) {
					return child
				}
			}
		}
		if nested := detachedWindowHasUnsaved(child.runtime.detachedWindows, seen); nested != nil {
			return nested
		}
	}
	return nil
}

func (state *model) openActiveTabInNewWindow() {
	cur := state.session.Current()
	targetPath := ""
	var args []string
	if cur != nil && cur.Path != "" {
		if cur.Dirty() {
			state.saveActive(false)
			if cur.Dirty() {
				return
			}
		}
		targetPath = cur.Path
		args = append(args, cur.Path)
	} else if state.session.Root != "" {
		args = append(args, state.session.Root)
	}

	// Custom test hook when explicitly injected
	if state.runtime.spawnWindowProcess != nil {
		exe, _ := os.Executable()
		if exe == "" {
			exe = "markstack"
		}
		if err := state.runtime.spawnWindowProcess(exe, args); err != nil {
			state.message = err.Error()
			showFeedback(state, feedbackError, err.Error(), err.Error())
			return
		}
		msg := state.local("已在独立新窗口打开当前文档", "Opened active note in a new window")
		state.message = msg
		state.showToast(msg, msg)
		return
	}

	title := ""
	if cur != nil {
		title = cur.Title
	}
	child := state.buildDetachedWindowModel(targetPath)
	if err := attachDetachedWindow(state, child, title); err != nil {
		state.message = err.Error()
		showFeedback(state, feedbackError, err.Error(), err.Error())
		return
	}
	msg := state.local("已在原生独立窗口打开当前文档", "Opened active note in a native window")
	state.message = msg
	state.showToast(msg, msg)
}

func (state *model) openNewEmptyWindow() error {
	if state.runtime.spawnWindowProcess != nil {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		return state.runtime.spawnWindowProcess(exe, []string{"--new-window"})
	}
	return attachDetachedWindow(state, state.buildDetachedWindowModel(""), "")
}

func attachDetachedWindow(state, child *model, title string) error {
	state.runtime.uiHandleMu.Lock()
	application := state.runtime.appHandle
	state.runtime.uiHandleMu.Unlock()
	var window *app.Window
	if application != nil {
		child.runtime.uiHandleMu.Lock()
		child.runtime.appHandle = application
		child.runtime.uiHandleMu.Unlock()
		var canvas gfx.Canvas
		cfg := newConfig(child)
		var err error
		// Keep the model invalidator attached so recovery write failures wake this window.
		window, err = application.OpenWindow(cfg, &canvas)
		if err != nil {
			child.shutdownBackground()
			return err
		}
		bindNativeWindow(child, window)
	}
	state.runtime.detachedWindows = append(state.runtime.detachedWindows, detachedWindowEntry{state: child, window: window})
	if window != nil {
		window.Show()
		activateWindowModel(child)
	}
	return nil
}

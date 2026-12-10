package main

import (
	"errors"
	"runtime"

	"github.com/vivaui/viva/app"
)

type WindowDocumentIdentity struct {
	Title, Path string
	Edited      bool
}

type desktopWindowState struct {
	window      *app.Window
	identity    WindowDocumentIdentity
	hasIdentity bool
}

func currentWindowDocumentIdentity(state *model) WindowDocumentIdentity {
	identity := WindowDocumentIdentity{Title: "墨栈 MarkStack"}
	if document := state.session.Current(); document != nil {
		identity.Path = document.Path
		identity.Edited = document.Dirty() || state.hasCardDraft() || state.documentComposing(document)
		identity.Title = state.navigationDocumentTitle(document.Title)
		if identity.Edited {
			identity.Title = "*" + identity.Title
		}
		identity.Title += " — 墨栈 MarkStack"
	}
	return identity
}

func syncWindowDocumentIdentity(window *app.Window, identity WindowDocumentIdentity) error {
	if err := window.SetTitle(identity.Title); err != nil {
		return err
	}
	return window.SetDocumentIdentity(app.DocumentIdentity{Path: identity.Path, Edited: identity.Edited})
}

func syncNativeWindowIdentity(state *model) {
	desktop := &state.runtime.desktop
	if desktop.window == nil || desktop.window.Closed() {
		return
	}
	identity := currentWindowDocumentIdentity(state)
	if desktop.hasIdentity && desktop.identity == identity {
		return
	}
	if err := syncWindowDocumentIdentity(desktop.window, identity); err != nil && !errors.Is(err, app.ErrUnsupported) {
		state.message = err.Error()
		return
	}
	desktop.identity, desktop.hasIdentity = identity, true
}

func bindNativeWindow(state *model, window *app.Window) {
	state.runtime.desktop.window = window
	syncNativeWindowIdentity(state)
	var paths []string
	for _, document := range state.session.Tabs {
		if document.Path != "" {
			paths = append(paths, document.Path)
		}
	}
	state.recordOSRecentDocuments(paths)
	syncDesktopActions(state)
}

func (state *model) recordOSRecentDocuments(paths []string) {
	window := state.runtime.desktop.window
	if state.runtime.appHandle == nil || window == nil || window.Closed() || modelIsClosed(state) {
		return
	}
	for _, path := range paths {
		if err := app.AddRecentDocument(path); err != nil && !errors.Is(err, app.ErrUnsupported) {
			state.message = err.Error()
		}
	}
}

func syncDesktopActions(state *model) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" || state.runtime.appHandle == nil || state.runtime.desktop.window == nil {
		return
	}
	locale := string(state.effectiveLocale())
	windowGroupMu.Lock()
	group := ensureWindowGroupLocked(state)
	current := group.hasDesktopLocale && group.desktopLocale == locale
	windowGroupMu.Unlock()
	if current {
		return
	}
	item := state.cmdReg().nativeItem(cmdIDFileNewWindow)
	var err error
	if runtime.GOOS == "darwin" {
		err = state.runtime.appHandle.SetDockMenu([]app.MenuBarItem{item})
	} else {
		err = state.runtime.appHandle.SetJumpList(app.JumpList{Recent: true, Tasks: []app.JumpListTask{{Title: item.Title, Arguments: []string{"--new-window"}}}})
	}
	if err != nil {
		if !errors.Is(err, app.ErrUnsupported) {
			state.message = err.Error()
		}
		return
	}
	windowGroupMu.Lock()
	group.desktopLocale, group.hasDesktopLocale = locale, true
	windowGroupMu.Unlock()
}

func reopenNativeWindow(state *model) {
	state.runtime.desktop.window.Show()
	activateWindowModel(state)
	state.invalidator.Invalidate()
}

func requestApplicationQuit(state *model, allow func()) {
	state = activeWindowModel(state)
	windowGroupMu.Lock()
	var peers []*model
	for candidate, group := range windowGroups {
		if candidate != state && group == state.runtime.windowGroup && candidate.runtime.desktop.window != nil && !modelIsClosed(candidate) {
			peers = append(peers, candidate)
		}
	}
	windowGroupMu.Unlock()
	for _, peer := range peers {
		unsaved := peer.session.Pending() != nil || peer.hasCardDraft()
		for _, document := range peer.session.Tabs {
			if document.Dirty() || peer.documentComposing(document) {
				unsaved = true
				break
			}
		}
		if unsaved {
			peer.message = peer.local("独立窗口存在未保存更改，请先保存或关闭独立窗口", "Another window has unsaved changes; save or close it before quitting")
			reopenNativeWindow(peer)
			return
		}
	}
	state.requestClose(allow)
}

func (state *model) requestWindowClose(allow func()) {
	if state.preferences.CloseBehavior != "minimize" {
		state.requestClose(allow)
		return
	}
	defer state.runtime.enterUI()()
	if state.updates.installing {
		return
	}
	if err := state.runtime.desktop.window.Minimize(); err != nil {
		state.message = err.Error()
		state.invalidator.Invalidate()
	}
}

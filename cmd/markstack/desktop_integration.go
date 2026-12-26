package main

import (
	"context"
	"errors"
	"maps"
	"os"
	"runtime"
	"sync"
	"sync/atomic"

	"markstack/cmd/markstack/vivaapp"

	"markstack/internal/aiclient"
	"markstack/internal/imagehost"
	"markstack/internal/mcpbridge"
	"markstack/internal/syncbackup"
	"markstack/internal/workspace"
	"markstack/internal/workspace/treeindex"
)

type WindowDocumentIdentity struct {
	Title, Path string
	Edited      bool
}

type loadedStartupCredentials struct {
	hasImageHost bool
	imageHostCfg imagehost.Config
	imageHostSt  *imagehost.ConfigStore
	imageHostErr error

	hasSync       bool
	syncCfg       syncbackup.Config
	syncSecrets   syncbackup.Secrets
	syncStateData syncbackup.SyncState
	syncSt        *syncbackup.Store
	syncErr       error

	hasAI bool
	aiCfg aiclient.Config
	aiSt  *aiclient.Store
	aiErr error
}

type startupAsyncCoord struct {
	mu            sync.Mutex
	scanCancel    context.CancelFunc
	scanDone      chan struct{}
	credCancel    context.CancelFunc
	credReady     chan struct{}
	credLoaded    loadedStartupCredentials
	credApplied   bool
	credAutoMCP   bool
	credWaitCount atomic.Int64
}

type desktopWindowState struct {
	window             *vivaapp.Window
	identity           WindowDocumentIdentity
	hasIdentity        bool
	deferWorkspaceScan bool
	deferCredentials   bool
	startup            *startupAsyncCoord
}

func (d *desktopWindowState) ensureStartupCoord() *startupAsyncCoord {
	if d.startup == nil {
		d.startup = &startupAsyncCoord{}
	}
	return d.startup
}

func loadStartupCredentialsFromDisk(ctx context.Context) loadedStartupCredentials {
	var res loadedStartupCredentials
	if ctx.Err() != nil {
		return res
	}
	// 1. Image host credentials
	if os.Getenv("VIVA_HEADLESS") != "1" || os.Getenv("MARKSTACK_IMAGEHOST_PATH") != "" {
		res.hasImageHost = true
		store, err := imagehost.DefaultStore()
		if err == nil {
			if store.Secrets == nil {
				store.Secrets = applicationSecretStore()
			}
			st := store
			res.imageHostSt = &st
			res.imageHostCfg, err = st.Load()
		}
		res.imageHostErr = err
	}
	if ctx.Err() != nil {
		return res
	}
	// 2. Sync backup credentials
	if os.Getenv("VIVA_HEADLESS") != "1" || os.Getenv(syncbackup.EnvConfigPath) != "" {
		res.hasSync = true
		store, err := syncbackup.DefaultStore()
		if err == nil {
			st := store
			res.syncSt = &st
			cfg, sec, loadErr := st.Load()
			cfg, _ = syncbackup.EnsureDeviceIdentity(cfg)
			res.syncCfg, res.syncSecrets, err = cfg, sec, loadErr
			res.syncStateData = st.LoadSyncState()
		}
		res.syncErr = err
	} else {
		res.hasSync = true
		res.syncCfg = syncbackup.DefaultConfig()
	}
	if ctx.Err() != nil {
		return res
	}
	// 3. AI credentials
	res.hasAI = true
	res.aiCfg = aiclient.DefaultConfig()
	if aiclient.Enabled() {
		path, err := aiclient.DefaultPath()
		if err != nil {
			res.aiErr = err
		} else {
			st := &aiclient.Store{Path: path, Secrets: applicationSecretStore()}
			res.aiSt = st
			res.aiCfg, res.aiErr = st.Load()
		}
	}
	return res
}

func (d *desktopWindowState) startDeferredWorkspaceScan(state *model, scanFn func(string) ([]workspace.Node, error)) {
	if d == nil || state == nil || state.session.Root == "" || state.session.Nodes != nil {
		return
	}
	if scanFn == nil {
		scanFn = workspace.Scan
	}
	root := state.session.Root
	expanded := maps.Clone(state.tree.expanded)
	coord := d.ensureStartupCoord()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	coord.mu.Lock()
	if coord.scanCancel != nil {
		coord.scanCancel()
	}
	coord.scanCancel = cancel
	coord.scanDone = done
	coord.mu.Unlock()

	go func() {
		defer close(done)
		nodes, err := scanFn(root)
		if err != nil || ctx.Err() != nil || state.runtime.isClosed() {
			return
		}
		// A restored branch may require extra disk reads in a truncated workspace.
		// Finish those on the scanner, without racing the UI's live choices.
		nodes = treeindex.MergeLazyExpanded(nodes, expanded, lazySubtreeScanLimit, workspace.ScanSubtree)
		_ = state.dispatchUIAsync(ctx, func() {
			if state.runtime.isClosed() || state.session.Root != root || state.session.Nodes != nil {
				return
			}
			state.tree.pruneMissing(root, nodes)
			state.session.Nodes = nodes
			state.tree.resetTreeCache()
			state.invalidator.Invalidate()
		})
	}()
}

func (d *desktopWindowState) startAsyncCredentials(state *model, autoMCP bool, loader func(context.Context) loadedStartupCredentials) {
	if d == nil || state == nil {
		return
	}
	if loader == nil {
		loader = loadStartupCredentialsFromDisk
	}
	coord := d.ensureStartupCoord()
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan struct{})
	coord.mu.Lock()
	if coord.credCancel != nil {
		coord.credCancel()
	}
	coord.credCancel = cancel
	coord.credReady = ready
	coord.credApplied = false
	coord.credAutoMCP = autoMCP
	coord.mu.Unlock()

	go func() {
		loaded := loader(ctx)
		coord.mu.Lock()
		coord.credLoaded = loaded
		close(ready)
		coord.mu.Unlock()
		if ctx.Err() != nil || state.runtime.isClosed() {
			return
		}
		_ = state.dispatchUIAsync(ctx, func() {
			d.applyLoadedCredentials(state)
		})
	}()
}

func (d *desktopWindowState) applyLoadedCredentials(state *model) {
	if d == nil || d.startup == nil || state == nil || state.runtime.isClosed() {
		return
	}
	coord := d.startup
	coord.mu.Lock()
	if coord.credApplied {
		coord.mu.Unlock()
		return
	}
	coord.credApplied = true
	res := coord.credLoaded
	autoMCP := coord.credAutoMCP
	coord.mu.Unlock()

	if res.hasImageHost {
		state.imageHost.store = res.imageHostSt
		state.imageHost.cfg = res.imageHostCfg
		state.imageHost.loadErr = res.imageHostErr
	}
	if res.hasSync {
		state.sync.store = res.syncSt
		state.sync.cfg = res.syncCfg
		state.sync.secrets = res.syncSecrets
		state.sync.syncStateData = res.syncStateData
		state.sync.loadErr = res.syncErr
	}
	if res.hasAI {
		state.ai.store = res.aiSt
		state.ai.config = res.aiCfg
		state.ai.loadErr = res.aiErr
		state.mcpCoord().syncResources()
		mcpbridge.SyncWorkspaceEmbeddingProvider(state.ai.config)
		if autoMCP {
			state.mcpCoord().startConfiguredServer()
		}
	}
	state.invalidator.Invalidate()
}

func (d *desktopWindowState) ensureCredentialsReady(state *model) {
	if d == nil || d.startup == nil || state == nil {
		return
	}
	coord := d.startup
	coord.mu.Lock()
	if coord.credApplied || coord.credReady == nil {
		coord.mu.Unlock()
		return
	}
	ready := coord.credReady
	coord.mu.Unlock()

	coord.credWaitCount.Add(1)
	select {
	case <-ready:
	case <-state.runtime.uiDone:
		return
	}
	d.applyLoadedCredentials(state)
}

func (d *desktopWindowState) stopStartupAsync() {
	if d == nil || d.startup == nil {
		return
	}
	coord := d.startup
	coord.mu.Lock()
	scanCancel := coord.scanCancel
	credCancel := coord.credCancel
	coord.scanCancel = nil
	coord.credCancel = nil
	coord.mu.Unlock()
	if scanCancel != nil {
		scanCancel()
	}
	if credCancel != nil {
		credCancel()
	}
}

func currentWindowDocumentIdentity(state *model) WindowDocumentIdentity {
	identity := WindowDocumentIdentity{Title: "墨栈 MarkStack"}
	if document := state.session.Current(); document != nil {
		identity.Path = document.Path
		identity.Edited = document.Dirty() || state.hasCardDraft() || state.documentComposing(document)
		identity.Title = state.preferences.NavigationDocumentTitle(document.Title)
		if identity.Edited {
			identity.Title = "*" + identity.Title
		}
		identity.Title += " — 墨栈 MarkStack"
	}
	return identity
}

func syncWindowDocumentIdentity(window *vivaapp.Window, identity WindowDocumentIdentity) error {
	if err := window.SetTitle(identity.Title); err != nil {
		return err
	}
	return window.SetDocumentIdentity(vivaapp.DocumentIdentity{Path: identity.Path, Edited: identity.Edited})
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
	if err := syncWindowDocumentIdentity(desktop.window, identity); err != nil && !errors.Is(err, vivaapp.ErrUnsupported) {
		state.message = err.Error()
		return
	}
	desktop.identity, desktop.hasIdentity = identity, true
}

func bindNativeWindow(state *model, window *vivaapp.Window) {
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
		if err := vivaapp.AddRecentDocument(path); err != nil && !errors.Is(err, vivaapp.ErrUnsupported) {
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
		err = state.runtime.appHandle.SetDockMenu([]vivaapp.MenuBarItem{item})
	} else {
		err = state.runtime.appHandle.SetJumpList(vivaapp.JumpList{Recent: true, Tasks: []vivaapp.JumpListTask{{Title: item.Title, Arguments: []string{"--new-window"}}}})
	}
	if err != nil {
		if !errors.Is(err, vivaapp.ErrUnsupported) {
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

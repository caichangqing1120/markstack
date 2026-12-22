package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"markstack/internal/session"
	"markstack/internal/workspace"
)

func findNativeMenuItem(menus []app.Menu, title string) (app.MenuBarItem, bool) {
	for _, m := range menus {
		for _, it := range m.Items {
			if it.Title == title {
				return it, true
			}
		}
	}
	return app.MenuBarItem{}, false
}

func hasPaletteCommand(commands []paletteEntry, en string) (paletteEntry, bool) {
	for _, entry := range commands {
		if entry.en == en {
			return entry, true
		}
	}
	return paletteEntry{}, false
}

func TestWorkspaceHeaderMenuAndClosePreservesDirtyTabs(t *testing.T) {
	root := t.TempDir()
	ws := filepath.Join(root, "Documents")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	notePath := filepath.Join(ws, "draft.md")
	if err := os.WriteFile(notePath, []byte("# Saved\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	manifestStore := session.SessionStore{Path: filepath.Join(t.TempDir(), "private", "session.json")}
	recoveryStore := session.RecoveryStore{Path: filepath.Join(t.TempDir(), "private", "recovery.json")}
	recentStore := testRecentStore(t)

	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.preferences.Language = "zh-CN"
	if err := state.persistence.enableRecents(recentStore); err != nil {
		t.Fatal(err)
	}
	if err := state.enableRecovery(recoveryStore); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = state.stopRecovery() })
	if err := state.enableSessionManifest(manifestStore, false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = state.stopSessionManifest() })

	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	if err := driver.QueueOpenDirectory(ws, nil); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, openFolderID)
	canonicalWS := workspace.CleanResolvedPath(ws)
	if state.session.Root != canonicalWS {
		t.Fatalf("Root = %q, want %q", state.session.Root, canonicalWS)
	}

	// Narrow sidebar header must not overlap New File / New Folder / Refresh buttons.
	rootHit, ok := findHitBounds(driver, rootSelectID)
	if !ok {
		t.Fatal("rootSelectID missing from sidebar header")
	}
	fileNewHit, ok := findHitBounds(driver, fileNewID)
	if !ok {
		t.Fatal("fileNewID missing from sidebar header")
	}
	if rootHit.Bounds.X+rootHit.Bounds.Width > fileNewHit.Bounds.X {
		t.Fatalf("root header %+v overlaps fileNewID %+v", rootHit.Bounds, fileNewHit.Bounds)
	}

	// Open file and make both disk and untitled tabs dirty.
	clickID(t, driver, fileRows.At(0))
	diskDoc := state.session.Current()
	diskDoc.Replace("# Unsaved draft\n")
	untitled := state.session.NewDocument()
	untitled.Replace("scratch note")

	// Start a blocking workspace search to confirm CloseWorkspace cancels it.
	searchCanceled := make(chan struct{})
	state.workspaceSearch.worker = func(ctx context.Context, _ string, _ workspace.SearchOptions, _ func(workspace.SearchHit) bool) (workspace.SearchSummary, error) {
		<-ctx.Done()
		close(searchCanceled)
		return workspace.SearchSummary{}, ctx.Err()
	}
	state.startWorkspaceSearch(state.session.Root, workspace.SearchOptions{Query: "Saved"})

	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	if err := state.flushSessionManifest(); err != nil {
		t.Fatal(err)
	}
	if saved, err := manifestStore.Load(); err != nil || saved.Root != canonicalWS {
		t.Fatalf("manifest before close = %+v err=%v", saved, err)
	}

	// Left-click header opens Layer 11 dropdown menu with all zh-CN entries.
	clickID(t, driver, rootSelectID)
	if !state.tree.itemMenu.open || state.tree.itemMenu.kind != fileContextWorkspaceRoot {
		t.Fatalf("left-click root header did not open workspace menu: %+v", state.tree.itemMenu)
	}
	for _, id := range []gfx.ID{wsCtxParentID, wsCtxSwitchID, wsCtxCloseID, fileCtxCopyPathID, fileCtxRevealID} {
		hit, exists := findHitBounds(driver, id)
		if !exists {
			t.Fatalf("workspace menu missing %v", id)
		}
		if hit.Disabled {
			t.Fatalf("workspace menu entry %v unexpectedly disabled for nested folder", id)
		}
	}
	for _, label := range []string{"返回上一级目录", "切换文件夹…", "关闭工作区", "复制路径"} {
		if !hasText(driver, label) {
			t.Fatalf("workspace menu missing zh-CN label %q", label)
		}
	}

	// Switch to English and verify localized labels.
	state.preferences.Language = "en"
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"Open Parent Folder", "Switch Folder…", "Close Workspace", "Copy Path"} {
		if !hasText(driver, label) {
			t.Fatalf("workspace menu missing en-US label %q", label)
		}
	}

	// Escape dismisses menu cleanly and restores focus to rootSelectID.
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.tree.itemMenu.open {
		t.Fatal("Escape did not close workspace header menu")
	}
	if got := driver.Snapshot().Focused; got != rootSelectID {
		t.Fatalf("focus after Escape = %v, want rootSelectID (%v)", got, rootSelectID)
	}

	// Right-click header also opens the workspace menu.
	state.preferences.Language = "zh-CN"
	state.searchInput.Editor.Insert("draft")
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rightClickID(t, driver, rootSelectID)
	if !state.tree.itemMenu.open || state.tree.itemMenu.kind != fileContextWorkspaceRoot {
		t.Fatalf("right-click root header did not open workspace menu: %+v", state.tree.itemMenu)
	}

	// Close Workspace from header menu keeps dirty tabs, clears filter, cancels search, detaches daemon, shows message.
	clickID(t, driver, wsCtxCloseID)
	if state.searchInput.Editor.String() != "" {
		t.Fatalf("sidebar filter not cleared on close workspace: %q", state.searchInput.Editor.String())
	}
	if state.session.Root != "" || len(state.session.Nodes) != 0 {
		t.Fatalf("workspace not closed: root=%q nodes=%d", state.session.Root, len(state.session.Nodes))
	}
	if state.message != "已关闭工作区" {
		t.Fatalf("status message = %q, want %q", state.message, "已关闭工作区")
	}
	if _, ok := findHitBounds(driver, emptySidebarOpenID); !ok {
		t.Fatal("empty sidebar open-folder button not shown after closing workspace")
	}
	if diskDoc.Text() != "# Unsaved draft\n" || !diskDoc.Dirty() {
		t.Fatalf("dirty disk tab lost on close workspace: text=%q dirty=%v", diskDoc.Text(), diskDoc.Dirty())
	}
	if untitled.Text() != "scratch note" || !untitled.Dirty() {
		t.Fatalf("dirty untitled tab lost on close workspace: text=%q dirty=%v", untitled.Text(), untitled.Dirty())
	}
	select {
	case <-searchCanceled:
	case <-time.After(2 * time.Second):
		t.Fatal("active workspace search was not canceled on CloseWorkspace")
	}
	if daemon := workspace.PeekVaultDaemon(canonicalWS); daemon != nil {
		t.Fatal("VaultDaemon was not closed/detached when workspace closed")
	}

	// Restart with persisted manifest + recovery does NOT reopen old folder.
	if err := state.flushSessionManifest(); err != nil {
		t.Fatal(err)
	}
	if err := state.flushRecovery(); err != nil {
		t.Fatal(err)
	}
	savedManifest, err := manifestStore.Load()
	if err != nil {
		t.Fatal(err)
	}
	if savedManifest.Root != "" {
		t.Fatalf("manifest still contains old root %q after close", savedManifest.Root)
	}
	restarted := newModel()
	t.Cleanup(restarted.shutdownBackground)
	if err := restarted.enableRecovery(recoveryStore); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = restarted.stopRecovery() })
	if err := restarted.enableSessionManifest(manifestStore, true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = restarted.stopSessionManifest() })
	if restarted.session.Root != "" {
		t.Fatalf("restarted session reopened closed workspace: %q", restarted.session.Root)
	}
	if len(restarted.session.Tabs) != 2 {
		t.Fatalf("restarted tabs = %d, want 2 dirty tabs", len(restarted.session.Tabs))
	}
}

func TestWorkspaceParentNavigationAndFilesystemRootGuard(t *testing.T) {
	base := workspace.CleanResolvedPath(t.TempDir())
	child := filepath.Join(base, "sub")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "top.md"), []byte("# Top"), 0o600); err != nil {
		t.Fatal(err)
	}
	childNote := filepath.Join(child, "child.md")
	if err := os.WriteFile(childNote, []byte("# Child"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Filesystem root helper guard.
	fsRoot := filepath.VolumeName(base) + string(filepath.Separator)
	if parent, ok := parentWorkspaceDir(fsRoot); ok || parent != "" {
		t.Fatalf("parentWorkspaceDir(%q) = (%q, %v), want (\"\", false)", fsRoot, parent, ok)
	}
	if got := workspaceHeaderLabel(fsRoot); got != filepath.Clean(fsRoot) {
		t.Fatalf("workspaceHeaderLabel(%q) = %q, want %q", fsRoot, got, filepath.Clean(fsRoot))
	}
	if parent, ok := parentWorkspaceDir(child); !ok || parent != base {
		t.Fatalf("parentWorkspaceDir(%q) = (%q, %v), want (%q, true)", child, parent, ok, base)
	}

	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	recentStore := testRecentStore(t)
	if err := state.persistence.enableRecents(recentStore); err != nil {
		t.Fatal(err)
	}
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	if !switchWorkspaceRoot(state, child) {
		t.Fatalf("switchWorkspaceRoot(child) failed: %s", state.message)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// With a dirty tab, Open Parent Folder triggers confirmation rather than losing edits.
	clickID(t, driver, fileRows.At(0))
	state.session.Current().Replace("# Dirty child")
	clickID(t, driver, rootSelectID)
	clickID(t, driver, wsCtxParentID)
	if pending := state.session.Pending(); pending == nil || pending.Action != session.SwitchWorkspace {
		t.Fatalf("expected pending SwitchWorkspace confirmation, got %+v", pending)
	}
	state.resolve(session.Cancel)
	if state.session.Root != child || state.session.Current().Text() != "# Dirty child" {
		t.Fatalf("cancel altered state: root=%q text=%q", state.session.Root, state.session.Current().Text())
	}

	// Resolving with Discard completes switch to parent folder.
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, rootSelectID)
	clickID(t, driver, wsCtxParentID)
	state.resolve(session.Discard)
	if state.session.Root != base {
		t.Fatalf("Root after parent switch = %q, want %q", state.session.Root, base)
	}
	if daemon := workspace.PeekVaultDaemon(child); daemon != nil {
		t.Fatal("child VaultDaemon was not detached after navigating to parent")
	}

	// Menu entry is disabled at filesystem root and openParentWorkspace returns false.
	rootOnly := newModel()
	t.Cleanup(rootOnly.shutdownBackground)
	rootOnly.session.Root = fsRoot
	rootOnly.tree.itemMenu = fileContextMenuState{open: true, kind: fileContextWorkspaceRoot, path: fsRoot, isDir: true}
	entries := buildFileContextEntries(rootOnly)
	foundParent := false
	for _, e := range entries {
		if e.option.ID == wsCtxParentID {
			foundParent = true
			if !e.option.Disabled {
				t.Fatalf("wsCtxParentID should be disabled at filesystem root %q", fsRoot)
			}
		}
	}
	if !foundParent {
		t.Fatal("wsCtxParentID missing at filesystem root")
	}
	if openParentWorkspace(rootOnly) {
		t.Fatalf("openParentWorkspace(%q) returned true, want false", fsRoot)
	}
}

func TestFolderContextMenuOpenAsWorkspaceRootAndSwitchFolder(t *testing.T) {
	parent := workspace.CleanResolvedPath(t.TempDir())
	sub := filepath.Join(parent, "chapters")
	other := workspace.CleanResolvedPath(t.TempDir())
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parent, "index.md"), []byte("# Index"), 0o600); err != nil {
		t.Fatal(err)
	}
	nestedNote := filepath.Join(sub, "ch1.md")
	if err := os.WriteFile(nestedNote, []byte("# Ch1"), 0o600); err != nil {
		t.Fatal(err)
	}

	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	recentStore := testRecentStore(t)
	if err := state.persistence.enableRecents(recentStore); err != nil {
		t.Fatal(err)
	}
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	if !switchWorkspaceRoot(state, parent) {
		t.Fatalf("switchWorkspaceRoot(parent) failed: %s", state.message)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// File row right-click must NOT expose "Open as Workspace Root".
	rightClickID(t, driver, fileRows.At(0))
	if _, ok := findHitBounds(driver, fileCtxOpenAsRootID); ok {
		t.Fatal("file context menu should not show Open as Workspace Root")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}

	// Folder row right-click exposes "设为工作区根目录" and drills into subfolder.
	rightClickID(t, driver, folderRows.At(0))
	if _, ok := findHitBounds(driver, fileCtxOpenAsRootID); !ok {
		t.Fatal("folder context menu missing fileCtxOpenAsRootID")
	}
	if !hasText(driver, "设为工作区根目录") {
		t.Fatal("folder context menu missing zh-CN drill-down label")
	}
	clickID(t, driver, fileCtxOpenAsRootID)
	if state.session.Root != sub {
		t.Fatalf("Root after drill-down = %q, want %q", state.session.Root, sub)
	}
	if len(state.session.Nodes) != 1 || state.session.Nodes[0].Path != nestedNote {
		t.Fatalf("unexpected nodes after drill-down: %+v", state.session.Nodes)
	}
	if len(state.persistence.recents.Workspaces) == 0 || state.persistence.recents.Workspaces[0] != sub {
		t.Fatalf("subfolder not recorded in recent workspaces: %+v", state.persistence.recents.Workspaces)
	}
	if daemon := workspace.PeekVaultDaemon(parent); daemon != nil {
		t.Fatal("parent VaultDaemon not closed after drilling into subfolder")
	}

	// Header menu "Switch Folder…" delegates to openFolder().
	if err := driver.QueueOpenDirectory(other, nil); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, rootSelectID)
	clickID(t, driver, wsCtxSwitchID)
	if state.session.Root != other {
		t.Fatalf("Root after Switch Folder = %q, want %q", state.session.Root, other)
	}
}

func TestCloseWorkspaceFileMenuNativeMenuAndPaletteAvailability(t *testing.T) {
	ws := workspace.CleanResolvedPath(t.TempDir())
	if err := os.WriteFile(filepath.Join(ws, "a.md"), []byte("# A"), 0o600); err != nil {
		t.Fatal(err)
	}

	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.preferences.Language = "zh-CN"
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}

	// No workspace open: File menu disabled, native menu disabled, command palette hides Close Workspace.
	clickID(t, driver, fileMenuID)
	closeHit, ok := findHitBounds(driver, menuCloseWorkspaceID)
	if !ok || !closeHit.Disabled {
		t.Fatalf("in-window File menu Close Workspace with no root: ok=%v disabled=%v", ok, closeHit.Disabled)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	nativeItem, ok := findNativeMenuItem(state.menuCtrl().buildNativeMenus(), "关闭工作区")
	if !ok || !nativeItem.Disabled {
		t.Fatalf("native File menu Close Workspace (zh) with no root: ok=%v disabled=%v", ok, nativeItem.Disabled)
	}
	if _, ok := hasPaletteCommand(state.paletteCtrl().commands(), "Close Workspace"); ok {
		t.Fatal("palette should omit Close Workspace when no workspace is open")
	}
	emptyKey := state.menuCtrl().currentNativeMenuKey()

	// Open workspace -> all three surfaces enable Close Workspace, and nativeMenuKey changes.
	if !switchWorkspaceRoot(state, ws) {
		t.Fatalf("switchWorkspaceRoot failed: %s", state.message)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if openKey := state.menuCtrl().currentNativeMenuKey(); openKey == emptyKey {
		t.Fatal("nativeMenuKey did not invalidate when workspace opened")
	}

	// 1) In-window File menu click closes workspace while keeping dirty tab.
	state.session.Current().Replace("keep via file menu")
	clickID(t, driver, fileMenuID)
	closeHit, ok = findHitBounds(driver, menuCloseWorkspaceID)
	if !ok || closeHit.Disabled {
		t.Fatalf("in-window File menu Close Workspace with root open: ok=%v disabled=%v", ok, closeHit.Disabled)
	}
	clickID(t, driver, menuCloseWorkspaceID)
	if state.session.Root != "" || state.session.Current().Text() != "keep via file menu" {
		t.Fatalf("File menu Close Workspace failed: root=%q text=%q", state.session.Root, state.session.Current().Text())
	}

	// 2) Native File menu OnSelect closes workspace (test English label too).
	state.preferences.Language = "en"
	if changed, err := state.session.RequestWorkspace(ws); err != nil {
		t.Fatal(err)
	} else if !changed {
		state.resolve(session.Discard)
	}
	nativeItem, ok = findNativeMenuItem(state.menuCtrl().buildNativeMenus(), "Close Workspace")
	if !ok || nativeItem.Disabled || nativeItem.OnSelect == nil {
		t.Fatalf("native File menu Close Workspace (en) with root open: ok=%v disabled=%v", ok, nativeItem.Disabled)
	}
	nativeItem.OnSelect()
	if state.session.Root != "" || state.message != "Workspace closed" {
		t.Fatalf("native menu Close Workspace failed: root=%q msg=%q", state.session.Root, state.message)
	}

	// 3) Command palette exposes and runs Close Workspace when open.
	if !switchWorkspaceRoot(state, ws) {
		t.Fatalf("switchWorkspaceRoot failed: %s", state.message)
	}
	entry, ok := hasPaletteCommand(state.paletteCtrl().commands(), "Close Workspace")
	if !ok || entry.zh != "关闭工作区" {
		t.Fatalf("palette Close Workspace missing or wrong label: ok=%v entry=%+v", ok, entry)
	}
	state.session.Current().Replace("keep via palette")
	entry.run()
	if state.session.Root != "" || state.session.Current().Text() != "keep via palette" {
		t.Fatalf("palette Close Workspace failed: root=%q text=%q", state.session.Root, state.session.Current().Text())
	}
	if _, ok := hasPaletteCommand(state.paletteCtrl().commands(), "Close Workspace"); ok {
		t.Fatal("palette still exposes Close Workspace after closing")
	}
}

func TestDetachWorkspaceWatcherPreservesSharedMultiWindowDaemon(t *testing.T) {
	rootA := workspace.CleanResolvedPath(t.TempDir())
	rootB := workspace.CleanResolvedPath(t.TempDir())
	t.Cleanup(func() {
		workspace.CloseVaultDaemon(rootA)
		workspace.CloseVaultDaemon(rootB)
	})
	daemonA, err := workspace.GetVaultDaemon(rootA)
	if err != nil || daemonA == nil {
		t.Fatalf("GetVaultDaemon(rootA) = (%v, %v)", daemonA, err)
	}

	primary := newModel()
	t.Cleanup(primary.shutdownBackground)
	if changed, err := primary.session.RequestWorkspace(rootA); !changed || err != nil {
		t.Fatalf("primary RequestWorkspace = (%v, %v)", changed, err)
	}

	// 1) Direct detached child sharing rootA prevents primary from closing daemonA.
	child := primary.buildDetachedWindowModel("")
	t.Cleanup(child.shutdownBackground)
	primary.runtime.detachedWindows = append(primary.runtime.detachedWindows, detachedWindowEntry{state: child})
	if !closeWorkspace(primary) {
		t.Fatal("primary closeWorkspace failed")
	}
	if workspace.PeekVaultDaemon(rootA) != daemonA {
		t.Fatal("primary closed VaultDaemon still used by direct detached child")
	}

	// 2) Nested grandchild sharing rootA prevents primary from closing daemonA even after child switches to rootB.
	if changed, err := primary.session.RequestWorkspace(rootA); !changed || err != nil {
		t.Fatalf("primary reopen rootA = (%v, %v)", changed, err)
	}
	grandchild := child.buildDetachedWindowModel("")
	t.Cleanup(grandchild.shutdownBackground)
	child.runtime.detachedWindows = append(child.runtime.detachedWindows, detachedWindowEntry{state: grandchild})
	if !switchWorkspaceRoot(child, rootB) {
		t.Fatalf("child switchWorkspaceRoot(rootB) failed: %s", child.message)
	}
	if workspace.PeekVaultDaemon(rootA) != daemonA {
		t.Fatal("detached child closed shared VaultDaemon on workspace switch")
	}
	if !switchWorkspaceRoot(primary, rootB) {
		t.Fatalf("primary switchWorkspaceRoot(rootB) failed: %s", primary.message)
	}
	if workspace.PeekVaultDaemon(rootA) != daemonA {
		t.Fatal("primary closed VaultDaemon still used by nested grandchild window")
	}

	// 3) Detached grandchild closing rootA must not close primary's daemonA while primary owns rootA.
	if !switchWorkspaceRoot(primary, rootA) {
		t.Fatalf("primary switchWorkspaceRoot(rootA) failed: %s", primary.message)
	}
	if !closeWorkspace(grandchild) {
		t.Fatal("grandchild closeWorkspace failed")
	}
	if workspace.PeekVaultDaemon(rootA) != daemonA {
		t.Fatal("detached grandchild closed primary's VaultDaemon")
	}

	// 4) Once no detached descendant uses rootA, primary closing rootA closes daemonA cleanly.
	if !closeWorkspace(primary) {
		t.Fatal("primary final closeWorkspace failed")
	}
	if workspace.PeekVaultDaemon(rootA) != nil {
		t.Fatal("primary failed to close unshared VaultDaemon on workspace close")
	}
}

func TestWorkspaceHeaderMenuBackdropRestoresFocusInReadMode(t *testing.T) {
	ws := workspace.CleanResolvedPath(t.TempDir())
	notePath := filepath.Join(ws, "readme.md")
	if err := os.WriteFile(notePath, []byte("# Title\n\nBody paragraph.\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	if !switchWorkspaceRoot(state, ws) {
		t.Fatalf("switchWorkspaceRoot failed: %s", state.message)
	}
	if !state.openFile(notePath) {
		t.Fatalf("openFile failed: %s", state.message)
	}
	clickID(t, driver, readModeID)
	if state.mode != readMode {
		t.Fatalf("mode = %v, want readMode", state.mode)
	}

	clickID(t, driver, rootSelectID)
	if !state.tree.itemMenu.open || state.tree.itemMenu.kind != fileContextWorkspaceRoot {
		t.Fatalf("workspace menu did not open in readMode: %+v", state.tree.itemMenu)
	}
	// Click outside menu on Layer-11 backdrop.
	if err := driver.Click(700, 400); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.tree.itemMenu.open {
		t.Fatal("backdrop click did not close workspace menu in readMode")
	}
	if !state.focusRequest.IsZero() {
		t.Fatalf("stale focusRequest left pending in readMode: %v", state.focusRequest)
	}
	if got := driver.Snapshot().Focused; got != rootSelectID {
		t.Fatalf("focus after readMode backdrop dismiss = %v, want rootSelectID (%v)", got, rootSelectID)
	}

	// Switching back to source editing must focus sourceID without stale rootSelectID stealing focus.
	clickID(t, driver, editModeID)
	for range 3 {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	if got := driver.Snapshot().Focused; got != sourceID {
		t.Fatalf("focus after switching to editMode = %v, want sourceID (%v)", got, sourceID)
	}

	// If sidebar hides while focusRequest targets rootSelectID, paint clears it instead of leaking.
	state.panes.Sidebar = false
	state.focusRequest = rootSelectID
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !state.focusRequest.IsZero() {
		t.Fatalf("focusRequest not cleared when sidebar hidden: %v", state.focusRequest)
	}
}

func TestWorkspaceNavigationGuardsActiveIMEComposition(t *testing.T) {
	base := workspace.CleanResolvedPath(t.TempDir())
	ws := filepath.Join(base, "vault")
	sub := filepath.Join(ws, "nested")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	notePath := filepath.Join(ws, "note.md")
	const initial = "Hello world\n"
	if err := os.WriteFile(notePath, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Run("rendered", func(t *testing.T) {
		state, driver := testDriver(t)
		t.Cleanup(state.shutdownBackground)
		if err := driver.Resize(1200, 780); err != nil {
			t.Fatal(err)
		}
		if !switchWorkspaceRoot(state, ws) {
			t.Fatalf("switchWorkspaceRoot failed: %s", state.message)
		}
		if !state.openFile(notePath) {
			t.Fatalf("openFile failed: %s", state.message)
		}
		clickID(t, driver, renderedModeID)
		clickID(t, driver, renderedRows.At(0))
		if err := driver.Compose("ni"); err != nil {
			t.Fatal(err)
		}
		state.tree.selection = notePath

		clickID(t, driver, rootSelectID)
		if state.tree.itemMenu.open {
			t.Fatal("left-clicking rootSelectID opened menu during active IME composition")
		}
		if state.tree.selection != notePath {
			t.Fatalf("left-click during composition cleared tree selection: %q", state.tree.selection)
		}
		requireMarked(t, state, driver, "rich", richInputID, initial)

		rightClickID(t, driver, rootSelectID)
		if state.tree.itemMenu.open {
			t.Fatal("right-clicking rootSelectID opened menu during active IME composition")
		}
		if state.tree.selection != notePath {
			t.Fatalf("right-click during composition cleared tree selection: %q", state.tree.selection)
		}
		requireMarked(t, state, driver, "rich", richInputID, initial)

		if switchWorkspaceRoot(state, sub) {
			t.Fatal("switchWorkspaceRoot succeeded during active IME composition")
		}
		if openParentWorkspace(state) {
			t.Fatal("openParentWorkspace succeeded during active IME composition")
		}
		if state.session.Root != ws {
			t.Fatalf("workspace root changed during IME composition: %q", state.session.Root)
		}
		requireMarked(t, state, driver, "rich", richInputID, initial)
	})

	t.Run("source", func(t *testing.T) {
		state, driver := testDriver(t)
		t.Cleanup(state.shutdownBackground)
		if err := driver.Resize(1200, 780); err != nil {
			t.Fatal(err)
		}
		if !switchWorkspaceRoot(state, ws) {
			t.Fatalf("switchWorkspaceRoot failed: %s", state.message)
		}
		if !state.openFile(notePath) {
			t.Fatalf("openFile failed: %s", state.message)
		}
		clickID(t, driver, editModeID)
		clickID(t, driver, sourceID)
		if err := driver.Compose("nihao"); err != nil {
			t.Fatal(err)
		}
		state.tree.selection = notePath

		clickID(t, driver, rootSelectID)
		rightClickID(t, driver, rootSelectID)
		if state.tree.itemMenu.open {
			t.Fatal("rootSelectID menu opened during source IME composition")
		}
		if state.tree.selection != notePath {
			t.Fatalf("composition-blocked header click altered selection: %q", state.tree.selection)
		}
		if switchWorkspaceRoot(state, sub) || openParentWorkspace(state) || state.session.Root != ws {
			t.Fatalf("workspace switch ran during source IME composition: root=%q", state.session.Root)
		}
		if _, composing := state.session.Current().Editor.Composition(); !composing {
			t.Fatal("source IME composition was lost")
		}
	})
}

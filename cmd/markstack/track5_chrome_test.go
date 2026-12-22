package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unsafe"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/editoradapter"
	"markstack/internal/icons"
	"markstack/internal/portablemode"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func TestRecoveryWarningNotOccludedByStatusBar(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.persistence.recovery.SetWriteErr(errors.New("disk full"))
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	if !hasText(driver, "disk full") {
		t.Fatal("recovery warning text missing from snapshot")
	}
	_, palette := state.look()
	baseStatusH := palette.scaled(statusBarHeight)
	for _, prim := range driver.Snapshot().Primitives {
		if prim.Bounds.X == 0 && prim.Bounds.Width == 1200 && prim.Bounds.Y == 780-baseStatusH-22 && prim.Bounds.Height >= baseStatusH+22 {
			t.Fatalf("status bar expanded across recovery warning strip: %+v", prim.Bounds)
		}
	}
}

func TestTabDisplayLabelsDisambiguationAndTooltips(t *testing.T) {
	root := workspace.CleanResolvedPath(t.TempDir())
	dirA := filepath.Join(root, "alpha")
	dirB := filepath.Join(root, "beta")
	for _, d := range []string{dirA, dirB} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	pathA := filepath.Join(dirA, "README.md")
	pathB := filepath.Join(dirB, "README.md")
	diskUntitled := filepath.Join(dirA, "未命名-1.md")
	for _, p := range []string{pathA, pathB, diskUntitled} {
		if err := os.WriteFile(p, []byte("# Doc\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.preferences.Language = "zh-CN"
	// Tab 0 is untitled "未命名-1.md".
	if !state.openFile(diskUntitled) || !state.openFile(pathA) || !state.openFile(pathB) {
		t.Fatalf("failed to open fixture docs: %s", state.message)
	}
	labels := session.TabDisplayLabels(state.session.Tabs, state.local)
	if labels[0] != "未命名-1.md (未保存)" {
		t.Fatalf("untitled collision label = %q, want %q", labels[0], "未命名-1.md (未保存)")
	}
	if labels[2] != "alpha/README.md" || labels[3] != "beta/README.md" {
		t.Fatalf("duplicate disk labels = %q, %q; want alpha/README.md, beta/README.md", labels[2], labels[3])
	}
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	if hit, ok := findHitBounds(driver, tabRows.At(2)); !ok || hit.Hint != pathA {
		t.Fatalf("tab 2 hint = %q (ok=%v), want %q", hit.Hint, ok, pathA)
	}
	if hit, ok := findHitBounds(driver, tabRows.At(0)); !ok || !strings.Contains(hit.Hint, "未保存") {
		t.Fatalf("untitled tab hint = %q (ok=%v), want unsaved hint", hit.Hint, ok)
	}

	// Confirmation modal shows full path subtitle.
	state.session.Current().Replace("dirty content")
	state.session.RequestClose(state.session.Active)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !hasText(driver, "beta") {
		t.Fatal("save confirmation modal did not render path subtitle")
	}
}

func TestSidebarFilterTooltipSideClearButtonEscapeAndShortcut(t *testing.T) {
	if chromeTooltipOptions.SideOf == nil {
		t.Fatal("chromeTooltipOptions.SideOf is nil")
	}
	if got := chromeTooltipOptions.SideOf(rootSelectID); got != components.TooltipRight {
		t.Fatalf("SideOf(rootSelectID) = %v, want TooltipRight", got)
	}
	for _, id := range []gfx.ID{fileNewID, folderNewID, refreshID} {
		if got := chromeTooltipOptions.SideOf(id); got != components.TooltipTop {
			t.Fatalf("SideOf(%v) = %v, want TooltipTop", id, got)
		}
	}

	ws := workspace.CleanResolvedPath(t.TempDir())
	if err := os.WriteFile(filepath.Join(ws, "alpha.md"), []byte("# A"), 0o600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	if !switchWorkspaceRoot(state, ws) {
		t.Fatalf("switchWorkspaceRoot failed: %s", state.message)
	}
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}

	// Open workspace full-text search, then Primary+Alt+F closes it and focuses searchID.
	state.openWorkspaceSearch()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierAlt, 'f'); err != nil {
		t.Fatal(err)
	}
	if state.workspaceSearch.open || driver.Snapshot().Focused != searchID {
		t.Fatalf("Primary+Alt+F failed to exit workspaceSearch and focus searchID: open=%v focus=%v", state.workspaceSearch.open, driver.Snapshot().Focused)
	}

	// Typing exposes clearSearchID and Escape clears query.
	if err := driver.Type("alp"); err != nil {
		t.Fatal(err)
	}
	if _, ok := findHitBounds(driver, clearSearchID); !ok {
		t.Fatal("clearSearchID button missing when filter query is non-empty")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.searchInput.Editor.String() != "" {
		t.Fatalf("Escape did not clear searchID: %q", state.searchInput.Editor.String())
	}

	// Clicking clearSearchID also clears query.
	if err := driver.Type("zz"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, clearSearchID)
	if state.searchInput.Editor.String() != "" {
		t.Fatalf("clearSearchID did not clear searchID: %q", state.searchInput.Editor.String())
	}
}

func TestContextMenuGhostFixDeadZonesEmptyTreeF2AndInlineError(t *testing.T) {
	if !workspace.RenameAvailable() {
		t.Skip("native rename unavailable")
	}
	ws := workspace.CleanResolvedPath(t.TempDir())
	note := filepath.Join(ws, "hello.md")
	other := filepath.Join(ws, "taken.md")
	for _, p := range []string{note, other} {
		if err := os.WriteFile(p, []byte("# Hi\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	cfg := newConfig(state)
	if !switchWorkspaceRoot(state, ws) {
		t.Fatalf("switchWorkspaceRoot failed: %s", state.message)
	}
	if !state.openFile(note) {
		t.Fatalf("openFile failed: %s", state.message)
	}
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}

	// Right-click inside open itemMenu surface returns Handled+Repaint (no ghost menu).
	rightClickID(t, driver, rootSelectID)
	if !state.tree.itemMenu.open || !cfg.CaptureMenuKeys() {
		t.Fatalf("itemMenu open=%v capture=%v", state.tree.itemMenu.open, cfg.CaptureMenuKeys())
	}
	mr := state.tree.itemMenu.menuRect
	res := handleFileContextPointer(state, gfx.PointerEvent{
		Kind: gfx.PointerDown, Button: gfx.PointerButtonSecondary,
		X: mr.X + mr.Width/2, Y: mr.Y + mr.Height/2,
	})
	if !res.Handled || !res.Repaint || state.tree.itemMenu.open {
		t.Fatalf("secondary click inside itemMenu = %+v open=%v, want handled+repaint+closed", res, state.tree.itemMenu.open)
	}

	// OnDeactivate dismisses itemMenu.
	rightClickID(t, driver, rootSelectID)
	deact := cfg.OnDeactivate()
	if !deact.Repaint || state.tree.itemMenu.open {
		t.Fatalf("OnDeactivate did not dismiss itemMenu: res=%+v open=%v", deact, state.tree.itemMenu.open)
	}

	// Dead zones: right-click tabClose routes to tab context menu.
	rightClickID(t, driver, tabClose.At(state.session.Active))
	if !state.tree.itemMenu.open || state.tree.itemMenu.kind != fileContextTab {
		t.Fatalf("right-click tabClose failed: %+v", state.tree.itemMenu)
	}
	state.tree.dismissMenu()

	// Dead zones: right-click treeRenameID routes to tree node context menu.
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	hoverID(t, driver, fileRows.At(0))
	rightClickID(t, driver, treeRenameID)
	if !state.tree.itemMenu.open || state.tree.itemMenu.kind != fileContextTreeNode {
		t.Fatalf("right-click treeRenameID failed: %+v", state.tree.itemMenu)
	}
	state.tree.dismissMenu()

	// Blank sidebar tree area right-click opens fileContextTreeEmpty.
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	emptyPt := ui.Rect{X: state.tree.rect.X + 20, Y: state.tree.rect.Y + state.tree.rect.Height - 20, Width: 2, Height: 2}
	rightClickRect(t, driver, emptyPt)
	if !state.tree.itemMenu.open || state.tree.itemMenu.kind != fileContextTreeEmpty {
		t.Fatalf("right-click empty tree failed: %+v", state.tree.itemMenu)
	}
	for _, id := range []gfx.ID{fileCtxNewFileID, fileCtxNewFolderID, fileCtxRefreshID} {
		if _, ok := findHitBounds(driver, id); !ok {
			t.Fatalf("empty tree menu missing %v", id)
		}
	}
	state.tree.dismissMenu()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// Appearance & stats popover backdrops set PassSecondary: true.
	clickID(t, driver, appearancePopoverID)
	if hit, ok := findHitBounds(driver, appearanceBackdropID); !ok || !hit.PassSecondary {
		t.Fatalf("appearanceBackdropID PassSecondary=%v ok=%v", hit.PassSecondary, ok)
	}
	clickID(t, driver, appearanceBackdropID)
	clickID(t, driver, statusStatsID)
	if hit, ok := findHitBounds(driver, statusStatsBackdropID); !ok || !hit.PassSecondary {
		t.Fatalf("statusStatsBackdropID PassSecondary=%v ok=%v", hit.PassSecondary, ok)
	}
	clickID(t, driver, statusStatsBackdropID)

	// F2 on focused tree row opens inline rename with filename stem pre-selected (excluding .md).
	f2Res := state.onKey(gfx.KeyEvent{Key: gfx.KeyF2, Target: fileRows.At(0)})
	if !f2Res.Handled || state.tree.fileAction != fileActionRename {
		t.Fatalf("F2 did not start inline rename: res=%+v action=%v", f2Res, state.tree.fileAction)
	}
	if sel := state.tree.nameInput.Editor.Selection(); sel.Start != 0 || sel.End != 5 {
		t.Fatalf("inline rename stem selection = %+v, want {0 5} for hello.md", sel)
	}
	// Inline rename Enter is ignored during IME composition.
	(app.TextEvent{Kind: app.TextSetMarked, Text: "pin", MarkedSelection: app.TextRange{Start: 0, End: 3}}).Apply(state.tree.nameInput.Editor)
	state.applyFileAction()
	if state.tree.fileAction != fileActionRename {
		t.Fatal("applyFileAction committed while tree name editor was composing")
	}
	state.tree.nameInput.Editor.CancelComposition()
	state.cancelFileAction()

	// Tab rename modal renders inline conflict error and Invalid input state.
	openTabRenameModal(state, state.session.Active)
	state.tree.tabRename.editor = text.NewEditor("taken.md")
	state.tree.tabRename.lastVal = "taken.md"
	applyTabRename(state)
	if state.tree.tabRename.errMsg == "" {
		t.Fatal("expected inline errMsg on rename collision")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if hit, ok := findHitBounds(driver, fileRenameInputID); !ok || !hit.Invalid {
		t.Fatalf("fileRenameInputID Invalid=%v ok=%v, want true", hit.Invalid, ok)
	}
	if !hasText(driver, state.tree.tabRename.errMsg) {
		t.Fatalf("inline rename error text %q not painted", state.tree.tabRename.errMsg)
	}
	closeTabRenameModal(state)
}

func TestNonMarkdownModeMemoryOutlineAndMenus(t *testing.T) {
	dir := workspace.CleanResolvedPath(t.TempDir())
	mdPath := filepath.Join(dir, "doc.md")
	txtPath := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(mdPath, []byte("# Title\n\nBody\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(txtPath, []byte("plain line\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.preferences.Language = "zh-CN"
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	if !state.openFile(mdPath) {
		t.Fatal("open md failed")
	}
	state.cmdReg().setViewMode(renderedMode)
	if state.mode != renderedMode {
		t.Fatalf("mode = %v, want renderedMode", state.mode)
	}

	// Switching to .txt forces editMode, shows outline empty-state, keeps macOS Export submenu enabled, and explains disabled Canvas pill.
	if !state.openFile(txtPath) {
		t.Fatal("open txt failed")
	}
	state.panes.Outline = true
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.mode != editMode {
		t.Fatalf(".txt mode = %v, want editMode", state.mode)
	}
	if hit, ok := findHitBounds(driver, renderedModeID); !ok || !hit.Disabled || !strings.Contains(hit.Hint, "Markdown") {
		t.Fatalf("disabled canvas hint = %q disabled=%v ok=%v", hit.Hint, hit.Disabled, ok)
	}
	if !hasText(driver, "仅支持 Markdown / .mh 大纲") {
		t.Fatal("outline empty-state label missing for .txt document")
	}
	if expItem, ok := findNativeMenuItem(state.menuCtrl().buildNativeMenus(), "导出"); !ok || expItem.Disabled {
		t.Fatalf("native Export parent menu should remain enabled for .txt/.csv: ok=%v disabled=%v", ok, expItem.Disabled)
	}

	// Switching back to .md restores renderedMode!
	if !state.openFile(mdPath) {
		t.Fatal("reopen md failed")
	}
	if state.mode != renderedMode {
		t.Fatalf("mode after returning to .md = %v, want renderedMode", state.mode)
	}

	// Palette view switching routes through setViewMode and updates preferredMarkdownMode.
	state.paletteCtrl().switchView(editMode)
	if state.mode != editMode || state.chrome.view.PreferredMarkdownMode != editMode {
		t.Fatalf("switchPaletteView did not update preferredMarkdownMode: mode=%v pref=%v", state.mode, state.chrome.view.PreferredMarkdownMode)
	}
}

func TestTabBarNoOverflowCliffPanningWheelAndMiddleClick(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	for range 12 {
		state.session.NewDocument()
	}
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	initialActive := state.session.Active
	initialStart := state.chrome.view.TabStart
	if initialStart <= 0 {
		t.Fatalf("expected overflowing tabStart > 0, got %d (cap=%d)", initialStart, state.chrome.view.TabVisibleCap)
	}
	// Clicking ‹ pans tabStart without changing Active.
	clickID(t, driver, tabPreviousID)
	if state.session.Active != initialActive || state.chrome.view.TabStart != initialStart-1 {
		t.Fatalf("tabPreviousID: active=%d (want %d) tabStart=%d (want %d)", state.session.Active, initialActive, state.chrome.view.TabStart, initialStart-1)
	}
	// Next button disabled once panned to right boundary.
	clickID(t, driver, tabNextID)
	if hit, ok := findHitBounds(driver, tabNextID); !ok || !hit.Disabled {
		t.Fatalf("tabNextID at right boundary: ok=%v disabled=%v", ok, hit.Disabled)
	}

	// Horizontal wheel over tabBarRect pans tabStart left.
	bar := state.chrome.tabBarRect
	wRes := state.onScroll(gfx.ScrollEvent{X: bar.X + 40, Y: bar.Y + 10, DeltaX: -12})
	if !wRes.Handled || !wRes.Repaint || state.chrome.view.TabStart != initialStart-1 {
		t.Fatalf("tab bar wheel pan failed: res=%+v start=%d", wRes, state.chrome.view.TabStart)
	}

	// Unhovered inactive clean tab does NOT expose tabClose hit box.
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	inactiveIdx := state.chrome.view.TabStart
	if inactiveIdx == state.session.Active {
		inactiveIdx++
	}
	if _, ok := findHitBounds(driver, tabClose.At(inactiveIdx)); ok {
		t.Fatalf("unhovered inactive clean tab %d unexpectedly registered tabClose hit", inactiveIdx)
	}

	// Middle-click closes target tab.
	beforeCount := len(state.session.Tabs)
	mRes := state.onPointer(gfx.PointerEvent{
		Kind:   gfx.PointerDown,
		Button: gfx.PointerButtonMiddle,
		Target: tabRows.At(inactiveIdx),
	})
	if !mRes.Handled || len(state.session.Tabs) != beforeCount-1 {
		t.Fatalf("middle-click close failed: res=%+v count=%d want %d", mRes, len(state.session.Tabs), beforeCount-1)
	}
}

func TestStatusBarBOMTruncationHintAndVisibleNodesCache(t *testing.T) {
	ws := workspace.CleanResolvedPath(t.TempDir())
	bomPath := filepath.Join(ws, "bom.md")
	if err := os.WriteFile(bomPath, []byte("\xef\xbb\xbf# BOM\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	if !switchWorkspaceRoot(state, ws) || !state.openFile(bomPath) {
		t.Fatal("failed to open BOM workspace file")
	}
	longMsg := strings.Repeat("很长的状态提示信息用于触发省略号截断", 10)
	state.message = longMsg
	if err := driver.Resize(800, 600); err != nil {
		t.Fatal(err)
	}
	if hit, ok := findHitBounds(driver, statusMessageID); !ok || !hit.ReadOnly || hit.Hint != longMsg {
		t.Fatalf("truncated status message hit missing or wrong hint: ok=%v readOnly=%v", ok, hit.ReadOnly)
	}
	clickID(t, driver, statusStatsID)
	if !hasText(driver, "CRLF · UTF-8 BOM") {
		t.Fatal("DocInfoCard missing UTF-8 BOM label")
	}
	clickID(t, driver, statusStatsBackdropID)

	// visibleNodes caches backing slice across identical queries.
	first := state.visibleNodes("")
	second := state.visibleNodes("")
	if len(first) == 0 || unsafe.SliceData(first) != unsafe.SliceData(second) {
		t.Fatal("visibleNodes rebuilt slice instead of returning cached result")
	}
	filtered := state.visibleNodes("nonexistent")
	if len(filtered) != 0 {
		t.Fatalf("filtered visibleNodes = %d, want 0", len(filtered))
	}

	// Selected tree row without hover/focus does NOT expose treeRenameID/treeTrashID.
	state.tree.selection = bomPath
	if err := driver.Move(500, 300); err != nil {
		t.Fatal(err)
	}
	if _, ok := findHitBounds(driver, treeRenameID); ok {
		t.Fatal("unhovered unfocused selected row should not paint treeRenameID")
	}
}

func TestMultiWindowQuitGuardCLIStartupCSVDelimiterAndPlainNewlines(t *testing.T) {
	// 1) requestClose blocks quit if detached grandchild has dirty tab.
	primary := newModel()
	t.Cleanup(primary.shutdownBackground)
	child := primary.buildDetachedWindowModel("")
	t.Cleanup(child.shutdownBackground)
	grandchild := child.buildDetachedWindowModel("")
	t.Cleanup(grandchild.shutdownBackground)
	grandchild.session.Current().Replace("unsaved in grandchild")
	child.runtime.detachedWindows = append(child.runtime.detachedWindows, detachedWindowEntry{state: grandchild})
	primary.runtime.detachedWindows = append(primary.runtime.detachedWindows, detachedWindowEntry{state: child})
	allowed := false
	primary.requestClose(func() { allowed = true })
	if allowed {
		t.Fatal("requestClose allowed silent quit with dirty detached grandchild")
	}

	// 2) openActiveTabInNewWindow aborts if dirty save fails (e.g. composing).
	dir := workspace.CleanResolvedPath(t.TempDir())
	p := filepath.Join(dir, "doc.md")
	if err := os.WriteFile(p, []byte("disk"), 0o600); err != nil {
		t.Fatal(err)
	}
	spawned := false
	primary.runtime.spawnWindowProcess = func(string, []string) error { spawned = true; return nil }
	if !primary.openFile(p) {
		t.Fatal("openFile failed")
	}
	primary.session.Current().Replace("dirty")
	(app.TextEvent{Kind: app.TextSetMarked, Text: "ni", MarkedSelection: app.TextRange{Start: 0, End: 2}}).Apply(editoradapter.Native(primary.session.Current().Editor))
	primary.openActiveTabInNewWindow()
	if spawned {
		t.Fatal("openActiveTabInNewWindow spawned window after failed dirty save")
	}
	primary.session.Current().Editor.CancelComposition()

	// 3) enableSessionManifest(store, false) on empty session does NOT wipe existing session.json.
	store := session.SessionStore{Path: filepath.Join(t.TempDir(), "private", "session.json")}
	if err := store.Save(session.SessionManifest{Version: 1, Root: dir}); err != nil {
		t.Fatal(err)
	}
	fresh := newModel()
	t.Cleanup(fresh.shutdownBackground)
	if err := fresh.enableSessionManifest(store, false); err != nil {
		t.Fatal(err)
	}
	if err := fresh.flushSessionManifest(); err != nil {
		t.Fatal(err)
	}
	_ = fresh.stopSessionManifest()
	if saved, err := store.Load(); err != nil || saved.Root != dir {
		t.Fatalf("empty enableSessionManifest(false) wiped existing manifest: %+v err=%v", saved, err)
	}

	// 4) Plain/Code source newline normalization preserves CRLF and LF.
	crlfPath := filepath.Join(dir, "win.txt")
	if err := os.WriteFile(crlfPath, []byte("a\r\nb\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	plainModel := newModel()
	t.Cleanup(plainModel.shutdownBackground)
	if !plainModel.openFile(crlfPath) {
		t.Fatal("open crlf txt failed")
	}
	doc := plainModel.session.Current()
	doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
	if _, err := handlePlainSourceTextEvent(plainModel, app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextInsertNewline}); err != nil {
		t.Fatal(err)
	}
	if _, err := handlePlainSourceTextEvent(plainModel, app.TextEvent{Kind: app.TextPaste, Text: "c\nd"}); err != nil {
		t.Fatal(err)
	}
	if got := doc.Text(); got != "a\r\nb\r\n\r\nc\r\nd" {
		t.Fatalf("CRLF plain source text = %q, want %q", got, "a\r\nb\r\n\r\nc\r\nd")
	}

	// 5) languageInput composition is observed by documentComposing and requestSessionQuit.
	langModel := newModel()
	t.Cleanup(langModel.shutdownBackground)
	langModel.codeBlock.active = true
	langModel.codeBlock.documentID = langModel.session.Current().ID
	langModel.codeBlock.languageInput = text.NewEditor("")
	(app.TextEvent{Kind: app.TextSetMarked, Text: "py", MarkedSelection: app.TextRange{Start: 0, End: 2}}).Apply(langModel.codeBlock.languageInput)
	if !langModel.documentComposing(langModel.session.Current()) {
		t.Fatal("documentComposing missed codeBlock.languageInput composition")
	}
	if langModel.requestSessionQuit() {
		t.Fatal("requestSessionQuit allowed quit during codeBlock.languageInput composition")
	}

	// 6) CSV delimiter cache and workspaceNodesDiff.
	csvPath := filepath.Join(dir, "data.csv")
	if err := os.WriteFile(csvPath, []byte("a,b\n1,2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !plainModel.openFile(csvPath) {
		t.Fatal("open csv failed")
	}
	var w diskWatch
	if !documentHasCSVDelimiter(&w, plainModel.session.Current()) || !w.csvValid {
		t.Fatal("documentHasCSVDelimiter failed to detect comma and populate cache")
	}
	changed, imgChanged := workspaceNodesDiff(
		[]workspace.Node{{Path: "/a/x.md", Name: "x.md", Depth: 1}},
		[]workspace.Node{{Path: "/a/x.md", Name: "x.md", Depth: 1}, {Path: "/a/y.md", Name: "y.md", Depth: 1}},
	)
	if !changed || imgChanged {
		t.Fatalf("workspaceNodesDiff markdown = (%v, %v), want (true, false)", changed, imgChanged)
	}
	changed, imgChanged = workspaceNodesDiff(
		[]workspace.Node{{Path: "/a/x.md", Name: "x.md", Depth: 1}},
		[]workspace.Node{{Path: "/a/x.md", Name: "x.md", Depth: 1}, {Path: "/a/pic.png", Name: "pic.png", Depth: 1}},
	)
	if !changed || !imgChanged {
		t.Fatalf("workspaceNodesDiff image = (%v, %v), want (true, true)", changed, imgChanged)
	}
}

func TestCrossOSHelpersPortablePathPrefixAndBlockingOverlay(t *testing.T) {
	pDir := t.TempDir()
	t.Setenv("MARKSTACK_PORTABLE_DIR", pDir)
	for _, key := range []string{"MARKSTACK_SYNC_CONFIG_PATH", "MARKSTACK_MCP_RUNTIME_PATH", "MARKSTACK_REMOTE_IMAGE_CACHE"} {
		t.Setenv(key, "")
	}
	t.Setenv("MARKSTACK_SETTINGS_PATH", "")
	t.Setenv("MARKSTACK_SESSION_PATH", "")
	t.Setenv("MARKSTACK_RECOVERY_PATH", "")
	t.Setenv("MARKSTACK_RECENT_PATH", "")
	t.Setenv("MARKSTACK_SNAPSHOTS_DIR", "")
	if got, ok, err := portablemode.ApplyEnvironmentIfPresent(""); !ok || got != pDir || err != nil {
		t.Fatalf("applyPortableEnvironmentIfPresent = (%q, %v)", got, ok)
	}
	if got := os.Getenv("MARKSTACK_SNAPSHOTS_DIR"); got != filepath.Join(pDir, "snapshots") {
		t.Fatalf("MARKSTACK_SNAPSHOTS_DIR = %q, want %q", got, filepath.Join(pDir, "snapshots"))
	}

	sep := string(filepath.Separator)
	rootPrefix := sep
	childPath := sep + "notes" + sep + "a.md"
	if !workspace.HasPathPrefix(childPath, rootPrefix) {
		t.Fatalf("workspace.HasPathPrefix(%q, %q) = false, want true", childPath, rootPrefix)
	}
	if rebased := workspace.RebasePath(childPath, rootPrefix, sep+"vault"); rebased != sep+"vault"+sep+"notes"+sep+"a.md" {
		t.Fatalf("workspace.RebasePath = %q", rebased)
	}

	state := newModel()
	t.Cleanup(state.shutdownBackground)
	if hasBlockingOverlay(state) {
		t.Fatal("fresh model reported blocking overlay")
	}
	state.quickCapture.open = true
	if !hasBlockingOverlay(state) {
		t.Fatal("hasBlockingOverlay missed quickCapture.open")
	}
	state.quickCapture.open = false
	state.ai.switcher.open = true
	if !hasBlockingOverlay(state) {
		t.Fatal("hasBlockingOverlay missed ai.switcher.open")
	}
	state.ai.switcher.open = false
	state.ai.mention.open = true
	if !hasBlockingOverlay(state) {
		t.Fatal("hasBlockingOverlay missed ai.mention.open")
	}
	state.ai.mention.open = false
	state.updates.Prompt = true
	if !hasBlockingOverlay(state) {
		t.Fatal("hasBlockingOverlay missed updates.prompt")
	}

	// Verify brand mark paints inside workspace search panel when leading inset == 0.
	state.updates.Prompt = false
	state.panes.Sidebar = true
	state.workspaceSearch.open = true
	var canvas gfx.Canvas
	cfg := newConfig(state)
	origPaint := cfg.Paint
	cfg.Paint = func(c *gfx.Canvas, size gfx.Size) {
		c.SetTitlebarInsets(0, 138)
		origPaint(c, size)
	}
	driver, err := app.NewDriver(cfg, &canvas)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	if !hasText(driver, "墨栈 MarkStack") {
		t.Fatal("workspace search sidebar omitted brand mark")
	}

	// Confirm Format top menu icon is distinct from Appearance (icons.Type).
	if reflect.DeepEqual(icons.Bold, icons.Type) {
		t.Fatal("expected icons.Bold to be distinct from icons.Type")
	}
}

func TestClosedDetachedWindowDoesNotLockQuitOrPinDaemon(t *testing.T) {
	rootA := workspace.CleanResolvedPath(t.TempDir())
	t.Cleanup(func() { workspace.CloseVaultDaemon(rootA) })
	daemonA, err := workspace.GetVaultDaemon(rootA)
	if err != nil || daemonA == nil {
		t.Fatalf("GetVaultDaemon(rootA) = (%v, %v)", daemonA, err)
	}

	primary := newModel()
	t.Cleanup(primary.shutdownBackground)
	if changed, err := primary.session.RequestWorkspace(rootA); !changed || err != nil {
		t.Fatalf("primary RequestWorkspace = (%v, %v)", changed, err)
	}

	// Dirty child closed with Discard keeps Dirty()==true in memory, but shutdownBackground closes uiDone.
	child := primary.buildDetachedWindowModel("")
	child.session.Current().Replace("discarded draft")
	primary.runtime.detachedWindows = append(primary.runtime.detachedWindows, detachedWindowEntry{state: child})

	grandchild := child.buildDetachedWindowModel("")
	grandchild.session.Current().Replace("live grandchild draft")
	child.runtime.detachedWindows = append(child.runtime.detachedWindows, detachedWindowEntry{state: grandchild})

	// Simulate child closing via Discard (do not close shared daemon via child.shutdownBackground before test check:
	// ui_dispatch.go closes session.Root on shutdown, so recreate/re-fetch if needed after closing child).
	child.session.Root = ""
	child.shutdownBackground()
	// Restore child.session.Root to verify modelIsClosed(child) is what ignores it in anyDetachedWindowUsesRoot.
	child.session.Root = rootA
	if !modelIsClosed(child) {
		t.Fatal("expected modelIsClosed(child) == true after shutdownBackground")
	}

	// Closed child + live dirty grandchild MUST still block primary quit AND retain daemonA.
	allowed := false
	primary.requestClose(func() { allowed = true })
	if allowed {
		t.Fatal("requestClose allowed quit while live dirty grandchild existed under closed child")
	}
	if !anyDetachedWindowUsesRoot(primary.runtime.detachedWindows, rootA, map[*model]bool{primary: true}) {
		t.Fatal("anyDetachedWindowUsesRoot missed live grandchild under closed child")
	}

	// After grandchild also shuts down (still Dirty()==true in memory), primary quit MUST succeed and daemonA MUST detach.
	grandchild.session.Root = ""
	grandchild.shutdownBackground()
	grandchild.session.Root = rootA
	if anyDetachedWindowUsesRoot(primary.runtime.detachedWindows, rootA, map[*model]bool{primary: true}) {
		t.Fatal("closed detached windows still pinned rootA")
	}
	if !closeWorkspace(primary) {
		t.Fatal("primary closeWorkspace failed")
	}
	if primary.tree.index.HasCachedRefs() {
		t.Fatal("closeWorkspace did not release cachedVisible/cacheNodesPtr")
	}
	if workspace.PeekVaultDaemon(rootA) != nil {
		t.Fatal("closed detached windows prevented VaultDaemon cleanup")
	}
	allowed = false
	primary.requestClose(func() { allowed = true })
	if !allowed {
		t.Fatal("requestClose remained locked after all dirty detached windows closed")
	}
}

func TestCSVDelimiterCacheDetectsEqualLengthReplacement(t *testing.T) {
	dir := workspace.CleanResolvedPath(t.TempDir())
	p := filepath.Join(dir, "plain.csv")
	if err := os.WriteFile(p, []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	if !state.openFile(p) {
		t.Fatal("openFile failed")
	}
	doc := state.session.Current()
	var w diskWatch
	if documentHasCSVDelimiter(&w, doc) || !w.csvValid {
		t.Fatalf("expected clean no-delimiter cache hit, valid=%v", w.csvValid)
	}
	// Replace 'b' with ',' keeping identical length, caret, and undo/redo booleans.
	doc.Editor.SetSelection(text.Range{Start: 1, End: 2})
	doc.Editor.Insert(",")
	if !documentHasCSVDelimiter(&w, doc) {
		t.Fatal("equal-length dirty edit 'abc' -> 'a,c' missed delimiter")
	}
	doc.Editor.SetSelection(text.Range{Start: 1, End: 2})
	doc.Editor.Insert("x")
	if documentHasCSVDelimiter(&w, doc) {
		t.Fatal("equal-length dirty edit 'a,c' -> 'axc' retained stale delimiter")
	}
}

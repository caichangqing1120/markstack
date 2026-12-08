package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/internal/icons"
	"markstack/internal/imagehost"
	"markstack/internal/keybindings"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func TestTabRenameModalEnterOnCancelShortcutBlockAndFocusRestore(t *testing.T) {
	ws := t.TempDir()
	pathA := filepath.Join(ws, "a.md")
	pathB := filepath.Join(ws, "b.md")
	if err := os.WriteFile(pathA, []byte("# A\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pathB, []byte("# B\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	if changed, err := state.session.RequestWorkspace(ws); err != nil || !changed {
		t.Fatalf("RequestWorkspace: changed=%v err=%v", changed, err)
	}
	if !state.openFile(pathA) || !state.openFile(pathB) {
		t.Fatal("failed to open fixture tabs")
	}
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}

	// 1. Enter on focused Cancel button must cancel without renaming on disk.
	openTabRenameModal(state, 1) // tab 1 is a.md or b.md; check its original path
	targetOriginal := state.session.Tabs[1].Path
	for range 3 {
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	if got := driver.Snapshot().Focused; got != fileRenameInputID {
		t.Fatalf("initial focus = %v, want fileRenameInputID", got)
	}
	if err := driver.SelectText(0, state.tree.tabRename.editor.RuneCount()); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("canceled_still_renamed.md"); err != nil {
		t.Fatal(err)
	}

	// Standard editing chord (Select All) inside fileRenameInputID remains unblocked,
	// whereas global shortcuts (Cmd+P / Cmd+Shift+P / Cmd+N / Cmd+1) are blocked.
	if res := state.onShortcut(gfx.KeyEvent{Target: fileRenameInputID, Modifiers: primaryModifier(), Text: "a"}); res.Handled {
		t.Fatalf("expected Cmd/Ctrl+A to pass through to fileRenameInputID, got %+v", res)
	}
	tabsBefore := len(state.session.Tabs)
	activeBefore := state.session.Active
	for _, sc := range []struct {
		mod gfx.Modifiers
		ch  rune
	}{
		{primaryModifier(), 'p'},
		{primaryModifier() | gfx.ModifierShift, 'p'},
		{primaryModifier(), 'n'},
		{primaryModifier(), '1'},
	} {
		if _, err := driver.ShortcutChord(sc.mod, sc.ch); err != nil {
			t.Fatal(err)
		}
	}
	if state.palette.query != nil || len(state.session.Tabs) != tabsBefore || state.session.Active != activeBefore {
		t.Fatalf("global shortcut leaked while fileRenameInputID focused: palette=%v tabs=%d active=%d",
			state.palette.query != nil, len(state.session.Tabs), state.session.Active)
	}

	// Tab moves focus to Cancel button; shortcuts remain blocked and Enter cancels instead of renaming!
	if err := driver.Key(gfx.KeyTab, 0); err != nil {
		t.Fatal(err)
	}
	if got := driver.Snapshot().Focused; got != fileRenameCancelID {
		t.Fatalf("after Tab focus = %v, want fileRenameCancelID", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'n'); err != nil {
		t.Fatal(err)
	}
	if len(state.session.Tabs) != tabsBefore || state.palette.query != nil {
		t.Fatal("global shortcut leaked while fileRenameCancelID focused")
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if state.tree.tabRename.open {
		t.Fatal("expected Enter on focused Cancel button to close tabRename modal")
	}
	if _, err := os.Stat(filepath.Join(ws, "canceled_still_renamed.md")); !os.IsNotExist(err) {
		t.Fatalf("Enter on Cancel unexpectedly renamed file on disk: err=%v", err)
	}
	if _, err := os.Stat(targetOriginal); err != nil {
		t.Fatalf("original file missing after Cancel: %v", err)
	}

	// 2. Enter while fileRenameInputID is focused still applies rename cleanly.
	if workspace.RenameAvailable() {
		openTabRenameModal(state, 1)
		for range 3 {
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
		}
		if err := driver.SelectText(0, state.tree.tabRename.editor.RuneCount()); err != nil {
			t.Fatal(err)
		}
		if err := driver.Type("applied_rename.md"); err != nil {
			t.Fatal(err)
		}
		if err := driver.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatal(err)
		}
		if state.tree.tabRename.open {
			t.Fatal("expected Enter on fileRenameInputID to apply and close modal")
		}
		if _, err := os.Stat(filepath.Join(ws, "applied_rename.md")); err != nil {
			t.Fatalf("expected applied_rename.md on disk: %v", err)
		}
	}

	// 3. closeTabRenameModal restores mode-appropriate focus without leaving sourceID lingering in renderedMode/readMode.
	for _, tc := range []struct {
		mode      viewMode
		wantFocus gfx.ID
	}{
		{renderedMode, renderedModeID},
		{readMode, readModeID},
		{editMode, sourceID},
	} {
		state.cmdReg().setViewMode(tc.mode)
		state.rich = renderedEditor{}
		openTabRenameModal(state, state.session.Active)
		for range 2 {
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
		}
		closeTabRenameModal(state)
		for range 3 {
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
		}
		if !state.focusRequest.IsZero() {
			t.Fatalf("mode=%v: lingering focusRequest=%v after closeTabRenameModal", tc.mode, state.focusRequest)
		}
		if got := driver.Snapshot().Focused; got != tc.wantFocus {
			t.Fatalf("mode=%v: focused=%v after closeTabRenameModal, want %v", tc.mode, got, tc.wantFocus)
		}
	}
}

func TestOverlayShortcutsBlockedAndTopDownZOrder(t *testing.T) {
	ws := t.TempDir()
	note := filepath.Join(ws, "note.md")
	if err := os.WriteFile(note, []byte("# Slide 1\n\n---\n\n# Slide 2\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.preferences.Labs.Graph = true
	if changed, err := state.session.RequestWorkspace(ws); err != nil || !changed {
		t.Fatalf("RequestWorkspace: changed=%v err=%v", changed, err)
	}
	if !state.openFile(note) {
		t.Fatal("openFile failed")
	}
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}

	// 1. High-layer modals block Cmd+Shift+P / Cmd+P / Cmd+N while keeping editing chords in their inputs.
	modals := []struct {
		name    string
		open    func()
		close   func()
		inputID gfx.ID
	}{
		{
			name:    "manuscriptBinder",
			open:    state.openManuscriptBinderModal,
			close:   state.closeManuscriptBinderModal,
			inputID: manuscriptBinderTitleID,
		},
		{
			name:    "vaultGraph",
			open:    state.openVaultGraphModal,
			close:   state.closeVaultGraphModal,
			inputID: vaultGraphFilterID,
		},
		{
			name:    "quickCapture",
			open:    state.openQuickCaptureModal,
			close:   func() { state.closeQuickCapture() },
			inputID: quickCaptureInputID,
		},
	}

	for _, m := range modals {
		m.open()
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		tabsBefore := len(state.session.Tabs)
		for _, ch := range []struct {
			mod gfx.Modifiers
			key rune
		}{
			{primaryModifier() | gfx.ModifierShift, 'p'},
			{primaryModifier(), 'p'},
			{primaryModifier(), 'n'},
		} {
			if _, err := driver.ShortcutChord(ch.mod, ch.key); err != nil {
				t.Fatal(err)
			}
		}
		if state.palette.query != nil {
			t.Fatalf("%s: CommandPalette opened invisibly behind modal", m.name)
		}
		if len(state.session.Tabs) != tabsBefore {
			t.Fatalf("%s: FileNew mutated tabs behind modal", m.name)
		}
		for _, editKey := range []string{"a", "c", "v", "x", "z"} {
			if res := state.onShortcut(gfx.KeyEvent{Target: m.inputID, Modifiers: primaryModifier(), Text: editKey}); res.Handled {
				t.Fatalf("%s: standard editing chord %s was swallowed on %v", m.name, editKey, m.inputID)
			}
		}
		m.close()
	}

	// Settings inputs also allow standard clipboard/undo chords (e.g. pasting an API key).
	state.openSettingsSection(settingsAI)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if res := state.onShortcut(gfx.KeyEvent{Target: settingsSearchID, Modifiers: primaryModifier(), Text: "v"}); res.Handled {
		t.Fatal("expected Cmd/Ctrl+V to pass through on settingsSearchID")
	}
	for fieldID := range state.ai.form.fields {
		if res := state.onShortcut(gfx.KeyEvent{Target: fieldID, Modifiers: primaryModifier(), Text: "v"}); res.Handled {
			t.Fatalf("expected Cmd/Ctrl+V to pass through on AI settings form field %v", fieldID)
		}
	}
	state.dismissSettings()

	// 2. Top-down z-order Escape precedence: higher-layer modals dismiss before Settings (layer 11).
	state.settingsOpen = true
	state.panels.vaultHealth.open = true
	state.panels.changeset.open = true
	state.panels.presentation.open = true
	state.panels.vaultGraph.open = true
	state.panels.manuscriptBinder.open = true

	// Order: manuscriptBinder (32) -> vaultGraph (31) -> presentation (18) -> changeset (14) -> vaultHealth (13) -> settings (11).
	steps := []struct {
		name  string
		check func() bool
	}{
		{"manuscriptBinder", func() bool { return !state.panels.manuscriptBinder.open && state.panels.vaultGraph.open }},
		{"vaultGraph", func() bool { return !state.panels.vaultGraph.open && state.panels.presentation.open }},
		{"presentation", func() bool { return !state.panels.presentation.open && state.panels.changeset.open }},
		{"changeset", func() bool { return !state.panels.changeset.open && state.panels.vaultHealth.open }},
		{"vaultHealth", func() bool { return !state.panels.vaultHealth.open && state.settingsOpen }},
		{"settings", func() bool { return !state.settingsOpen }},
	}
	for _, st := range steps {
		res := state.onKey(gfx.KeyEvent{Key: gfx.KeyEscape})
		if !res.Handled || !st.check() {
			t.Fatalf("z-order Escape failed at %s: res=%+v", st.name, res)
		}
	}

	// 3. Invoking Settings via commandRegistry closes competing full-canvas modals.
	state.panels.vaultGraph.open = true
	state.panels.manuscriptBinder.open = true
	state.panels.presentation.open = true
	state.panels.vaultHealth.open = true
	state.panels.changeset.open = true
	state.cmdReg().execute(cmdIDAppSettings)
	if !state.settingsOpen || state.panels.vaultGraph.open || state.panels.manuscriptBinder.open ||
		state.panels.presentation.open || state.panels.vaultHealth.open || state.panels.changeset.open {
		t.Fatal("cmdIDAppSettings did not dismiss competing full-canvas modals")
	}
	state.dismissSettings()
}

func TestRequestCloseDismissesHighLayerModalsAndElevatesConfirmation(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.session.Current().Replace("# Dirty Slide 1\n\n---\n\n# Slide 2\n")
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}

	state.startPresentation()
	state.panels.vaultGraph.open = true
	state.panels.manuscriptBinder.open = true
	state.panels.vaultHealth.open = true
	state.panels.changeset.open = true
	state.quickCapture.open = true
	state.sync.conflictModal.open = true
	state.panels.localHistory.open = true
	state.tree.tabRename = tabRenameModalState{open: true, editor: text.NewEditor("x.md")}
	state.tree.fileAction = fileActionTrashConfirm
	state.updates.prompt = true

	closed := false
	state.requestClose(func() { closed = true })
	if closed {
		t.Fatal("expected dirty tab to block immediate close and show confirmation")
	}
	if state.session.Pending() == nil {
		t.Fatal("expected pending quit confirmation")
	}
	if state.panels.presentation.open || state.panels.vaultGraph.open || state.panels.manuscriptBinder.open ||
		state.panels.vaultHealth.open || state.panels.changeset.open || state.quickCapture.open ||
		state.sync.conflictModal.open || state.panels.localHistory.open || state.tree.tabRename.open ||
		state.tree.fileAction != fileActionNone || state.updates.prompt {
		t.Fatal("requestClose left a competing modal open over quit confirmation")
	}

	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if _, ok := findHitBounds(driver, cancelConfirmID); !ok {
		t.Fatal("expected cancelConfirmID hit to be painted and unoccluded")
	}
	if !(layerConfirmModal > layerQuickCapture && layerConfirmModal < layerToast) {
		t.Fatalf("layerConfirmModal=%d must sit above layerQuickCapture (%d) and below layerToast (%d)",
			layerConfirmModal, layerQuickCapture, layerToast)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.session.Pending() != nil || closed {
		t.Fatalf("Escape on quit confirmation should cancel pending close: pending=%v closed=%v", state.session.Pending(), closed)
	}
}

func TestEmptyFocusedInputsRenderPlaceholderWithSingleCaret(t *testing.T) {
	ws := t.TempDir()
	note := filepath.Join(ws, "outline.md")
	if err := os.WriteFile(note, []byte("# Heading One\n\nBody\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.preferences.Language = "zh-CN"
	state.sidebar = true
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}

	// 1. Empty-workspace searchID placeholder when focused
	state.focusRequest = searchID
	for range 3 {
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	if driver.Snapshot().Focused != searchID || !hasText(driver, "筛选文件…") {
		t.Fatalf("empty-workspace searchID lost placeholder on focus: focused=%v", driver.Snapshot().Focused)
	}

	// Open workspace for remaining 5 inputs
	if changed, err := state.session.RequestWorkspace(ws); err != nil || !changed {
		t.Fatalf("RequestWorkspace: changed=%v err=%v", changed, err)
	}
	if !state.openFile(note) {
		t.Fatal("openFile failed")
	}
	state.outline = true
	state.aiChat.selected = false
	state.tags.selected = false
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}

	// 2. Workspace searchID placeholder when focused
	clickID(t, driver, searchID)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if driver.Snapshot().Focused != searchID || !hasText(driver, "筛选文件…") {
		t.Fatalf("workspace searchID lost placeholder on focus: focused=%v", driver.Snapshot().Focused)
	}

	// 3. workspaceQueryID placeholder when focused
	state.openWorkspaceSearch()
	for range 3 {
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	if driver.Snapshot().Focused != workspaceQueryID || !hasText(driver, "搜索文件内容…") {
		t.Fatalf("workspaceQueryID lost placeholder on focus: focused=%v", driver.Snapshot().Focused)
	}
	if err := driver.Type("x"); err != nil {
		t.Fatal(err)
	}
	if hasText(driver, "搜索文件内容…") || state.workspaceSearch.queryEditor.String() != "x" {
		t.Fatal("workspaceQueryID did not transition to PlatformEditing on first rune")
	}
	state.closeWorkspaceSearch()

	// 4. treeNameID placeholder when focused (+ New File)
	state.beginFileAction(fileActionCreateFile)
	for range 3 {
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	if driver.Snapshot().Focused != treeNameID || !hasText(driver, "输入名称…") {
		t.Fatalf("treeNameID lost placeholder on focus: focused=%v", driver.Snapshot().Focused)
	}
	state.cancelFileAction()

	// 5. outlineFilterID placeholder when focused
	clickID(t, driver, outlineFilterID)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if driver.Snapshot().Focused != outlineFilterID || !hasText(driver, "筛选标题") {
		t.Fatalf("outlineFilterID lost placeholder on focus: focused=%v", driver.Snapshot().Focused)
	}

	// 6. fileRenameInputID placeholder when focused and cleared
	openTabRenameModal(state, state.session.Active)
	state.tree.tabRename.editor = text.NewEditor("")
	state.tree.tabRename.input.Editor = state.tree.tabRename.editor
	for range 3 {
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	if driver.Snapshot().Focused != fileRenameInputID || !hasText(driver, "输入新文件名…") {
		t.Fatalf("fileRenameInputID lost placeholder when empty and focused: focused=%v", driver.Snapshot().Focused)
	}
	closeTabRenameModal(state)
}

func TestNativeMenuKeyRefreshAndDetachedWindowRouting(t *testing.T) {
	wsA := t.TempDir()
	wsB := t.TempDir()
	notePath := filepath.Join(wsA, "note.md")
	if err := os.WriteFile(notePath, []byte("# Primary\n\nBody\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	primary, _ := testDriver(t)
	t.Cleanup(primary.shutdownBackground)
	primary.preferences.Language = "system"
	primary.systemEnglish = true
	settingsPath := filepath.Join(t.TempDir(), "private", "settings.json")
	primary.settingsStore = &session.PreferencesStore{Path: settingsPath}
	recentPath := filepath.Join(t.TempDir(), "private", "recent.json")
	primary.persistence.recentStore = &session.RecentStore{Path: recentPath}
	snapDir := filepath.Join(t.TempDir(), "snapshots")
	primary.persistence.snapshots = session.SnapshotStore{Dir: snapDir}
	primary.persistence.autoSave.delay = 250 * time.Millisecond
	primary.imageHost.cfg = imagehost.Config{
		Mode: imagehost.ModeHTTP,
		HTTP: imagehost.HTTPConfig{Endpoint: "https://img.example.test/upload"},
	}
	primary.sync.syncStateData.Baseline = map[string]string{"workspace/note.md": "abc123"}

	if changed, err := primary.session.RequestWorkspace(wsA); err != nil || !changed {
		t.Fatalf("RequestWorkspace(wsA): %v", err)
	}
	if !primary.openFile(notePath) {
		t.Fatal("openFile failed")
	}

	mc := primary.menuCtrl()
	k0 := mc.currentNativeMenuKey()

	// 1. RichCopyTheme change refreshes nativeMenuKey.
	primary.cmdReg().setRichCopyTheme("wechat-blue")
	k1 := mc.currentNativeMenuKey()
	if k1 == k0 || k1.richCopyTheme != "wechat-blue" {
		t.Fatalf("nativeMenuKey did not update on RichCopyTheme change: %+v", k1)
	}

	// 2. Navigation history back/forward availability refreshes nativeMenuKey.
	primary.recordNavPoint()
	k2 := mc.currentNativeMenuKey()
	if k2 == k1 || !k2.canNavBack || k2.canNavForward {
		t.Fatalf("nativeMenuKey did not reflect canNavBack: %+v", k2)
	}
	primary.session.Current().Editor.MoveTo(5, false)
	primary.navigateBack()
	k3 := mc.currentNativeMenuKey()
	if k3 == k2 || !k3.canNavForward {
		t.Fatalf("nativeMenuKey did not reflect canNavForward: %+v", k3)
	}

	// 3. Workspace A -> Workspace B switch refreshes nativeMenuKey (workspaceRoot string, not bool).
	switchWorkspaceRoot(primary, wsB)
	k4 := mc.currentNativeMenuKey()
	if k4 == k3 || k4.workspaceRoot != primary.session.Root {
		t.Fatalf("nativeMenuKey did not refresh across workspace-to-workspace switch: k3=%q k4=%q", k3.workspaceRoot, k4.workspaceRoot)
	}
	switchWorkspaceRoot(primary, wsA)
	if !primary.openFile(notePath) {
		t.Fatal("reopen notePath failed")
	}

	// 4. Detached window inherits locale, stores, snapshots, autoSave, imageHost.cfg, and non-nil sync Baseline.
	child := primary.buildDetachedWindowModel(notePath)
	t.Cleanup(child.shutdownBackground)
	if child.local("设置", "Settings") != "Settings" {
		t.Fatal("detached window dropped systemEnglish locale preference")
	}
	if child.settingsStore != primary.settingsStore || child.persistence.recentStore != primary.persistence.recentStore {
		t.Fatal("detached window dropped settingsStore or recentStore")
	}
	if child.persistence.snapshots.Dir != snapDir {
		t.Fatalf("detached window snapshots.Dir = %q, want %q", child.persistence.snapshots.Dir, snapDir)
	}
	if child.persistence.autoSave.delay != 250*time.Millisecond {
		t.Fatalf("detached window autoSave.delay = %v, want 250ms", child.persistence.autoSave.delay)
	}
	if child.imageHost.cfg.HTTP.Endpoint != primary.imageHost.cfg.HTTP.Endpoint {
		t.Fatalf("detached window imageHost.cfg = %+v", child.imageHost.cfg)
	}
	if child.sync.syncStateData.Baseline == nil {
		t.Fatal("detached window sync.syncStateData.Baseline is nil")
	}
	// Verify writing to child's Baseline never panics or mutates primary's map.
	child.sync.syncStateData.Baseline["workspace/other.md"] = "def456"
	if _, leaked := primary.sync.syncStateData.Baseline["workspace/other.md"]; leaked {
		t.Fatal("detached window Baseline aliased primary Baseline map")
	}

	// 5. macOS Native MenuBar OnSelect routes to the active focused window and falls back when closed.
	primaryCfg := newConfig(primary)
	childCfg := newConfig(child)
	menus := mc.buildNativeMenus()
	zenItem, ok := findRegistryNativeItem(menus, "Distraction-Free Mode")
	if !ok || zenItem.OnSelect == nil {
		t.Fatalf("Distraction-Free Mode native item missing: ok=%v", ok)
	}

	// Focus child window -> menu action mutates child, leaving primary untouched.
	childCfg.OnActivate()
	if activeWindowModel(primary) != child {
		t.Fatal("expected child to become activeWindowModel after OnActivate")
	}
	zenItem.OnSelect()
	if !child.zen.active || primary.zen.active {
		t.Fatalf("native menu OnSelect targeted wrong window: child.zen=%v primary.zen=%v", child.zen.active, primary.zen.active)
	}

	// Focus back to primary -> menu action mutates primary.
	primaryCfg.OnActivate()
	zenItem.OnSelect()
	if !primary.zen.active {
		t.Fatal("native menu OnSelect did not route back to primary after primary OnActivate")
	}

	// Focus child then close child -> activeWindowModel automatically falls back to primary.
	childCfg.OnActivate()
	child.shutdownBackground()
	if activeWindowModel(primary) != primary {
		t.Fatal("expected closed detached window to fall back to primary")
	}
	zenItem.OnSelect()
	if primary.zen.active {
		t.Fatal("expected menu OnSelect after child close to toggle primary.zen off")
	}
}

func TestPreferredMarkdownModePreservedAcrossRichHTMLTabHops(t *testing.T) {
	dir := t.TempDir()
	mdPath := filepath.Join(dir, "n.md")
	goPath := filepath.Join(dir, "c.go")
	mhPath := filepath.Join(dir, "r.mh")
	if err := os.WriteFile(mdPath, []byte("# Note\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(goPath, []byte("package p\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mhPath, []byte("<p>Rich</p>\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	tabIndexByBase := func(s *model, base string) int {
		for i, tab := range s.session.Tabs {
			if tab != nil && filepath.Base(tab.Path) == base {
				return i
			}
		}
		t.Fatalf("missing open tab %s", base)
		return -1
	}

	for _, startMode := range []viewMode{splitMode, readMode} {
		state := newModel()
		t.Cleanup(state.shutdownBackground)
		if !state.openFile(mdPath) || !state.openFile(goPath) || !state.openFile(mhPath) {
			t.Fatal("failed to open md/go/mh tabs")
		}
		idxMD := tabIndexByBase(state, "n.md")
		idxGo := tabIndexByBase(state, "c.go")
		idxMH := tabIndexByBase(state, "r.mh")

		// Activate n.md in startMode
		state.selectDocumentTab(idxMD)
		state.cmdReg().setViewMode(startMode)
		if state.mode != startMode {
			t.Fatalf("initial mode = %v, want %v", state.mode, startMode)
		}

		// Hop n.md -> c.go -> r.mh -> n.md
		state.selectDocumentTab(idxGo)
		if state.mode != editMode {
			t.Fatalf("c.go mode = %v, want editMode", state.mode)
		}
		state.selectDocumentTab(idxMH)
		wantMHMode := renderedMode
		if startMode == readMode {
			wantMHMode = readMode
		}
		if state.mode != wantMHMode {
			t.Fatalf("r.mh mode (from %v) = %v, want %v", startMode, state.mode, wantMHMode)
		}
		state.selectDocumentTab(idxMD)
		if state.mode != startMode {
			t.Fatalf("n.md mode after c.go -> r.mh hop = %v, want %v", state.mode, startMode)
		}
	}

	// Direct splitMode -> r.mh -> n.md hop also restores splitMode.
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	if !state.openFile(mdPath) || !state.openFile(mhPath) {
		t.Fatal("failed to open md/mh tabs")
	}
	idxMD := tabIndexByBase(state, "n.md")
	idxMH := tabIndexByBase(state, "r.mh")
	state.selectDocumentTab(idxMD)
	state.cmdReg().setViewMode(splitMode)
	state.selectDocumentTab(idxMH)
	if state.mode != renderedMode {
		t.Fatalf("direct hop r.mh mode = %v, want renderedMode", state.mode)
	}
	state.selectDocumentTab(idxMD)
	if state.mode != splitMode {
		t.Fatalf("direct hop back to n.md mode = %v, want splitMode", state.mode)
	}
}

func TestDiskWatchFallbackDigestReloadAndDebounceClamp(t *testing.T) {
	ws := t.TempDir()
	initial := filepath.Join(ws, "a.md")
	if err := os.WriteFile(initial, []byte("# A\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	state := newModel()
	t.Cleanup(state.shutdownBackground)
	t.Cleanup(state.persistence.stopDiskWatch)
	if changed, err := state.session.RequestWorkspace(ws); err != nil || !changed {
		t.Fatalf("RequestWorkspace: %v", err)
	}

	watch := &state.persistence.diskWatch
	watch.treeRoot = state.session.Root
	watch.treeSeeded = true
	watch.treeDigest = 111
	watch.due = time.Now().Add(-time.Millisecond)
	watch.timer = time.NewTimer(time.Hour)

	// Simulate fallback treeScan delivering a new digest while watch.due has already elapsed.
	added := filepath.Join(state.session.Root, "b.md")
	if err := os.WriteFile(added, []byte("# B\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ch := make(chan panelScanResult[uint64], 1)
	ch <- panelScanResult[uint64]{data: 222}
	watch.treeScan.ready = ch

	state.drainDiskWatch()

	// reloadScan must have started immediately (not delayed by 2s diskPollInterval!).
	deadline := time.Now().Add(500 * time.Millisecond)
	foundB := false
	for time.Now().Before(deadline) {
		state.drainDiskWatch()
		for _, n := range state.session.Nodes {
			if n.Path == added {
				foundB = true
				break
			}
		}
		if foundB {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !foundB {
		t.Fatalf("expected immediate reloadScan after treeScan digest change, nodes=%+v", state.session.Nodes)
	}

	// Verify syncDiskWatch clamps watch.due to watch.reloadPendingAt when earlier than diskPollInterval.
	if watch.timer != nil {
		watch.timer.Stop()
		watch.timer = nil
	}
	wantDue := time.Now().Add(120 * time.Millisecond)
	watch.reloadPendingAt = wantDue
	state.syncDiskWatch()
	if watch.due.After(wantDue.Add(10 * time.Millisecond)) {
		t.Fatalf("syncDiskWatch did not clamp watch.due (%v) to reloadPendingAt (%v)", watch.due, wantDue)
	}
}

func TestP2FormatMenuIconBlockingOverlaySearchCancelAndPlainIMECommitCRLF(t *testing.T) {
	// 1. Distinct Format top-menu icon (no collision with Bold toolbar or Appearance Type icon, and unique in topMenuSpecs).
	formatIcon := topMenuSpecs[2].icon
	if len(formatIcon.Commands) == 0 {
		t.Fatal("topMenuSpecs[2] (Format) icon is empty")
	}
	if formatIcon.Commands[0] == icons.Bold.Commands[0] && len(formatIcon.Commands) == len(icons.Bold.Commands) {
		t.Fatal("Format top-menu icon still collides with icons.Bold")
	}
	if formatIcon.Commands[0] == icons.Type.Commands[0] && len(formatIcon.Commands) == len(icons.Type.Commands) {
		t.Fatal("Format top-menu icon collides with Appearance icons.Type")
	}

	// 2. hasBlockingOverlay includes renderedContext.open and aux.crashModalOpen.
	state := newOverlayTestModel(t)
	t.Cleanup(state.shutdownBackground)
	if hasBlockingOverlay(state) {
		t.Fatal("clean state reported hasBlockingOverlay == true")
	}
	state.renderedContext.open = true
	if !hasBlockingOverlay(state) {
		t.Fatal("hasBlockingOverlay missed renderedContext.open")
	}
	state.renderedContext.open = false
	state.aux.crashModalOpen = true
	if !hasBlockingOverlay(state) {
		t.Fatal("hasBlockingOverlay missed aux.crashModalOpen")
	}
	state.aux.crashModalOpen = false

	// 3. SearchFilename shortcut cancels in-flight workspaceSearch goroutine.
	ctx, cancel := context.WithCancel(context.Background())
	state.workspaceSearch.open = true
	state.workspaceSearch.searching = true
	state.workspaceSearch.cancel = cancel
	sfChords := state.preferences.Shortcuts.Chords(keybindings.SearchFilename)
	if len(sfChords) == 0 {
		t.Fatal("missing default SearchFilename chord")
	}
	sfEvent := gfx.KeyEvent{
		Key:       sfChords[0].Key,
		Modifiers: sfChords[0].Modifiers,
	}
	if sfChords[0].Char != 0 {
		sfEvent.Text = string(sfChords[0].Char)
	}
	res := state.onShortcut(sfEvent)
	if !res.Handled || state.workspaceSearch.open || state.workspaceSearch.searching || ctx.Err() == nil {
		t.Fatalf("SearchFilename did not cancel in-flight workspaceSearch: res=%+v open=%v searching=%v ctxErr=%v",
			res, state.workspaceSearch.open, state.workspaceSearch.searching, ctx.Err())
	}

	// 4. handlePlainSourceTextEvent normalizes multi-line TextInsert/TextPaste to CRLF even during IME composition commit.
	crlfDir := t.TempDir()
	txtPath := filepath.Join(crlfDir, "notes.txt")
	if err := os.WriteFile(txtPath, []byte("first\r\nsecond\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	plainState, plainDriver := testDriver(t)
	t.Cleanup(plainState.shutdownBackground)
	if !plainState.openFile(txtPath) {
		t.Fatal("openFile(notes.txt) failed")
	}
	if err := plainDriver.Resize(960, 640); err != nil {
		t.Fatal(err)
	}
	clickID(t, plainDriver, sourceID)
	cur := plainState.session.Current()
	if cur.Newline() != "\r\n" {
		t.Fatalf("expected CRLF document newline, got %q", cur.Newline())
	}
	if err := plainDriver.SelectText(5, 5); err != nil {
		t.Fatal(err)
	}
	// Begin active IME composition, then commit multi-line TextInsert while Composing() == true.
	if err := plainDriver.Compose("pre"); err != nil {
		t.Fatal(err)
	}
	if !cur.Composing() {
		t.Fatal("expected active IME composition before commit")
	}
	if _, err := handlePlainSourceTextEvent(plainState, app.TextEvent{
		Kind: app.TextInsert,
		Text: "_lineA\nlineB",
	}); err != nil {
		t.Fatal(err)
	}
	if cur.Composing() {
		t.Fatal("expected IME composition to finish after TextInsert commit")
	}
	if got, want := cur.Text(), "first_lineA\r\nlineB\r\nsecond\r\n"; got != want {
		t.Fatalf("handlePlainSourceTextEvent CRLF IME commit = %q, want %q", got, want)
	}
}

func TestFileMenuSubmenuHitTestingBackdropDismissAndEscapeRelease(t *testing.T) {
	ws := t.TempDir()
	tplDir := filepath.Join(ws, ".markstack", "templates")
	if err := os.MkdirAll(tplDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tplDir, "sprint.md"), []byte("# Sprint\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.chrome.nativeMenuActive = false
	if changed, err := state.session.RequestWorkspace(ws); err != nil || !changed {
		t.Fatalf("RequestWorkspace: changed=%v err=%v", changed, err)
	}
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}

	// (a) Open File menu -> More Templates & Daily submenu, then click a sibling parent-menu item below (menuSettingsID).
	// Previously deadlocked by TrapFocus(fileSubmenuScope).
	clickID(t, driver, fileMenuID)
	clickID(t, driver, menuTemplatesSubID)
	if !state.chrome.fileMenuOpen || !state.chrome.fileMenuSub.IsOpen(menuTemplatesSubID) {
		t.Fatalf("expected templates submenu open, open=%v sub=%v", state.chrome.fileMenuOpen, state.chrome.fileMenuSub)
	}
	if _, ok := findHitBounds(driver, menuDailyTemplateID); !ok {
		t.Fatal("expected menuDailyTemplateID in templates submenu")
	}
	clickID(t, driver, menuSettingsID)
	if !state.settingsOpen || state.chrome.fileMenuOpen || state.chrome.fileMenuSub.IsAnyOpen() {
		t.Fatalf("clicking sibling parent item while submenu open failed: settings=%v menuOpen=%v sub=%v",
			state.settingsOpen, state.chrome.fileMenuOpen, state.chrome.fileMenuSub)
	}
	state.dismissSettings()

	// (b) Open File menu -> More Export & Publish submenu, then click outside on fileMenuBackdropID.
	clickID(t, driver, fileMenuID)
	clickID(t, driver, menuMoreExportSubID)
	if !state.chrome.fileMenuOpen || !state.chrome.fileMenuSub.IsOpen(menuMoreExportSubID) {
		t.Fatalf("expected export submenu open, open=%v sub=%v", state.chrome.fileMenuOpen, state.chrome.fileMenuSub)
	}
	if err := driver.Click(1190, 770); err != nil {
		t.Fatal(err)
	}
	if state.chrome.fileMenuOpen || state.chrome.fileMenuSub.IsAnyOpen() {
		t.Fatalf("outside click did not dismiss submenu and File menu: menuOpen=%v sub=%v",
			state.chrome.fileMenuOpen, state.chrome.fileMenuSub)
	}

	// (c) Real OS Escape press+release (KeyDown + KeyUp) closes ONLY the open submenu first,
	// leaving fileMenuOpen == true; second Escape (KeyDown + KeyUp) closes fileMenuOpen.
	clickID(t, driver, fileMenuID)
	clickID(t, driver, menuTemplatesSubID)
	if !state.chrome.fileMenuSub.IsOpen(menuTemplatesSubID) {
		t.Fatal("expected templates submenu open before Escape")
	}
	if err := driver.KeyDown(gfx.KeyEscape, ""); err != nil {
		t.Fatal(err)
	}
	if err := driver.KeyUp(gfx.KeyEscape, ""); err != nil {
		t.Fatal(err)
	}
	if !state.chrome.fileMenuOpen || state.chrome.fileMenuSub.IsAnyOpen() || driver.Snapshot().Focused != menuTemplatesSubID {
		t.Fatalf("first Escape KeyDown+KeyUp should close only submenu: menuOpen=%v sub=%v focus=%v",
			state.chrome.fileMenuOpen, state.chrome.fileMenuSub, driver.Snapshot().Focused)
	}
	// ArrowRight (KeyDown+KeyUp) opens submenu and focuses its first item; ArrowLeft (KeyDown+KeyUp) closes submenu without double-firing.
	if err := driver.KeyDown(gfx.KeyRight, ""); err != nil {
		t.Fatal(err)
	}
	if err := driver.KeyUp(gfx.KeyRight, ""); err != nil {
		t.Fatal(err)
	}
	if !state.chrome.fileMenuSub.IsOpen(menuTemplatesSubID) || driver.Snapshot().Focused != menuDailyTemplateID {
		t.Fatalf("ArrowRight KeyDown+KeyUp did not focus menuDailyTemplateID: sub=%v focus=%v",
			state.chrome.fileMenuSub, driver.Snapshot().Focused)
	}
	if err := driver.KeyDown(gfx.KeyLeft, ""); err != nil {
		t.Fatal(err)
	}
	if err := driver.KeyUp(gfx.KeyLeft, ""); err != nil {
		t.Fatal(err)
	}
	if !state.chrome.fileMenuOpen || state.chrome.fileMenuSub.IsAnyOpen() || driver.Snapshot().Focused != menuTemplatesSubID {
		t.Fatalf("ArrowLeft KeyDown+KeyUp failed: menuOpen=%v sub=%v focus=%v",
			state.chrome.fileMenuOpen, state.chrome.fileMenuSub, driver.Snapshot().Focused)
	}
	if err := driver.KeyDown(gfx.KeyEscape, ""); err != nil {
		t.Fatal(err)
	}
	if err := driver.KeyUp(gfx.KeyEscape, ""); err != nil {
		t.Fatal(err)
	}
	if state.chrome.fileMenuOpen {
		t.Fatal("second Escape KeyDown+KeyUp did not close File menu")
	}

	// (d) Hovering vertically onto a sibling parent row or outside onto backdrop closes the open submenu,
	// while diagonal motion into the 28px trailing aim strip keeps it open until horizontal exit onto the row body.
	clickID(t, driver, fileMenuID)
	clickID(t, driver, menuTemplatesSubID)
	openFolderHit, ok := findHitBounds(driver, openFolderID)
	if !ok {
		t.Fatal("missing openFolderID hit")
	}
	aimX := state.chrome.fileMenuRect.X + state.chrome.fileMenuRect.Width - 12
	aimY := openFolderHit.Bounds.Y + openFolderHit.Bounds.Height/2
	if err := driver.Move(aimX, aimY); err != nil {
		t.Fatal(err)
	}
	if !state.chrome.fileMenuSub.IsOpen(menuTemplatesSubID) {
		t.Fatal("diagonal move into 28px trailing aim strip of openFolderID prematurely closed submenu")
	}
	if err := driver.Move(openFolderHit.Bounds.X+24, aimY); err != nil {
		t.Fatal(err)
	}
	if state.chrome.fileMenuSub.IsAnyOpen() || !state.chrome.fileMenuOpen {
		t.Fatalf("horizontal move left out of aim strip onto openFolderID body did not close submenu: menuOpen=%v sub=%v",
			state.chrome.fileMenuOpen, state.chrome.fileMenuSub)
	}

	// Stationary pointer resting on openFolderID must NOT kill a keyboard-opened submenu!
	if err := driver.KeyDown(gfx.KeyUp, ""); err != nil {
		t.Fatal(err)
	}
	if err := driver.KeyUp(gfx.KeyUp, ""); err != nil {
		t.Fatal(err)
	}
	// Navigate up to menuTemplatesSubID while pointer remains stationary over openFolderID.
	for range 8 {
		if driver.Snapshot().Focused == menuTemplatesSubID {
			break
		}
		if err := driver.KeyDown(gfx.KeyUp, ""); err != nil {
			t.Fatal(err)
		}
		if err := driver.KeyUp(gfx.KeyUp, ""); err != nil {
			t.Fatal(err)
		}
	}
	if driver.Snapshot().Focused != menuTemplatesSubID {
		t.Fatalf("expected keyboard navigation to reach menuTemplatesSubID, focused=%v", driver.Snapshot().Focused)
	}
	if err := driver.KeyDown(gfx.KeyRight, ""); err != nil {
		t.Fatal(err)
	}
	if err := driver.KeyUp(gfx.KeyRight, ""); err != nil {
		t.Fatal(err)
	}
	if !state.chrome.fileMenuSub.IsOpen(menuTemplatesSubID) || driver.Snapshot().Focused != menuDailyTemplateID {
		t.Fatalf("stationary pointer on openFolderID killed keyboard-opened submenu: sub=%v focus=%v",
			state.chrome.fileMenuSub, driver.Snapshot().Focused)
	}
	if _, ok := findHitBounds(driver, menuDailyTemplateID); !ok {
		t.Fatal("expected menuDailyTemplateID hit while stationary pointer rests on openFolderID")
	}

	// Clicking topbar fileMenuID anchor bounds while submenu is open dismisses both submenu and File menu cleanly.
	fileAnchor := state.chrome.fileMenuAnchor
	if err := driver.Click(fileAnchor.X+fileAnchor.Width/2, fileAnchor.Y+fileAnchor.Height/2); err != nil {
		t.Fatal(err)
	}
	if state.chrome.fileMenuOpen || state.chrome.fileMenuSub.IsAnyOpen() {
		t.Fatalf("clicking topbar fileMenuID anchor while submenu open did not dismiss cleanly: menuOpen=%v sub=%v",
			state.chrome.fileMenuOpen, state.chrome.fileMenuSub)
	}

	// (e) Every topbar menu trigger dismisses cleanly via outside click and Escape KeyDown+KeyUp.
	for _, trigger := range []gfx.ID{paragraphMenuID, formatMenuID, viewMenuID, themeMenuID, helpMenuID, topExportMenuID} {
		clickID(t, driver, trigger)
		if trigger == topExportMenuID {
			if !state.chrome.fileMenuOpen || !state.chrome.topExportOpen {
				t.Fatal("topExportMenuID did not open")
			}
		} else if state.chrome.formatMenu.trigger != trigger {
			t.Fatalf("trigger %v did not open markdown menu", trigger)
		}
		if err := driver.Click(1190, 770); err != nil {
			t.Fatal(err)
		}
		if state.chrome.fileMenuOpen || !state.chrome.formatMenu.trigger.IsZero() {
			t.Fatalf("outside click did not close menu %v", trigger)
		}
		clickID(t, driver, trigger)
		if err := driver.KeyDown(gfx.KeyEscape, ""); err != nil {
			t.Fatal(err)
		}
		if err := driver.KeyUp(gfx.KeyEscape, ""); err != nil {
			t.Fatal(err)
		}
		if state.chrome.fileMenuOpen || !state.chrome.formatMenu.trigger.IsZero() {
			t.Fatalf("Escape KeyDown+KeyUp did not close menu %v", trigger)
		}
	}
}

func TestEmptyDisplayMathAndMermaidPlaceholdersVsUnsupportedFallback(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.chrome.nativeMenuActive = false
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)

	// 1. Insert empty math block via Paragraph menu -> 公式块 ("$$\n\n$$").
	clickID(t, driver, paragraphMenuID)
	clickID(t, driver, paragraphItems.At(10))
	if !state.codeBlock.active {
		t.Fatal("expected newly inserted math block to be active")
	}
	if hasText(driver, "不支持的公式") {
		t.Fatal("active empty math block falsely displayed '不支持的公式'")
	}
	if !hasText(driver, "输入 LaTeX 公式后实时预览") {
		t.Fatal("active empty math block missing live preview placeholder hint")
	}

	// Unfocus to reading/rendered card view and verify empty math card placeholder.
	clickID(t, driver, readModeID)
	if hasText(driver, "不支持的公式") {
		t.Fatal("unfocused empty math block in read mode falsely displayed '不支持的公式'")
	}
	if !hasText(driver, "数学公式 · LaTeX") || !hasText(driver, "点击输入 LaTeX 公式") {
		t.Fatal("unfocused empty math block missing friendly card title or placeholder")
	}
	clickID(t, driver, renderedModeID)
	if len(state.preview.blocks) == 0 || !state.preview.blocks[0].emptyMath || state.preview.blocks[0].mathFallback {
		t.Fatalf("expected emptyMath=true and mathFallback=false on empty $$ block, got %+v", state.preview.blocks)
	}
	if hasText(driver, "不支持的公式") {
		t.Fatal("unfocused empty math block in rendered mode falsely displayed '不支持的公式'")
	}

	// Click empty math card to activate in-place editing and type valid LaTeX \frac{a}{b}.
	clickID(t, driver, renderedRows.At(0))
	if !state.codeBlock.active {
		t.Fatal("clicking empty math card did not activate codeBlock editor")
	}
	if err := driver.Type(`\frac{a}{b}`); err != nil {
		t.Fatal(err)
	}
	if state.preview.blocks[0].vector.Width == 0 || hasText(driver, "不支持的公式") {
		t.Fatal("typing valid LaTeX \\frac{a}{b} did not render vector math")
	}

	// Replace with genuinely unsupported non-empty LaTeX \unknown{x} -> must still show '不支持的公式'.
	state.codeBlock.input.SetSelection(text.Range{Start: 0, End: state.codeBlock.input.RuneCount()})
	if err := driver.Type(`\unknown{x}`); err != nil {
		t.Fatal(err)
	}
	if !hasText(driver, "不支持的公式") {
		t.Fatal("active unsupported non-empty LaTeX should display '不支持的公式'")
	}
	clickID(t, driver, readModeID)
	if !state.preview.blocks[0].mathFallback || state.preview.blocks[0].emptyMath || !hasText(driver, "不支持的公式") {
		t.Fatal("unfocused unsupported non-empty LaTeX should set mathFallback and display '不支持的公式'")
	}

	// 2. Empty Mermaid block shows live preview hint instead of '不支持的 Mermaid 语法' when active.
	clickID(t, driver, renderedModeID)
	state.session.Current().Replace("```mermaid\n\n```\n")
	state.resetDocumentView()
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedRows.At(0))
	if !state.codeBlock.active {
		t.Fatal("clicking empty mermaid block did not activate editor")
	}
	if hasText(driver, "不支持的 Mermaid 语法") || !hasText(driver, "输入 Mermaid 图表语法后实时预览") {
		t.Fatal("active empty Mermaid block did not show friendly live preview placeholder")
	}
}

func assertUniqueMenuIcons(t *testing.T, menuName string, iconsList []gfx.Icon, labels []string) {
	t.Helper()
	var seen []gfx.Icon
	var seenLabels []string
	for i, ic := range iconsList {
		if len(ic.Commands) == 0 && len(ic.Layers) == 0 {
			continue
		}
		for j, prev := range seen {
			if reflect.DeepEqual(ic, prev) {
				t.Fatalf("%s: duplicate icon reused between %q and %q", menuName, seenLabels[j], labels[i])
			}
		}
		seen = append(seen, ic)
		seenLabels = append(seenLabels, labels[i])
	}
}

func assertUniqueFileMenuEntries(t *testing.T, menuName string, entries []fileMenuEntry) {
	t.Helper()
	iconsList := make([]gfx.Icon, 0, len(entries))
	labels := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.separator || entry.group != "" {
			continue
		}
		iconsList = append(iconsList, entry.option.Icon)
		labels = append(labels, entry.option.Label)
	}
	assertUniqueMenuIcons(t, menuName, iconsList, labels)
}

func TestMenuIconsUniquenessAcrossAllMenus(t *testing.T) {
	ws := t.TempDir()
	tplDir := filepath.Join(ws, ".markstack", "templates")
	if err := os.MkdirAll(tplDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tplDir, "custom.md"), []byte("# Custom\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	notePath := filepath.Join(ws, "note.md")
	if err := os.WriteFile(notePath, []byte("# Note\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	subDir := filepath.Join(ws, "docs")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}

	state := newModel()
	t.Cleanup(state.shutdownBackground)
	state.preferences.Labs.CSVGrid = true
	if changed, err := state.session.RequestWorkspace(ws); err != nil || !changed {
		t.Fatalf("RequestWorkspace: changed=%v err=%v", changed, err)
	}
	if !state.openFile(notePath) {
		t.Fatal("openFile(note.md) failed")
	}
	ctrl := state.menuCtrl()
	reg := ctrl.registry()

	// 1. Top menu triggers
	var topIcons []gfx.Icon
	var topLabels []string
	for _, spec := range topMenuSpecs {
		topIcons = append(topIcons, spec.icon)
		topLabels = append(topLabels, spec.zh)
	}
	assertUniqueMenuIcons(t, "topMenuSpecs", topIcons, topLabels)

	// 2. File menu (including Windows file-association entry even on non-Windows)
	fileEntries := ctrl.buildFileMenuEntries()
	hasAssoc := false
	for _, e := range fileEntries {
		if e.option.ID == menuFileAssocID {
			hasAssoc = true
			break
		}
	}
	if !hasAssoc {
		fileEntries = append(fileEntries, reg.fileEntry(menuFileAssocID, cmdIDFileRegisterAssociations))
	}
	assertUniqueFileMenuEntries(t, "FileMenu", fileEntries)

	// 3. File submenus
	assertUniqueFileMenuEntries(t, "FileSubmenu(Templates)", ctrl.buildFileSubmenuEntries(menuTemplatesSubID))
	assertUniqueFileMenuEntries(t, "FileSubmenu(MoreExport)", ctrl.buildFileSubmenuEntries(menuMoreExportSubID))

	// 4. Top-Right Export menu (12 icon items)
	topExportEntries := ctrl.buildTopExportMenuEntries()
	assertUniqueFileMenuEntries(t, "TopExportMenu", topExportEntries)

	// 5. Help menu
	helpItems := ctrl.helpMenuOptions()
	var helpIcons []gfx.Icon
	var helpLabels []string
	for _, item := range helpItems {
		if item.action == nil {
			continue
		}
		helpIcons = append(helpIcons, item.option.Icon)
		helpLabels = append(helpLabels, item.option.Label)
	}
	assertUniqueMenuIcons(t, "HelpMenu", helpIcons, helpLabels)

	// 6. Workspace header, folder, file, empty-tree, and tab context menus
	for _, tc := range []struct {
		name string
		menu fileContextMenuState
	}{
		{"WorkspaceRootContext", fileContextMenuState{open: true, kind: fileContextWorkspaceRoot, path: ws, isDir: true}},
		{"FolderContext", fileContextMenuState{open: true, kind: fileContextTreeNode, path: subDir, isDir: true}},
		{"FileContext", fileContextMenuState{open: true, kind: fileContextTreeNode, path: notePath, isDir: false}},
		{"EmptyTreeContext", fileContextMenuState{open: true, kind: fileContextTreeEmpty}},
		{"TabContext", fileContextMenuState{open: true, kind: fileContextTab, tabIndex: 0}},
	} {
		state.tree.itemMenu = tc.menu
		assertUniqueFileMenuEntries(t, tc.name, buildFileContextEntries(state))
	}

	// 7. Editor right-click context menu & Insert submenu
	var insertIcons []gfx.Icon
	var insertLabels []string
	for _, entry := range renderedContextInsertEntries {
		insertIcons = append(insertIcons, entry.icon)
		insertLabels = append(insertLabels, entry.zh)
	}
	assertUniqueMenuIcons(t, "RenderedContextInsertSubmenu", insertIcons, insertLabels)

	ctxIcons := []gfx.Icon{
		icons.Check, icons.BookMarked, icons.X,
		icons.Copy, icons.FileText, icons.FileCode2, icons.Scissors,
		icons.ClipboardPaste, icons.FileInput, icons.TextSelect,
		icons.Plus, icons.Pilcrow, icons.Table,
		icons.Bold, icons.Italic, icons.CodeXml, icons.Link2, icons.Eraser,
		icons.Sparkles,
	}
	ctxLabels := []string{
		"SpellSuggestion", "AddToDictionary", "IgnoreWord",
		"Copy", "CopyMarkdown", "CopyRichHTML", "Cut",
		"Paste", "PasteAsMarkdown", "SelectAll",
		"Insert", "ParagraphFormat", "TableOperations",
		"Bold", "Italic", "InlineCode", "Link", "ClearFormatting",
		"AIAssistant",
	}
	assertUniqueMenuIcons(t, "RenderedContextMenu", ctxIcons, ctxLabels)
}

func TestTruncatedWorkspaceLazyFolderExpandAndOneClickOpenAsRoot(t *testing.T) {
	ws := t.TempDir()
	evalWS, err := filepath.EvalSymlinks(ws)
	if err != nil {
		t.Fatal(err)
	}
	desktopDir := filepath.Join(evalWS, "Desktop")
	docsDir := filepath.Join(evalWS, "Documents")
	if err := os.MkdirAll(desktopDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(docsDir, "work"), 0o755); err != nil {
		t.Fatal(err)
	}
	todoPath := filepath.Join(desktopDir, "todo.md")
	planPath := filepath.Join(docsDir, "work", "plan.md")
	if err := os.WriteFile(todoPath, []byte("# Todo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(planPath, []byte("# Plan\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	if changed, err := state.session.RequestWorkspace(evalWS); err != nil || !changed {
		t.Fatalf("RequestWorkspace: changed=%v err=%v", changed, err)
	}
	state.sidebar = true
	// Simulate a truncated scan where Desktop and Documents were emitted as top-level shells with 0 children.
	truncatedShells := []workspace.Node{
		{Path: desktopDir, Name: "Desktop", Depth: 1, Dir: true},
		{Path: docsDir, Name: "Documents", Depth: 1, Dir: true},
	}
	state.session.Nodes = append([]workspace.Node(nil), truncatedShells...)
	state.tree.collapsed[desktopDir] = true
	state.tree.collapsed[docsDir] = true
	state.tree.cacheValid = false
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}

	// 1. Clicking Documents lazily populates and expands its subtree on demand.
	clickID(t, driver, folderRows.At(1))
	if state.tree.collapsed[docsDir] {
		t.Fatal("expected Documents to expand on click")
	}
	foundPlan := false
	for _, n := range state.visible {
		if n.Path == planPath {
			foundPlan = true
			break
		}
	}
	if !foundPlan {
		t.Fatalf("expected lazy-scanned %q in visible sidebar nodes, got %+v", planPath, state.visible)
	}

	// Verify mergeLazyExpandedSubtrees preserves lazily expanded folder children across truncated rescans.
	merged := mergeLazyExpandedSubtrees(state, append([]workspace.Node(nil), truncatedShells...))
	foundInMerged := false
	for _, n := range merged {
		if n.Path == planPath {
			foundInMerged = true
			break
		}
	}
	if !foundInMerged {
		t.Fatalf("mergeLazyExpandedSubtrees dropped lazy-expanded children: %+v", merged)
	}

	// 2. Hovering Desktop reveals one-click drill-down button treeOpenRootID; clicking it switches workspace root.
	desktopHit, ok := findHitBounds(driver, folderRows.At(0))
	if !ok {
		t.Fatal("missing Desktop folder row hit")
	}
	if err := driver.Move(desktopHit.Bounds.X+20, desktopHit.Bounds.Y+desktopHit.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	if _, ok := findHitBounds(driver, treeOpenRootID); !ok {
		t.Fatal("expected treeOpenRootID hover action button on folder row")
	}
	clickID(t, driver, treeOpenRootID)
	if state.session.Root != desktopDir {
		t.Fatalf("treeOpenRootID did not drill workspace root into %q: got %q", desktopDir, state.session.Root)
	}
	if len(state.session.Nodes) != 1 || state.session.Nodes[0].Path != todoPath {
		t.Fatalf("unexpected nodes after drilling into Desktop: %+v", state.session.Nodes)
	}
}

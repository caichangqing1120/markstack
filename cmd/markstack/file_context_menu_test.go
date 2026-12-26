package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/workspace"
)

func rightClickRect(t *testing.T, driver *app.Driver, rect ui.Rect) {
	t.Helper()
	cx, cy := rect.X+rect.Width/2, rect.Y+rect.Height/2
	if err := driver.ClickButton(cx, cy, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
}

func rightClickID(t *testing.T, driver *app.Driver, id gfx.ID) {
	t.Helper()
	hit, ok := findHitBounds(driver, id)
	if !ok {
		t.Fatalf("rightClickID: control %v not found", id)
	}
	rightClickRect(t, driver, hit.Bounds)
}

func TestSidebarTreeRightClickRenameAndFolderActions(t *testing.T) {
	if !workspace.RenameAvailable() {
		t.Skip("native no-replace rename is unavailable")
	}
	root := t.TempDir()
	sub := filepath.Join(root, "docs")
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatal(err)
	}
	notePath := filepath.Join(sub, "note.md")
	if err := os.WriteFile(notePath, []byte("# Hello"), 0644); err != nil {
		t.Fatal(err)
	}

	state, driver := testDriver(t)
	store := testRecentStore(t)
	if err := state.persistence.enableRecents(store); err != nil {
		t.Fatal(err)
	}
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	if err := driver.QueueOpenDirectory(root, nil); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, openFolderID)
	clickID(t, driver, folderRows.At(0))
	clickID(t, driver, fileRows.At(0))

	// Right-click folder row exposes New File / New Folder / Rename / Copy Path / Reveal / Trash.
	rightClickID(t, driver, folderRows.At(0))
	if !state.tree.itemMenu.open {
		t.Fatal("right-click on folder row did not open context menu")
	}
	for _, id := range []gfx.ID{fileCtxNewFileID, fileCtxNewFolderID, fileCtxRenameID, fileCtxCopyPathID, fileCtxRevealID, fileCtxTrashID} {
		if _, ok := findHitBounds(driver, id); !ok {
			t.Fatalf("folder context menu missing %v", id)
		}
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.tree.itemMenu.open {
		t.Fatal("Escape did not dismiss folder context menu")
	}

	// Right-click file row and rename via inline editor.
	rightClickID(t, driver, fileRows.At(0))
	for _, id := range []gfx.ID{fileCtxOpenID, fileCtxRenameID, fileCtxCopyPathID, fileCtxRevealID, fileCtxTrashID} {
		if _, ok := findHitBounds(driver, id); !ok {
			t.Fatalf("file context menu missing %v", id)
		}
	}
	clickID(t, driver, fileCtxRenameID)
	if state.tree.fileAction != fileActionRename {
		t.Fatalf("fileAction=%v, want fileActionRename", state.tree.fileAction)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("renamed.md"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	canonicalSub, err := filepath.EvalSymlinks(sub)
	if err != nil {
		t.Fatal(err)
	}
	wantPath := filepath.Join(canonicalSub, "renamed.md")
	if _, err := os.Stat(wantPath); err != nil {
		t.Fatalf("renamed file missing on disk: %v", err)
	}
	if _, err := os.Stat(notePath); !os.IsNotExist(err) {
		t.Fatalf("old file still exists: %v", err)
	}
	if state.session.Current().Path != wantPath || state.session.Current().Title != "renamed.md" {
		t.Fatalf("active tab not updated: path=%q title=%q", state.session.Current().Path, state.session.Current().Title)
	}
	loaded, err := store.Load()
	if err != nil || len(loaded.Files) != 1 || loaded.Files[0] != wantPath {
		t.Fatalf("recent file not rebased after context rename: %+v, %v", loaded, err)
	}
}

func TestTabBarAndSingleDocRightClickRenameStandaloneAndUntitled(t *testing.T) {
	if !workspace.RenameAvailable() {
		t.Skip("native no-replace rename is unavailable")
	}
	dir := t.TempDir()
	orig := filepath.Join(dir, "测试1.md")
	existing := filepath.Join(dir, "已存在.md")
	if err := os.WriteFile(orig, []byte("adada"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(existing, []byte("other"), 0644); err != nil {
		t.Fatal(err)
	}

	state, driver := testDriver(t)
	store := testRecentStore(t)
	if err := state.persistence.enableRecents(store); err != nil {
		t.Fatal(err)
	}
	if !state.openFile(orig) {
		t.Fatalf("failed to open standalone file: %s", state.message)
	}
	// Close initial untitled tab so only the standalone file remains (single-doc topbar mode).
	state.session.RequestClose(0)
	state.resetDocumentView()
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	if state.showTabBar() || state.tree.singleDocTitleRect.Width <= 0 {
		t.Fatalf("expected single-doc topbar title rect, showTabs=%v rect=%+v", state.showTabBar(), state.tree.singleDocTitleRect)
	}

	// Left-pressing the single-doc title must still allow dragging the window.
	titleRect := state.tree.singleDocTitleRect
	if got := driver.PressAt(titleRect.X+titleRect.Width/2, titleRect.Y+titleRect.Height/2); got != app.PressMove {
		t.Fatalf("single-doc title PressAt=%v, want PressMove", got)
	}

	// Right-clicking the single-doc title opens the tab context menu and renames standalone file on disk.
	rightClickRect(t, driver, titleRect)
	for _, id := range []gfx.ID{fileCtxRenameID, fileCtxCopyPathID, fileCtxRevealID, fileCtxCloseTabID} {
		if _, ok := findHitBounds(driver, id); !ok {
			t.Fatalf("single-doc context menu missing %v", id)
		}
	}
	clickID(t, driver, fileCtxRenameID)
	if !state.tree.tabRename.open {
		t.Fatal("tab rename modal did not open")
	}
	// Conflict check first: renaming to an existing file keeps modal open and leaves files untouched.
	if err := driver.Type("已存在"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if !state.tree.tabRename.open || !strings.Contains(state.message, "已存在") {
		t.Fatalf("expected conflict error with modal still open: open=%v msg=%q", state.tree.tabRename.open, state.message)
	}

	// Replace with new name omitting .md — extension is preserved automatically.
	if _, err := driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("周报"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if state.tree.tabRename.open {
		t.Fatalf("rename modal stayed open after valid rename: msg=%q", state.message)
	}
	canonicalDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	wantRenamed := filepath.Join(canonicalDir, "周报.md")
	data, err := os.ReadFile(wantRenamed)
	if err != nil || string(data) != "adada" {
		t.Fatalf("renamed standalone file mismatch: %q, %v", data, err)
	}
	if _, err := os.Stat(orig); !os.IsNotExist(err) {
		t.Fatalf("original standalone file still exists: %v", err)
	}
	if state.session.Current().Title != "周报.md" || state.session.Current().Path != wantRenamed {
		t.Fatalf("standalone tab not updated: title=%q path=%q", state.session.Current().Title, state.session.Current().Path)
	}
	loaded, err := store.Load()
	if err != nil || len(loaded.Files) != 1 || loaded.Files[0] != wantRenamed {
		t.Fatalf("standalone recent history not rebased: %+v, %v", loaded, err)
	}

	// Open second untitled tab, right-click it in tab bar, rename title in memory.
	state.newDocumentFromControl()
	state.session.Current().Replace("unsaved note")
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rightClickID(t, driver, tabRows.At(1))
	for _, id := range []gfx.ID{fileCtxRenameID, fileCtxSaveAsID, fileCtxCloseTabID, fileCtxCloseOthersID} {
		if _, ok := findHitBounds(driver, id); !ok {
			t.Fatalf("untitled tab context menu missing %v", id)
		}
	}
	clickID(t, driver, fileCtxRenameID)
	if _, err := driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("会议纪要"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if state.session.Tabs[1].Title != "会议纪要.md" || state.session.Tabs[1].Path != "" {
		t.Fatalf("untitled tab rename mismatch: title=%q path=%q", state.session.Tabs[1].Title, state.session.Tabs[1].Path)
	}

	// Clicking the rename modal backdrop dismisses cleanly without panicking.
	rightClickID(t, driver, tabRows.At(0))
	clickID(t, driver, fileCtxRenameID)
	if !state.tree.tabRename.open {
		t.Fatal("expected tab rename modal to open before backdrop click")
	}
	if err := driver.Click(8, 8); err != nil {
		t.Fatal(err)
	}
	if state.tree.tabRename.open {
		t.Fatal("clicking rename modal backdrop did not close modal")
	}

	// Close other clean tabs keeps dirty tab 1 safe.
	rightClickID(t, driver, tabRows.At(0))
	clickID(t, driver, fileCtxCloseOthersID)
	if len(state.session.Tabs) != 2 || state.session.Tabs[1].Text() != "unsaved note" {
		t.Fatalf("closeOtherCleanTabs discarded dirty tab: len=%d", len(state.session.Tabs))
	}
}

func TestTabRightClickRenameUpdatesWorkspaceMarkdownLinks(t *testing.T) {
	if !workspace.RenameAvailable() {
		t.Skip("native no-replace rename is unavailable")
	}
	root := t.TempDir()
	pathA := filepath.Join(root, "a.md")
	pathB := filepath.Join(root, "b.md")
	if err := os.WriteFile(pathA, []byte("See [b](b.md)\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pathB, []byte("# B\n"), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	if _, err := state.session.RequestWorkspace(root); err != nil {
		t.Fatal(err)
	}
	state.openFile(pathA)
	state.openFile(pathB)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	tabIdx := state.session.Active
	rightClickID(t, driver, tabRows.At(tabIdx))
	clickID(t, driver, fileCtxRenameID)
	if err := driver.Type("c"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "c.md")); err != nil {
		t.Fatalf("expected c.md on disk: %v", err)
	}
	bodyA, err := os.ReadFile(pathA)
	if err != nil || !strings.Contains(string(bodyA), "c.md") {
		t.Fatalf("expected link in a.md rewritten to c.md, got %q (err=%v)", bodyA, err)
	}
}

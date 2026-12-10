package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"markstack/internal/session"
)

func stageCommittedProjection(t *testing.T, kind string) (*model, string) {
	t.Helper()
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	source := map[string]string{
		"code": "```go\nbody\n```\n", "prose": "body **bold**\n",
		"table": "| Head |\n| --- |\n| Cell |\n", "frontmatter": "---\ntitle: old\n---\n\nbody\n",
		"html": "<p>body</p>\n",
	}[kind]
	ext := ".md"
	if kind == "html" {
		ext = ".mh"
	}
	path := filepath.Join(t.TempDir(), "note"+ext)
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	clickID(t, driver, renderedModeID)
	event := app.TextEvent{Kind: app.TextInsert, Text: "Draft"}
	var err error
	switch kind {
	case "html":
		clickID(t, driver, htmlLeafRows.At(0))
		_, err = state.onHTMLTextEvent(event)
	case "table":
		activateTableCell(state, 0)
		_, err = state.onTableCellTextEvent(event)
	case "code":
		clickID(t, driver, renderedRows.At(0))
		_, err = state.onCodeBlockTextEvent(event)
	default:
		clickID(t, driver, renderedRows.At(0))
		_, err = state.onRenderedTextEvent(event)
	}
	if err != nil {
		t.Fatal(err)
	}
	return state, path
}

func TestExternalAutoReloadPreservesCommittedProjection(t *testing.T) {
	for _, kind := range []string{"code", "prose", "table", "frontmatter", "html"} {
		t.Run(kind, func(t *testing.T) {
			state, path := stageCommittedProjection(t, kind)
			doc := state.session.Current()
			state.syncDiskWatch()
			state.preferences.ExternalChangePolicy = "auto_reload"
			if err := os.WriteFile(path, []byte("external replacement"), 0600); err != nil {
				t.Fatal(err)
			}
			state.observeDisk(doc, false)
			if doc.Text() == "external replacement" {
				t.Fatal("external reload discarded the last committed input before paint")
			}
		})
	}
}

func TestBlurSaveIncludesCommittedProjection(t *testing.T) {
	for _, kind := range []string{"code", "prose", "table", "frontmatter", "html"} {
		t.Run(kind, func(t *testing.T) {
			state, path := stageCommittedProjection(t, kind)
			state.preferences.AutoSaveOnBlur = true
			state.autosaveOnBlur()
			got, err := os.ReadFile(path)
			if err != nil || !strings.Contains(string(got), "Draft") {
				t.Fatalf("blur omitted the last committed input before paint: %q, %v", got, err)
			}
		})
	}
}

func TestStartupBlankPreservesRecoveredDirtyDrafts(t *testing.T) {
	root := t.TempDir()
	clean, dirty := filepath.Join(root, "clean.md"), filepath.Join(root, "dirty.md")
	for _, path := range []string{clean, dirty} {
		if err := os.WriteFile(path, []byte("disk"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	opened := session.New()
	if _, err := opened.Open(clean); err != nil {
		t.Fatal(err)
	}
	draft, err := opened.Open(dirty)
	if err != nil {
		t.Fatal(err)
	}
	draft.Replace("未保存草稿")
	opened.NewDocument().Replace("未命名稿")
	for index, doc := range opened.Tabs {
		if doc.Path == clean {
			opened.Active = index
		}
	}
	manifest := session.SessionStore{Path: filepath.Join(t.TempDir(), "private", "session.json")}
	recovery := session.RecoveryStore{Path: filepath.Join(t.TempDir(), "private", "recovery.json")}
	if err := manifest.Save(opened.Manifest()); err != nil {
		t.Fatal(err)
	}
	if err := recovery.Save(opened.RecoverySnapshot()); err != nil {
		t.Fatal(err)
	}
	state := newModel()
	state.preferences.StartupBehavior = "blank"
	if err := state.enableRecovery(recovery); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = state.stopRecovery() })
	if err := state.enableSessionManifest(manifest, true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = state.stopSessionManifest() })
	foundNamed, foundUnnamed := false, false
	for _, doc := range state.session.Tabs {
		if doc.Path == clean {
			t.Fatal("blank startup reopened a clean tab")
		}
		foundNamed = foundNamed || doc.Path == dirty && doc.Text() == "未保存草稿" && doc.Dirty()
		foundUnnamed = foundUnnamed || doc.Path == "" && doc.Text() == "未命名稿" && doc.Dirty()
	}
	if !foundNamed || !foundUnnamed {
		t.Fatal("blank startup hid a named or unnamed recovered draft")
	}
}

func TestBlurSaveSkipsCompositionConflictAndUntitled(t *testing.T) {
	for _, scenario := range []string{"disabled", "save", "composition", "conflict"} {
		t.Run(scenario, func(t *testing.T) {
			state, driver := testDriver(t)
			t.Cleanup(state.shutdownBackground)
			state.session.Current().Replace("未命名稿")
			path := filepath.Join(t.TempDir(), "note.md")
			original := append([]byte{0xef, 0xbb, 0xbf}, []byte("# 原文\r\n正文\r\n")...)
			if err := os.WriteFile(path, original, 0600); err != nil {
				t.Fatal(err)
			}
			doc, err := state.session.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
			doc.Editor.Insert("已提交")
			state.preferences.AutoSaveOnBlur = scenario != "disabled"
			if scenario == "composition" {
				doc.Editor.SetMarkedText("pinyin", doc.Editor.Selection())
			}
			want := original
			if scenario == "conflict" {
				want = []byte("外部新版")
				if err := os.WriteFile(path, want, 0600); err != nil {
					t.Fatal(err)
				}
			} else if scenario == "save" {
				want = append(append([]byte(nil), original...), []byte("已提交")...)
			}
			if err := driver.DeactivateWindow(); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("blur disk bytes=%q, want %q, err=%v", got, want, err)
			}
			if scenario == "save" && doc.Dirty() {
				t.Fatal("blur did not save committed named content")
			}
			if scenario == "composition" {
				if _, composing := doc.Editor.Composition(); !composing {
					t.Fatal("blur forced IME commit or cancellation")
				}
			}
			if state.session.Tabs[0].Path != "" || state.session.Tabs[0].Text() != "未命名稿" || !state.session.Tabs[0].Dirty() {
				t.Fatal("blur named or discarded the untitled draft")
			}
		})
	}
}

func TestSingleDocumentModeNeverHidesOrClosesDirtyTabs(t *testing.T) {
	state, driver := testDriver(t)
	root := t.TempDir()
	paths := []string{filepath.Join(root, "one.md"), filepath.Join(root, "draft.md"), filepath.Join(root, "three.md")}
	for _, path := range paths {
		if err := os.WriteFile(path, []byte("disk"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	state.openFile(paths[0])
	state.openFile(paths[1])
	draft := state.session.Current()
	draft.Replace("keep me")
	next := state.preferences
	next.SingleDocumentMode = true
	if err := state.applyPreferences(next); err != nil {
		t.Fatal(err)
	}
	if !state.openFile(paths[2]) {
		t.Fatal("could not open new document")
	}
	if len(state.session.Tabs) != 2 || state.session.Tabs[0] != draft || draft.Text() != "keep me" || !draft.Editor.CanUndo() {
		t.Fatalf("single document policy did not retain active + dirty: %+v", state.session.Tabs)
	}
	state.newDocumentFromControl()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if len(state.session.Tabs) != 2 || state.session.Tabs[0] != draft || state.session.Current().Path != "" {
		t.Fatal("new blank document did not replace only the previous clean document")
	}
	draft.Editor.Undo()
	if draft.Text() != "disk" {
		t.Fatal("single document mode damaged the retained draft's history")
	}
}

func TestExternalOpenReadingPolicyDoesNotAffectSidebarOpen(t *testing.T) {
	state, driver := testDriver(t)
	state.preferences.OpenExternalInReadMode = true
	root := t.TempDir()
	first, second := filepath.Join(root, "external.md"), filepath.Join(root, "internal.md")
	for _, path := range []string{first, second} {
		if err := os.WriteFile(path, []byte("# Note\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	openForwardedCLIArgs(state, []string{first})
	if state.mode != readMode {
		t.Fatal("new externally opened Markdown did not honor reading policy")
	}
	if !state.openFile(second) || state.mode == readMode {
		t.Fatal("external reading policy leaked into application navigation")
	}
	draft := state.session.Current()
	draft.Replace("dirty")
	state.mode = editMode
	openForwardedCLIArgs(state, []string{second})
	if state.session.Current() != draft || state.mode != editMode || draft.Text() != "dirty" {
		t.Fatal("external open silently locked an already open draft")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
}

func TestExternalAutoReloadRequiresCleanMatchingRevision(t *testing.T) {
	for _, scenario := range []string{"clean", "dirty", "composing", "prompt"} {
		t.Run(scenario, func(t *testing.T) {
			state := newModel()
			t.Cleanup(state.shutdownBackground)
			state.preferences.ExternalChangePolicy = "auto_reload"
			path := filepath.Join(t.TempDir(), "note.md")
			if err := os.WriteFile(path, []byte("old text"), 0600); err != nil {
				t.Fatal(err)
			}
			doc, err := state.session.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			doc.Editor.MoveTo(3, false)
			state.syncDiskWatch()
			switch scenario {
			case "dirty":
				doc.Replace("draft")
			case "composing":
				doc.Editor.SetMarkedText("pin", text.Range{Start: 3, End: 3})
			case "prompt":
				state.preferences.ExternalChangePolicy = "prompt"
			}
			if err := os.WriteFile(path, []byte("new text"), 0600); err != nil {
				t.Fatal(err)
			}
			state.observeDisk(doc, false)
			if scenario == "clean" {
				if doc.Text() != "new text" || doc.Dirty() || doc.Editor.Caret() != 3 {
					t.Fatalf("clean external reload failed: %q dirty=%t caret=%d", doc.Text(), doc.Dirty(), doc.Editor.Caret())
				}
			} else if doc.Editor.CommittedString() == "new text" {
				t.Fatal("external reload replaced a protected editor")
			}
		})
	}
}

func TestSidebarDividerDoubleClickResetAndPersistence(t *testing.T) {
	state, driver := testDriver(t)
	store := session.PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	if err := state.enablePreferences(store); err != nil {
		t.Fatal(err)
	}
	dragPane(t, driver, paneHandle(t, driver, "调整文件侧栏宽度"), 310)
	saved, err := store.Load()
	if err != nil || saved.SidebarWidth != 310 {
		t.Fatalf("sidebar width was not saved after drag: %d, %v", saved.SidebarWidth, err)
	}
	state.onPanePointer(gfx.PointerEvent{Kind: gfx.PointerDown, Button: gfx.PointerButtonPrimary, Target: sidebarResizeID, ClickCount: 2})
	saved, err = store.Load()
	if err != nil || saved.SidebarWidth != 0 || state.chrome.sidebarWidth != 0 {
		t.Fatal("double click did not restore adaptive default sidebar width")
	}
}

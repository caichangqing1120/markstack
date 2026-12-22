package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"markstack/internal/session"
)

func TestNewFileNewlinePreferenceReachesCreationPaths(t *testing.T) {
	state, _ := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	store := session.PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	if err := store.Save(session.DefaultPreferences()); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	var settings map[string]any
	if err := json.Unmarshal(raw, &settings); err != nil {
		t.Fatal(err)
	}
	settings["newFileNewline"] = "\r\n"
	raw, err = json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := state.enablePreferences(store); err != nil {
		t.Fatal(err)
	}
	assertCRLF := func(doc *session.Document) {
		t.Helper()
		if doc.Newline() != "\r\n" || strings.Contains(strings.ReplaceAll(doc.Text(), "\r\n", ""), "\n") {
			t.Fatalf("new document: newline=%q body=%q", doc.Newline(), doc.Text())
		}
	}
	seed := state.session.Current()
	assertCRLF(seed)
	if seed.Dirty() || seed.Editor.CanUndo() {
		t.Fatal("initial newline policy created content or Undo")
	}
	if err := seed.EditRange(0, 0, "first\nnext"); err != nil {
		t.Fatal(err)
	}
	if seed.Text() != "first\r\nnext" {
		t.Fatalf("initial draft ignored CRLF: %q", seed.Text())
	}
	child := newDetachedWindowModel(state)
	t.Cleanup(child.shutdownBackground)
	assertCRLF(child.session.Current())
	assertCRLF(child.session.NewDocument())
	for _, create := range []func(){
		state.newDocumentFromControl,
		func() { state.newFromTemplate(session.TemplateNote) },
		func() {
			state.newFromWorkspaceTemplate(session.WorkspaceTemplate{Name: "Example", Body: "# {{title}}\n\nBody\n"})
		},
		func() { state.session.NewPlainText() },
		func() { state.session.NewRichHTML() },
		state.openDailyNote,
	} {
		create()
		assertCRLF(state.session.Current())
	}
	path := filepath.Join(t.TempDir(), "new.md")
	if err := state.session.Save(state.session.Active, path); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || !strings.Contains(string(data), "\r\n") || strings.Contains(strings.ReplaceAll(string(data), "\r\n", ""), "\n") {
		t.Fatalf("saved new document newline: %q, %v", data, err)
	}

	const original = "\xef\xbb\xbf# Existing\n\r\nTail"
	existing := filepath.Join(t.TempDir(), "existing.md")
	if err := os.WriteFile(existing, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if !state.openFile(existing) {
		t.Fatal(state.message)
	}
	if err := state.applyPreferences(session.DefaultPreferences()); err != nil {
		t.Fatal(err)
	}
	if err := state.session.Save(state.session.Active, ""); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(existing); err != nil || string(raw) != original {
		t.Fatalf("new-file preference changed existing bytes: %q, %v", raw, err)
	}
	state.newDocumentFromControl()
	if state.session.Current().Newline() != "\n" {
		t.Fatal("resetting preferences did not restore LF for future documents")
	}
}

func TestNewFileNewlinePreferenceReachesWorkspaceFiles(t *testing.T) {
	for _, creation := range []string{"tree", "daily", "capture"} {
		t.Run(creation, func(t *testing.T) {
			state, _ := testDriver(t)
			t.Cleanup(state.shutdownBackground)
			data, _ := json.Marshal(state.preferences)
			var settings map[string]any
			if err := json.Unmarshal(data, &settings); err != nil {
				t.Fatal(err)
			}
			settings["newFileNewline"] = "\r\n"
			data, _ = json.Marshal(settings)
			var prefs session.Preferences
			if err := json.Unmarshal(data, &prefs); err != nil {
				t.Fatal(err)
			}
			if err := state.applyPreferences(prefs); err != nil {
				t.Fatal(err)
			}
			root := t.TempDir()
			t.Setenv("MARKSTACK_SETTINGS_PATH", filepath.Join(t.TempDir(), "settings.json"))
			if changed, err := state.session.RequestWorkspace(root); err != nil || !changed {
				t.Fatalf("workspace: %v, %v", changed, err)
			}
			root = state.session.Root
			state.aux.dailyNoteClock = time.Date(2026, 12, 11, 10, 30, 0, 0, time.UTC)
			path := filepath.Join(root, session.DailyNoteRelativePath(state.aux.dailyNoteClock))
			switch creation {
			case "tree":
				state.beginFileAction(fileActionCreateFile)
				state.tree.nameInput.Editor.Insert("created.md")
				state.applyFileAction()
				path = filepath.Join(root, "created.md")
				if doc := state.session.Current(); doc.Path != path || doc.Dirty() || doc.Newline() != "\r\n" {
					t.Fatalf("new tree file: path=%q dirty=%v newline=%q message=%s", doc.Path, doc.Dirty(), doc.Newline(), state.message)
				}
				if err := state.session.Current().EditRange(0, 0, "First\nSecond\n"); err != nil {
					t.Fatal(err)
				}
				if err := state.session.Save(state.session.Active, ""); err != nil {
					t.Fatal(err)
				}
			case "daily":
				state.openDailyNote()
			case "capture":
				state.openQuickCaptureModal()
				state.quickCapture.editor.Insert("Capture")
				if !state.commitQuickCapture(false) {
					t.Fatal(state.message)
				}
			}
			raw, err := os.ReadFile(path)
			if err != nil || !strings.Contains(string(raw), "\r\n") || strings.Contains(strings.ReplaceAll(string(raw), "\r\n", ""), "\n") {
				t.Fatalf("created %s: body=%q error=%v", creation, raw, err)
			}
		})
	}
}

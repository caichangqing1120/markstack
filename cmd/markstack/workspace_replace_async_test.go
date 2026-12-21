package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/text"
)

func TestWorkspaceReplacementCanBeCanceledBeforeShowingPreview(t *testing.T) {
	for _, reason := range []string{"stop", "edit query", "edit replacement", "close panel", "newer preview"} {
		t.Run(reason, func(t *testing.T) {
			root := t.TempDir()
			file := filepath.Join(root, "one.md")
			if err := os.WriteFile(file, []byte("初稿\n"), 0600); err != nil {
				t.Fatal(err)
			}
			state, driver := testDriver(t)
			if changed, err := state.session.RequestWorkspace(root); err != nil || !changed {
				t.Fatalf("workspace changed=%v error=%v", changed, err)
			}
			state.openWorkspaceSearch()
			s := &state.workspaceSearch
			s.replaceOpen = true
			s.queryEditor = text.NewEditor("初稿")
			s.replaceEditor = text.NewEditor("旧值")
			s.setEditingReplace(true)
			state.runWorkspaceSearch()
			if !s.searching || state.panels.changeset.open {
				t.Fatal("replace scan ran synchronously in the event handler")
			}
			switch reason {
			case "stop":
				s.cancelWorkspaceSearch()
			case "edit query":
				s.savedQueryEditor.Insert("changed")
			case "edit replacement":
				s.queryEditor.Insert("changed")
			case "close panel":
				state.closeWorkspaceSearch()
			case "newer preview":
				s.queryEditor = text.NewEditor("新值")
				state.runWorkspaceSearch()
			}
			awaitWorkspaceSearch(t, driver, state)
			cs := &state.panels.changeset
			if reason == "newer preview" {
				if !cs.open || len(cs.items) != 1 || cs.items[0].ProposedText != "新值\n" {
					t.Fatalf("wrong replacement preview: %+v", cs.items)
				}
			} else if cs.open {
				t.Fatal("canceled or outdated preview opened a modal")
			}
			if b, err := os.ReadFile(file); err != nil || string(b) != "初稿\n" {
				t.Fatalf("preview modified the file: %q %v", b, err)
			}
		})
	}
}

func TestWorkspaceChangesetPreservesDraftCreatedAfterPreview(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "one.md")
	const original = "$x+y$\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	if changed, err := state.session.RequestWorkspace(root); err != nil || !changed {
		t.Fatalf("workspace changed=%v error=%v", changed, err)
	}
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	state.mode = renderedMode
	if err := driver.Resize(1000, 720); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(1, 1); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("文"); err != nil {
		t.Fatal(err)
	}
	view := state.rich.input.String()
	item := changesetFileItem{RelSlash: "one.md", AbsPath: path, OriginalText: original, ProposedText: "new\n"}
	if err := state.applySingleChangesetFile(item); err == nil {
		t.Fatal("applying a preview overwrote a pending inline draft")
	}
	assertLiveDraftKept(t, state, view, original)
	if b, err := os.ReadFile(path); err != nil || string(b) != original {
		t.Fatalf("unexpected disk change %q %v", b, err)
	}
}

package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"markstack/internal/buildinfo"
	"markstack/internal/desktopintegration"
	"markstack/internal/workspace"
)

func TestNewWindowCLIAndSecondLaunchRouting(t *testing.T) {
	t.Run("flag stays a launch request", func(t *testing.T) {
		path := filepath.Join("中文 notes", "draft.md")
		absolute, err := filepath.Abs(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := desktopintegration.ResolveAbsoluteCLIArgs([]string{"--new-window", path}); !reflect.DeepEqual(got, []string{"--new-window", absolute}) {
			t.Fatalf("forwarded arguments = %q", got)
		}
	})
	t.Run("second launch opens an empty independent window", func(t *testing.T) {
		state := newModel()
		t.Cleanup(state.shutdownBackground)
		state.session.Current().Replace("keep this unsaved draft")
		openForwardedCLIArgs(state, []string{"--new-window"})
		if len(state.runtime.detachedWindows) != 1 {
			t.Fatal("--new-window was treated as a file or did not create a window")
		}
		child := state.runtime.detachedWindows[0].state
		t.Cleanup(child.shutdownBackground)
		if child.session.Current().Path != "" || child.session.Current().Text() != "" || child.session.Current().Dirty() || state.session.Current().Text() != "keep this unsaved draft" || state.session.Pending() != nil {
			t.Fatal("new window reused, saved or discarded the existing draft")
		}
	})
	t.Run("first launch keeps restored drafts and focuses an empty document", func(t *testing.T) {
		state := newModel()
		t.Cleanup(state.shutdownBackground)
		restored := state.session.Current()
		restored.Replace("recovered draft")
		if err := openStartupCLIArgs(state, []string{"--new-window"}); err != nil {
			t.Fatal(err)
		}
		if restored.Text() != "recovered draft" || state.session.Current() == restored || state.session.Current().Text() != "" {
			t.Fatal("startup new-window request lost recovery or reused its document")
		}
	})
	t.Run("forwarded paths use the focused window and deduplicate aliases", func(t *testing.T) {
		root := workspace.CleanResolvedPath(t.TempDir())
		path := filepath.Join(root, "中文 note.md")
		if err := os.WriteFile(path, []byte("# Forwarded"), 0o600); err != nil {
			t.Fatal(err)
		}
		state := newModel()
		t.Cleanup(state.shutdownBackground)
		child := state.buildDetachedWindowModel("")
		t.Cleanup(child.shutdownBackground)
		state.runtime.detachedWindows = append(state.runtime.detachedWindows, detachedWindowEntry{state: child})
		activateWindowModel(child)
		openForwardedCLIArgs(state, []string{path, filepath.Join(root, ".", "中文 note.md")})
		if child.session.Current().Path != path || state.session.Current().Path != "" {
			t.Fatal("forwarded files ignored the active window")
		}
		count := 0
		for _, document := range child.session.Tabs {
			if document.Path == path {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("duplicate forwarded document tabs = %d", count)
		}
	})
	t.Run("closed primary still routes to its surviving window", func(t *testing.T) {
		state := newModel()
		child := state.buildDetachedWindowModel("")
		t.Cleanup(child.shutdownBackground)
		state.runtime.detachedWindows = append(state.runtime.detachedWindows, detachedWindowEntry{state: child})
		activateWindowModel(child)
		state.shutdownBackground()
		if activeWindowModel(state) != child {
			t.Fatal("external callbacks retained the closed primary instead of a live window")
		}
	})
}

func TestWindowIdentityTracksActiveDirtyAndSaveAs(t *testing.T) {
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	state.session.Current().Title = "中文 draft.md"
	config := newConfig(state)
	if config.Class != buildinfo.AppID || config.Title != "中文 draft.md — 墨栈 MarkStack" {
		t.Fatalf("native identity at open: class=%q title=%q", config.Class, config.Title)
	}
	state.session.Current().Replace("unsaved")
	config = newConfig(state)
	if !strings.Contains(config.Title, "中文 draft.md") || !strings.Contains(config.Title, "*") {
		t.Fatalf("native title hides its unsaved document: %q", config.Title)
	}
}

func TestCloseMinimizeDoesNotRunQuitOrDropDrafts(t *testing.T) {
	state, store := newPrimaryWithRecovery(t)
	state.preferences.CloseBehavior = "minimize"
	state.session.Current().Replace("keep this draft while minimized")
	if err := state.flushRecovery(); err != nil {
		t.Fatal(err)
	}
	closed := false
	newConfig(state).OnCloseRequest(func() { closed = true })
	if closed || state.session.Pending() != nil || state.allowClose != nil || modelIsClosed(state) || state.session.Current().Text() != "keep this draft while minimized" {
		t.Fatal("minimize-on-close entered Quit or changed the draft")
	}
	loaded, err := store.Load()
	if err != nil || len(loaded.Drafts) != 1 || loaded.Drafts[0].Body != "keep this draft while minimized" {
		t.Fatalf("minimize removed the recovery journal: %+v, %v", loaded, err)
	}
	state.requestClose(func() { closed = true })
	if closed || state.session.Pending() == nil {
		t.Fatal("explicit Quit ignored the original unsaved-content protection")
	}
}

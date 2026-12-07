package session

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRecentStateKeepsNewestEightUniquePaths(t *testing.T) {
	base := t.TempDir()
	var state RecentState
	for index := range 12 {
		state.AddWorkspace(filepath.Join(base, "work", fmt.Sprintf("%02d", index)))
		state.AddFile(filepath.Join(base, "notes", fmt.Sprintf("%02d.md", index)))
	}
	wantWS := filepath.Join(base, "work", "06")
	wantFile := filepath.Join(base, "notes", "06.md")
	state.AddWorkspace(wantWS)
	state.AddFile(wantFile)
	state.AddFile(filepath.Join(base, "notes", "unsupported.xlsx"))
	state.AddWorkspace("relative")
	if len(state.Workspaces) != 8 || state.Workspaces[0] != wantWS || len(state.Files) != 8 || state.Files[0] != wantFile {
		t.Fatalf("recent order/cap: %+v", state)
	}
	for _, path := range state.Files {
		if strings.HasSuffix(path, ".xlsx") {
			t.Fatalf("unsupported file entered history: %q", path)
		}
	}
	state.Clear()
	if len(state.Workspaces) != 0 || len(state.Files) != 0 {
		t.Fatalf("clear retained paths: %+v", state)
	}
}

func TestRecentStorePersistsPrivatePathsOnly(t *testing.T) {
	base := t.TempDir()
	notesDir := filepath.Join(base, "work", "notes")
	oneMD := filepath.Join(notesDir, "one.md")
	path := filepath.Join(base, "private", "recent.json")
	store := RecentStore{Path: path}
	state := RecentState{}
	state.AddWorkspace(notesDir)
	state.AddFile(oneMD)
	if err := store.Save(state); err != nil {
		t.Fatal(err)
	}
	directory, err := os.Stat(filepath.Dir(path))
	if err != nil || runtime.GOOS != "windows" && directory.Mode().Perm() != 0700 {
		t.Fatalf("directory mode=%v, err=%v", directory, err)
	}
	info, err := os.Stat(path)
	if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("file mode=%v, err=%v", info, err)
	}
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte("document body")) || bytes.Contains(data, []byte("saved")) {
		t.Fatalf("history contained content or could not be read: %q, %v", data, err)
	}
	loaded, err := store.Load()
	if err != nil || loaded.Version != 1 || len(loaded.Workspaces) != 1 || loaded.Workspaces[0] != notesDir || len(loaded.Files) != 1 || loaded.Files[0] != oneMD {
		t.Fatalf("loaded history=%+v, %v", loaded, err)
	}
	loaded.Clear()
	if err := store.Save(loaded); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("clear left history file: %v", err)
	}
}

func TestRecentStoreKeepsRichHTMLFilePath(t *testing.T) {
	base := t.TempDir()
	richMH := filepath.Join(base, "notes", "rich.mh")
	store := RecentStore{Path: filepath.Join(base, "private", "recent.json")}
	state := RecentState{}
	state.AddFile(richMH)
	if err := store.Save(state); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil || len(loaded.Files) != 1 || loaded.Files[0] != richMH {
		t.Fatalf("recent rich file=%+v, %v", loaded, err)
	}
}

func TestRecentStorePreservesCorruptAndUnsafeTargets(t *testing.T) {
	root := t.TempDir()
	private := filepath.Join(root, "private")
	if err := os.Mkdir(private, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(private, "recent.json")
	store := RecentStore{Path: path}
	corrupt := []byte(`{"version":99,"workspaces":["relative"],"files":[]}`)
	if err := os.WriteFile(path, corrupt, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); !errors.Is(err, ErrCorruptRecent) {
		t.Fatalf("corrupt load = %v", err)
	}
	valid := RecentState{}
	valid.AddFile(filepath.Join(root, "notes", "valid.md"))
	if err := store.Save(valid); !errors.Is(err, ErrCorruptRecent) {
		t.Fatalf("corrupt overwrite = %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, corrupt) {
		t.Fatalf("corrupt history changed: %q, %v", got, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(root, "outside.json")
	if err := os.WriteFile(outside, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, path); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(valid); !errors.Is(err, ErrUnsafeRecentPath) {
		t.Fatalf("symlink overwrite = %v", err)
	}
	if got, err := os.ReadFile(outside); err != nil || string(got) != "outside" {
		t.Fatalf("outside target changed: %q, %v", got, err)
	}
	if runtime.GOOS != "windows" {
		permissive := RecentStore{Path: filepath.Join(root, "public", "recent.json")}
		if err := os.Mkdir(filepath.Dir(permissive.Path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := permissive.Save(valid); !errors.Is(err, ErrUnsafeRecentPath) {
			t.Fatalf("permissive directory accepted: %v", err)
		}
		if _, err := os.Lstat(permissive.Path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("permissive directory contains history: %v", err)
		}
	}
}

func TestRecentStateRemoveWorkspaceAndFile(t *testing.T) {
	base := t.TempDir()
	parentWS := filepath.Join(base, "work")
	childWS := filepath.Join(parentWS, "nested")
	fileA := filepath.Join(parentWS, "a.md")
	fileB := filepath.Join(childWS, "b.md")

	store := RecentStore{Path: filepath.Join(base, "private", "recent.json")}
	state := RecentState{}
	state.AddWorkspace(childWS)
	state.AddWorkspace(parentWS)
	state.LastKind = "workspace"
	state.AddFile(fileB)
	state.AddFile(fileA)

	if state.RemoveWorkspace("") || state.RemoveWorkspace(filepath.Join(base, "absent")) {
		t.Fatal("removed nonexistent workspace")
	}
	if !state.RemoveWorkspace(parentWS) {
		t.Fatal("expected exact workspace removal")
	}
	if len(state.Workspaces) != 1 || state.Workspaces[0] != childWS || len(state.Files) != 2 {
		t.Fatalf("exact removal affected nested entries: %+v", state)
	}
	if state.LastKind != "workspace" {
		t.Fatalf("LastKind=%q, want workspace while another workspace exists", state.LastKind)
	}
	if !state.RemoveWorkspace(childWS) {
		t.Fatal("expected last workspace removal")
	}
	if len(state.Workspaces) != 0 || state.LastKind != "file" {
		t.Fatalf("expected LastKind fallback to file: %+v", state)
	}
	if !state.RemoveFile(fileA) || len(state.Files) != 1 || state.Files[0] != fileB || state.LastKind != "file" {
		t.Fatalf("single file removal mismatch: %+v", state)
	}
	if err := store.Save(state); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil || len(loaded.Workspaces) != 0 || len(loaded.Files) != 1 || loaded.Files[0] != fileB || loaded.LastKind != "file" {
		t.Fatalf("persisted state=%+v, err=%v", loaded, err)
	}
	if !loaded.RemoveFile(fileB) || loaded.LastKind != "" {
		t.Fatalf("removing last file should clear LastKind: %+v", loaded)
	}
	if err := store.Save(loaded); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(store.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("saving empty history should delete file: %v", err)
	}
}

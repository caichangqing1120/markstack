package main

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"markstack/internal/desktopintegration"
	"markstack/internal/editproposal"
	"markstack/internal/mcpbridge"
	"markstack/internal/portablemode"
	"markstack/internal/workspace"
)

func TestMCPWorkspaceProposalDoesNotCreateBeforeApproval(t *testing.T) {
	state, _, root := mcpFixture(t)
	state.ai.config.ServerAllowWrite = true
	for _, hash := range []string{"wrong", editproposal.ComputeHash("")} {
		args := map[string]any{"path": "new/note.md", "start": 0, "end": 0, "baseHash": hash, "originalText": "", "proposedText": "new", "createIfMissing": true}
		result := mcpToolCall(t, state, "propose_workspace_edit", args, hash == "wrong")
		if hash != "wrong" {
			var value struct {
				ProposalID string `json:"proposalId"`
			}
			if json.Unmarshal([]byte(result), &value) != nil || value.ProposalID == "" {
				t.Fatal(result)
			}
			state.rejectAllChangeset()
		}
		if _, err := os.Stat(filepath.Join(root, "new")); !os.IsNotExist(err) {
			t.Fatal("unapproved proposal created directory/file")
		}
	}
}
func TestMCPWorkspaceProposalRejectsIntermediateSymlink(t *testing.T) {
	state, _, root := mcpFixture(t)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.md"), []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "linked")); err != nil {
		t.Skip(err)
	}
	state.ai.config.ServerAllowWrite = true
	args := map[string]any{"path": "linked/secret.md", "start": 0, "end": 6, "baseHash": editproposal.ComputeHash("secret"), "originalText": "secret", "proposedText": "changed"}
	mcpToolCall(t, state, "propose_workspace_edit", args, true)
}
func TestMCPReadRejectsHiddenSensitiveFiles(t *testing.T) {
	state, _, root := mcpFixture(t)
	for _, path := range []string{".env", ".ssh/id_rsa", ".git/config", ".hidden.md"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, path)), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, path), []byte("credential"), 0600); err != nil {
			t.Fatal(err)
		}
		if got := mcpToolCall(t, state, "read_workspace_file", map[string]any{"path": path}, true); got != "invalid_target" {
			t.Fatalf("hidden file was not rejected at entry: %q", got)
		}
	}
}
func TestPortableRoutesAllPersistentPaths(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MARKSTACK_PORTABLE_DIR", dir)
	for _, key := range []string{"MARKSTACK_SETTINGS_PATH", "MARKSTACK_SESSION_PATH", "MARKSTACK_RECOVERY_PATH", "MARKSTACK_RECENT_PATH", "MARKSTACK_SNAPSHOTS_DIR", "MARKSTACK_AI_CONFIG_PATH", "MARKSTACK_IMAGEHOST_PATH", "MARKSTACK_SYNC_CONFIG_PATH", "MARKSTACK_MCP_RUNTIME_PATH", "MARKSTACK_REMOTE_IMAGE_CACHE"} {
		t.Setenv(key, "")
	}
	portablemode.ApplyEnvironmentIfPresent("")
	for _, key := range []string{"MARKSTACK_SYNC_CONFIG_PATH", "MARKSTACK_MCP_RUNTIME_PATH", "MARKSTACK_REMOTE_IMAGE_CACHE"} {
		if !strings.HasPrefix(os.Getenv(key), dir+string(filepath.Separator)) {
			t.Errorf("%s escaped portable dir", key)
		}
	}
}
func TestCLIFileURIArguments(t *testing.T) {
	path := filepath.Join(t.TempDir(), "中文 space %.md")
	uriPath := filepath.ToSlash(path)
	if runtime.GOOS == "windows" {
		uriPath = "/" + uriPath
	}
	uri := (&url.URL{Scheme: "file", Path: uriPath}).String()
	got := desktopintegration.ResolveAbsoluteCLIArgs([]string{uri})
	if len(got) != 1 || got[0] != path {
		t.Fatalf("resolved=%q want=%q", got, path)
	}
	paths, _ := desktopintegration.WindowCLIArgs([]string{uri})
	if len(paths) != 1 || paths[0] != path {
		t.Fatalf("direct startup=%q", paths)
	}
}

func TestWindowsCLILauncherEscapesPercentAndDisablesExpansion(t *testing.T) {
	got := desktopintegration.WindowsCLILauncher(`C:\Users\%NAME%!\MarkStack.exe`)
	if !strings.Contains(got, `C:\Users\%%NAME%%!\MarkStack.exe`) || !strings.Contains(got, "DisableDelayedExpansion") {
		t.Fatal(got)
	}
}

func TestChangesetRefusesSymlinkAndOtherWindow(t *testing.T) {
	state, _, root := mcpFixture(t)
	outside := t.TempDir()
	outsidePath := filepath.Join(outside, "secret.md")
	if err := os.WriteFile(outsidePath, []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "linked")); err != nil {
		t.Skip(err)
	}
	if err := state.applySingleChangesetFile(changesetFileItem{RelSlash: "linked/secret.md", OriginalText: "secret", ProposedText: "overwrite"}); err == nil {
		t.Fatal("changeset followed intermediate symlink")
	}
	child := newDetachedWindowModel(state)
	t.Cleanup(child.shutdownBackground)
	path := filepath.Join(root, "note.md")
	if !child.openFile(path) {
		t.Fatal(child.message)
	}
	old := state.session.Current().Text()
	if err := state.applySingleChangesetFile(changesetFileItem{RelSlash: "note.md", OriginalText: old, ProposedText: "overwrite"}); err == nil {
		t.Fatal("changeset overwrote another window's document")
	}
}

func TestChangesetFailedSavePreservesEditorHistory(t *testing.T) {
	state, _, root := mcpFixture(t)
	doc := state.session.Current()
	doc.Editor.Insert("draft")
	doc.Editor.BreakUndoGroup()
	doc.Editor.Insert("redo")
	doc.Editor.Undo()
	before := doc.Text()
	selection := doc.Editor.Selection()
	undo, redo := doc.Editor.CanUndo(), doc.Editor.CanRedo()
	if err := os.WriteFile(filepath.Join(root, "note.md"), []byte("external"), 0600); err != nil {
		t.Fatal(err)
	}
	err := state.applySingleChangesetFile(changesetFileItem{RelSlash: "note.md", OriginalText: before, ProposedText: "new", fromOpenTab: true})
	if err == nil {
		t.Fatal("stale disk save should fail")
	}
	if doc.Text() != before || doc.Editor.Selection() != selection || doc.Editor.CanUndo() != undo || doc.Editor.CanRedo() != redo {
		t.Fatal("failed changeset mutated editor or history")
	}
}

func TestMCPWorkspaceCreateIsAppliedOnlyAfterApproval(t *testing.T) {
	state, _, root := mcpFixture(t)
	state.ai.config.ServerAllowWrite = true
	args := map[string]any{"path": "new/approved.md", "start": 0, "end": 0, "baseHash": editproposal.ComputeHash(""), "originalText": "", "proposedText": "approved", "createIfMissing": true}
	mcpToolCall(t, state, "propose_workspace_edit", args, false)
	state.acceptAllChangeset()
	got, err := os.ReadFile(filepath.Join(root, "new", "approved.md"))
	if err != nil || string(got) != "approved" {
		t.Fatalf("approved file: %q %v message=%s", got, err, state.message)
	}
}

func TestClosedChangesetKeepsRichHTMLCompatibility(t *testing.T) {
	state, _, root := mcpFixture(t)
	path := filepath.Join(root, "legacy.mh")
	if err := os.WriteFile(path, []byte("<p>original</p>"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := state.applySingleChangesetFile(changesetFileItem{RelSlash: "legacy.mh", OriginalText: "<p>original</p>", ProposedText: "<p>changed</p>"}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "<p>changed</p>" {
		t.Fatalf(".mh write %q %v", got, err)
	}
}

func TestChangesetMissingWithoutCreateDoesNotMakeParents(t *testing.T) {
	state, _, root := mcpFixture(t)
	if err := state.applySingleChangesetFile(changesetFileItem{RelSlash: "missing/sub/note.md", ProposedText: "new"}); !os.IsNotExist(err) {
		t.Fatalf("missing result %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "missing")); !os.IsNotExist(err) {
		t.Fatal("rejected missing target created parent directories")
	}
}
func TestCLIInstallDoesNotFollowFixedTemporarySymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix launcher")
	}
	dir := t.TempDir()
	victim := filepath.Join(t.TempDir(), "existing")
	if err := os.WriteFile(victim, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, filepath.Join(dir, "markstack.tmp")); err != nil {
		t.Skip(err)
	}
	if _, err := desktopintegration.InstallCLICommandTo(filepath.Join(dir, "app"), dir); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(victim)
	if err != nil || string(got) != "preserve" {
		t.Fatal("launcher overwrote symlink target")
	}
}

func TestWorkspaceReadRejectsReplacedAndGrowingFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "note.md")
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	expected, err := root.Lstat("note.md")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new.md"), []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := root.Rename("new.md", "note.md"); err != nil {
		t.Fatal(err)
	}
	if _, err := mcpbridge.ReadWorkspaceFileVersion(root, "note.md", expected); err == nil {
		t.Error("replaced file passed old stat validation")
	}
	expected, err = root.Lstat("note.md")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, workspace.MaxDocumentSize+1); err != nil {
		t.Fatal(err)
	}
	if _, err := mcpbridge.ReadWorkspaceFileVersion(root, "note.md", expected); err == nil {
		t.Error("growing file bypassed size bound")
	}
}
func TestMCPReadUsesCanonicalOpenTabLocation(t *testing.T) {
	state, _, root := mcpFixture(t)
	doc := state.session.Current()
	doc.Replace("unsaved canonical content")
	// Keep a non-clean spelling; filepath.Join would normally clean it.
	doc.Path = root + string(filepath.Separator) + "sub" + string(filepath.Separator) + ".." + string(filepath.Separator) + "note.md"
	got := mcpToolCall(t, state, "read_workspace_file", map[string]any{"path": "note.md"}, false)
	if !strings.Contains(got, "unsaved canonical content") {
		t.Fatal("MCP returned stale disk bytes for open document alias")
	}
}

func TestWorkspaceRootSwapCannotReadOrCreateOutside(t *testing.T) {
	for _, action := range []string{"read", "create"} {
		t.Run(action, func(t *testing.T) {
			state, _, root := mcpFixture(t)
			outside := t.TempDir()
			if err := os.WriteFile(filepath.Join(outside, "leak.md"), []byte("outside credential fixture"), 0600); err != nil {
				t.Fatal(err)
			}
			moved := root + "-original"
			if err := os.Rename(root, moved); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				_ = os.Remove(root)
				if err := os.Rename(moved, root); err != nil {
					t.Error(err)
				}
			})
			if err := os.Symlink(outside, root); err != nil {
				t.Skip(err)
			}
			if action == "read" {
				mcpToolCall(t, state, "read_workspace_file", map[string]any{"path": "leak.md"}, true)
			} else {
				err := state.applySingleChangesetFile(changesetFileItem{RelSlash: "created.md", ProposedText: "new", CreateIfMissing: true})
				if err == nil {
					t.Error("changeset followed replaced workspace root")
				}
				if _, err := os.Stat(filepath.Join(outside, "created.md")); !os.IsNotExist(err) {
					t.Error("outside file created through replaced root")
				}
			}
		})
	}
}

func TestChangesetCreationKeepsVerifiedRootHandle(t *testing.T) {
	directory := t.TempDir()
	outside := t.TempDir()
	root, _, err := openMCPExportRoot(directory)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	moved := directory + "-original"
	if err := os.Rename(directory, moved); err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() {
		_ = os.Remove(directory)
		if err := os.Rename(moved, directory); err != nil {
			t.Error(err)
		}
	})
	if err := os.Symlink(outside, directory); err != nil {
		t.Skip(err)
	}
	if err := writeAtomicChangesetNewFile(root, "created.md", []byte("approved")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(outside, "created.md")); !os.IsNotExist(err) {
		t.Fatal("creation reopened replaced root path")
	}
	if got, err := os.ReadFile(filepath.Join(moved, "created.md")); err != nil || string(got) != "approved" {
		t.Fatalf("verified root bytes=%q err=%v", got, err)
	}
}

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"markstack/internal/syncbackup"
	"markstack/internal/workspace"
)

func syncSafetyModel(t *testing.T) *model {
	t.Helper()
	t.Setenv("VIVA_HEADLESS", "1")
	dir := t.TempDir()
	for _, name := range []string{"SETTINGS", "RECOVERY", "SESSION", "RECENT", "SYNC_CONFIG", "AI_CONFIG", "IMAGEHOST", "MCP_RUNTIME"} {
		t.Setenv("MARKSTACK_"+name+"_PATH", filepath.Join(dir, name+".json"))
	}
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	state.session.Root = workspace.CleanResolvedPath(t.TempDir())
	return state
}

func TestSyncRestorePropagatesFileError(t *testing.T) {
	state := syncSafetyModel(t)
	if err := os.Mkdir(filepath.Join(state.session.Root, "blocked.md"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := state.syncCoord().applyRestoredFiles(map[string][]byte{"workspace/blocked.md": []byte("remote")}); err == nil {
		t.Fatal("restoring over a directory reported success")
	}
}

func TestSyncRestoreReconcilesOpenDocuments(t *testing.T) {
	for _, mode := range []string{"clean", "dirty"} {
		t.Run(mode, func(t *testing.T) {
			state := syncSafetyModel(t)
			path := filepath.Join(state.session.Root, "note.md")
			if err := os.WriteFile(path, []byte("original\r\n"), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := state.session.Open(path); err != nil {
				t.Fatal(err)
			}
			doc := state.session.Current()
			if mode == "dirty" {
				doc.Replace("local draft\r\n")
			}
			err := state.syncCoord().applyRestoredFiles(map[string][]byte{"workspace/note.md": []byte("remote\r\n")})
			if mode == "dirty" {
				raw, _ := os.ReadFile(path)
				if err == nil || doc.Text() != "local draft\r\n" || string(raw) != "original\r\n" {
					t.Fatalf("dirty document was overwritten: err=%v editor=%q disk=%q", err, doc.Text(), raw)
				}
			} else if err != nil || doc.Text() != "remote\r\n" || doc.Dirty() || doc.VerifyDisk() != nil {
				t.Fatalf("clean document did not reload coherently: err=%v editor=%q dirty=%v", err, doc.Text(), doc.Dirty())
			}
		})
	}
}

func TestSyncCollectionIncludesEmptyMarkdown(t *testing.T) {
	state := syncSafetyModel(t)
	if err := os.WriteFile(filepath.Join(state.session.Root, "empty.md"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	files, err := state.syncCoord().collectBackupFiles(syncbackup.Config{SyncWorkspace: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := files["workspace/empty.md"]; !ok {
		t.Fatal("empty Markdown was omitted and could be interpreted as a deletion")
	}
}

func TestSyncDiscardsResultsForChangedWorkspaceOrTarget(t *testing.T) {
	for _, change := range []string{"workspace", "target", "credentials", "scope"} {
		t.Run(change, func(t *testing.T) {
			state := syncSafetyModel(t)
			state.sync.cfg.Provider = syncbackup.ProviderGit
			state.sync.cfg.GitRepoURL = "https://example.com/first.git"
			key := syncOperationKey(state)
			if change == "workspace" {
				if !switchWorkspaceRoot(state, workspace.CleanResolvedPath(t.TempDir())) {
					t.Fatal("workspace switch failed")
				}
			} else if change == "target" {
				state.sync.cfg.GitRepoURL = "https://example.com/second.git"
			} else if change == "credentials" {
				state.sync.secrets.GitToken = "{{SECRET_jk15yupi}}"
			} else {
				state.sync.cfg.SyncWorkspace = !state.sync.cfg.SyncWorkspace
			}
			path := filepath.Join(state.session.Root, "note.md")
			if err := os.WriteFile(path, []byte("keep local"), 0600); err != nil {
				t.Fatal(err)
			}
			before := map[string]string{"keep": "baseline"}
			state.sync.syncStateData.Baseline = before
			ch := make(chan panelScanResult[syncOpResult], 1)
			ch <- panelScanResult[syncOpResult]{data: syncOpResult{key: key, restored: map[string][]byte{"workspace/note.md": []byte("stale remote")}}}
			state.sync.scan.ready = ch
			state.syncCoord().drainSync()
			raw, _ := os.ReadFile(path)
			if string(raw) != "keep local" || !reflect.DeepEqual(state.sync.syncStateData.Baseline, before) {
				t.Fatalf("stale result changed workspace or baseline: %q %v", raw, state.sync.syncStateData.Baseline)
			}
		})
	}
}

func TestSyncRejectsFileChangesWhileRequestWasPending(t *testing.T) {
	state := syncSafetyModel(t)
	path := filepath.Join(state.session.Root, "note.md")
	if err := os.WriteFile(path, []byte("newer local"), 0600); err != nil {
		t.Fatal(err)
	}
	ch := make(chan panelScanResult[syncOpResult], 1)
	ch <- panelScanResult[syncOpResult]{data: syncOpResult{
		key:   syncOperationKey(state),
		local: map[string][]byte{"workspace/note.md": []byte("original")},
		merged: &syncbackup.MergeResult{
			ToWriteLocal: map[string][]byte{"workspace/note.md": []byte("remote")},
			NextBaseline: map[string]string{"workspace/note.md": "remote"},
		},
	}}
	state.sync.scan.ready = ch
	state.syncCoord().drainSync()
	raw, _ := os.ReadFile(path)
	if string(raw) != "newer local" || len(state.sync.syncStateData.Baseline) != 0 {
		t.Fatalf("pending request overwrote a newer file: %q %v", raw, state.sync.syncStateData.Baseline)
	}
}

func TestSyncCollectionRejectsOmittedExistingFiles(t *testing.T) {
	state := syncSafetyModel(t)
	path := filepath.Join(state.session.Root, "large.md")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(9 << 20); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := state.syncCoord().collectBackupFiles(syncbackup.Config{SyncWorkspace: true}); err == nil {
		t.Fatal("incomplete Markdown scan was accepted")
	}
	media := filepath.Join(state.session.Root, "large.png")
	if err := os.WriteFile(media, bytes.Repeat([]byte("x"), int(syncbackup.MaxSyncAssetFileBytes)+1), 0600); err != nil {
		t.Fatal(err)
	}
	state.sync.syncStateData.Baseline = map[string]string{"workspace/large.png": "previous"}
	if _, err := state.syncCoord().collectBackupFiles(syncbackup.Config{SyncMediaAndRich: true}); err == nil {
		t.Fatal("an existing skipped media file was accepted as a deletion")
	}
}

func TestSyncBaselinesAreIsolatedByWorkspaceAndRemote(t *testing.T) {
	state := syncSafetyModel(t)
	state.sync.cfg.Provider = syncbackup.ProviderGit
	state.sync.cfg.GitRepoURL = "https://example.com/a.git"
	rootA := state.session.Root
	syncBaseline(state)["workspace/note.md"] = "A"
	state.session.Root = workspace.CleanResolvedPath(t.TempDir())
	if len(syncBaseline(state)) != 0 {
		t.Fatal("new workspace inherited another workspace's baseline")
	}
	syncBaseline(state)["workspace/note.md"] = "B"
	state.session.Root = rootA
	if got := syncBaseline(state)["workspace/note.md"]; got != "A" {
		t.Fatalf("returning to workspace lost its baseline: %q", got)
	}
	state.sync.cfg.GitRepoURL = "https://example.com/b.git"
	if len(syncBaseline(state)) != 0 {
		t.Fatal("new remote inherited the previous remote's baseline")
	}
	state.sync.cfg.GitRepoURL = "https://example.com/a.git"
	if got := syncBaseline(state)["workspace/note.md"]; got != "A" {
		t.Fatalf("returning to remote lost its baseline: %q", got)
	}
}

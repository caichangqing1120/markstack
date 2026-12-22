package syncbackup

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestIncrementalS3DeduplicatesUnchangedChunksAndDetectsConflicts(t *testing.T) {
	var mu sync.Mutex
	objects := make(map[string][]byte)
	putCalls := make(map[string]int)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodPut:
			data, _ := io.ReadAll(r.Body)
			objects[r.URL.Path] = data
			putCalls[r.URL.Path]++
			w.WriteHeader(http.StatusCreated)
		case http.MethodGet:
			data, ok := objects[r.URL.Path]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(data)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer srv.Close()

	baseCfg := DefaultConfig()
	baseCfg.Provider = ProviderS3
	baseCfg.S3Endpoint = srv.URL
	baseCfg.S3Bucket = "vault"
	baseCfg.S3Prefix = "sync"
	baseCfg.S3AccessKey = "AKIA1"
	sec := Secrets{Passphrase: "e2ee-pass-2026", S3SecretKey: "SECRET1"}

	devA := baseCfg
	devA.DeviceID, devA.DeviceName = "dev-a", "MacStudio"
	devB := baseCfg
	devB.DeviceID, devB.DeviceName = "dev-b", "ThinkPad"

	t0 := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	filesA := map[string][]byte{
		"workspace/big-static.md": []byte("# Static Reference\nUnchanged content.\n"),
		"workspace/active.md":     []byte("# Active v1\n"),
	}

	// 1. Device A initial sync uploads both chunks + manifest.
	resA1, err := SyncBidirectional(context.Background(), devA, sec, "", nil, filesA, t0)
	if err != nil {
		t.Fatalf("devA initial sync: %v", err)
	}
	staticChunkPath := "/vault/sync/" + chunkRelKey(ContentHash(filesA["workspace/big-static.md"]))
	mu.Lock()
	initialStaticPuts := putCalls[staticChunkPath]
	mu.Unlock()
	if initialStaticPuts != 1 {
		t.Fatalf("expected 1 upload of static chunk, got %d", initialStaticPuts)
	}

	// 2. Device A edits only active.md; static chunk MUST NOT be re-uploaded!
	filesA["workspace/active.md"] = []byte("# Active v2 from A\n")
	resA2, err := SyncBidirectional(context.Background(), devA, sec, "", resA1.NextBaseline, filesA, t0.Add(time.Minute))
	if err != nil {
		t.Fatalf("devA incremental sync: %v", err)
	}
	mu.Lock()
	afterStaticPuts := putCalls[staticChunkPath]
	mu.Unlock()
	if afterStaticPuts != 1 {
		t.Fatalf("unchanged chunk was re-uploaded (%d PUTs, want 1)", afterStaticPuts)
	}

	// 3. Device B syncs from empty local -> pulls both files cleanly.
	resB1, err := SyncBidirectional(context.Background(), devB, sec, "", nil, nil, t0.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("devB pull sync: %v", err)
	}
	if string(resB1.ToWriteLocal["workspace/active.md"]) != "# Active v2 from A\n" {
		t.Fatalf("devB pulled wrong content: %q", string(resB1.ToWriteLocal["workspace/active.md"]))
	}

	// 4. Concurrent conflicting edits on active.md between Device A and Device B!
	filesA["workspace/active.md"] = []byte("# Active v3A (MacStudio edit)\n")
	_, err = SyncBidirectional(context.Background(), devA, sec, "", resA2.NextBaseline, filesA, t0.Add(3*time.Minute))
	if err != nil {
		t.Fatalf("devA v3A push: %v", err)
	}

	filesB := map[string][]byte{
		"workspace/big-static.md": resB1.ToWriteLocal["workspace/big-static.md"],
		"workspace/active.md":     []byte("# Active v3B (ThinkPad edit)\n"),
	}
	resBConflict, err := SyncBidirectional(context.Background(), devB, sec, "", resB1.NextBaseline, filesB, t0.Add(4*time.Minute))
	if err != nil {
		t.Fatalf("devB conflict sync: %v", err)
	}
	if len(resBConflict.Conflicts) != 1 {
		t.Fatalf("expected 1 conflict, got %+v", resBConflict.Conflicts)
	}
	conflict := resBConflict.Conflicts[0]
	if conflict.WorkspaceRel != "active.md" || !strings.Contains(conflict.ConflictRel, "conflict-MacStudio-") {
		t.Fatalf("unexpected conflict metadata: %+v", conflict)
	}
	// Zero data loss: Device B keeps its v3B in active.md AND receives MacStudio's v3A in conflict copy!
	if string(resBConflict.MergedRemote["workspace/active.md"]) != "# Active v3B (ThinkPad edit)\n" {
		t.Fatal("local file was overwritten on conflict")
	}
	if string(resBConflict.ToWriteLocal["workspace/"+conflict.ConflictRel]) != "# Active v3A (MacStudio edit)\n" {
		t.Fatal("remote conflicting version was not preserved as conflict copy")
	}
	if len(resBConflict.Devices) != 2 {
		t.Fatalf("expected 2 tracked devices, got %+v", resBConflict.Devices)
	}
}

func TestIncrementalGitRetriesRejectedPushWithoutNewChanges(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary unavailable")
	}
	ctx := context.Background()
	dir := t.TempDir()
	bare := filepath.Join(dir, "remote.git")
	if _, err := runGit(ctx, "", Secrets{}, "init", "--bare", "-b", "main", bare); err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.Provider = ProviderGit
	cfg.GitRepoURL = bare
	cfg.DeviceID, cfg.DeviceName = "git-retry", "RetryDevice"
	sec := Secrets{Passphrase: "incremental-retry-pass"}
	cache := filepath.Join(dir, "cache")
	files := map[string][]byte{"workspace/note.md": []byte("# Retried sync\n")}
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	lock := filepath.Join(bare, "refs", "heads", "main.lock")
	if err := os.WriteFile(lock, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := SyncBidirectional(ctx, cfg, sec, cache, nil, files, now); err == nil || !strings.Contains(err.Error(), "git push:") {
		t.Fatalf("first sync should fail at the locked remote: %v", err)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if _, err := SyncBidirectional(ctx, cfg, sec, cache, nil, files, now.Add(time.Minute)); err != nil {
		t.Fatalf("retry unchanged sync: %v", err)
	}
	pulled, _, err := PullRemoteTree(ctx, cfg, sec, filepath.Join(dir, "pull-cache"))
	if err != nil || len(pulled) != 1 || string(pulled["workspace/note.md"]) != "# Retried sync\n" {
		t.Fatalf("remote tree after retry: files=%q err=%v", pulled, err)
	}
}

func TestIncrementalGitDeletionPropagationAndPullRemoteTree(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary unavailable")
	}
	bare := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "--bare", "-b", "main", bare).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare: %v (%s)", err, string(out))
	}

	cfgA := DefaultConfig()
	cfgA.Provider = ProviderGit
	cfgA.GitRepoURL = bare
	cfgA.DeviceID, cfgA.DeviceName = "git-a", "DevA"
	sec := Secrets{Passphrase: "git-incremental-secret"}
	workA := filepath.Join(t.TempDir(), "work-a")
	workB := filepath.Join(t.TempDir(), "work-b")

	t0 := time.Date(2026, 12, 5, 11, 0, 0, 0, time.UTC)
	resA1, err := SyncBidirectional(context.Background(), cfgA, sec, workA, nil, map[string][]byte{
		"workspace/keep.md": []byte("# Keep\n"),
		"workspace/temp.md": []byte("# Temp\n"),
	}, t0)
	if err != nil {
		t.Fatalf("git initial sync: %v", err)
	}

	cfgB := cfgA
	cfgB.DeviceID, cfgB.DeviceName = "git-b", "DevB"
	resB1, err := SyncBidirectional(context.Background(), cfgB, sec, workB, nil, nil, t0.Add(time.Minute))
	if err != nil || len(resB1.ToWriteLocal) != 2 {
		t.Fatalf("git B pull: err=%v files=%d", err, len(resB1.ToWriteLocal))
	}

	// Device A deletes temp.md -> Device B receives ToDeleteRel=["temp.md"].
	_, err = SyncBidirectional(context.Background(), cfgA, sec, workA, resA1.NextBaseline, map[string][]byte{
		"workspace/keep.md": []byte("# Keep\n"),
	}, t0.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("git A delete sync: %v", err)
	}

	resB2, err := SyncBidirectional(context.Background(), cfgB, sec, workB, resB1.NextBaseline, map[string][]byte{
		"workspace/keep.md": []byte("# Keep\n"),
		"workspace/temp.md": []byte("# Temp\n"),
	}, t0.Add(3*time.Minute))
	if err != nil {
		t.Fatalf("git B delete pull: %v", err)
	}
	if len(resB2.ToDeleteRel) != 1 || resB2.ToDeleteRel[0] != "temp.md" {
		t.Fatalf("expected ToDeleteRel=[temp.md], got %+v", resB2.ToDeleteRel)
	}

	pulledAll, _, err := PullRemoteTree(context.Background(), cfgB, sec, workB)
	if err != nil || len(pulledAll) != 1 || string(pulledAll["workspace/keep.md"]) != "# Keep\n" {
		t.Fatalf("PullRemoteTree mismatch: %+v err=%v", pulledAll, err)
	}
}

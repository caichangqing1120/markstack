package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/text"

	"markstack/internal/aiclient"
	"markstack/internal/exportpng"
	"markstack/internal/publication"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func TestVaultDaemonMultiWindowRefcountAndDetachedExit(t *testing.T) {
	root := workspace.CleanResolvedPath(t.TempDir())
	if err := os.WriteFile(filepath.Join(root, "note.md"), []byte("# Note\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { workspace.CloseVaultDaemon(root) })

	primary := newModel()
	t.Cleanup(primary.shutdownBackground)
	if changed, err := primary.session.RequestWorkspace(root); !changed || err != nil {
		t.Fatalf("primary RequestWorkspace = (%v, %v)", changed, err)
	}
	primary.syncDiskWatch()
	daemon := workspace.PeekVaultDaemon(root)
	if daemon == nil {
		t.Fatal("primary syncDiskWatch did not acquire VaultDaemon")
	}
	if primary.persistence.diskWatch.daemonRoot != root || primary.persistence.diskWatch.daemonUnsub == nil {
		t.Fatalf("primary diskWatch missing acquired daemon handle: root=%q", primary.persistence.diskWatch.daemonRoot)
	}

	// Unreferenced release helper must never disturb active refcounted owners.
	if done := workspace.ReleaseVaultDaemonIfUnreferencedAsync(root); done != nil {
		<-done
		t.Fatal("ReleaseVaultDaemonIfUnreferencedAsync closed an actively referenced daemon")
	}
	if workspace.PeekVaultDaemon(root) != daemon {
		t.Fatal("daemon disappeared while primary held ref")
	}

	// Detached child acquires its own ref and subscribes independently.
	child := primary.buildDetachedWindowModel("")
	child.syncDiskWatch()
	if workspace.PeekVaultDaemon(root) != daemon {
		t.Fatal("child did not share primary VaultDaemon")
	}

	// Closing the detached window must release only its ref, leaving primary's daemon alive.
	child.shutdownBackground()
	if workspace.PeekVaultDaemon(root) != daemon {
		t.Fatal("detached window shutdown killed primary's shared VaultDaemon")
	}

	// Second detached child survives primary closing the workspace, and final child close unregisters it.
	child2 := primary.buildDetachedWindowModel("")
	t.Cleanup(child2.shutdownBackground)
	child2.syncDiskWatch()
	if !closeWorkspace(primary) {
		t.Fatal("primary closeWorkspace failed")
	}
	if workspace.PeekVaultDaemon(root) != daemon {
		t.Fatal("primary closeWorkspace killed daemon still owned by child2")
	}
	if !closeWorkspace(child2) {
		t.Fatal("child2 closeWorkspace failed")
	}
	if workspace.PeekVaultDaemon(root) != nil {
		t.Fatal("VaultDaemon remained registered after final refcounted owner closed")
	}
}

func TestRenameMigratesSnapshotBuckets(t *testing.T) {
	if !workspace.RenameAvailable() {
		t.Skip("native no-replace rename is unavailable")
	}
	snapDir := t.TempDir()
	t.Setenv("MARKSTACK_SNAPSHOTS_DIR", snapDir)

	root := workspace.CleanResolvedPath(t.TempDir())
	sub := filepath.Join(root, "chapter")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	alpha := filepath.Join(root, "alpha.md")
	nested := filepath.Join(sub, "part.md")
	if err := os.WriteFile(alpha, []byte("# Alpha\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nested, []byte("# Part\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	state, _ := testDriver(t)
	state.persistence.snapshots = session.SnapshotStore{Dir: snapDir}
	if changed, err := state.session.RequestWorkspace(root); !changed || err != nil {
		t.Fatalf("RequestWorkspace = (%v, %v)", changed, err)
	}
	if !state.openFile(alpha) {
		t.Fatalf("openFile(alpha): %s", state.message)
	}
	if _, err := state.persistence.snapshots.RecordWithReason(alpha, []byte("# Alpha v1\n"), session.SnapshotReasonManual); err != nil {
		t.Fatal(err)
	}
	if _, err := state.persistence.snapshots.RecordWithReason(nested, []byte("# Part v1\n"), session.SnapshotReasonManual); err != nil {
		t.Fatal(err)
	}

	// 1) Tab rename modal migrates file snapshot bucket.
	state.tree.tabRename = tabRenameModalState{
		open:     true,
		tabIndex: state.session.Active,
		editor:   text.NewEditor("beta.md"),
	}
	applyTabRename(state)
	beta := filepath.Join(root, "beta.md")
	if state.tree.tabRename.open || state.session.Current().Path != beta {
		t.Fatalf("tab rename failed: open=%v path=%q msg=%q", state.tree.tabRename.open, state.session.Current().Path, state.message)
	}
	if got := state.persistence.snapshots.List(beta); len(got) != 1 {
		t.Fatalf("expected 1 migrated snapshot for beta.md, got %d", len(got))
	}
	if got := state.persistence.snapshots.List(alpha); len(got) != 0 {
		t.Fatalf("expected old alpha.md snapshot bucket moved, got %d", len(got))
	}

	// 2) File tree inline rename of a file migrates snapshot bucket.
	state.tree.selection = beta
	state.beginFileAction(fileActionRename)
	state.tree.nameInput.Editor = text.NewEditor("gamma.md")
	state.applyFileAction()
	gamma := filepath.Join(root, "gamma.md")
	if state.tree.fileAction != fileActionNone || state.session.Current().Path != gamma {
		t.Fatalf("tree file rename failed: action=%v path=%q msg=%q", state.tree.fileAction, state.session.Current().Path, state.message)
	}
	if got := state.persistence.snapshots.List(gamma); len(got) != 1 {
		t.Fatalf("expected 1 migrated snapshot for gamma.md, got %d", len(got))
	}

	// 3) File tree inline rename of a folder migrates nested file snapshot buckets.
	state.tree.selection = sub
	state.beginFileAction(fileActionRename)
	state.tree.nameInput.Editor = text.NewEditor("unit")
	state.applyFileAction()
	movedNested := filepath.Join(root, "unit", "part.md")
	if state.tree.fileAction != fileActionNone {
		t.Fatalf("tree folder rename failed: action=%v msg=%q", state.tree.fileAction, state.message)
	}
	if got := state.persistence.snapshots.List(movedNested); len(got) != 1 {
		t.Fatalf("expected 1 migrated snapshot for unit/part.md, got %d", len(got))
	}
	if got := state.persistence.snapshots.List(nested); len(got) != 0 {
		t.Fatalf("expected old chapter/part.md snapshot bucket moved, got %d", len(got))
	}
}

func TestPNGTruncationNoticeFormatting(t *testing.T) {
	zh := func(z, _ string) string { return z }
	en := func(_, e string) string { return e }
	if got := publication.PNGTruncationNotice(zh, exportpng.RenderResult{Truncated: false}); got != "" {
		t.Fatalf("unexpected notice when not truncated: %q", got)
	}
	if got := publication.PNGTruncationNotice(zh, exportpng.RenderResult{Truncated: true}); !strings.Contains(got, "截断") || !strings.Contains(got, "8192 px") {
		t.Fatalf("unexpected zh truncation notice: %q", got)
	}
	if got := publication.PNGTruncationNotice(en, exportpng.RenderResult{Truncated: true}); !strings.Contains(got, "truncated") || !strings.Contains(got, "8192 px") {
		t.Fatalf("unexpected en truncation notice: %q", got)
	}
}

func TestAIMaxTokensWiredForGhostTextAndFullDocReview(t *testing.T) {
	payloads := make(chan map[string]any, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var decoded map[string]any
		_ = json.Unmarshal(body, &decoded)
		payloads <- decoded
		writeAIFixture(w, "openai", "[]", true)
	}))
	defer server.Close()

	state, driver := testDriver(t)
	state.ai.config = aiclient.DefaultConfig()
	state.ai.config.Provider = "custom"
	state.ai.config.APIProtocol = "openai-chat"
	state.ai.config.BaseURL = server.URL
	state.ai.config.Model = "mock-model"
	state.ai.config.FastModel = "instant-model"
	profile := state.ai.config.Profile("writer")
	state.ai.config.Providers = []aiclient.AIProviderProfile{profile}
	state.ai.config.ActiveProviderID = profile.ID
	state.preferences.Labs.GhostText = true
	state.mode = editMode
	doc := state.session.Current()
	doc.Replace("Hello world from MarkStack")
	doc.Editor.MoveTo(len([]rune(doc.Text())), false)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	waitPayload := func(label string) map[string]any {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for {
			select {
			case p := <-payloads:
				return p
			case <-deadline:
				t.Fatalf("timed out waiting for %s AI request", label)
			default:
				_ = driver.Pump()
				time.Sleep(5 * time.Millisecond)
			}
		}
	}

	// 1) Ghost text passes MaxTokens: 64.
	if !state.aiCtrl().requestAIGhostCompletion() {
		t.Fatal("requestAIGhostCompletion returned false")
	}
	if p := waitPayload("ghost-text"); p["max_tokens"] != float64(64) || p["model"] != "instant-model" {
		t.Fatalf("ghost-text model=%v max_tokens=%v, want instant-model/64", p["model"], p["max_tokens"])
	}
	state.aiCtrl().clearAIGhost()

	// 2) Full-doc proofread (index 2) passes MaxTokens: 16384.
	state.aiCtrl().runAIDocumentAction(2)
	if p := waitPayload("proofread"); p["max_tokens"] != float64(16384) || p["model"] != "mock-model" {
		t.Fatalf("full-doc proofread model=%v max_tokens=%v, want mock-model/16384", p["model"], p["max_tokens"])
	}
	state.proposals.shutdown()

	// 3) Summary document action (index 0) leaves MaxTokens unset (0 -> omitted on standard openai-chat).
	state.aiCtrl().runAIDocumentAction(0)
	if p := waitPayload("summary"); p["max_tokens"] != nil {
		t.Fatalf("summary action unexpected max_tokens = %v, want nil", p["max_tokens"])
	}
	state.proposals.shutdown()

	// 4) Editorial margin review passes MaxTokens: 16384.
	state.aiCtrl().runAIEditorialReview()
	if p := waitPayload("editorial-review"); p["max_tokens"] != float64(16384) {
		t.Fatalf("editorial review max_tokens = %v, want 16384", p["max_tokens"])
	}
	state.aiCtrl().stopAIChat()
}

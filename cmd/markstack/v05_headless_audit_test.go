package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/color"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/keymap"

	"markstack/internal/aiclient"
	"markstack/internal/editproposal"
	"markstack/internal/exporthtml"
	"markstack/internal/mcpserver"
	"markstack/internal/session"
	"markstack/internal/syncbackup"
	"markstack/internal/workspace"
)

func openV05HeadlessSession(t *testing.T, width, height int) (*model, *headless.Session, *app.Driver, string) {
	t.Helper()
	t.Setenv("VIVA_HEADLESS", "1")
	privDir := filepath.Join(t.TempDir(), "private")
	if err := os.MkdirAll(privDir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MARKSTACK_SETTINGS_PATH", filepath.Join(privDir, "settings.json"))
	t.Setenv("MARKSTACK_AI_CONFIG_PATH", filepath.Join(privDir, "ai.json"))
	t.Setenv("MARKSTACK_MCP_RUNTIME_PATH", "")
	t.Setenv("MARKSTACK_RECOVERY_PATH", filepath.Join(privDir, "recovery"))
	t.Setenv("MARKSTACK_SESSION_PATH", filepath.Join(privDir, "session.json"))
	t.Setenv(syncbackup.EnvConfigPath, filepath.Join(privDir, "sync.json"))

	state := newModel()
	t.Cleanup(state.shutdownBackground)
	state.persistence.snapshots.Dir = filepath.Join(privDir, "snapshots")

	var canvas gfx.Canvas
	hs, err := headless.Open(newConfig(state), &canvas, headless.Options{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { hs.Close() })
	if err := hs.Resize(width, height); err != nil {
		t.Fatal(err)
	}
	if err := state.enablePreferences(session.PreferencesStore{Path: filepath.Join(privDir, "settings.json")}); err != nil {
		t.Fatal(err)
	}
	state.sync.loadSyncBackup()
	return state, hs, hs.Driver(), privDir
}

func assertV05LayoutClean(t *testing.T, hs *headless.Session, driver *app.Driver, state *model, label string) {
	t.Helper()
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatalf("%s pump: %v", label, err)
	}
	if err := hs.Rest(); err != nil {
		t.Fatalf("%s rest: %v", label, err)
	}
	for _, problem := range headless.CheckLayout(hs.Snapshot()) {
		if problem.Kind == headless.LayoutOverlap || problem.Kind == headless.LayoutSpill {
			// Task checkboxes intentionally paint a paper-colored mask + ☐/☑ over Viva's list bullet "•".
			if problem.Kind == headless.LayoutOverlap && problem.Text == "•" &&
				(strings.Contains(problem.Detail, `"☐"`) || strings.Contains(problem.Detail, `"☑"`)) {
				continue
			}
			t.Fatalf("%s layout violation: %+v", label, problem)
		}
	}
}

func snapshotContainsText(hs *headless.Session, needle string) bool {
	for _, txt := range hs.Snapshot().Texts {
		if strings.Contains(txt.Value, needle) {
			return true
		}
	}
	return false
}

// TestV05HeadlessOptimizationsAndSystems verifies non-UI performance & architecture optimizations
// end-to-end inside a live headless.Open event + rasterization loop.
func TestV05HeadlessOptimizationsAndSystems(t *testing.T) {
	t.Run("5MiB_Keystroke_Latency_ZeroFullCopy_And_Lossless_BOM_CRLF", func(t *testing.T) {
		state, hs, driver, _ := openV05HeadlessSession(t, 1280, 820)
		wsRoot := workspace.CleanResolvedPath(t.TempDir())

		// Build a ~5.2 MiB Markdown file with UTF-8 BOM and Windows CRLF line endings.
		var sb strings.Builder
		sb.Grow(5500 * 1024)
		sb.WriteString("\xEF\xBB\xBF# Massive Systems Handbook\r\n\r\nLead paragraph ready for live headless typing.\r\n\r\n")
		sectionBody := "Pure Go + Viva incremental reparse keeps contiguous arena byte slices instead of copying multi-megabyte strings on every single keystroke. " +
			"Original byte spans, UTF-8 BOM headers, and CRLF line terminators remain untouched outside the edited block.\r\n\r\n" +
			"- Zero WebView overhead across macOS, Windows, and Linux\r\n" +
			"- Incremental block projection and viewport-culled layout\r\n\r\n"
		secIdx := 1
		for sb.Len() < 5_250_000 {
			fmt.Fprintf(&sb, "## Chapter %04d: Distributed Storage Engine\r\n\r\n%s", secIdx, sectionBody)
			secIdx++
		}
		initialBytes := []byte(sb.String())
		bigPath := filepath.Join(wsRoot, "handbook-5mb.md")
		if err := os.WriteFile(bigPath, initialBytes, 0o644); err != nil {
			t.Fatal(err)
		}

		m5OpenWorkspace(t, driver, wsRoot)
		m5OpenFile(t, driver, bigPath)
		clickID(t, driver, renderedModeID)
		assertV05LayoutClean(t, hs, driver, state, "5mb-rendered-initial")

		clickID(t, driver, renderedRows.At(1))
		if driver.Snapshot().Focused != richInputID {
			t.Fatalf("expected richInputID focused in 5.2 MiB rendered mode, got %v", driver.Snapshot().Focused)
		}

		// Warmup keystroke so steady-state buffers are initialized.
		if err := driver.Type(" "); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if err := hs.Rest(); err != nil {
			t.Fatal(err)
		}

		runtime.GC()
		var memBefore, memAfter runtime.MemStats
		runtime.ReadMemStats(&memBefore)
		const keystrokes = "FAST TYPING"
		start := time.Now()
		for i := range len(keystrokes) {
			if err := driver.Type(keystrokes[i : i+1]); err != nil {
				t.Fatal(err)
			}
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
		}
		elapsed := time.Since(start)
		runtime.ReadMemStats(&memAfter)
		if err := hs.Rest(); err != nil {
			t.Fatal(err)
		}

		avgPerKey := elapsed / time.Duration(len(keystrokes))
		totalAllocBytes := memAfter.TotalAlloc - memBefore.TotalAlloc
		avgAllocPerKeyMiB := float64(totalAllocBytes) / float64(len(keystrokes)) / (1024 * 1024)
		t.Logf("5.2 MiB live headless rendered typing (%d keys): avg_latency=%v, avg_alloc=%.2f MiB/key", len(keystrokes), avgPerKey, avgAllocPerKeyMiB)

		// Previously, 2x full-document Goldmark AST reparses + 3x full string copies allocated ~241 MiB/key (175ms/key)!
		// With CRLF-aware local reparse + byte-slice UTF-8 validation, allocation drops ~8x (~30 MiB/key) and latency <10ms/key.
		if avgAllocPerKeyMiB > 45.0 {
			t.Fatalf("regression: 5.2 MiB keystroke allocated %.2f MiB/key (expected <45 MiB/key, down from 241 MiB/key)", avgAllocPerKeyMiB)
		}
		latencyBudget := 45 * time.Millisecond
		if os.Getenv("CI") != "" {
			latencyBudget = 95 * time.Millisecond
		}
		if !raceDetectorEnabled && avgPerKey > latencyBudget {
			t.Fatalf("regression: 5.2 MiB keystroke latency too slow: %v/key (budget %v)", avgPerKey, latencyBudget)
		}

		// Save via real Primary+S chord and verify BOM + CRLF + untouched tail bytes on disk.
		if _, err := driver.ShortcutChord(keymap.Primary, 's'); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		savedBytes, err := os.ReadFile(bigPath)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(savedBytes, []byte("\xEF\xBB\xBF# Massive Systems Handbook\r\n\r\n")) {
			t.Fatalf("UTF-8 BOM or header CRLF lost after headless save")
		}
		if !bytes.Contains(savedBytes[:512], []byte(" FAST TYPING")) {
			t.Fatalf("typed text missing in saved 5.2 MiB file")
		}
		if bytes.Contains(bytes.ReplaceAll(savedBytes, []byte("\r\n"), nil), []byte("\n")) {
			t.Fatalf("bare LF introduced into CRLF 5.2 MiB document")
		}
	})

	t.Run("Incremental_Chunked_S3_Sync_Bandwidth_And_3Way_Conflict_Modal", func(t *testing.T) {
		var mu sync.Mutex
		objects := map[string][]byte{}
		putChunkCount := 0
		putChunkBytes := 0

		s3Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			switch r.Method {
			case http.MethodPut:
				data, _ := io.ReadAll(r.Body)
				objects[r.URL.Path] = data
				if strings.Contains(r.URL.Path, "/objects/") {
					putChunkCount++
					putChunkBytes += len(data)
				}
				w.WriteHeader(http.StatusOK)
			case http.MethodGet:
				data, ok := objects[r.URL.Path]
				if !ok {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(data)
			default:
				w.WriteHeader(http.StatusMethodNotAllowed)
			}
		}))
		defer s3Srv.Close()

		state, hs, driver, privDir := openV05HeadlessSession(t, 1280, 820)
		wsRoot := workspace.CleanResolvedPath(t.TempDir())
		notesDir := filepath.Join(wsRoot, "notes")
		assetsDir := filepath.Join(wsRoot, "assets")
		if err := os.MkdirAll(notesDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(assetsDir, 0o755); err != nil {
			t.Fatal(err)
		}
		// 18 bulk notes + 2 PNGs (~450 KB total) + 1 target roadmap.md
		bulkChunk := strings.Repeat("Knowledge vault paragraph with deterministic bulk payload for chunk dedup testing.\n", 260)
		for i := range 18 {
			p := filepath.Join(notesDir, fmt.Sprintf("bulk-%02d.md", i))
			if err := os.WriteFile(p, []byte(fmt.Sprintf("# Bulk %02d\n\n%s", i, bulkChunk)), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(assetsDir, "diagram-a.png"), makeTestPNGBytes(t, 360, 240, color.RGBA{R: 38, G: 99, B: 235, A: 255}), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(assetsDir, "diagram-b.png"), makeTestPNGBytes(t, 360, 240, color.RGBA{R: 16, G: 185, B: 129, A: 255}), 0o644); err != nil {
			t.Fatal(err)
		}
		roadmapPath := filepath.Join(notesDir, "roadmap.md")
		if err := os.WriteFile(roadmapPath, []byte("# Roadmap\n\nBaseline milestone v0.5.\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		m5OpenWorkspace(t, driver, wsRoot)
		m5OpenFile(t, driver, roadmapPath)

		passphrase := "v05-e2ee-chunk-secret"
		baseCfg := syncbackup.Config{
			Version:          1,
			Provider:         syncbackup.ProviderS3,
			DeviceID:         "dev-macbook",
			DeviceName:       "MacBook-Pro",
			S3Endpoint:       s3Srv.URL,
			S3Region:         "auto",
			S3Bucket:         "vault",
			S3Prefix:         "markstack/bundle.msbk",
			S3AccessKey:      "ak-test",
			SyncPreferences:  false,
			SyncAIConfig:     false,
			SyncWorkspace:    true,
			SyncMediaAndRich: true,
		}
		state.sync.cfg = baseCfg
		state.sync.secrets = syncbackup.Secrets{Passphrase: passphrase, S3SecretKey: "sk-test"}
		if state.sync.store != nil {
			_ = state.sync.store.Save(state.sync.cfg, state.sync.secrets)
		}

		waitSyncFor := func(st *model, drv *app.Driver, step string) {
			t.Helper()
			deadline := time.Now().Add(8 * time.Second)
			for time.Now().Before(deadline) {
				_ = drv.Pump()
				if !st.sync.busy() {
					return
				}
				time.Sleep(15 * time.Millisecond)
			}
			t.Fatalf("%s: sync timed out", step)
		}

		scrollClickSyncNow := func(st *model, drv *app.Driver) {
			t.Helper()
			st.settings.scroll = 0
			st.invalidator.Invalidate()
			_ = drv.Pump()
			for range 16 {
				snap := drv.Snapshot()
				found := false
				for _, hit := range snap.Hits {
					if hit.ID == syncNowID && !hit.Disabled {
						found = true
						break
					}
				}
				if found {
					clickID(t, drv, syncNowID)
					return
				}
				st.settings.scroll += 80
				st.invalidator.Invalidate()
				_ = drv.Pump()
			}
			t.Fatal("syncNowID not reachable in Sync Settings")
		}

		// Round 1: Click Sync Now in Settings -> initial upload of all chunks.
		clickID(t, driver, settingsToggleID)
		clickID(t, driver, settingsSyncID)
		assertV05LayoutClean(t, hs, driver, state, "sync-settings-before-round1")
		scrollClickSyncNow(state, driver)
		waitSyncFor(state, driver, "round1")

		mu.Lock()
		round1Chunks, round1Bytes := putChunkCount, putChunkBytes
		putChunkCount, putChunkBytes = 0, 0
		mu.Unlock()
		if round1Chunks < 20 || round1Bytes < 2000 {
			t.Fatalf("expected >=20 compressed encrypted chunks on initial sync, got chunks=%d bytes=%d feedback=%q", round1Chunks, round1Bytes, state.sync.feedback)
		}

		// Round 2: Edit ONLY roadmap.md via real editor keystrokes + Primary+S, then click Sync Now.
		clickID(t, driver, settingsBackID)
		clickID(t, driver, editModeID)
		clickID(t, driver, sourceID)
		if err := driver.Type("\nLocal incremental paragraph.\n"); err != nil {
			t.Fatal(err)
		}
		if _, err := driver.ShortcutChord(keymap.Primary, 's'); err != nil {
			t.Fatal(err)
		}
		clickID(t, driver, settingsToggleID)
		clickID(t, driver, settingsSyncID)
		scrollClickSyncNow(state, driver)
		waitSyncFor(state, driver, "round2")

		mu.Lock()
		round2Chunks, round2Bytes := putChunkCount, putChunkBytes
		mu.Unlock()
		t.Logf("Incremental S3 E2EE sync: round1=%d chunks (%d B) -> round2=%d chunks (%d B)", round1Chunks, round1Bytes, round2Chunks, round2Bytes)
		if round2Chunks != 1 || round2Bytes >= round1Bytes/4 {
			t.Fatalf("expected incremental upload of exactly 1 changed chunk (<25%% of round1 bytes), got chunks=%d bytes=%d (round1=%d)", round2Chunks, round2Bytes, round1Bytes)
		}

		// Round 3: Launch a SECOND headless MarkStack session (Device B) syncing against the same S3 server!
		stateB, _, driverB, _ := openV05HeadlessSession(t, 1024, 700)
		wsB := workspace.CleanResolvedPath(t.TempDir())
		m5OpenWorkspace(t, driverB, wsB)
		cfgB := baseCfg
		cfgB.DeviceID = "dev-workstation"
		cfgB.DeviceName = "Linux-Workstation"
		stateB.sync.cfg = cfgB
		stateB.sync.secrets = state.sync.secrets
		clickID(t, driverB, settingsToggleID)
		clickID(t, driverB, settingsSyncID)
		scrollClickSyncNow(stateB, driverB)
		waitSyncFor(stateB, driverB, "deviceB-pull")
		roadmapB := filepath.Join(wsB, "notes", "roadmap.md")
		if _, err := os.Stat(roadmapB); err != nil {
			t.Fatalf("device B did not pull notes/roadmap.md: %v (feedback=%q)", err, stateB.sync.feedback)
		}
		if err := os.WriteFile(roadmapB, []byte("# Roadmap\n\nRemote workstation milestone v0.6.\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		scrollClickSyncNow(stateB, driverB)
		waitSyncFor(stateB, driverB, "deviceB-push")

		// Device A also modifies roadmap.md locally before syncing -> 3-way conflict!
		clickID(t, driver, settingsBackID)
		if err := os.WriteFile(roadmapPath, []byte("# Roadmap\n\nMacBook local milestone v0.5.1.\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		state.session.Current().Replace("# Roadmap\n\nMacBook local milestone v0.5.1.\n")
		_ = state.session.Save(state.session.Active, "")

		clickID(t, driver, settingsToggleID)
		clickID(t, driver, settingsSyncID)
		scrollClickSyncNow(state, driver)
		waitSyncFor(state, driver, "round3-conflict")

		if len(state.sync.conflicts) != 1 {
			t.Fatalf("expected 1 3-way sync conflict, got %d (feedback=%q)", len(state.sync.conflicts), state.sync.feedback)
		}
		assertV05LayoutClean(t, hs, driver, state, "sync-settings-with-conflict-1280")
		if err := hs.Resize(740, 500); err != nil {
			t.Fatal(err)
		}
		assertV05LayoutClean(t, hs, driver, state, "sync-settings-with-conflict-740")

		// Scroll down to syncConflictOpenID and click it!
		state.settings.scroll = 0
		for range 16 {
			state.invalidator.Invalidate()
			_ = driver.Pump()
			found := false
			for _, hit := range driver.Snapshot().Hits {
				if hit.ID == syncConflictOpenID && !hit.Disabled {
					found = true
					break
				}
			}
			if found {
				break
			}
			state.settings.scroll += 80
		}
		clickID(t, driver, syncConflictOpenID)
		if !state.sync.conflictModal.open {
			t.Fatal("expected sync conflict modal to open")
		}
		assertV05LayoutClean(t, hs, driver, state, "sync-conflict-modal-740-light")
		state.dark = true
		state.preferences.Dark = true
		assertV05LayoutClean(t, hs, driver, state, "sync-conflict-modal-740-dark")
		state.dark = false
		state.preferences.Dark = false
		if err := hs.Resize(1280, 820); err != nil {
			t.Fatal(err)
		}
		assertV05LayoutClean(t, hs, driver, state, "sync-conflict-modal-1280-light")

		// Resolve conflict via clicking "采用远端版本" -> verifies pre-overwrite snapshot backup + disk update.
		clickID(t, driver, syncConflictAcceptRemoteID)
		assertV05LayoutClean(t, hs, driver, state, "after-conflict-accept-remote")
		if len(state.sync.conflicts) != 0 || state.sync.conflictModal.open {
			t.Fatalf("expected conflict resolved and modal closed, got %d open=%v", len(state.sync.conflicts), state.sync.conflictModal.open)
		}
		diskAfter, err := os.ReadFile(roadmapPath)
		if err != nil || !strings.Contains(string(diskAfter), "Remote workstation milestone v0.6.") {
			t.Fatalf("expected remote version written to roadmap.md, got %q err=%v", string(diskAfter), err)
		}
		snaps := state.persistence.snapshots.List(roadmapPath)
		if len(snaps) == 0 {
			t.Fatalf("expected SnapshotReasonBeforeRestore backup in %s, got 0", privDir)
		}
	})

	t.Run("Live_Workspace_Filesystem_Watcher_And_FullWorkspace_MCP_Gate", func(t *testing.T) {
		state, hs, driver, privDir := openV05HeadlessSession(t, 1280, 820)
		wsRoot := workspace.CleanResolvedPath(t.TempDir())
		targetPath := filepath.Join(wsRoot, "architecture.md")
		inactivePath := filepath.Join(wsRoot, "inactive-spec.md")
		if err := os.WriteFile(targetPath, []byte("# Architecture\n\nCore specification.\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(inactivePath, []byte("# Spec\n\nStatus: Draft\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		m5OpenWorkspace(t, driver, wsRoot)
		m5OpenFile(t, driver, targetPath)
		state.panes.Sidebar = true
		state.panes.Outline = true
		state.aiCtrl().selectRightPane("backlinks")
		assertV05LayoutClean(t, hs, driver, state, "watcher-initial")

		pumpWatcherTick := func() {
			t.Helper()
			if state.persistence.diskWatch.timer == nil {
				state.syncDiskWatch()
			}
			state.persistence.diskWatch.due = time.Now().Add(-10 * time.Millisecond)
			state.invalidator.Invalidate()
			_ = driver.Pump()
			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				state.invalidator.Invalidate()
				_ = driver.Pump()
				if state.persistence.diskWatch.treeScan.ready == nil {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			state.invalidator.Invalidate()
			_ = driver.Pump()
		}

		// Seed initial tree digest, then create a new file externally on disk WITHOUT calling state.refresh().
		pumpWatcherTick()
		extPath := filepath.Join(wsRoot, "external-agent-note.md")
		if err := os.WriteFile(extPath, []byte("# External Note\n\nLinks back to [Architecture](architecture.md) and [[architecture]].\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		pumpWatcherTick()
		// Wait briefly for async backlinks scan triggered by refreshBacklinks().
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			state.invalidator.Invalidate()
			_ = driver.Pump()
			if snapshotContainsText(hs, "external-agent-note") && len(state.panels.backlinks.data.rows) >= 1 {
				break
			}
			time.Sleep(15 * time.Millisecond)
		}
		if !snapshotContainsText(hs, "external-agent-note") {
			t.Fatalf("live filesystem watcher did not auto-add external-agent-note.md to sidebar")
		}
		if len(state.panels.backlinks.data.rows) < 1 {
			t.Fatalf("live filesystem watcher did not refresh backlinks for [[architecture]]")
		}

		// Delete external file on disk -> watcher automatically removes it from sidebar (< 2s).
		if err := os.Remove(extPath); err != nil {
			t.Fatal(err)
		}
		delDeadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(delDeadline) {
			state.invalidator.Invalidate()
			_ = driver.Pump()
			if !snapshotContainsText(hs, "external-agent-note") {
				break
			}
			time.Sleep(15 * time.Millisecond)
		}
		if snapshotContainsText(hs, "external-agent-note") {
			t.Fatalf("live filesystem watcher did not remove deleted external-agent-note.md from sidebar")
		}

		// Now test Full-Workspace MCP over real RunStdioBridge + loopback TCP + Bearer auth + UI write gate!
		state.mcpCoord().loadAIConfig()
		runtimePath := filepath.Join(privDir, "mcp-runtime.json")
		state.ai.config.ServerAllowWrite = false
		if err := state.mcpCoord().startServerForTest(0, runtimePath); err != nil {
			t.Fatal(err)
		}

		callBridge := func(reqObj map[string]any) map[string]any {
			t.Helper()
			raw, err := json.Marshal(reqObj)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			var out, errBuf bytes.Buffer
			done := make(chan error, 1)
			go func() {
				done <- mcpserver.RunStdioBridge(ctx, bytes.NewReader(append(raw, '\n')), &out, &errBuf, runtimePath)
			}()
			for {
				_ = driver.Pump()
				select {
				case err := <-done:
					if err != nil {
						t.Fatalf("RunStdioBridge error: %v stderr=%s", err, errBuf.String())
					}
					var resp map[string]any
					if uErr := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &resp); uErr != nil {
						t.Fatalf("unmarshal bridge response %q: %v", out.String(), uErr)
					}
					return resp
				case <-ctx.Done():
					t.Fatal("RunStdioBridge timed out")
				case <-time.After(5 * time.Millisecond):
				}
			}
		}

		// 1. Read inactive workspace file via read_workspace_file without switching active tab.
		readResp := callBridge(map[string]any{
			"jsonrpc": "2.0", "id": 10, "method": "tools/call",
			"params": map[string]any{"name": "read_workspace_file", "arguments": map[string]any{"path": "inactive-spec.md"}},
		})
		if !strings.Contains(fmt.Sprint(readResp["result"]), "Status: Draft") || state.session.Current().Path != targetPath {
			t.Fatalf("read_workspace_file unexpected response=%v active=%s", readResp, state.session.Current().Path)
		}
		var readTool struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		}
		resRaw, _ := json.Marshal(readResp["result"])
		_ = json.Unmarshal(resRaw, &readTool)
		var readDoc struct {
			Text     string `json:"text"`
			BaseHash string `json:"baseHash"`
		}
		if len(readTool.Content) > 0 {
			_ = json.Unmarshal([]byte(readTool.Content[0].Text), &readDoc)
		}
		draftStart := strings.Index(readDoc.Text, "Status: Draft")
		draftEnd := draftStart + len("Status: Draft")

		// 2. Reject path traversal outside workspace root.
		travResp := callBridge(map[string]any{
			"jsonrpc": "2.0", "id": 11, "method": "tools/call",
			"params": map[string]any{"name": "read_workspace_file", "arguments": map[string]any{"path": "../outside.md"}},
		})
		if !strings.Contains(fmt.Sprint(travResp["result"]), "isError:true") && !strings.Contains(fmt.Sprint(travResp), "true") {
			t.Fatalf("expected path traversal error, got %v", travResp)
		}

		// 3. Reject propose_workspace_edit when ServerAllowWrite == false.
		propArgs := map[string]any{
			"path":         "inactive-spec.md",
			"start":        draftStart,
			"end":          draftEnd,
			"baseHash":     readDoc.BaseHash,
			"originalText": "Status: Draft",
			"proposedText": "Status: Approved",
		}
		deniedResp := callBridge(map[string]any{
			"jsonrpc": "2.0", "id": 12, "method": "tools/call",
			"params": map[string]any{"name": "propose_workspace_edit", "arguments": propArgs},
		})
		if deniedResp["error"] == nil && !strings.Contains(fmt.Sprint(deniedResp["result"]), "write_disabled") && !strings.Contains(fmt.Sprint(deniedResp["result"]), "not available") {
			t.Fatalf("expected write-gated rejection when ServerAllowWrite=false, got %v", deniedResp)
		}

		// 4. Enable ServerAllowWrite via real click in MCP Settings (opt-in Labs.MCPServer), then propose_workspace_edit -> review & accept in headless UI!
		state.preferences.Labs.MCPServer = true
		clickID(t, driver, settingsToggleID)
		clickID(t, driver, settingsMCPID)
		assertV05LayoutClean(t, hs, driver, state, "mcp-settings-1280")
		clickID(t, driver, mcpAllowWriteID)
		clickID(t, driver, settingsBackID)
		if !state.ai.config.ServerAllowWrite {
			t.Fatal("clicking mcpAllowWriteID did not enable ServerAllowWrite")
		}
		// Headless mode intentionally suppresses implicit TCP auto-start; re-bind explicit test listener with write gate active.
		if state.mcp.runtime.Server == nil {
			if err := state.mcpCoord().startServerForTest(0, runtimePath); err != nil {
				t.Fatal(err)
			}
		}

		propResp := callBridge(map[string]any{
			"jsonrpc": "2.0", "id": 13, "method": "tools/call",
			"params": map[string]any{"name": "propose_workspace_edit", "arguments": propArgs},
		})
		if propResp["error"] != nil {
			t.Fatalf("propose_workspace_edit failed: %v", propResp["error"])
		}
		assertV05LayoutClean(t, hs, driver, state, "mcp-workspace-proposal-banner")
		proposal, review := state.aiCtrl().currentProposal()
		if proposal.Status != editproposal.StatusPending || state.session.Current().Path != inactivePath {
			t.Fatalf("expected active pending proposal on inactive-spec.md, got status=%v path=%s", proposal.Status, state.session.Current().Path)
		}
		clickID(t, driver, review.buttonID(proposalReplace))
		assertV05LayoutClean(t, hs, driver, state, "mcp-workspace-proposal-accepted")
		if !strings.Contains(state.session.Current().Text(), "Status: Approved") {
			t.Fatalf("accepted MCP workspace proposal did not update document: %q", state.session.Current().Text())
		}
	})
}

// TestV05HeadlessUIAndVisualAudit exercises all new UI, typography, math, diagram, template,
// search operator, sync conflict, and AI vault citation flows across 1280x820 and 740x500
// (Light & Dark), saving 2x HiDPI PNGs when MARKSTACK_V05_AUDIT_DIR is set.
func TestV05HeadlessUIAndVisualAudit(t *testing.T) {
	shotDir := os.Getenv("MARKSTACK_V05_AUDIT_DIR")
	if shotDir != "" {
		if err := os.MkdirAll(shotDir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Mock OpenAI SSE server capturing incoming prompts to verify BM25 vault grounding end-to-end!
	var promptMu sync.Mutex
	var lastPromptPayload string
	aiSSE := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		promptMu.Lock()
		lastPromptPayload = string(body)
		promptMu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		chunks := []string{
			`data: {"choices":[{"delta":{"content":"根据工作区加密文档，同步采用 **AES-256-GCM** 与 **Argon2id** 派生密钥，并按 SHA-256 内容寻址分块去重。"}}]}`,
			`data: [DONE]`,
		}
		for _, c := range chunks {
			_, _ = fmt.Fprintln(w, c)
			_, _ = fmt.Fprintln(w)
			if flusher != nil {
				flusher.Flush()
			}
		}
	}))
	defer aiSSE.Close()

	state, hs, driver, _ := openV05HeadlessSession(t, 1280, 820)
	state.aux.dailyNoteClock = time.Date(2026, 12, 5, 9, 30, 0, 0, time.Local)
	state.preferences.Language = "zh-CN"

	wsRoot := workspace.CleanResolvedPath(t.TempDir())
	for rel, content := range map[string]string{
		".markstack/templates/daily.md": "---\ntitle: \"{{title}}\"\ntags: [daily, journal]\n---\n\n# {{date}} ({{weekday}})\n\n- [ ] 晨间复盘\n",
		".markstack/templates/adr.md":   "---\ntitle: \"ADR: {{title}}\"\ntags: [architecture, adr]\n---\n\n# 架构决策记录 ({{date}})\n\n## 背景与决策\n\n采用本地优先 + 分块加密同步架构。\n",
		"notes/encryption-guide.md":     "---\ntitle: 加密同步白皮书\ntags: [architecture, security, e2ee]\n---\n\n# 端到端加密协议\n\n使用 Argon2id 密钥派生与 AES-256-GCM 认证加密保护每一个 SHA-256 内容分块。\n",
		"notes/editorial-showcase.md": strings.Join([]string{
			"---",
			"title: 墨栈排版与公式引擎审美实测",
			"tags: [architecture, typography, math]",
			"---",
			"",
			"# 墨栈出版级排版与科学计算",
			"",
			"正文支持 **系统无衬线**、**出版衬线（屏显宋体 / Georgia）** 与 **等宽打字机** 三档切换，兼顾沉浸式长文阅读与技术规格写作。行内数学如 $\\hat{f}(\\xi) \\in \\mathbb{R}^n$、组合数 $\\binom{n}{k}$ 与三次根式 $\\sqrt[3]{x^2 + 1}$ 自动应用斜体变量与运算符间距：",
			"",
			"$$",
			"\\begin{aligned}",
			"\\mathcal{L}(\\theta) &= \\operatorname{argmin}_{\\theta \\in \\mathbb{R}^d} \\sum_{i=1}^{n} \\|y_i - \\vec{w}^\\top x_i\\|_2^2 \\\\",
			"f(x) &= \\begin{cases} x^2 + \\bar{\\mu}, & x \\ge 0 \\\\ -\\tilde{\\lambda} x, & x < 0 \\end{cases}",
			"\\end{aligned}",
			"$$",
			"",
			"```mermaid",
			"flowchart LR",
			"    A[本地 Markdown 原文] --> B{SHA-256 分块}",
			"    B -->|未变更| C[零上传跳过]",
			"    B -->|新增分块| D[AES-256-GCM 密文上传]",
			"```",
			"",
		}, "\n"),
	} {
		full := filepath.Join(wsRoot, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	capture := func(name string, width, height int, dark bool) {
		t.Helper()
		if err := hs.Resize(width, height); err != nil {
			t.Fatal(err)
		}
		state.dark = dark
		state.preferences.Dark = dark
		assertV05LayoutClean(t, hs, driver, state, fmt.Sprintf("%s@%dx%d", name, width, height))
		if shotDir != "" {
			if err := hs.Screenshot(filepath.Join(shotDir, name+".png")); err != nil {
				t.Fatal(err)
			}
		}
	}

	// 1. Single-File Zen Launch (no workspace bound yet -> sidebar=false, outline=false, HideFormatBar=true)
	showcasePath := filepath.Join(wsRoot, "notes", "editorial-showcase.md")
	m5OpenFile(t, driver, showcasePath)
	state.panes.Sidebar = false
	state.panes.Outline = false
	state.preferences.HideFormatBar = true
	state.cmdReg().setViewMode(renderedMode)
	capture("01-zen-editorial-math-mermaid-light", 1280, 820, false)
	capture("02-zen-editorial-math-mermaid-dark", 1280, 820, true)
	assertV05LayoutClean(t, hs, driver, state, "zen-min-740x500")
	if snapshotContainsText(hs, "不支持的公式") || snapshotContainsText(hs, "不支持的图表") {
		t.Fatalf("unexpected fallback placeholder in editorial showcase snapshot")
	}
	if !snapshotContainsText(hs, "#architecture") || !snapshotContainsText(hs, "#typography") {
		t.Fatalf("expected Frontmatter #tag pills rendered in snapshot")
	}

	// 2. Warm Paper ("soft"), Parchment & Academic Themes in Rendered & Read Modes
	m5OpenWorkspace(t, driver, wsRoot)
	m5OpenFile(t, driver, showcasePath)
	state.panes.Sidebar = true
	state.preferences.ReadingTheme = "soft"
	state.cmdReg().setViewMode(renderedMode)
	capture("03-soft-paper-serif-workspace-light", 1280, 820, false)
	if err := hs.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	assertV05LayoutClean(t, hs, driver, state, "soft-paper-min-740x500")

	state.preferences.ReadingTheme = "parchment"
	state.cmdReg().setViewMode(readMode)
	capture("04-parchment-readmode-light", 1280, 820, false)
	state.preferences.ReadingTheme = "standard"
	state.cmdReg().setViewMode(renderedMode)

	// 3. BodyFont Switching (Sans -> Serif -> Mono) via Real Settings Clicks + HTML Export Font Check
	clickID(t, driver, settingsToggleID)
	clickID(t, driver, settingsWritingID)
	scrollToAIMCPControl(t, driver, bodyFontSerifID, 72)
	clickID(t, driver, bodyFontSerifID)
	if state.preferences.BodyFont != "serif" {
		t.Fatalf("expected BodyFont=serif, got %q", state.preferences.BodyFont)
	}
	capture("05-settings-writing-serif-light", 1280, 820, false)
	assertV05LayoutClean(t, hs, driver, state, "settings-writing-min-740")
	if htmlOut, err := exporthtml.RenderMarkdownWithOptions([]byte("Hello"), nil, exporthtml.Options{BodyFont: state.preferences.BodyFont}); err != nil || !strings.Contains(string(htmlOut), "Songti SC") {
		t.Fatalf("HTML export did not apply serif font stack: err=%v", err)
	}
	scrollToAIMCPControl(t, driver, bodyFontMonoID, 72)
	clickID(t, driver, bodyFontMonoID)
	if state.preferences.BodyFont != "mono" {
		t.Fatalf("expected BodyFont=mono, got %q", state.preferences.BodyFont)
	}
	clickID(t, driver, settingsBackID)
	capture("06-editor-mono-font-light", 1280, 820, false)
	state.preferences.BodyFont = "serif"

	// 4. Welcome Guide in Chinese & English (clean baseline: no unsaved dot, no save prompt on close, no version suffix, no duplicate tabs)
	state.openWelcomeGuide()
	tabsAfterFirstWelcome := len(state.session.Tabs)
	if state.session.Current().Dirty() {
		t.Fatal("untouched Welcome Guide must not be marked Dirty()")
	}
	if strings.Contains(state.session.Current().Text(), "v0.") {
		t.Fatal("Welcome Guide must not contain hardcoded version strings")
	}
	state.openWelcomeGuide()
	if len(state.session.Tabs) != tabsAfterFirstWelcome {
		t.Fatalf("clicking Welcome Guide twice spawned duplicate tab: got %d want %d", len(state.session.Tabs), tabsAfterFirstWelcome)
	}
	capture("07-welcome-guide-zh-light", 1280, 820, false)
	if snapshotContainsText(hs, "不支持的公式") || snapshotContainsText(hs, "不支持的图表") || snapshotContainsText(hs, "未保存") {
		t.Fatalf("Chinese welcome guide contains unsupported fallback or unsaved indicator")
	}
	capture("07b-welcome-guide-zh-min740", 740, 500, false)
	state.preferences.Language = "en"
	state.openWelcomeGuide()
	assertV05LayoutClean(t, hs, driver, state, "welcome-guide-en-1280")
	if snapshotContainsText(hs, "[Unsupported") || state.session.Current().Dirty() {
		t.Fatalf("English welcome guide dirty or contains unsupported fallback")
	}
	// Closing untouched Welcome Guide must close immediately WITHOUT prompting "Save changes?"!
	if !state.session.RequestClose(state.session.Active) || state.session.Pending() != nil {
		t.Fatalf("closing untouched Welcome Guide unexpectedly prompted to save: pending=%+v", state.session.Pending())
	}
	state.preferences.Language = "zh-CN"

	// 5. Daily Notes via Primary+Alt+Y & Custom Workspace Template via Command Palette (Primary+Shift+P)
	if err := hs.Resize(1280, 820); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(keymap.Primary|gfx.ModifierAlt, 'y'); err != nil {
		t.Fatal(err)
	}
	capture("08-daily-note-shortcut-light", 1280, 820, false)
	if cur := state.session.Current(); cur == nil || !strings.HasSuffix(filepath.ToSlash(cur.Path), "daily/2026-12-05.md") || !strings.Contains(cur.Text(), "2026-12-05") {
		t.Fatalf("Primary+Alt+Y did not open expanded daily/2026-12-05.md: %+v", state.session.Current())
	}

	if _, err := driver.ShortcutChord(keymap.Primary|gfx.ModifierShift, 'p'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("adr"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	capture("09-custom-template-adr-light", 1280, 820, false)
	if cur := state.session.Current(); cur == nil || !strings.Contains(cur.Text(), "架构决策记录 (2026-12-05)") {
		t.Fatalf("Command Palette custom template adr did not expand variables: %q", state.session.Current().Text())
	}
	// Discard untitled template tab cleanly before navigation tests.
	_ = state.session.Save(state.session.Active, filepath.Join(wsRoot, "notes", "adr-saved.md"))
	state.toast = toastState{}

	// 6. Workspace Search Operators (tag:security path:notes) via Real Sidebar Search UI
	clickID(t, driver, workspaceOpenID)
	if err := driver.Type("tag:security path:notes 密钥"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	awaitWorkspaceSearch(t, driver, state)
	capture("10-workspace-search-operators-light", 1280, 820, false)
	if len(state.workspaceSearch.results) != 1 || !strings.HasSuffix(filepath.ToSlash(state.workspaceSearch.results[0].Path), "notes/encryption-guide.md") {
		t.Fatalf("expected 1 filtered hit (encryption-guide.md), got %+v", state.workspaceSearch.results)
	}
	clickID(t, driver, workspaceResultRows.At(0))
	assertV05LayoutClean(t, hs, driver, state, "after-search-result-open")
	state.closeWorkspaceSearch()

	// 7. Sync Conflict Row & Visual Diff Merge Modal (Light & Dark, 1280x820 & 740x500)
	state.sync.cfg.Provider = syncbackup.ProviderS3
	state.sync.cfg.DeviceName = "MacBook-Pro"
	state.sync.cfg.LastSyncStatus = "已完成增量同步（跳过 21 个未变更分块）"
	state.sync.appendSyncConflicts([]syncbackup.ConflictRecord{
		{
			ArchivePath:  "workspace/notes/encryption-guide.md",
			WorkspaceRel: "notes/encryption-guide.md",
			ConflictRel:  "notes/encryption-guide (conflict 2026-12-05 Workstation).md",
			RemoteDevice: "Linux-Workstation",
			LocalBytes:   []byte("# 端到端加密协议\n\n使用 Argon2id (64 MiB) 派生密钥。\n保留本机离线修订说明。\n"),
			RemoteBytes:  []byte("# 端到端加密协议\n\n使用 Argon2id (128 MiB) 派生主密钥。\n新增 SHA-256 增量分块清单说明。\n"),
		},
	})
	clickID(t, driver, settingsToggleID)
	clickID(t, driver, settingsSyncID)
	state.settings.scroll = 320
	capture("11-sync-settings-conflict-row-light", 1280, 820, false)
	clickID(t, driver, syncConflictOpenID)
	capture("12-sync-conflict-modal-light", 1280, 820, false)
	capture("13-sync-conflict-modal-dark", 1280, 820, true)
	capture("14-sync-conflict-modal-min740-light", 740, 500, false)
	clickID(t, driver, syncConflictCloseID)
	state.sync.conflicts = nil

	// 8. End-to-End AI Chat with BM25 Vault Grounding + Clickable [[Note]] Citation Chips
	if err := hs.Resize(1280, 820); err != nil {
		t.Fatal(err)
	}
	m5OpenFile(t, driver, showcasePath)
	state.ai.config = aiclient.Config{
		Provider: "openai",
		BaseURL:  aiSSE.URL,
		APIKey:   "sk-test-local",
		Model:    "gpt-5.4",
	}

	state.panes.Outline = true
	state.aiCtrl().selectRightPane("ai")
	assertV05LayoutClean(t, hs, driver, state, "ai-chat-open")
	clickID(t, driver, aiChatInputID)
	if err := driver.Type("加密同步是如何派生密钥的？"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, aiChatSendID)
	pumpAIUntil(t, driver, func() bool {
		preview := state.aiChat.context
		return preview != nil && !preview.loading && preview.presented
	})
	preview := state.aiChat.context
	hasGrounding := false
	for _, item := range preview.items {
		if item.kind == "automatic" && item.relative == "notes/encryption-guide.md" && !item.excluded && item.text != "" {
			hasGrounding = true
		}
	}
	if preview.errText != "" || !hasGrounding {
		t.Fatalf("BM25 grounding was not ready in the visible reference snapshot: error=%q encryption-guide=%v", preview.errText, hasGrounding)
	}
	clickID(t, driver, aiChatSendID)
	pumpAIUntil(t, driver, func() bool {
		return state.aiChat.cancel == nil && len(state.aiChat.messages) >= 2 && !state.aiChat.messages[len(state.aiChat.messages)-1].streaming
	})
	promptMu.Lock()
	capturedPayload := lastPromptPayload
	promptMu.Unlock()
	if !strings.Contains(capturedPayload, "MS_CHAT_REF_") || !strings.Contains(capturedPayload, "encryption-guide.md") {
		t.Fatalf("AI HTTP request did not include BM25 retrieved encryption-guide.md inside MS_CHAT_REF_ markers; payload=%q msgs=%+v", capturedPayload, state.aiChat.messages)
	}

	capture("15-ai-chat-vault-citations-light", 1280, 820, false)
	capture("16-ai-chat-vault-citations-dark", 1280, 820, true)
	capture("17-ai-chat-vault-citations-min740", 740, 500, false)

	// Click [[encryption-guide]] citation chip in the 1280x820 right pane to verify navigation!
	if err := hs.Resize(1280, 820); err != nil {
		t.Fatal(err)
	}
	state.dark = false
	state.preferences.Dark = false
	assertV05LayoutClean(t, hs, driver, state, "ai-chat-before-citation-click")
	clickID(t, driver, aiChatCitationIDs.At(1*8+0))
	assertV05LayoutClean(t, hs, driver, state, "ai-chat-after-citation-click")
	if cur := state.session.Current(); cur == nil || !strings.HasSuffix(filepath.ToSlash(cur.Path), "notes/encryption-guide.md") {
		t.Fatalf("clicking [[encryption-guide]] citation chip did not navigate to encryption-guide.md, got %+v", state.session.Current())
	}

	// 9. Settings -> About ("开源与反馈" 2x2 Brand Icon Card Grid: GitHub / MarkStack / Bug / Viva)
	clickID(t, driver, settingsToggleID)
	clickID(t, driver, settingsAboutID)
	scrollSettings(t, driver, 1000)
	capture("18-settings-about-icons-light", 1280, 820, false)
	capture("19-settings-about-icons-dark", 1280, 820, true)
	capture("20-settings-about-icons-min740", 740, 500, false)
	if err := hs.Resize(1280, 820); err != nil {
		t.Fatal(err)
	}
	state.dark = false
	state.preferences.Dark = false
	scrollSettings(t, driver, 1000)
	clickID(t, driver, projectRepoID)
	if url, ok := driver.LastOpenedURL(); !ok || url != projectURL {
		t.Fatalf("expected projectRepoID to open %q, got %q (%v)", projectURL, url, ok)
	}
	clickID(t, driver, projectVivaID)
	if url, ok := driver.LastOpenedURL(); !ok || url != "https://github.com/vivaui/viva" {
		t.Fatalf("expected projectVivaID to open Viva repo, got %q (%v)", url, ok)
	}
}

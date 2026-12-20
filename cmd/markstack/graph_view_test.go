//go:build vivahead

package main

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"markstack/internal/workspace"
)

func TestH63GraphViewAsyncPanelScanAndCancel(t *testing.T) {
	root1 := canonicalTestDir(t)
	root2 := canonicalTestDir(t)

	for name, body := range map[string]string{
		"hub.md":   "---\ntags: [core]\n---\n# Hub\n\nLinks [[alpha]] and [[beta]].\n",
		"alpha.md": "# Alpha\n\nBack to [[hub]].\n",
		"beta.md":  "# Beta\n",
	} {
		if err := os.WriteFile(filepath.Join(root1, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range map[string]string{
		"other.md": "# Other Vault\n",
	} {
		if err := os.WriteFile(filepath.Join(root2, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.preferences.Labs.Graph = true
	m5OpenWorkspace(t, driver, root1)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// Verify graphNodeRadius lookup table matches math.Sqrt formula across all degrees.
	for deg := -2; deg <= 40; deg++ {
		want := float32(5.2) + min(float32(6.8), float32(math.Sqrt(float64(max(0, deg))))*1.75)
		got := graphNodeRadius(deg)
		if math.Abs(float64(got-want)) > 1e-4 {
			t.Fatalf("graphNodeRadius(%d) = %v, want %v", deg, got, want)
		}
	}

	// 1. openVaultGraphModal() returns immediately with async scan in flight (zero sync BuildVaultGraph on UI thread).
	state.openVaultGraphModal()
	if !state.panels.vaultGraph.open {
		t.Fatal("expected vaultGraph modal open immediately")
	}
	if !state.panels.vaultGraph.globalLoading {
		t.Fatal("expected openVaultGraphModal to launch async globalScan (globalLoading=true)")
	}
	if len(state.panels.vaultGraph.globalGraph.Nodes) != 0 {
		t.Fatalf("expected 0 synchronously populated nodes before async drain, got %d", len(state.panels.vaultGraph.globalGraph.Nodes))
	}

	// Render frame while loading and wait for async scan to deliver nodes cleanly.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		state.panels.drainVaultGraph()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if !state.panels.vaultGraph.globalLoading && len(state.panels.vaultGraph.globalGraph.Nodes) == 3 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if state.panels.vaultGraph.globalLoading || len(state.panels.vaultGraph.globalGraph.Nodes) != 3 {
		t.Fatalf("async global graph did not finish cleanly: loading=%v nodes=%d",
			state.panels.vaultGraph.globalLoading, len(state.panels.vaultGraph.globalGraph.Nodes))
	}

	// 2. Local graph uses async panelScan as well.
	state.openFile(filepath.Join(root1, "hub.md"))
	state.panels.vaultGraph.localMode = true
	state.panels.vaultGraph.localAttempted = false
	state.syncLocalGraph()
	if !state.panels.vaultGraph.localLoading {
		t.Fatal("expected syncLocalGraph to launch async localScan (localLoading=true)")
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		state.panels.drainVaultGraph()
		if !state.panels.vaultGraph.localLoading && len(state.panels.vaultGraph.localGraph.Nodes) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if state.panels.vaultGraph.localLoading || len(state.panels.vaultGraph.localGraph.Nodes) == 0 {
		t.Fatalf("async local graph did not finish cleanly: loading=%v nodes=%d",
			state.panels.vaultGraph.localLoading, len(state.panels.vaultGraph.localGraph.Nodes))
	}

	// 3. Switching workspace cancels prior global scan and rebuilds for new root.
	m5OpenWorkspace(t, driver, root2)
	state.rebuildGlobalGraph()
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		state.panels.drainVaultGraph()
		if !state.panels.vaultGraph.globalLoading && len(state.panels.vaultGraph.globalGraph.Nodes) == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(state.panels.vaultGraph.globalGraph.Nodes) != 1 || state.panels.vaultGraph.globalRoot != root2 {
		t.Fatalf("workspace switch did not rebuild graph for root2: root=%q nodes=%d",
			state.panels.vaultGraph.globalRoot, len(state.panels.vaultGraph.globalGraph.Nodes))
	}

	// 4. Closing modal cancels in-flight global scan; shutdownBackground cancels all graph scans without race.
	state.rebuildGlobalGraph()
	state.closeVaultGraphModal()
	if state.panels.vaultGraph.open || state.panels.vaultGraph.globalLoading || state.panels.vaultGraph.globalScan.cancel != nil {
		t.Fatalf("closeVaultGraphModal failed to cancel in-flight scan: open=%v loading=%v cancel=%v",
			state.panels.vaultGraph.open, state.panels.vaultGraph.globalLoading, state.panels.vaultGraph.globalScan.cancel != nil)
	}

	state.openVaultGraphModal()
	state.panels.vaultGraph.localAttempted = false
	state.syncLocalGraph()
	state.shutdownBackground()
	if state.panels.vaultGraph.globalLoading || state.panels.vaultGraph.localLoading ||
		state.panels.vaultGraph.globalScan.cancel != nil || state.panels.vaultGraph.localScan.cancel != nil {
		t.Fatalf("shutdownBackground did not stop active graph scans: globalLoading=%v localLoading=%v",
			state.panels.vaultGraph.globalLoading, state.panels.vaultGraph.localLoading)
	}

	// Keep workspace import verified if snapshot ready path is active.
	_ = workspace.VaultGraph{}
}

package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBuildVaultGraphGlobalAndLocalNeighborhood(t *testing.T) {
	root := t.TempDir()
	for name, body := range map[string]string{
		"hub.md":    "---\ntags: [core]\n---\n# Hub\n\nLinks [[alpha]] and [Beta](beta.md).\n",
		"alpha.md":  "# Alpha\n\nLinks [[leaf]].\n",
		"beta.md":   "---\ntags: [core]\n---\n# Beta\n",
		"leaf.md":   "# Leaf\n",
		"island.md": "# Island Orphan\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	global, err := BuildVaultGraph(root, filepath.Join(root, "hub.md"), 0, true)
	if err != nil {
		t.Fatalf("BuildVaultGraph(global): %v", err)
	}
	if len(global.Nodes) != 6 || global.OrphanCount != 1 {
		t.Fatalf("expected 5 notes + 1 #core tag and 1 orphan, got nodes=%d orphans=%d (%+v)", len(global.Nodes), global.OrphanCount, global.Nodes)
	}

	local1Hop, err := BuildVaultGraph(root, filepath.Join(root, "hub.md"), 1, false)
	if err != nil {
		t.Fatalf("BuildVaultGraph(local 1-hop): %v", err)
	}
	if len(local1Hop.Nodes) != 3 {
		t.Fatalf("expected hub + alpha + beta in 1-hop neighborhood, got %d (%+v)", len(local1Hop.Nodes), local1Hop.Nodes)
	}
}

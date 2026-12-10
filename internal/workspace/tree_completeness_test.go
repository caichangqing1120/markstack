package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTreeScanMarksCompleteAndUnloadedFolders(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"empty", "nested", "nested/child"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "nested", "child", "note.md"), []byte("# Note"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, limit := range []int{100, 1} {
		nodes, truncated, err := ScanWithLimit(root, limit)
		if err != nil {
			t.Fatal(err)
		}
		for _, node := range nodes {
			if node.Dir && node.ChildrenComplete == truncated {
				t.Fatalf("limit=%d directory=%s complete=%v truncated=%v", limit, node.Name, node.ChildrenComplete, truncated)
			}
		}
	}
}

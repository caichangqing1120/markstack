package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestScanSkipsHeavyBuildAndDependencyDirs(t *testing.T) {
	root := t.TempDir()
	skipped := []string{
		filepath.Join(root, "node_modules", "pkg", "readme.md"),
		filepath.Join(root, "vendor", "mod", "doc.md"),
		filepath.Join(root, "dist", "bundle.js"),
		filepath.Join(root, "build", "output.md"),
		filepath.Join(root, "target", "artifact.txt"),
		filepath.Join(root, "coverage", "report.html"),
		filepath.Join(root, "out", "gen.md"),
		filepath.Join(root, "__pycache__", "cache.py"),
	}
	kept := []string{
		filepath.Join(root, "notes", "keep.md"),
		filepath.Join(root, "root.md"),
	}
	for _, p := range append(skipped, kept...) {
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("ok"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	nodes, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	got := make(map[string]bool, len(nodes))
	for _, n := range nodes {
		got[n.Name] = true
	}
	if len(nodes) != 3 || !got["notes"] || !got["keep.md"] || !got["root.md"] {
		t.Fatalf("unexpected scanned nodes: %+v", nodes)
	}

	// Explicitly opening a folder named "build" as the root must still scan inside it.
	buildNodes, err := Scan(filepath.Join(root, "build"))
	if err != nil {
		t.Fatal(err)
	}
	if len(buildNodes) != 1 || buildNodes[0].Name != "output.md" {
		t.Fatalf("explicit root named build failed: %+v", buildNodes)
	}
}

func TestScanWithLimitCapsNodesAndPreservesTopLevelEntries(t *testing.T) {
	root := t.TempDir()
	hugeDir := filepath.Join(root, "aaa-huge")
	if err := os.MkdirAll(hugeDir, 0755); err != nil {
		t.Fatal(err)
	}
	for i := range 30 {
		if err := os.WriteFile(filepath.Join(hugeDir, fmt.Sprintf("f%02d.md", i)), []byte("# hi"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	siblingDir := filepath.Join(root, "zzz-vault")
	if err := os.MkdirAll(siblingDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(siblingDir, "deep.md"), []byte("# deep"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "top.md"), []byte("# top"), 0644); err != nil {
		t.Fatal(err)
	}

	nodes, truncated, err := ScanWithLimit(root, 10)
	if err != nil {
		t.Fatal(err)
	}
	if !truncated {
		t.Fatal("expected truncated=true when directory exceeds limit")
	}
	if len(nodes) > 13 {
		t.Fatalf("expected bounded node slice (<=13 with top-level entries), got %d", len(nodes))
	}
	topSeen := map[string]bool{}
	for _, n := range nodes {
		if n.Depth == 1 {
			topSeen[n.Name] = true
		}
		if n.Name == "deep.md" {
			t.Fatal("should not recurse into sibling directory after truncation limit is hit")
		}
	}
	for _, want := range []string{"aaa-huge", "zzz-vault", "top.md"} {
		if !topSeen[want] {
			t.Fatalf("top-level entry %q lost after truncation (seen=%v)", want, topSeen)
		}
	}
}

func TestScanSkipsUnreadableNestedDir(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("POSIX permission test skipped on Windows/root")
	}
	root := t.TempDir()
	locked := filepath.Join(root, "locked")
	if err := os.MkdirAll(locked, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(locked, "secret.md"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "keep.md"), []byte("ok"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0755) })

	nodes, err := Scan(root)
	if err != nil {
		t.Fatalf("Scan failed on unreadable nested subdir: %v", err)
	}
	foundKeep := false
	for _, n := range nodes {
		if n.Name == "keep.md" {
			foundKeep = true
		}
		if n.Name == "secret.md" {
			t.Fatal("should not read inside unreadable subdir")
		}
	}
	if !foundKeep {
		t.Fatalf("missing sibling keep.md: %+v", nodes)
	}
}

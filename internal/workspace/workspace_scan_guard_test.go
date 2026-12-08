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

func TestScanWithLimitBFSFairnessPreservesSiblingSubtreesAndPreOrderDFS(t *testing.T) {
	root := t.TempDir()
	// Create an early alphabetical deep Maven-like tree (>200 nodes across depths 2-8).
	for g := range 3 {
		for a := range 3 {
			for v := range 3 {
				deepDir := filepath.Join(
					root,
					"aaa-maven",
					fmt.Sprintf("group-%d", g),
					fmt.Sprintf("artifact-%d", a),
					fmt.Sprintf("v%d", v),
					"sub1",
					"sub2",
				)
				if err := os.MkdirAll(deepDir, 0755); err != nil {
					t.Fatal(err)
				}
				for f := range 4 {
					p := filepath.Join(deepDir, fmt.Sprintf("doc%d.md", f))
					if err := os.WriteFile(p, []byte("# maven"), 0644); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
	}
	mustWrite := func(rel string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("# note"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(filepath.Join("chatgpt", "summary.md"))
	mustWrite(filepath.Join("Desktop", "todo.md"))
	mustWrite(filepath.Join("Documents", "work", "note.md"))

	nodes, truncated, err := ScanWithLimit(root, 60)
	if err != nil {
		t.Fatal(err)
	}
	if !truncated {
		t.Fatal("expected truncated=true when deep tree exceeds limit=60")
	}
	if len(nodes) > 60 {
		t.Fatalf("expected len(nodes) <= 60, got %d", len(nodes))
	}
	seenRel := make(map[string]int, len(nodes))
	evalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	var stack []Node
	for i, n := range nodes {
		rel, err := filepath.Rel(evalRoot, n.Path)
		if err != nil {
			t.Fatal(err)
		}
		seenRel[filepath.ToSlash(rel)] = i
		// Verify strict pre-order DFS tree structure: every node with Depth > 1 must sit directly under its parent directory.
		for len(stack) > 0 && stack[len(stack)-1].Depth >= n.Depth {
			stack = stack[:len(stack)-1]
		}
		if n.Depth == 1 {
			if filepath.Dir(n.Path) != evalRoot {
				t.Fatalf("depth-1 node %q parent != root %q", n.Path, evalRoot)
			}
		} else {
			if len(stack) == 0 || !stack[len(stack)-1].Dir || filepath.Dir(n.Path) != stack[len(stack)-1].Path {
				t.Fatalf("pre-order DFS invariant violated at index %d: node=%+v stack=%+v", i, n, stack)
			}
		}
		if n.Dir {
			stack = append(stack, n)
		}
	}
	for _, want := range []string{"chatgpt/summary.md", "Desktop/todo.md", "Documents/work/note.md"} {
		if _, ok := seenRel[want]; !ok {
			t.Fatalf("BFS fairness failed: missing %q in limited scan (got %d nodes)", want, len(nodes))
		}
	}

	// Also verify ScanSubtree expands an arbitrary subdirectory starting at requested childDepth.
	docsPath := filepath.Join(evalRoot, "Documents")
	sub, err := ScanSubtree(docsPath, 2, 100)
	if err != nil {
		t.Fatalf("ScanSubtree failed: %v", err)
	}
	if len(sub) != 2 || sub[0].Name != "work" || sub[0].Depth != 2 || !sub[0].Dir || sub[1].Name != "note.md" || sub[1].Depth != 3 {
		t.Fatalf("unexpected ScanSubtree output: %+v", sub)
	}
}

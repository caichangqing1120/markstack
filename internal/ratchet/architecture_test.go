package ratchet

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestH97NewInternalPackagesZeroGUIDependenciesAndRatchetMetrics(t *testing.T) {
	root := repoRootForTest(t)
	packages := []string{
		"internal/mediadecode", "internal/chromestate", "internal/i18n", "internal/docfind",
		"internal/mcpbridge", "internal/updatecoord", "internal/viewportmotion",
		"internal/assetledger", "internal/reviewmatch", "internal/docir",
		"internal/markdownview", "internal/markdownedit", "internal/markdownedit/command",
		"internal/markdownmedia", "internal/richedit/command", "internal/imagecodec",
		"internal/editorcore", "internal/editing", "internal/editproposal", "internal/historydiff",
		"internal/workspace", "internal/lru", "internal/syncbackup", "internal/imagehost", "internal/secrets",
	}
	forbidden := []string{
		"markstack/cmd/markstack",
		"github.com/vivaui/viva/gfx",
		"github.com/vivaui/viva/ui",
		"github.com/vivaui/viva/app",
		"github.com/vivaui/viva/text",
	}
	// Ask Go for the union of the dependency trees in a single invocation.
	args := []string{"list", "-deps"}
	for _, pkg := range packages {
		args = append(args, "./"+pkg)
	}
	cmd := exec.Command("go", args...)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps: %v: %s", err, out)
	}
	for _, dep := range strings.Fields(string(out)) {
		for _, banned := range forbidden {
			if dep == banned || strings.HasPrefix(dep, banned+"/") {
				t.Fatalf("GUI-free domains have a forbidden transitive dependency on %s", dep)
			}
		}
	}
	// Every internal domain package must stay free of cmd/markstack and the
	// GUI toolkit, not only the packages introduced by Wave G.
	internalRoot := filepath.Join(root, "internal")
	err = filepath.WalkDir(internalRoot, func(current string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			name := entry.Name()
			if current != internalRoot && (strings.HasPrefix(name, ".") || name == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			return nil
		}
		rel, relErr := filepath.Rel(root, current)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)
		if strings.HasPrefix(rel, "internal/icons/") {
			return nil
		}
		file, parseErr := parser.ParseFile(token.NewFileSet(), current, nil, parser.ImportsOnly)
		if parseErr != nil {
			t.Fatalf("parse %s: %v", rel, parseErr)
		}
		for _, spec := range file.Imports {
			importPath, unquoteErr := strconv.Unquote(spec.Path.Value)
			if unquoteErr != nil {
				t.Fatalf("import path in %s: %v", rel, unquoteErr)
			}
			for _, banned := range forbidden {
				if importPath == banned || strings.HasPrefix(importPath, banned+"/") {
					t.Fatalf("%s imports forbidden package %s", rel, importPath)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Use the same ceilings as the shell gate. An absent or zero limit would
	// silently disable that check in the generic fixture-friendly analyzer.
	limits, err := LoadLimits(filepath.Join(root, "scripts", "ratchet.json"))
	if err != nil {
		t.Fatal(err)
	}
	if limits.MaxModelFields <= 0 || limits.MaxModelMethods <= 0 || limits.MaxTotalModelRoutines <= 0 ||
		limits.MaxFlattenedFields <= 0 || limits.MaxFileLines <= 0 || limits.MaxTestFileLines <= 0 ||
		limits.MaxCmdFiles <= 0 || limits.MaxCmdTotalLines <= 0 || limits.MaxNewFileLines <= 0 ||
		limits.MaxNewTestFileLines <= 0 || strings.TrimSpace(limits.NewFileBaseCommit) == "" {
		t.Fatal("repository ratchet requires positive limits and a new-file baseline")
	}
	opts := DefaultOptions()
	report, prod, tests, err := AnalyzeRepo(root, filepath.Join(root, "cmd", "markstack"), opts)
	if err != nil {
		t.Fatal(err)
	}
	if failures := CheckRepoLimits(root, report, prod, tests, limits, opts); len(failures) > 0 {
		t.Fatal(strings.Join(failures, "\n"))
	}
}

func BenchmarkRatchetAnalyzeFullRepo(b *testing.B) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		b.Fatal(err)
	}
	cmdDir := filepath.Join(root, "cmd", "markstack")
	limits, err := LoadLimits(filepath.Join(root, "scripts", "ratchet.json"))
	if err != nil {
		b.Fatalf("load authoritative ratchet limits: %v", err)
	}
	opts := DefaultOptions()
	opts.BaselineNewFileMax = limits.MaxNewFileLines
	opts.BaselineNewTestFileMax = limits.MaxNewTestFileLines
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		report, prod, test, err := AnalyzeRepo(root, cmdDir, opts)
		if err != nil {
			b.Fatal(err)
		}
		if failures := CheckRepoLimits(root, report, prod, test, limits, opts); len(failures) > 0 {
			b.Fatalf("ratchet gate failed: %v", failures)
		}
	}
}

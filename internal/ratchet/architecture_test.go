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
	}
	forbidden := []string{
		"markstack/cmd/markstack",
		"github.com/vivaui/viva/gfx",
		"github.com/vivaui/viva/ui",
		"github.com/vivaui/viva/app",
		"github.com/vivaui/viva/text",
	}
	for _, pkg := range packages {
		cmd := exec.Command("go", "list", "-deps", "./"+pkg)
		cmd.Dir = root
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("go list -deps %s: %v", pkg, err)
		}
		for _, line := range strings.Split(string(out), "\n") {
			line = strings.TrimSpace(line)
			for _, banned := range forbidden {
				if line == banned || strings.HasPrefix(line, banned+"/") {
					t.Fatalf("%s depends on forbidden package %s", pkg, line)
				}
			}
		}
	}
	// Every internal domain package must stay free of cmd/markstack and the
	// GUI toolkit, not only the packages introduced by Wave G.
	internalRoot := filepath.Join(root, "internal")
	err := filepath.WalkDir(internalRoot, func(current string, entry fs.DirEntry, walkErr error) error {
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
	report, _, _, err := AnalyzeRepo(root, filepath.Join(root, "cmd", "markstack"), DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if report.ModelFields > 90 || report.ModelMethods > 660 || report.TotalModelRoutines > 980 || report.FlattenedFields > 240 {
		t.Fatalf("AST ratchet target exceeded: fields=%d methods=%d routines=%d flattened=%d",
			report.ModelFields, report.ModelMethods, report.TotalModelRoutines, report.FlattenedFields)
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

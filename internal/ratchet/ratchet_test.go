package ratchet

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func writeFixtureFile(t *testing.T, dir, name, content string) {
	t.Helper()
	target := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestH26ASTRatchetFixtures(t *testing.T) {
	t.Run("named-fields-methods-freefuncs-and-cross-platform-build-tags", func(t *testing.T) {
		dir := t.TempDir()
		writeFixtureFile(t, dir, "main.go", `package main

type model struct {
	a, b int       // 2 named fields in one declaration
	name string    // 1 named field
	sub  ownedSub  // 1 owned subsystem (value)
	ptr  *ownedPtr // 1 owned subsystem (pointer)
	dup1 dupSub    // duplicate instance #1
	dup2 dupSub    // duplicate instance #2
	assoc externalAssoc // non-owned associated struct: must NOT be flattened
	slice []ownedSub    // slice of owned struct: must NOT be flattened
}

type externalAssoc struct {
	x, y, z int
}

func (m *model) ptrMethod() {}
func (m model) valMethod()  {}

func helperWithModel(state *model) {}
func helperTwoModels(a, b *model)  {}
func helperVariadic(states ...*model) {}

// Closures, map[*model]bool cycle guards, and non-*model controllers are intentionally excluded.
func standaloneController(x int) func(*model) {
	return func(m *model) { _ = m }
}

func visitedGuard(seen map[*model]bool) bool { return len(seen) > 0 }

func (e *externalAssoc) otherMethod(m *model) {}
`)
		// Platform-specific build-tagged file MUST still be parsed regardless of host GOOS.
		writeFixtureFile(t, dir, "platform_plan9.go", `//go:build plan9

package main

func (m *model) plan9OnlyMethod() {}
func plan9FreeFunc(state *model) {}
`)
		// Test files MUST be excluded from production metrics.
		writeFixtureFile(t, dir, "main_test.go", `package main

func (m *model) testOnlyMethod() {}
func testOnlyFree(m *model) {}
`)
		writeFixtureFile(t, dir, "model_subsystems.go", `package main

type ownedSub struct {
	f1, f2 int
	nested nestedOwned
	ext    externalAssoc // non-owned: counts as 1 leaf field
}

type nestedOwned struct {
	n1 string
	n2 bool
}

type ownedPtr struct {
	p1   int
	back *ownedPtr // self-cycle: counts as 1 leaf field, no infinite recursion
}

type dupSub struct {
	d1, d2 int
}
`)

		got, err := AnalyzeDir(dir, DefaultOptions())
		if err != nil {
			t.Fatalf("AnalyzeDir failed: %v", err)
		}
		// model fields: a, b (2) + name (1) + sub (1) + ptr (1) + dup1 (1) + dup2 (1) + assoc (1) + slice (1) = 9
		if got.ModelFields != 9 {
			t.Errorf("ModelFields = %d, want 9", got.ModelFields)
		}
		// methods: ptrMethod + valMethod + plan9OnlyMethod = 3 (excludes testOnlyMethod & externalAssoc.otherMethod)
		if got.ModelMethods != 3 {
			t.Errorf("ModelMethods = %d, want 3", got.ModelMethods)
		}
		// free funcs: helperWithModel + helperTwoModels + helperVariadic + plan9FreeFunc = 4
		// (excludes standaloneController closure, testOnlyFree, and method otherMethod)
		if got.ModelFreeFuncs != 4 {
			t.Errorf("ModelFreeFuncs = %d, want 4", got.ModelFreeFuncs)
		}
		if got.TotalModelRoutines != 7 {
			t.Errorf("TotalModelRoutines = %d, want 7", got.TotalModelRoutines)
		}
		// Top-level non-owned fields: a, b, name, assoc, slice = 5
		if got.TopLevelFields != 5 {
			t.Errorf("TopLevelFields = %d, want 5", got.TopLevelFields)
		}
		// Owned subsystem fields on model: sub, ptr, dup1, dup2 = 4 instances
		if got.SubsystemCount != 4 {
			t.Errorf("SubsystemCount = %d, want 4", got.SubsystemCount)
		}
		// SubsystemFields:
		//   sub: f1,f2 (2) + nested(n1,n2=2) + ext (1) = 5
		//   ptr: p1 (1) + back (1 cyclic leaf) = 2
		//   dup1: d1,d2 = 2
		//   dup2: d1,d2 = 2
		//   total = 11
		if got.SubsystemFields != 11 {
			t.Errorf("SubsystemFields = %d, want 11", got.SubsystemFields)
		}
		if got.FlattenedFields != 16 {
			t.Errorf("FlattenedFields = %d, want 16", got.FlattenedFields)
		}
		if got.FilesParsed != 3 {
			t.Errorf("FilesParsed = %d, want 3 (excluding *_test.go)", got.FilesParsed)
		}
	})

	t.Run("mutual-cycle-and-extra-owned-subsystem", func(t *testing.T) {
		dir := t.TempDir()
		writeFixtureFile(t, dir, "main.go", `package main

type model struct {
	aux studioAux
	a   *cycA
}

type studioAux struct {
	x, y int
}
`)
		writeFixtureFile(t, dir, "model_subsystems.go", `package main

type cycA struct {
	v int
	b *cycB
}

type cycB struct {
	w int
	a *cycA
}
`)
		got, err := AnalyzeDir(dir, DefaultOptions())
		if err != nil {
			t.Fatalf("AnalyzeDir mutual cycle failed: %v", err)
		}
		// aux -> x,y (2); a -> v (1) + b -> (w (1) + a cyclic back-edge (1)) = 3; total = 5
		if got.SubsystemCount != 2 || got.SubsystemFields != 5 || got.FlattenedFields != 5 {
			t.Fatalf("mutual cycle report = %+v, want subCount=2 subFields=5 flattened=5", got)
		}
	})

	t.Run("zero-files-error", func(t *testing.T) {
		dir := t.TempDir()
		writeFixtureFile(t, dir, "only_test.go", "package main\n")
		if _, err := AnalyzeDir(dir, DefaultOptions()); err == nil || !strings.Contains(err.Error(), "no non-test Go source files") {
			t.Fatalf("expected zero-file error, got %v", err)
		}
	})

	t.Run("parse-failure-error", func(t *testing.T) {
		dir := t.TempDir()
		writeFixtureFile(t, dir, "broken.go", "package main\ntype model struct { broken syntax\n")
		if _, err := AnalyzeDir(dir, DefaultOptions()); err == nil || !strings.Contains(err.Error(), "parse broken.go") {
			t.Fatalf("expected parse error, got %v", err)
		}
	})

	t.Run("missing-target-type-error", func(t *testing.T) {
		dir := t.TempDir()
		writeFixtureFile(t, dir, "other.go", "package main\ntype somethingElse struct { a int }\n")
		if _, err := AnalyzeDir(dir, DefaultOptions()); err == nil || !strings.Contains(err.Error(), `"model" not found`) {
			t.Fatalf("expected missing target struct error, got %v", err)
		}
	})

	t.Run("check-limits-enforces-all-ceilings", func(t *testing.T) {
		rep := Report{
			ModelFields:        96,
			ModelMethods:       701,
			TotalModelRoutines: 1100,
			FlattenedFields:    330,
		}
		lim := Limits{
			MaxModelFields:        95,
			MaxModelMethods:       700,
			MaxTotalModelRoutines: 1059,
			MaxFlattenedFields:    318,
		}
		failures := CheckLimits(rep, lim)
		if len(failures) != 4 {
			t.Fatalf("got %d failures %v, want 4", len(failures), failures)
		}
		okFailures := CheckLimits(Report{ModelFields: 95, ModelMethods: 700, TotalModelRoutines: 1059, FlattenedFields: 318}, lim)
		if len(okFailures) != 0 {
			t.Fatalf("unexpected failures at exact ceiling: %v", okFailures)
		}
	})
}

func repoRootForTest(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("locate repo root: %v", err)
	}
	return root
}

func uniqueTestLines(count, offset int) string {
	var b strings.Builder
	for i := range count {
		fmt.Fprintf(&b, "// unique fixture line %04d\n", offset+i)
	}
	return b.String()
}

func paddedGoFile(packageName, header string, lines int) string {
	var b strings.Builder
	b.WriteString("package " + packageName + "\n\n")
	b.WriteString(header + "\n")
	for b.Len() < lines*10 || strings.Count(b.String(), "\n") < lines {
		b.WriteString("// padding line\n")
	}
	text := b.String()
	existing := strings.Count(text, "\n")
	if existing < lines {
		text += strings.Repeat("\n", lines-existing)
	}
	parts := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(parts) > lines {
		parts = parts[:lines]
	}
	for len(parts) < lines {
		parts = append(parts, "")
	}
	return strings.Join(parts, "\n") + "\n"
}

func TestH103FileLineAndShellRatchet(t *testing.T) {
	t.Run("count-lines-crlf-lf-and-boundaries", func(t *testing.T) {
		if got := CountLines(nil); got != 0 {
			t.Fatalf("empty file lines = %d, want 0", got)
		}
		if CountLines([]byte("a\nb\n")) != 2 || CountLines([]byte("a\nb")) != 2 {
			t.Fatal("CountLines newline handling mismatch")
		}
		lf := strings.Repeat("x\n", 800)
		crlf := strings.Repeat("x\r\n", 800)
		if CountLines([]byte(lf)) != CountLines([]byte(crlf)) {
			t.Fatal("CRLF and LF line counts differ")
		}
		dir := t.TempDir()
		writeFixtureFile(t, dir, "main.go", "package main\ntype model struct{ a int }\n")
		prod800 := paddedGoFile("main", "", 800)
		prod801 := paddedGoFile("main", "", 801)
		test1500 := paddedGoFile("main", "", 1500)
		test1501 := paddedGoFile("main", "", 1501)
		writeFixtureFile(t, dir, "cmd/a/prod.go", prod800)
		writeFixtureFile(t, dir, "cmd/a/prod_test.go", test1500)
		writeFixtureFile(t, dir, "cmd/a/testdata/ignored.go", prod801)
		writeFixtureFile(t, dir, "cmd/a/.hidden/ignored.go", prod801)
		report := Report{FilesParsed: 1}
		prod := map[string]int{"cmd/a/prod.go": CountLines([]byte(prod800))}
		test := map[string]int{"cmd/a/prod_test.go": CountLines([]byte(test1500))}
		limits := Limits{MaxFileLines: 800, MaxTestFileLines: 1500}
		if failures := CheckRepoLimits(dir, report, prod, test, limits, Options{}); len(failures) != 0 {
			t.Fatalf("exact 800/1500 boundaries failed: %v", failures)
		}
		prod["cmd/a/prod.go"] = CountLines([]byte(prod801))
		test["cmd/a/prod_test.go"] = CountLines([]byte(test1501))
		failures := CheckRepoLimits(dir, report, prod, test, limits, Options{})
		if len(failures) != 2 {
			t.Fatalf("801/1501 boundaries failures = %v, want 2", failures)
		}
		// Shell budgets.
		limits = Limits{MaxCmdFiles: 1, MaxCmdTotalLines: 10}
		report = Report{FilesParsed: 2, CmdTotalLines: 11}
		failures = CheckRepoLimits(dir, report, map[string]int{}, map[string]int{}, limits, Options{})
		if len(failures) != 2 {
			t.Fatalf("cmd budgets failures = %v, want 2", failures)
		}
	})

	t.Run("analyze-repo-prunes-testdata-and-hidden", func(t *testing.T) {
		root := t.TempDir()
		writeFixtureFile(t, root, "cmd/markstack/main.go", "package main\ntype model struct{ a int }\n")
		writeFixtureFile(t, root, "cmd/markstack/testdata/code/main.go", strings.Repeat("// fixture\n", 20))
		writeFixtureFile(t, root, "cmd/markstack/.hidden/secret.go", strings.Repeat("// hidden\n", 20))
		writeFixtureFile(t, root, "internal/x/x.go", "package x\n")
		writeFixtureFile(t, root, "internal/x/x_test.go", "package x\n")
		report, prod, test, err := AnalyzeRepo(root, filepath.Join(root, "cmd", "markstack"), DefaultOptions())
		if err != nil {
			t.Fatal(err)
		}
		if report.ProdFilesScanned != 2 || report.TestFilesScanned != 1 {
			t.Fatalf("prod=%d test=%d, want 2/1", report.ProdFilesScanned, report.TestFilesScanned)
		}
		if _, ok := prod["cmd/markstack/testdata/code/main.go"]; ok {
			t.Fatal("testdata fixture was counted")
		}
		if _, ok := prod["cmd/markstack/.hidden/secret.go"]; ok {
			t.Fatal("hidden directory was counted")
		}
		if _, ok := test["internal/x/x_test.go"]; !ok {
			t.Fatal("test file missing from inventory")
		}
		if report.MaxProdFilePath == "" || report.MaxTestFilePath != "internal/x/x_test.go" {
			t.Fatalf("unexpected max paths: %+v", report)
		}
	})

	t.Run("analyze-repo-sorts-scan-roots-without-mutating-caller", func(t *testing.T) {
		root := t.TempDir()
		// Equal line counts force deterministic tie-breaking: the first root
		// visited keeps the MaxProdFilePath/MaxTestFilePath slot.
		body := strings.Repeat("// tie\n", 4) + "package p\n"
		writeFixtureFile(t, root, "cmd/markstack/main.go", "package main\ntype model struct{ a int }\n")
		writeFixtureFile(t, root, "scripts/z/z.go", body)
		writeFixtureFile(t, root, "internal/i/i.go", body)
		writeFixtureFile(t, root, "cmd/c/c.go", body)
		writeFixtureFile(t, root, "scripts/z/z_test.go", body)
		writeFixtureFile(t, root, "internal/i/i_test.go", body)
		writeFixtureFile(t, root, "cmd/c/c_test.go", body)

		input := []string{"scripts", "internal", "cmd"}
		opts := DefaultOptions()
		opts.ScanRoots = input
		report, prod, test, err := AnalyzeRepo(root, filepath.Join(root, "cmd", "markstack"), opts)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Join(input, ",") != "scripts,internal,cmd" {
			t.Fatalf("caller ScanRoots mutated to %v", input)
		}
		if report.MaxProdFilePath != "cmd/c/c.go" || report.MaxTestFilePath != "cmd/c/c_test.go" {
			t.Fatalf("tie-break max paths = %q / %q, want cmd/c/c.go / cmd/c/c_test.go", report.MaxProdFilePath, report.MaxTestFilePath)
		}
		if len(prod) != 4 || len(test) != 3 {
			t.Fatalf("inventories prod=%d test=%d, want 4/3", len(prod), len(test))
		}

		reverse := DefaultOptions()
		reverse.ScanRoots = []string{"cmd", "scripts", "internal"}
		other, _, _, err := AnalyzeRepo(root, filepath.Join(root, "cmd", "markstack"), reverse)
		if err != nil {
			t.Fatal(err)
		}
		if other != report {
			t.Fatalf("report differs across root orders: %+v vs %+v", report, other)
		}
	})

	t.Run("static-data-whitelist-real-files-and-rejections", func(t *testing.T) {
		root := repoRootForTest(t)
		for _, rel := range []string{"internal/vectorrender/math_outlines_data.go", "internal/icons/icons.go"} {
			if err := VerifyStaticDataFile(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
				t.Fatalf("real static data file %s rejected: %v", rel, err)
			}
		}
		dir := t.TempDir()
		writeFixtureFile(t, dir, "main.go", "package main\ntype model struct{ a int }\n")
		writeFixtureFile(t, dir, "cmd/a/big.go", "package a\nfunc business() {}\n")
		writeFixtureFile(t, dir, "cmd/a/static.go", "package a\nconst X = 1\nvar Y = []string{\"a\"}\n")
		for _, tc := range []struct {
			name string
			src  string
		}{
			{"anonymous function", "package a\nvar handler = func() { runBusinessLogic() }\n"},
			{"immediately invoked closure", "package a\nvar handler = func() { runBusinessLogic() }()\n"},
			{"business call", "package a\nvar handler = runBusinessLogic()\n"},
			{"selector business call", "package a\nvar handler = service.Run()\n"},
			{"nested business call", "package a\nvar handler = []int{business()}\n"},
			{"aliased non-static constructor call", "package a\nimport gfx \"example.com/business\"\nvar handler = gfx.MoveTo(1, 2)\n"},
		} {
			writeFixtureFile(t, dir, "cmd/a/reject.go", tc.src)
			if err := VerifyStaticDataFile(filepath.Join(dir, "cmd", "a", "reject.go")); err == nil {
				t.Fatalf("%s fixture was accepted as static data file", tc.name)
			}
		}
		writeFixtureFile(t, dir, "cmd/a/icons_like.go", `package a
import "github.com/vivaui/viva/gfx"
var Icon = gfx.Icon{Commands: []gfx.PathCommand{gfx.MoveTo(1, 2), gfx.LineTo(3, 4), gfx.CubicTo(1, 2, 3, 4, 5, 6), gfx.QuadTo(1, 2, 3, 4), gfx.ClosePath()}}
`)
		if err := VerifyStaticDataFile(filepath.Join(dir, "cmd", "a", "icons_like.go")); err != nil {
			t.Fatalf("static constructor fixture rejected: %v", err)
		}
		prod := map[string]int{"cmd/a/big.go": 801, "cmd/a/static.go": 10}
		test := map[string]int{}
		report := Report{FilesParsed: 1}
		limits := Limits{MaxFileLines: 800, LineLimitExemptFiles: []string{"cmd/a/big.go"}}
		if failures := CheckRepoLimits(dir, report, prod, test, limits, Options{}); len(failures) == 0 {
			t.Fatal("handwritten file with FuncDecl was accepted in whitelist")
		}
		limits = Limits{MaxFileLines: 800, LineLimitExemptFiles: []string{"cmd/a/static.go"}}
		if failures := CheckRepoLimits(dir, report, prod, test, limits, Options{}); len(failures) == 0 {
			t.Fatal("801-line production file passed limit")
		}
		prod["cmd/a/big.go"] = 10
		if failures := CheckRepoLimits(dir, report, prod, test, limits, Options{}); len(failures) != 0 {
			t.Fatalf("valid static whitelist rejected: %v", failures)
		}
		limits = Limits{MaxFileLines: 800, LineLimitExemptFiles: []string{"cmd/a/static.go", "cmd/a/big.go", "cmd/a/missing.go"}}
		failures := CheckRepoLimits(dir, report, prod, test, limits, Options{})
		if len(failures) < 2 {
			t.Fatalf("expected >2 entries and missing path failures, got %v", failures)
		}
	})

	t.Run("shell-entrypoint-new-file-gates", func(t *testing.T) {
		root := repoRootForTest(t)
		script := filepath.Join(root, "scripts", "ratchet.sh")
		repo := t.TempDir()
		git := func(args ...string) string {
			t.Helper()
			cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
			cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com", "GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com")
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("git %v: %v: %s", args, err, out)
			}
			return strings.TrimSpace(string(out))
		}
		git("init", "-q", "-b", "main")
		writeFixtureFile(t, repo, "cmd/markstack/main.go", "package main\ntype model struct{ a int }\n")
		oldTest := "package main\n" + uniqueTestLines(520, 0)
		writeFixtureFile(t, repo, "cmd/markstack/old_test.go", oldTest)
		git("add", "-A")
		git("commit", "-q", "-m", "base")
		base := git("rev-parse", "HEAD")
		limitsPath := filepath.Join(repo, "limits.json")
		writeLimits := func(baseSHA string) {
			content := `{"maxModelFields":0,"maxModelMethods":0,"maxTotalModelRoutines":0,"maxFileLines":0,"maxTestFileLines":0,"newFileBaseCommit":"` + baseSHA + `","maxNewFileLines":500,"maxNewTestFileLines":600,"windowsExcludedTests":[]}`
			writeFixtureFile(t, repo, "limits.json", content)
		}
		runRatchet := func() (int, string) {
			cmd := exec.Command("bash", script, "-limits", limitsPath, "-root", repo, "-dir", filepath.Join(repo, "cmd", "markstack"))
			cmd.Dir = root
			out, err := cmd.CombinedOutput()
			code := 0
			if err != nil {
				if exitErr, ok := err.(*exec.ExitError); ok {
					code = exitErr.ExitCode()
				} else {
					t.Fatalf("run ratchet: %v", err)
				}
			}
			return code, string(out)
		}
		requireFailure := func(label, out string, wants ...string) {
			t.Helper()
			for _, want := range wants {
				if !strings.Contains(out, want) {
					t.Fatalf("%s: output missing %q:\n%s", label, want, out)
				}
			}
		}

		writeLimits(base)
		writeFixtureFile(t, repo, "cmd/markstack/new500.go", paddedGoFile("main", "", 500))
		writeFixtureFile(t, repo, "cmd/markstack/new600_test.go", paddedGoFile("main", "", 600))
		if code, out := runRatchet(); code != 0 {
			t.Fatalf("500/600 new files should pass: %s", out)
		}

		writeFixtureFile(t, repo, "cmd/markstack/new501.go", paddedGoFile("main", "", 501))
		if code, out := runRatchet(); code == 0 {
			t.Fatalf("501-line new production file should fail: %s", out)
		} else {
			requireFailure("new production file", out, "new production file cmd/markstack/new501.go has 501 lines, exceeds new-file ratchet limit (500)")
		}
		if err := os.Remove(filepath.Join(repo, "cmd/markstack", "new501.go")); err != nil {
			t.Fatal(err)
		}

		// Untracked 601-line test file.
		writeFixtureFile(t, repo, "cmd/markstack/new601_test.go", paddedGoFile("main", "", 601))
		if code, out := runRatchet(); code == 0 {
			t.Fatalf("601-line untracked test file should fail: %s", out)
		} else {
			requireFailure("untracked test file", out, "new test file cmd/markstack/new601_test.go has 601 lines, exceeds new-test-file ratchet limit (600)")
		}
		if err := os.Remove(filepath.Join(repo, "cmd/markstack", "new601_test.go")); err != nil {
			t.Fatal(err)
		}

		// Staged but uncommitted 601-line test file.
		writeFixtureFile(t, repo, "cmd/markstack/new601_staged_test.go", paddedGoFile("main", "", 601))
		git("add", "cmd/markstack/new601_staged_test.go")
		if code, out := runRatchet(); code == 0 {
			t.Fatalf("601-line staged test file should fail: %s", out)
		} else {
			requireFailure("staged test file", out, "new test file cmd/markstack/new601_staged_test.go has 601 lines, exceeds new-test-file ratchet limit (600)")
		}
		git("reset", "-q", "HEAD", "--", "cmd/markstack/new601_staged_test.go")
		if err := os.Remove(filepath.Join(repo, "cmd/markstack", "new601_staged_test.go")); err != nil {
			t.Fatal(err)
		}

		// Committed 601-line test file.
		writeFixtureFile(t, repo, "cmd/markstack/new601_committed_test.go", paddedGoFile("main", "", 601))
		git("add", "cmd/markstack/new601_committed_test.go")
		git("commit", "-q", "-m", "add oversized test")
		if code, out := runRatchet(); code == 0 {
			t.Fatalf("601-line committed test file should fail: %s", out)
		} else {
			requireFailure("committed test file", out, "new test file cmd/markstack/new601_committed_test.go has 601 lines, exceeds new-test-file ratchet limit (600)")
		}
		git("reset", "-q", "--hard", base)

		// High-similarity split: delete old test file and add a 601-line copy
		// that keeps most of the original content so Git classifies it as a
		// rename. --no-renames must still list it as an added file.
		if err := os.Remove(filepath.Join(repo, "cmd/markstack", "old_test.go")); err != nil {
			t.Fatal(err)
		}
		split := "package main\n" + uniqueTestLines(519, 0) + uniqueTestLines(81, 519)
		if got := strings.Count(split, "\n"); got != 601 {
			t.Fatalf("split fixture has %d lines, want 601", got)
		}
		writeFixtureFile(t, repo, "cmd/markstack/old_split_test.go", split)
		git("add", "-A")
		git("commit", "-q", "-m", "split")
		renameStatus := git("diff", "--find-renames", "--name-status", base, "HEAD")
		if !strings.Contains(renameStatus, "R") || !strings.Contains(renameStatus, "cmd/markstack/old_split_test.go") {
			t.Fatalf("split fixture was not detected as a rename: %q", renameStatus)
		}
		addedWithoutRenames := git("diff", "--no-renames", "--name-only", "--diff-filter=A", base, "HEAD")
		if !strings.Contains(addedWithoutRenames, "cmd/markstack/old_split_test.go") {
			t.Fatalf("--no-renames did not list split file as added: %q", addedWithoutRenames)
		}
		if code, out := runRatchet(); code == 0 {
			t.Fatalf("601-line high-similarity split test file should fail with --no-renames: %s", out)
		} else {
			requireFailure("high-similarity split", out, "new test file cmd/markstack/old_split_test.go has 601 lines, exceeds new-test-file ratchet limit (600)")
		}

		writeLimits("0000000000000000000000000000000000000000")
		if code, out := runRatchet(); code == 0 {
			t.Fatalf("unreachable baseline commit should fail closed: %s", out)
		} else {
			requireFailure("unreachable baseline", out, "FAIL: new-file baseline commit")
		}
	})

	t.Run("shell-entrypoint-chinese-filenames", func(t *testing.T) {
		root := repoRootForTest(t)
		script := filepath.Join(root, "scripts", "ratchet.sh")
		repo := t.TempDir()
		git := func(args ...string) string {
			t.Helper()
			cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
			cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com", "GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com")
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("git %v: %v: %s", args, err, out)
			}
			return strings.TrimSpace(string(out))
		}
		git("init", "-q", "-b", "main")
		writeFixtureFile(t, repo, "cmd/markstack/main.go", "package main\ntype model struct{ a int }\n")
		git("add", "-A")
		git("commit", "-q", "-m", "base")
		base := git("rev-parse", "HEAD")
		limitsPath := filepath.Join(repo, "limits.json")
		writeLimits := func(baseSHA string) {
			content := `{"maxModelFields":0,"maxModelMethods":0,"maxTotalModelRoutines":0,"maxFileLines":0,"maxTestFileLines":0,"newFileBaseCommit":"` + baseSHA + `","maxNewFileLines":500,"maxNewTestFileLines":600,"windowsExcludedTests":[]}`
			writeFixtureFile(t, repo, "limits.json", content)
		}
		runRatchet := func() (int, string) {
			cmd := exec.Command("bash", script, "-limits", limitsPath, "-root", repo, "-dir", filepath.Join(repo, "cmd", "markstack"))
			cmd.Dir = root
			out, err := cmd.CombinedOutput()
			code := 0
			if err != nil {
				if exitErr, ok := err.(*exec.ExitError); ok {
					code = exitErr.ExitCode()
				} else {
					t.Fatalf("run ratchet: %v", err)
				}
			}
			return code, string(out)
		}
		expectPass := func(label string) {
			t.Helper()
			if code, out := runRatchet(); code != 0 {
				t.Fatalf("%s should pass: %s", label, out)
			}
		}
		expectFail := func(label, path string, lines int) {
			t.Helper()
			code, out := runRatchet()
			if code == 0 {
				t.Fatalf("%s should fail: %s", label, out)
			}
			var want string
			if strings.HasSuffix(path, "_test.go") {
				want = "new test file " + path + " has " + strconv.Itoa(lines) + " lines, exceeds new-test-file ratchet limit (600)"
			} else {
				want = "new production file " + path + " has " + strconv.Itoa(lines) + " lines, exceeds new-file ratchet limit (500)"
			}
			if !strings.Contains(out, want) {
				t.Fatalf("%s: output missing %q:\n%s", label, want, out)
			}
		}
		remove := func(rel string) {
			t.Helper()
			if err := os.Remove(filepath.Join(repo, filepath.FromSlash(rel))); err != nil {
				t.Fatal(err)
			}
		}
		writeLimits(base)

		// Untracked Chinese filenames.
		writeFixtureFile(t, repo, "cmd/markstack/新增生产500.go", paddedGoFile("main", "", 500))
		writeFixtureFile(t, repo, "cmd/markstack/新增测试600_test.go", paddedGoFile("main", "", 600))
		expectPass("untracked Chinese 500/600 files")
		writeFixtureFile(t, repo, "cmd/markstack/新增生产501.go", paddedGoFile("main", "", 501))
		expectFail("untracked Chinese 501-line production file", "cmd/markstack/新增生产501.go", 501)
		remove("cmd/markstack/新增生产501.go")
		writeFixtureFile(t, repo, "cmd/markstack/新增测试601_test.go", paddedGoFile("main", "", 601))
		expectFail("untracked Chinese 601-line test file", "cmd/markstack/新增测试601_test.go", 601)
		remove("cmd/markstack/新增测试601_test.go")
		remove("cmd/markstack/新增生产500.go")
		remove("cmd/markstack/新增测试600_test.go")

		// Staged Chinese filenames.
		writeFixtureFile(t, repo, "cmd/markstack/暂存生产500.go", paddedGoFile("main", "", 500))
		writeFixtureFile(t, repo, "cmd/markstack/暂存测试600_test.go", paddedGoFile("main", "", 600))
		git("add", "cmd/markstack/暂存生产500.go", "cmd/markstack/暂存测试600_test.go")
		expectPass("staged Chinese 500/600 files")
		writeFixtureFile(t, repo, "cmd/markstack/暂存生产501.go", paddedGoFile("main", "", 501))
		git("add", "cmd/markstack/暂存生产501.go")
		expectFail("staged Chinese 501-line production file", "cmd/markstack/暂存生产501.go", 501)
		git("reset", "-q", "HEAD", "--", "cmd/markstack/暂存生产501.go")
		remove("cmd/markstack/暂存生产501.go")
		writeFixtureFile(t, repo, "cmd/markstack/暂存测试601_test.go", paddedGoFile("main", "", 601))
		git("add", "cmd/markstack/暂存测试601_test.go")
		expectFail("staged Chinese 601-line test file", "cmd/markstack/暂存测试601_test.go", 601)
		git("reset", "-q", "HEAD", "--", "cmd/markstack/暂存生产500.go", "cmd/markstack/暂存测试600_test.go", "cmd/markstack/暂存测试601_test.go")
		remove("cmd/markstack/暂存生产500.go")
		remove("cmd/markstack/暂存测试600_test.go")
		remove("cmd/markstack/暂存测试601_test.go")

		// Committed Chinese filenames.
		writeFixtureFile(t, repo, "cmd/markstack/提交生产500.go", paddedGoFile("main", "", 500))
		writeFixtureFile(t, repo, "cmd/markstack/提交测试600_test.go", paddedGoFile("main", "", 600))
		git("add", "cmd/markstack/提交生产500.go", "cmd/markstack/提交测试600_test.go")
		git("commit", "-q", "-m", "add Chinese 500/600 files")
		expectPass("committed Chinese 500/600 files")
		writeFixtureFile(t, repo, "cmd/markstack/提交生产501.go", paddedGoFile("main", "", 501))
		git("add", "cmd/markstack/提交生产501.go")
		git("commit", "-q", "-m", "add oversized Chinese production file")
		expectFail("committed Chinese 501-line production file", "cmd/markstack/提交生产501.go", 501)
		git("reset", "-q", "--hard", base)
		writeLimits(base)
		writeFixtureFile(t, repo, "cmd/markstack/提交测试601_test.go", paddedGoFile("main", "", 601))
		git("add", "cmd/markstack/提交测试601_test.go")
		git("commit", "-q", "-m", "add oversized Chinese test file")
		expectFail("committed Chinese 601-line test file", "cmd/markstack/提交测试601_test.go", 601)
		git("reset", "-q", "--hard", base)
	})
}

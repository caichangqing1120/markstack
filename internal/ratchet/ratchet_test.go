package ratchet

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFixtureFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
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

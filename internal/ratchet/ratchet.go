// Package ratchet computes deterministic Go AST god-object metrics over a fixed
// cross-platform set of non-test Go source files (independent of GOOS/GOARCH
// build tags).
//
// Counting rules:
//   - ModelFields: every named field identifier declared on the target struct
//     (e.g. `a, b int` counts as 2), plus 1 per embedded anonymous field.
//   - ModelMethods: top-level methods whose receiver base type is the target
//     struct, including both pointer (`*model`) and value (`model`) receivers.
//   - ModelFreeFuncs: top-level non-method functions (`Recv == nil`) with at
//     least one parameter of type `*model` (or `...*model`). Closures
//     (`*ast.FuncLit`) and standalone controller functions/methods that do not
//     accept `*model` are intentionally excluded.
//   - FlattenedFields: top-level non-owned fields on `model` plus recursively
//     expanded fields of explicitly owned subsystem structs (value `T` or
//     single pointer `*T`). Arbitrary associated structs, slices, maps, and
//     external package types are never traversed. Duplicate sibling instances of
//     an owned subsystem each expand independently (they hold independent state).
//     Cycles among owned subsystem pointers stop at the back-edge and count that
//     cyclic field as 1 leaf field.
package ratchet

import (
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Options configures AST metric extraction and repository-wide file gates.
type Options struct {
	TargetType             string
	SubsystemFiles         []string
	ExtraOwnedSubsystems   []string
	ScanRoots              []string
	BaselineNewFileMax     int
	NewProdFiles           []string
	BaselineNewTestFileMax int
	NewTestFiles           []string
}

// DefaultOptions returns MarkStack's default Ratchet analysis options for cmd/markstack.
func DefaultOptions() Options {
	return Options{
		TargetType:           "model",
		SubsystemFiles:       []string{"model_subsystems.go"},
		ExtraOwnedSubsystems: []string{"studioAux"},
	}
}

// Report holds the AST-measured god-object metrics and repository file metrics.
type Report struct {
	FilesParsed        int
	ModelFields        int
	ModelMethods       int
	ModelFreeFuncs     int
	TotalModelRoutines int
	TopLevelFields     int
	SubsystemFields    int
	SubsystemCount     int
	FlattenedFields    int

	CmdTotalLines    int
	ProdFilesScanned int
	ProdTotalLines   int
	TestFilesScanned int
	TestTotalLines   int
	MaxProdFilePath  string
	MaxProdFileLines int
	MaxTestFilePath  string
	MaxTestFileLines int
}

// Limits mirrors scripts/ratchet.json thresholds.
type Limits struct {
	MaxModelFields        int      `json:"maxModelFields"`
	MaxModelMethods       int      `json:"maxModelMethods"`
	MaxTotalModelRoutines int      `json:"maxTotalModelRoutines,omitempty"`
	MaxFlattenedFields    int      `json:"maxFlattenedFields,omitempty"`
	MaxFileLines          int      `json:"maxFileLines,omitempty"`
	MaxTestFileLines      int      `json:"maxTestFileLines,omitempty"`
	MaxCmdFiles           int      `json:"maxCmdFiles,omitempty"`
	MaxCmdTotalLines      int      `json:"maxCmdTotalLines,omitempty"`
	NewFileBaseCommit     string   `json:"newFileBaseCommit,omitempty"`
	MaxNewFileLines       int      `json:"maxNewFileLines,omitempty"`
	MaxNewTestFileLines   int      `json:"maxNewTestFileLines,omitempty"`
	LineLimitExemptFiles  []string `json:"lineLimitExemptFiles,omitempty"`
	WindowsExcludedTests  []string `json:"windowsExcludedTests"`
}

// LoadLimits reads and parses a ratchet JSON configuration file.
func LoadLimits(path string) (Limits, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Limits{}, err
	}
	var limits Limits
	if err := json.Unmarshal(data, &limits); err != nil {
		return Limits{}, fmt.Errorf("parse ratchet limits %s: %w", path, err)
	}
	return limits, nil
}

// CheckLimits returns a slice of human-readable failure messages for any metric
// exceeding its configured positive ceiling.
func CheckLimits(report Report, limits Limits) []string {
	var failures []string
	if limits.MaxModelFields > 0 && report.ModelFields > limits.MaxModelFields {
		failures = append(failures, fmt.Sprintf("model struct field count (%d) exceeds ratchet limit (%d)", report.ModelFields, limits.MaxModelFields))
	}
	if limits.MaxModelMethods > 0 && report.ModelMethods > limits.MaxModelMethods {
		failures = append(failures, fmt.Sprintf("model method count (%d) exceeds ratchet limit (%d)", report.ModelMethods, limits.MaxModelMethods))
	}
	if limits.MaxTotalModelRoutines > 0 && report.TotalModelRoutines > limits.MaxTotalModelRoutines {
		failures = append(failures, fmt.Sprintf("total *model routine count (%d) exceeds ratchet limit (%d)", report.TotalModelRoutines, limits.MaxTotalModelRoutines))
	}
	if limits.MaxFlattenedFields > 0 && report.FlattenedFields > limits.MaxFlattenedFields {
		failures = append(failures, fmt.Sprintf("flattened subsystem field count (%d) exceeds ratchet limit (%d)", report.FlattenedFields, limits.MaxFlattenedFields))
	}
	return failures
}

// AnalyzeDir parses every non-test *.go file directly inside dir (ignoring
// build tags so results are identical across GOOS/GOARCH) and computes AST metrics.
func AnalyzeDir(dir string, opts Options) (Report, error) {
	if opts.TargetType == "" {
		opts.TargetType = "model"
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Report{}, fmt.Errorf("read directory %s: %w", dir, err)
	}
	var filenames []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
			filenames = append(filenames, name)
		}
	}
	slices.Sort(filenames)
	if len(filenames) == 0 {
		return Report{}, fmt.Errorf("no non-test Go source files found in %s", dir)
	}

	subsystemFileSet := make(map[string]bool, len(opts.SubsystemFiles))
	for _, name := range opts.SubsystemFiles {
		subsystemFileSet[name] = true
	}
	ownedSubsystems := make(map[string]bool, len(opts.ExtraOwnedSubsystems))
	for _, name := range opts.ExtraOwnedSubsystems {
		ownedSubsystems[name] = true
	}

	fset := token.NewFileSet()
	structs := make(map[string]*ast.StructType)
	var report Report
	report.FilesParsed = len(filenames)

	for _, name := range filenames {
		fullPath := filepath.Join(dir, name)
		file, parseErr := parser.ParseFile(fset, fullPath, nil, 0)
		if parseErr != nil {
			return Report{}, fmt.Errorf("parse %s: %w", name, parseErr)
		}
		isSubsystemFile := subsystemFileSet[name]
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				if d.Tok != token.TYPE {
					continue
				}
				for _, spec := range d.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if !ok {
						continue
					}
					st, ok := ts.Type.(*ast.StructType)
					if !ok {
						continue
					}
					structs[ts.Name.Name] = st
					if isSubsystemFile && ts.Name.Name != opts.TargetType {
						ownedSubsystems[ts.Name.Name] = true
					}
				}
			case *ast.FuncDecl:
				if d.Recv != nil && len(d.Recv.List) > 0 {
					if receiverBaseTypeName(d.Recv.List[0].Type) == opts.TargetType {
						report.ModelMethods++
					}
				} else if d.Recv == nil && hasPointerParam(d.Type, opts.TargetType) {
					report.ModelFreeFuncs++
				}
			}
		}
	}

	targetStruct, ok := structs[opts.TargetType]
	if !ok {
		return Report{}, errors.New("target struct type " + fmt.Sprintf("%q", opts.TargetType) + " not found in " + dir)
	}

	report.ModelFields = countStructFields(targetStruct)
	report.TotalModelRoutines = report.ModelMethods + report.ModelFreeFuncs

	ancestors := map[string]bool{opts.TargetType: true}
	if targetStruct.Fields != nil {
		for _, field := range targetStruct.Fields.List {
			multiplicity := fieldMultiplicity(field)
			subName, isDirect := directOwnedTypeName(field.Type)
			if isDirect && ownedSubsystems[subName] {
				if subStruct, exists := structs[subName]; exists {
					for range multiplicity {
						report.SubsystemCount++
						report.SubsystemFields += flattenOwnedStruct(subName, subStruct, structs, ownedSubsystems, ancestors)
					}
					continue
				}
			}
			report.TopLevelFields += multiplicity
		}
	}
	report.FlattenedFields = report.TopLevelFields + report.SubsystemFields
	return report, nil
}

func flattenOwnedStruct(name string, st *ast.StructType, structs map[string]*ast.StructType, owned map[string]bool, ancestors map[string]bool) int {
	if st == nil || st.Fields == nil {
		return 0
	}
	ancestors[name] = true
	defer delete(ancestors, name)

	total := 0
	for _, field := range st.Fields.List {
		multiplicity := fieldMultiplicity(field)
		subName, isDirect := directOwnedTypeName(field.Type)
		if isDirect && owned[subName] {
			if ancestors[subName] {
				// Cyclic back-reference: stop recursing and count the pointer field itself once.
				total += multiplicity
				continue
			}
			if subStruct, exists := structs[subName]; exists {
				for range multiplicity {
					total += flattenOwnedStruct(subName, subStruct, structs, owned, ancestors)
				}
				continue
			}
		}
		total += multiplicity
	}
	return total
}

func countStructFields(st *ast.StructType) int {
	if st == nil || st.Fields == nil {
		return 0
	}
	count := 0
	for _, field := range st.Fields.List {
		count += fieldMultiplicity(field)
	}
	return count
}

func fieldMultiplicity(field *ast.Field) int {
	if len(field.Names) == 0 {
		return 1
	}
	return len(field.Names)
}

func directOwnedTypeName(expr ast.Expr) (string, bool) {
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	if ident, ok := expr.(*ast.Ident); ok {
		return ident.Name, true
	}
	return "", false
}

func receiverBaseTypeName(expr ast.Expr) string {
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.IndexExpr:
		if id, ok := t.X.(*ast.Ident); ok {
			return id.Name
		}
	case *ast.IndexListExpr:
		if id, ok := t.X.(*ast.Ident); ok {
			return id.Name
		}
	}
	return ""
}

func hasPointerParam(ft *ast.FuncType, targetType string) bool {
	if ft == nil || ft.Params == nil {
		return false
	}
	for _, param := range ft.Params.List {
		expr := param.Type
		if ell, ok := expr.(*ast.Ellipsis); ok {
			expr = ell.Elt
		}
		if star, ok := expr.(*ast.StarExpr); ok {
			if ident, ok := star.X.(*ast.Ident); ok && ident.Name == targetType {
				return true
			}
		}
	}
	return false
}

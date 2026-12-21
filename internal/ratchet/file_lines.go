package ratchet

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var defaultScanRoots = []string{"cmd", "internal", "assets", "scripts"}

var generatedHeaderRE = regexp.MustCompile(`^// Code generated .* DO NOT EDIT\.$`)

// allowedStaticCallPackage and allowedStaticCallFuncs restrict initializer
// calls in static data files to the pure path constructors used by the
// compiled icon tables.
const allowedStaticCallPackage = "github.com/vivaui/viva/gfx"

var allowedStaticCallFuncs = map[string]bool{
	"MoveTo":    true,
	"LineTo":    true,
	"CubicTo":   true,
	"QuadTo":    true,
	"ClosePath": true,
}

// CountLines counts lines independently of CRLF/LF endings. An empty file has
// zero lines; otherwise the count is newlines plus a trailing unterminated line.
func CountLines(raw []byte) int {
	if len(raw) == 0 {
		return 0
	}
	lines := bytes.Count(raw, []byte("\n"))
	if raw[len(raw)-1] != '\n' {
		lines++
	}
	return lines
}

// AnalyzeRepo scans the repository-wide Go roots and the target cmd directory,
// producing AST metrics plus production/test file line inventories.
func AnalyzeRepo(repoRoot, cmdDir string, opts Options) (Report, map[string]int, map[string]int, error) {
	roots := opts.ScanRoots
	if len(roots) == 0 {
		roots = defaultScanRoots
	}
	roots = slices.Clone(roots)
	slices.Sort(roots)
	prodLines := make(map[string]int)
	testLines := make(map[string]int)
	report, err := AnalyzeDir(cmdDir, opts)
	if err != nil {
		return Report{}, nil, nil, err
	}

	for _, root := range roots {
		rootPath := filepath.Join(repoRoot, filepath.FromSlash(root))
		info, statErr := os.Stat(rootPath)
		if statErr != nil {
			if os.IsNotExist(statErr) {
				continue
			}
			return Report{}, nil, nil, fmt.Errorf("stat scan root %s: %w", root, statErr)
		}
		if !info.IsDir() {
			continue
		}
		walkErr := filepath.WalkDir(rootPath, func(current string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				name := entry.Name()
				if current != rootPath && (strings.HasPrefix(name, ".") || name == "testdata") {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(entry.Name(), ".go") {
				return nil
			}
			rel, relErr := filepath.Rel(repoRoot, current)
			if relErr != nil {
				return relErr
			}
			rel = filepath.ToSlash(rel)
			raw, readErr := os.ReadFile(current)
			if readErr != nil {
				return readErr
			}
			lines := CountLines(raw)
			if strings.HasSuffix(rel, "_test.go") {
				testLines[rel] = lines
				report.TestFilesScanned++
				report.TestTotalLines += lines
				if lines > report.MaxTestFileLines {
					report.MaxTestFilePath, report.MaxTestFileLines = rel, lines
				}
				return nil
			}
			prodLines[rel] = lines
			report.ProdFilesScanned++
			report.ProdTotalLines += lines
			if lines > report.MaxProdFileLines {
				report.MaxProdFilePath, report.MaxProdFileLines = rel, lines
			}
			if path.Dir(rel) == "cmd/markstack" {
				report.CmdTotalLines += lines
			}
			return nil
		})
		if walkErr != nil {
			return Report{}, nil, nil, fmt.Errorf("walk scan root %s: %w", root, walkErr)
		}
	}
	return report, prodLines, testLines, nil
}

// VerifyStaticDataFile accepts only generated files or files whose top-level
// declarations are purely static import/const/type/var declarations without
// business functions.
func VerifyStaticDataFile(filePath string) error {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return err
	}
	normalized := strings.ReplaceAll(string(raw), "\r\n", "\n")
	for _, line := range strings.Split(normalized, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "package ") {
			break
		}
		if generatedHeaderRE.MatchString(trimmed) {
			return nil
		}
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filePath, raw, 0)
	if err != nil {
		return fmt.Errorf("parse %s: %w", filePath, err)
	}
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			return fmt.Errorf("%s contains function declarations and is not a static data file", filePath)
		case *ast.GenDecl:
			switch d.Tok {
			case token.IMPORT, token.TYPE:
			case token.CONST, token.VAR:
				for _, spec := range d.Specs {
					valueSpec, ok := spec.(*ast.ValueSpec)
					if !ok {
						return fmt.Errorf("%s contains non-static declaration", filePath)
					}
					for _, value := range valueSpec.Values {
						if err := verifyStaticExpr(file, filePath, value); err != nil {
							return err
						}
					}
				}
			default:
				return fmt.Errorf("%s contains non-static declaration", filePath)
			}
		default:
			return fmt.Errorf("%s contains unsupported declaration", filePath)
		}
	}
	return nil
}

// verifyStaticExpr recursively validates initializer expressions so that a
// whitelisted static data file cannot smuggle executable logic through
// function literals or non-static business calls.
func verifyStaticExpr(file *ast.File, filePath string, expr ast.Expr) error {
	switch e := expr.(type) {
	case nil:
		return nil
	case *ast.BasicLit, *ast.Ident:
		return nil
	case *ast.FuncLit:
		return fmt.Errorf("%s contains a function literal in an initializer and is not a static data file", filePath)
	case *ast.ParenExpr:
		return verifyStaticExpr(file, filePath, e.X)
	case *ast.UnaryExpr:
		return verifyStaticExpr(file, filePath, e.X)
	case *ast.BinaryExpr:
		if err := verifyStaticExpr(file, filePath, e.X); err != nil {
			return err
		}
		return verifyStaticExpr(file, filePath, e.Y)
	case *ast.SelectorExpr:
		return verifyStaticExpr(file, filePath, e.X)
	case *ast.CompositeLit:
		for _, elt := range e.Elts {
			if err := verifyStaticExpr(file, filePath, elt); err != nil {
				return err
			}
		}
		return nil
	case *ast.KeyValueExpr:
		if err := verifyStaticExpr(file, filePath, e.Key); err != nil {
			return err
		}
		return verifyStaticExpr(file, filePath, e.Value)
	case *ast.IndexExpr:
		if err := verifyStaticExpr(file, filePath, e.X); err != nil {
			return err
		}
		return verifyStaticExpr(file, filePath, e.Index)
	case *ast.SliceExpr:
		if err := verifyStaticExpr(file, filePath, e.X); err != nil {
			return err
		}
		if err := verifyStaticExpr(file, filePath, e.Low); err != nil {
			return err
		}
		if err := verifyStaticExpr(file, filePath, e.High); err != nil {
			return err
		}
		return verifyStaticExpr(file, filePath, e.Max)
	case *ast.CallExpr:
		if !isAllowedStaticCall(file, e) {
			return fmt.Errorf("%s contains a non-static call in an initializer and is not a static data file", filePath)
		}
		for _, arg := range e.Args {
			if err := verifyStaticExpr(file, filePath, arg); err != nil {
				return err
			}
		}
		return nil
	default:
		return fmt.Errorf("%s contains unsupported expression %T in static data declaration", filePath, expr)
	}
}

func isAllowedStaticCall(file *ast.File, call *ast.CallExpr) bool {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkgIdent, ok := selector.X.(*ast.Ident)
	if !ok || !allowedStaticCallFuncs[selector.Sel.Name] {
		return false
	}
	for _, spec := range file.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil || importPath != allowedStaticCallPackage {
			continue
		}
		local := path.Base(importPath)
		if spec.Name != nil {
			local = spec.Name.Name
		}
		if local == pkgIdent.Name {
			return true
		}
	}
	return false
}

func firstPositive(values ...int) int {
	for _, value := range values {
		if value > 0 {
			return value
		}
	}
	return 0
}

// CheckRepoLimits enforces the four AST ceilings, file line budgets, shell
// size budgets, static-data whitelist integrity, and new-file line limits.
func CheckRepoLimits(repoRoot string, report Report, prodLines, testLines map[string]int, limits Limits, opts Options) []string {
	failures := CheckLimits(report, limits)

	exempt := make(map[string]bool, len(limits.LineLimitExemptFiles))
	if len(limits.LineLimitExemptFiles) > 2 {
		failures = append(failures, fmt.Sprintf("lineLimitExemptFiles has %d entries; at most 2 static data files are allowed", len(limits.LineLimitExemptFiles)))
	}
	for _, rel := range limits.LineLimitExemptFiles {
		clean := path.Clean(strings.ReplaceAll(rel, "\\", "/"))
		exempt[clean] = true
		if _, ok := prodLines[clean]; !ok {
			failures = append(failures, fmt.Sprintf("lineLimitExemptFiles entry %q does not exist in scanned production files", rel))
			continue
		}
		if err := VerifyStaticDataFile(filepath.Join(repoRoot, filepath.FromSlash(clean))); err != nil {
			failures = append(failures, fmt.Sprintf("lineLimitExemptFiles entry %q failed static data verification: %v", rel, err))
		}
	}

	if limits.MaxFileLines > 0 {
		for _, rel := range sortedKeys(prodLines) {
			if exempt[rel] {
				continue
			}
			if lines := prodLines[rel]; lines > limits.MaxFileLines {
				failures = append(failures, fmt.Sprintf("production file %s has %d lines, exceeds ratchet limit (%d)", rel, lines, limits.MaxFileLines))
			}
		}
	}
	if limits.MaxTestFileLines > 0 {
		for _, rel := range sortedKeys(testLines) {
			if lines := testLines[rel]; lines > limits.MaxTestFileLines {
				failures = append(failures, fmt.Sprintf("test file %s has %d lines, exceeds ratchet limit (%d)", rel, lines, limits.MaxTestFileLines))
			}
		}
	}
	if limits.MaxCmdFiles > 0 && report.FilesParsed > limits.MaxCmdFiles {
		failures = append(failures, fmt.Sprintf("cmd/markstack top-level production file count (%d) exceeds ratchet limit (%d)", report.FilesParsed, limits.MaxCmdFiles))
	}
	if limits.MaxCmdTotalLines > 0 && report.CmdTotalLines > limits.MaxCmdTotalLines {
		failures = append(failures, fmt.Sprintf("cmd/markstack top-level production line count (%d) exceeds ratchet limit (%d)", report.CmdTotalLines, limits.MaxCmdTotalLines))
	}
	if newProdMax := firstPositive(opts.BaselineNewFileMax, limits.MaxNewFileLines); newProdMax > 0 {
		for _, rel := range slices.Sorted(slices.Values(opts.NewProdFiles)) {
			clean := path.Clean(strings.ReplaceAll(rel, "\\", "/"))
			lines, ok := prodLines[clean]
			if !ok {
				continue
			}
			if lines > newProdMax {
				failures = append(failures, fmt.Sprintf("new production file %s has %d lines, exceeds new-file ratchet limit (%d)", clean, lines, newProdMax))
			}
		}
	}
	if newTestMax := firstPositive(opts.BaselineNewTestFileMax, limits.MaxNewTestFileLines); newTestMax > 0 {
		for _, rel := range slices.Sorted(slices.Values(opts.NewTestFiles)) {
			clean := path.Clean(strings.ReplaceAll(rel, "\\", "/"))
			lines, ok := testLines[clean]
			if !ok {
				continue
			}
			if lines > newTestMax {
				failures = append(failures, fmt.Sprintf("new test file %s has %d lines, exceeds new-test-file ratchet limit (%d)", clean, lines, newTestMax))
			}
		}
	}
	return failures
}

func sortedKeys(lines map[string]int) []string {
	keys := make([]string, 0, len(lines))
	for key := range lines {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

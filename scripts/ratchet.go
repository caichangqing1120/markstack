//go:build ignore

package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"markstack/internal/ratchet"
)

func gitRun(root string, args ...string) error {
	cmdArgs := append([]string{"-C", root}, args...)
	cmd := exec.Command("git", cmdArgs...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// gitPaths reads NUL-delimited Git output so paths with non-ASCII bytes or
// special characters stay raw instead of being quoted or trimmed.
func gitPaths(root string, args ...string) ([]string, error) {
	cmdArgs := append([]string{"-C", root}, args...)
	cmd := exec.Command("git", cmdArgs...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	raw := stdout.String()
	if raw == "" {
		return nil, nil
	}
	raw = strings.TrimSuffix(raw, "\x00")
	var paths []string
	for _, entry := range strings.Split(raw, "\x00") {
		if entry == "" {
			continue
		}
		paths = append(paths, filepath.ToSlash(entry))
	}
	return paths, nil
}

func scanRootsFor(opts ratchet.Options) []string {
	if len(opts.ScanRoots) > 0 {
		return opts.ScanRoots
	}
	return []string{"cmd", "internal", "assets", "scripts"}
}

func eligibleNewPath(rel string, roots []string) bool {
	rel = filepath.ToSlash(filepath.Clean(rel))
	if strings.HasPrefix(rel, "../") || rel == ".." {
		return false
	}
	inRoot := false
	for _, root := range roots {
		root = strings.Trim(filepath.ToSlash(filepath.Clean(root)), "/")
		if rel == root || strings.HasPrefix(rel, root+"/") {
			inRoot = true
			break
		}
	}
	if !inRoot {
		return false
	}
	for _, part := range strings.Split(rel, "/") {
		if strings.HasPrefix(part, ".") || part == "testdata" {
			return false
		}
	}
	return strings.HasSuffix(rel, ".go")
}

func main() {
	dir := flag.String("dir", "cmd/markstack", "directory of production Go files to analyze")
	rootFlag := flag.String("root", "", "repository root (defaults to two levels above -dir)")
	limitsPath := flag.String("limits", "scripts/ratchet.json", "path to ratchet limits JSON")
	newFileBase := flag.String("new-file-base", "", "baseline commit for new-file line gates (defaults to limits.newFileBaseCommit)")
	newFileMax := flag.Int("new-file-max", 0, "max lines for newly added production .go files")
	newTestFileMax := flag.Int("new-test-file-max", 0, "max lines for newly added *_test.go files")
	flag.Parse()

	root := *rootFlag
	if root == "" {
		root = filepath.Clean(filepath.Join(*dir, "..", ".."))
	}
	root, err := filepath.Abs(root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "FAIL: resolve root: %v\n", err)
		os.Exit(1)
	}

	limits, err := ratchet.LoadLimits(*limitsPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "FAIL: %v\n", err)
		os.Exit(1)
	}
	opts := ratchet.DefaultOptions()
	opts.BaselineNewFileMax = *newFileMax
	if opts.BaselineNewFileMax <= 0 {
		opts.BaselineNewFileMax = limits.MaxNewFileLines
	}
	opts.BaselineNewTestFileMax = *newTestFileMax
	if opts.BaselineNewTestFileMax <= 0 {
		opts.BaselineNewTestFileMax = limits.MaxNewTestFileLines
	}
	baseCommit := *newFileBase
	if baseCommit == "" {
		baseCommit = limits.NewFileBaseCommit
	}

	report, prodLines, testLines, err := ratchet.AnalyzeRepo(root, *dir, opts)
	if err != nil {
		fmt.Fprintf(os.Stderr, "FAIL: %v\n", err)
		os.Exit(1)
	}

	if baseCommit != "" {
		if err := gitRun(root, "cat-file", "-e", baseCommit+"^{commit}"); err != nil {
			fmt.Fprintf(os.Stderr, "FAIL: new-file baseline commit %q is unreachable in %s (fetch full history with fetch-depth: 0): %v\n", baseCommit, root, err)
			os.Exit(1)
		}
		var added []string
		seen := map[string]bool{}
		add := func(lines []string, err error) error {
			if err != nil {
				return err
			}
			for _, line := range lines {
				if !seen[line] {
					seen[line] = true
					added = append(added, line)
				}
			}
			return nil
		}
		if err := add(gitPaths(root, "diff", "--no-renames", "-z", "--name-only", "--diff-filter=A", baseCommit, "HEAD")); err != nil {
			fmt.Fprintf(os.Stderr, "FAIL: %v\n", err)
			os.Exit(1)
		}
		if err := add(gitPaths(root, "diff", "--cached", "--no-renames", "-z", "--name-only", "--diff-filter=A")); err != nil {
			fmt.Fprintf(os.Stderr, "FAIL: %v\n", err)
			os.Exit(1)
		}
		if err := add(gitPaths(root, "ls-files", "-z", "--others", "--exclude-standard")); err != nil {
			fmt.Fprintf(os.Stderr, "FAIL: %v\n", err)
			os.Exit(1)
		}
		roots := scanRootsFor(opts)
		for _, rel := range added {
			if !eligibleNewPath(rel, roots) {
				continue
			}
			clean := filepath.ToSlash(filepath.Clean(rel))
			if _, ok := prodLines[clean]; ok {
				opts.NewProdFiles = append(opts.NewProdFiles, clean)
			} else if _, ok := testLines[clean]; ok {
				opts.NewTestFiles = append(opts.NewTestFiles, clean)
			}
		}
		sort.Strings(opts.NewProdFiles)
		sort.Strings(opts.NewTestFiles)
	}

	fmt.Printf("ratchet (AST, %d files): model fields %d/%d, model methods %d/%d\n",
		report.FilesParsed, report.ModelFields, limits.MaxModelFields, report.ModelMethods, limits.MaxModelMethods)
	fmt.Printf("ratchet (AST): func(*model) free functions %d (total *model routines %d/%d), flattened subsystem fields %d/%d (%d top-level + %d across %d subsystem structs)\n",
		report.ModelFreeFuncs, report.TotalModelRoutines, limits.MaxTotalModelRoutines,
		report.FlattenedFields, limits.MaxFlattenedFields,
		report.TopLevelFields, report.SubsystemFields, report.SubsystemCount)
	fmt.Printf("ratchet (repo): cmd/markstack %d files / %d lines; production %d files / %d lines (max %s %d); tests %d files / %d lines (max %s %d)\n",
		report.FilesParsed, report.CmdTotalLines,
		report.ProdFilesScanned, report.ProdTotalLines, report.MaxProdFilePath, report.MaxProdFileLines,
		report.TestFilesScanned, report.TestTotalLines, report.MaxTestFilePath, report.MaxTestFileLines)
	if len(opts.NewProdFiles) > 0 || len(opts.NewTestFiles) > 0 {
		fmt.Printf("ratchet (new files vs %s): production %d (limit %d), tests %d (limit %d)\n",
			baseCommit, len(opts.NewProdFiles), opts.BaselineNewFileMax, len(opts.NewTestFiles), opts.BaselineNewTestFileMax)
	}

	failures := ratchet.CheckRepoLimits(root, report, prodLines, testLines, limits, opts)
	if len(failures) > 0 {
		for _, msg := range failures {
			fmt.Fprintf(os.Stderr, "FAIL: %s\n", msg)
		}
		os.Exit(1)
	}
}

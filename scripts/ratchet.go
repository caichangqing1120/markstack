//go:build ignore

package main

import (
	"flag"
	"fmt"
	"os"

	"markstack/internal/ratchet"
)

func main() {
	dir := flag.String("dir", "cmd/markstack", "directory of production Go files to analyze")
	limitsPath := flag.String("limits", "scripts/ratchet.json", "path to ratchet limits JSON")
	flag.Parse()

	limits, err := ratchet.LoadLimits(*limitsPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "FAIL: %v\n", err)
		os.Exit(1)
	}
	report, err := ratchet.AnalyzeDir(*dir, ratchet.DefaultOptions())
	if err != nil {
		fmt.Fprintf(os.Stderr, "FAIL: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("ratchet (AST, %d files): model fields %d/%d, model methods %d/%d\n",
		report.FilesParsed, report.ModelFields, limits.MaxModelFields, report.ModelMethods, limits.MaxModelMethods)
	fmt.Printf("ratchet (AST): func(*model) free functions %d (total *model routines %d/%d), flattened subsystem fields %d/%d (%d top-level + %d across %d subsystem structs)\n",
		report.ModelFreeFuncs, report.TotalModelRoutines, limits.MaxTotalModelRoutines,
		report.FlattenedFields, limits.MaxFlattenedFields,
		report.TopLevelFields, report.SubsystemFields, report.SubsystemCount)

	failures := ratchet.CheckLimits(report, limits)
	if len(failures) > 0 {
		for _, msg := range failures {
			fmt.Fprintf(os.Stderr, "FAIL: %s\n", msg)
		}
		os.Exit(1)
	}
}

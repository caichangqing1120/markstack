package publication

import (
	"context"
	"errors"
	"maps"
	"strings"

	"markstack/internal/exportpdf"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

type RepairTrial struct {
	Result       Result
	Source       string
	Layout       exportpdf.Repairs
	Patches      []session.Patch
	Passes       int
	NeedsRecheck bool
	Unresolved   map[int]bool // Original block IDs, independent of page numbers.
	Unverified   map[int]bool // The attempted layout crossed the proof boundary.
}

// RenderRepairTrial applies selected changes to a private copy and verifies
// pagination before any caller can install the result.
func (r Build) RenderRepairTrial(ctx context.Context, changes []RepairChange) (RepairTrial, error) {
	layout := exportpdf.Repairs{Blocks: map[int]exportpdf.BlockRepair{}, KeyLabels: map[rune]bool{}}
	maps.Copy(layout.Blocks, r.Repairs.Blocks)
	maps.Copy(layout.KeyLabels, r.Repairs.KeyLabels)
	layout.BalanceParagraphs = r.Repairs.BalanceParagraphs
	layout.CodepointLabels = r.Repairs.CodepointLabels
	var patches []session.Patch
	var output strings.Builder
	last := 0
	for _, change := range changes {
		if !change.Selected {
			continue
		}
		issue := change.Issue
		block := layout.Blocks[issue.Block]
		switch change.Mode {
		case "dedupe":
			if r.Rich || r.Offset != 0 || r.Original != r.Source || issue.Start < last || !repairablePunctuation(r.Source, issue) {
				return RepairTrial{}, workspace.ErrConflict
			}
			output.WriteString(r.Source[last:issue.Start])
			output.WriteString(issue.Replacement)
			patches = append(patches, session.Patch{Start: issue.Start, End: issue.End, Text: issue.Replacement})
			last = issue.End
			continue
		case "label":
			layout.KeyLabels[rune(issue.Number)] = true
			continue
		case "next":
			block.BreakBefore = true
		case "compact-flow", "sequence-pages", "fit-diagram":
			block.CompactDiagram = true
			block.Orientation = change.Orientation
		case "wide-table":
			block.LandscapeTable = true
		case "balance":
			block.Balance = true
		case "wrap72":
			block.CodeColumns = 72
		case "wrap88":
			block.CodeColumns = 88
		case "wrap96":
			block.CodeColumns = 96
		default:
			return RepairTrial{}, errors.New("invalid publication repair")
		}
		layout.Blocks[issue.Block] = block
	}
	if len(patches) > 0 {
		output.WriteString(r.Source[last:])
		r.Source = output.String()
		r.Original = r.Source
	}
	return recheckPagination(ctx, r, layout, changes, patches)
}

// Re-render the private source after removing each rejected layout rule.
func recheckPagination(ctx context.Context, r Build, layout exportpdf.Repairs, changes []RepairChange, patches []session.Patch) (RepairTrial, error) {
	trial := RepairTrial{
		Source: r.Source, Patches: patches, Layout: layout,
		Unresolved: make(map[int]bool), Unverified: make(map[int]bool),
	}
	original := r.Repairs.Blocks
	for {
		if err := ctx.Err(); err != nil {
			return RepairTrial{}, err
		}
		r.Repairs = trial.Layout
		result, err := r.Render(ctx)
		if err != nil {
			return RepairTrial{}, err
		}
		trial.Result = result
		trial.Passes++
		if !trial.CheckPagination(changes, original) {
			return trial, nil
		}
	}
}

// Each retry removes only rules that actually failed. Retain earlier edits
// to the same block (for example, soft wrapping) and all successful rules.
func (trial *RepairTrial) CheckPagination(changes []RepairChange, original map[int]exportpdf.BlockRepair) bool {
	const maxPasses = 3
	retry := false
	for _, change := range changes {
		id := change.Issue.Block
		if !change.Selected || !change.NeedsVerification() || trial.Unresolved[id] {
			continue
		}
		if trial.OutsideProof(change) {
			trial.Unverified[id] = true
		} else if change.Issue.Kind == "wide-table" {
			if trial.Result.Proof.Tables[id].FitsLandscape() {
				continue
			}
		} else if change.Issue.Kind == "diagram-text" {
			if trial.Result.Diagrams[id].Pt >= MinimumDiagramPt {
				continue
			}
		} else if !trial.Result.Stranded[id] {
			continue
		}
		trial.Unresolved[id] = true
		if trial.Passes >= maxPasses {
			// This PDF still contains a failed rule. Never install it.
			trial.NeedsRecheck = true
			continue
		}
		block := trial.Layout.Blocks[id]
		if change.Issue.Kind == "wide-table" {
			block.LandscapeTable = original[id].LandscapeTable
		} else if change.Issue.Kind == "diagram-text" {
			block.CompactDiagram = original[id].CompactDiagram
			block.Orientation = original[id].Orientation
		} else {
			block.Balance, block.BreakBefore = original[id].Balance, original[id].BreakBefore
		}
		if block == (exportpdf.BlockRepair{}) {
			delete(trial.Layout.Blocks, id)
		} else {
			trial.Layout.Blocks[id] = block
		}
		retry = true
	}
	return retry
}

func (change RepairChange) pagination() bool {
	return change.Issue.Kind == "orphan-heading" || change.Issue.Kind == "orphan-line"
}

func (change RepairChange) NeedsVerification() bool {
	return change.pagination() || change.Issue.Kind == "diagram-text" || change.Issue.Kind == "wide-table"
}

func (trial *RepairTrial) OutsideProof(change RepairChange) bool {
	id := change.Issue.Block
	if change.Issue.Kind == "wide-table" {
		return trial.Unverified[id] || !trial.Result.Proof.Tables[id].Previewed
	}
	if change.Issue.Kind == "diagram-text" {
		return trial.Unverified[id] || trial.Result.Diagrams[id].Pt <= 0
	}
	return change.pagination() && (trial.Unverified[id] || trial.Result.Proof.Truncated && id > trial.Result.VerifiedThrough)
}

func (trial *RepairTrial) Pending(change RepairChange) bool {
	return change.Selected && change.NeedsVerification() && (trial.Unresolved[change.Issue.Block] || trial.OutsideProof(change))
}

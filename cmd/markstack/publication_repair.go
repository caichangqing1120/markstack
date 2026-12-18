package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/text"
	"markstack/internal/exportpdf"
	"markstack/internal/publication"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

// A change represents a single decision. Several long lines in one listing
// share the same wrap setting. Text fixes are always individual source ranges.
type repairChange struct {
	issue    publication.Issue
	count    int
	mode     string
	selected bool
}

type repairTrial struct {
	result  publicationResult
	source  string
	layout  exportpdf.Repairs
	patches []session.Patch
}

type publicationRepair struct {
	changes  []repairChange
	plan     panelScan[[]repairChange]
	render   panelScan[repairTrial]
	trial    repairTrial
	provider string
	fallback bool
	err      error
	active   int
	scroll   float32
	view     int
}

type appliedRepair struct {
	textChanged bool
	revision    uint64
	page        int
	scroll      float32
}

func (review *publicationRepair) ready() bool {
	return review.plan.ready == nil && review.render.ready == nil && review.err == nil && review.trial.source != ""
}

func (p *publicationPanel) stopRepair() {
	if p.repair != nil {
		p.repair.plan.stop()
		p.repair.render.stop()
		p.repair = nil
	}
}

func (p *publicationPanel) repairChoices(s *model) []repairChange {
	r := p.request
	canEdit := !r.rich && !p.selection && s.mode != readMode && r.offset == 0 && r.source == r.original
	var changes []repairChange
	type group struct {
		kind  string
		block int
	}
	grouped := make(map[group]int)
	for _, issue := range p.result.issues {
		if issue.Generated {
			continue
		}
		var mode string
		key := group{issue.Kind, issue.Block}
		var tag string
		if issue.Block > 0 && issue.Block <= len(p.result.proof.BlockTags) {
			tag = p.result.proof.BlockTags[issue.Block-1]
		}
		switch issue.Kind {
		case "punctuation":
			if !canEdit || !repairablePunctuation(r.source, issue) {
				continue
			}
			mode = "dedupe"
			key.block = issue.Start
		case "wide-code":
			if tag != "pre" || issue.Page == 0 {
				continue
			}
			mode = "wrap88"
		case "orphan-heading":
			mode = "next"
		case "orphan-line":
			mode = "next"
			if tag == "p" {
				mode = "balance"
			}
		case "glyph":
			block := p.result.proof.KeyLabelBlocks[rune(issue.Number)]
			if block == 0 {
				continue
			}
			if issue.Block != block {
				issue.Block, issue.Line = block, 0
				issue.Page = repairPage(&p.result, issue) + 1
			}
			key.block = issue.Number
			mode = "label"
		default:
			continue
		}
		if i, ok := grouped[key]; ok {
			changes[i].count++
			continue
		}
		grouped[key] = len(changes)
		changes = append(changes, repairChange{issue: issue, count: 1, mode: mode, selected: true})
	}
	return changes
}

func repairablePunctuation(source string, issue publication.Issue) bool {
	return issue.Kind == "punctuation" && !issue.Generated && issue.Start >= 0 && issue.End > issue.Start && issue.End <= len(source) && utf8.RuneCountInString(issue.Replacement) == 1 && strings.Contains("，。、！？：；", issue.Replacement) && source[issue.Start:issue.End] == issue.Replacement+issue.Replacement
}

func (p *publicationPanel) beginRepair(s *model, useAI bool) {
	if p.repair != nil || p.applied != nil {
		return
	}
	if err := p.verify(s); err != nil {
		p.message = err.Error()
		return
	}
	changes := p.repairChoices(s)
	if len(changes) == 0 {
		return
	}
	review := &publicationRepair{changes: changes}
	p.repair = review
	p.message = ""
	if useAI && s.ai.aiEnabled() {
		review.requestPlan(s, p)
	} else {
		review.reflow(s, p.request)
	}
	s.invalidator.Invalidate()
}

func (review *publicationRepair) drain(s *model, p *publicationPanel) {
	if plan, ok := review.plan.receive(); ok {
		if plan.err != nil {
			review.fallback = true
		} else {
			review.changes = plan.data
			for i, change := range review.changes {
				if change.selected {
					review.active = i
					break
				}
			}
		}
		review.reflow(s, p.request)
	}
	if trial, ok := review.render.receive(); ok {
		review.trial, review.err = trial.data, trial.err
	}
}

func (review *publicationRepair) selectedCounts() (count, edits int) {
	for _, change := range review.changes {
		if change.selected {
			count++
			if change.mode == "dedupe" {
				edits++
			}
		}
	}
	return count, edits
}

func (review *publicationRepair) reflow(s *model, r publicationRequest) {
	review.render.stop()
	review.trial = repairTrial{}
	review.err = nil
	if count, _ := review.selectedCounts(); count == 0 {
		return
	}
	changes := slices.Clone(review.changes)
	review.render.start(s.invalidator.Invalidate, func(ctx context.Context) (repairTrial, error) {
		select {
		case <-ctx.Done():
			return repairTrial{}, ctx.Err()
		case <-time.After(85 * time.Millisecond):
		}
		return renderRepairTrial(ctx, r, changes)
	})
}

func renderRepairTrial(ctx context.Context, r publicationRequest, changes []repairChange) (repairTrial, error) {
	layout := exportpdf.Repairs{Blocks: map[int]exportpdf.BlockRepair{}, KeyLabels: map[rune]bool{}}
	var patches []session.Patch
	var output strings.Builder
	last := 0
	allSplits := true
	for _, change := range changes {
		if !change.selected {
			if change.issue.Kind == "orphan-line" {
				allSplits = false
			}
			continue
		}
		issue := change.issue
		block := layout.Blocks[issue.Block]
		switch change.mode {
		case "dedupe":
			if r.rich || r.offset != 0 || r.original != r.source || issue.Start < last || !repairablePunctuation(r.source, issue) {
				return repairTrial{}, workspace.ErrConflict
			}
			output.WriteString(r.source[last:issue.Start])
			output.WriteString(issue.Replacement)
			patches = append(patches, session.Patch{Start: issue.Start, End: issue.End, Text: issue.Replacement})
			last = issue.End
			continue
		case "label":
			layout.KeyLabels[rune(issue.Number)] = true
			continue
		case "next":
			block.BreakBefore = true
		case "balance":
			block.Balance = true
			layout.BalanceParagraphs = true
		case "wrap72":
			block.CodeColumns = 72
		case "wrap88":
			block.CodeColumns = 88
		case "wrap96":
			block.CodeColumns = 96
		default:
			return repairTrial{}, errors.New("invalid publication repair")
		}
		layout.Blocks[issue.Block] = block
	}
	if len(patches) > 0 {
		output.WriteString(r.source[last:])
		r.source = output.String()
		r.original = r.source
	}
	layout.BalanceParagraphs = layout.BalanceParagraphs && allSplits
	r.repairs = layout
	result, err := r.render(ctx)
	if err != nil {
		return repairTrial{}, err
	}
	return repairTrial{result: result, layout: layout, source: r.source, patches: patches}, nil
}

// Install exactly the bytes already reviewed. An automatic save may have
// advanced p.request.revision since the worker started, so retain that revision.
func (p *publicationPanel) acceptRepairs(s *model) {
	review := p.repair
	if review == nil || !review.ready() {
		return
	}
	if err := p.verify(s); err != nil {
		review.err = err
		return
	}
	trial := review.trial
	d := p.request.identity.document
	undo := &appliedRepair{textChanged: len(trial.patches) > 0, page: p.page, scroll: p.scroll}
	if undo.textChanged {
		if p.selection || p.request.rich || s.mode == readMode || d.ReadOnly() || p.request.offset != 0 || p.request.source != p.request.original {
			review.err = workspace.ErrReadOnlyPreview
			return
		}
		before := d.Editor.Selection()
		// Each patch removes exactly one of two identical punctuation marks.
		mapCaret := func(pos int) int {
			offset := d.Editor.ByteOffset(pos)
			for _, patch := range trial.patches {
				if patch.End <= offset {
					pos--
				}
			}
			return pos
		}
		after := text.Range{Start: mapCaret(before.Start), End: mapCaret(before.End)}
		if err := d.ApplyPatches(trial.patches, before, after); err != nil {
			review.err = err
			return
		}
		p.request.source, p.request.original = trial.source, trial.source
		s.resetDocumentView()
	}
	undo.revision = d.Editor.TrackEdits()
	p.request.repairs = trial.layout
	p.result = trial.result
	p.applied = undo
	p.stopRepair()
	p.page = min(p.page, max(0, len(p.result.proof.Pages)-1))
	p.previousPage = -1
	p.width, p.issueScroll = 0, 0
	s.invalidator.Invalidate()
}

func (p *publicationPanel) undoRepairs(s *model) {
	undo := p.applied
	if undo == nil {
		return
	}
	if err := p.verify(s); err != nil {
		p.message = err.Error()
		return
	}
	doc := p.request.identity.document
	if undo.textChanged {
		if s.mode == readMode || doc.ReadOnly() || doc.Editor.TrackEdits() != undo.revision || !doc.Editor.Undo() {
			p.message = workspace.ErrConflict.Error()
			return
		}
		s.resetDocumentView()
	}
	p.page, p.scroll = undo.page, undo.scroll
	p.previousPage = -1
	p.applied = nil
	p.refresh(s)
}

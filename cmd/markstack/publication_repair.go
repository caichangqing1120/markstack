package main

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/vivaui/viva/text"

	"markstack/internal/exportpdf"
	"markstack/internal/publication"
	"markstack/internal/workspace"
)

type publicationRepair struct {
	changes        []publication.RepairChange
	manual         map[int]bool // Failed decisions retained across checkbox changes in this review.
	plan           panelScan[[]publication.RepairChange]
	render         panelScan[publication.RepairTrial]
	trial          publication.RepairTrial
	provider       string
	skippedAll     bool
	fallback       bool
	err            error
	active         int
	scroll         float32
	view           int
	part           int
	previousView   int
	detail         bool
	detailPosition float32 // Fraction of the scrollable height, shared by both sheets.
	detailExtent   float32
	guidance       bool
	comparison     *publicationRepair // Completed trial to return to from manual guidance.
}

type appliedRepair struct {
	previous       *appliedRepair
	layout         exportpdf.Repairs
	unresolved     map[int]bool
	textChanged    bool
	beforeRevision uint64
	revision       uint64
	page           int
	scroll         float32
}

func (review *publicationRepair) ready() bool {
	return review.plan.ready == nil && review.render.ready == nil && review.err == nil && review.trial.Source != ""
}

func (p *publicationPanel) stopRepair() {
	if p.repair != nil {
		p.repair.plan.stop()
		p.repair.render.stop()
		p.repair = nil
	}
}

func (p *publicationPanel) repairChoices(s *model) []publication.RepairChange {
	if p.err != nil {
		return nil
	}
	r := p.request
	canEdit := !r.Rich && !p.selection && s.mode != readMode && r.Offset == 0 && r.Source == r.Original
	var unresolved map[int]bool
	if p.applied != nil {
		unresolved = p.applied.unresolved
	}
	return p.result.RepairChoices(r.Source, canEdit, unresolved)
}

func (p *publicationPanel) beginRepair(s *model, useAI bool) {
	if p.repair != nil || !p.open || p.scan.ready != nil || p.uploading.ready != nil {
		return
	}
	if !p.request.matches(s) {
		p.message = workspace.ErrConflict.Error()
		return
	}
	// A failed renderer may still have source checks. Allow guidance only.
	changes := p.repairChoices(s)
	if len(changes) == 0 {
		if len(p.result.Issues) > 0 {
			for _, issue := range p.result.Issues {
				changes = append(changes, publication.RepairChange{Issue: issue})
			}
			p.repair = &publicationRepair{changes: changes, guidance: true}
			s.invalidator.Invalidate()
		}
		return
	}
	if err := p.verify(s); err != nil {
		p.message = err.Error()
		return
	}
	p.result.NameChanges(changes)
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
			count, _ := review.selectedCounts()
			review.skippedAll = count == 0
			for i, change := range review.changes {
				if change.Selected {
					review.active = i
					break
				}
			}
		}
		review.reflow(s, p.request)
	}
	if trial, ok := review.render.receive(); ok {
		review.trial, review.err = trial.data, trial.err
		if trial.err == nil {
			if review.manual == nil {
				review.manual = make(map[int]bool)
			}
			for _, change := range review.changes {
				if change.NeedsVerification() && change.Selected {
					delete(review.manual, change.Issue.Block)
				}
			}
			maps.Copy(review.manual, review.trial.Unresolved)
			review.changes, review.active = review.trial.Result.MergeFindings(&p.result, review.changes, review.active)
		}
	}
}

func (review *publicationRepair) selectedCounts() (count, edits int) {
	for _, change := range review.changes {
		if change.Selected {
			count++
			if change.Mode == "dedupe" {
				edits++
			}
		}
	}
	return count, edits
}

func (review *publicationRepair) reflow(s *model, r publicationRequest) {
	review.render.stop()
	review.part = 0
	review.detailPosition = 0
	review.trial = publication.RepairTrial{}
	review.err = nil
	if count, _ := review.selectedCounts(); count == 0 {
		return
	}
	review.skippedAll = false
	changes := slices.Clone(review.changes)
	review.render.start(s.invalidator.Invalidate, func(ctx context.Context) (publication.RepairTrial, error) {
		select {
		case <-ctx.Done():
			return publication.RepairTrial{}, ctx.Err()
		case <-time.After(85 * time.Millisecond):
		}
		return r.RenderRepairTrial(ctx, changes)
	})
}

func (review *publicationRepair) effectiveCount() int {
	count := 0
	for _, change := range review.changes {
		if change.Selected && !review.trial.Pending(change) {
			count++
		}
	}
	return count
}

// Install exactly the bytes already reviewed. An automatic save may have
// advanced p.request.revision since the worker started, so retain that revision.
func (p *publicationPanel) acceptRepairs(s *model) {
	review := p.repair
	if review == nil || !review.ready() || review.trial.NeedsRecheck || review.effectiveCount() == 0 {
		return
	}
	if err := p.verify(s); err != nil {
		review.err = err
		return
	}
	trial := review.trial
	d := p.request.identity.document
	undo := &appliedRepair{
		previous: p.applied, layout: p.request.Repairs, unresolved: make(map[int]bool),
		textChanged: len(trial.Patches) > 0, page: p.page, scroll: p.scroll,
	}
	if p.applied != nil {
		maps.Copy(undo.unresolved, p.applied.unresolved)
	}
	maps.Copy(undo.unresolved, review.manual)
	maps.Copy(undo.unresolved, trial.Unresolved)
	if undo.textChanged {
		if p.selection || p.request.Rich || s.mode == readMode || d.ReadOnly() || p.request.Offset != 0 || p.request.Source != p.request.Original {
			review.err = workspace.ErrReadOnlyPreview
			return
		}
		undo.beforeRevision = d.Editor.TrackEdits()
		before := d.Editor.Selection()
		// Each patch removes exactly one of two identical punctuation marks.
		mapCaret := func(pos int) int {
			offset := d.Editor.ByteOffset(pos)
			for _, patch := range trial.Patches {
				if patch.End <= offset {
					pos--
				}
			}
			return pos
		}
		after := text.Range{Start: mapCaret(before.Start), End: mapCaret(before.End)}
		if err := d.ApplyPatches(trial.Patches, before, after); err != nil {
			review.err = err
			return
		}
		p.request.Source, p.request.Original = trial.Source, trial.Source
		undo.revision = d.Editor.TrackEdits()
		s.resetDocumentView()
	}
	if review.active >= 0 && review.active < len(review.changes) {
		change := review.changes[review.active]
		if change.Selected && change.NeedsVerification() && !trial.Pending(change) {
			if first, last := publication.RepairRange(&trial.Result, change.Issue); first >= 0 {
				p.page = min(first+review.part, last)
			}
		}
	}
	p.request.Repairs = trial.Layout
	p.setResult(trial.Result)
	p.applied = undo
	p.stopRepair()
	p.page = min(p.page, max(0, len(p.result.Proof.Pages)-1))
	if p.options.Mode == 1 {
		p.page -= p.page % 2
	}
	p.previousPage = -1
	p.width, p.issueScroll = 0, 0
	s.invalidator.Invalidate()
}

func (p *publicationPanel) undoRepairs(s *model) {
	undo := p.applied
	if undo == nil {
		return
	}
	if err := p.verifySource(s); err != nil {
		p.message = err.Error()
		return
	}
	doc := p.request.identity.document
	if undo.textChanged {
		if s.mode == readMode || doc.ReadOnly() || doc.Editor.TrackEdits() != undo.revision || !doc.Editor.Undo() {
			p.message = workspace.ErrConflict.Error()
			return
		}
		p.request.Original = doc.Editor.CommittedString()
		p.request.Source = p.request.Original
		// Advance only the preceding source edit we actually undid back to.
		// Layout-only rounds never own or retarget the editor's undo stack.
		for prev := undo.previous; prev != nil; prev = prev.previous {
			if prev.textChanged {
				if prev.revision == undo.beforeRevision {
					prev.revision = doc.Editor.TrackEdits()
				}
				break
			}
		}
		s.resetDocumentView()
	}
	p.page, p.scroll = undo.page, undo.scroll
	p.previousPage = -1
	p.request.Repairs = undo.layout
	p.applied = undo.previous
	p.refresh(s)
}

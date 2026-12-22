package main

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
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
	issue       publication.Issue
	title       string
	count       int
	mode        string
	orientation exportpdf.DiagramOrientation
	selected    bool
	added       bool // A new pagination finding surfaced by the current selection.
}

type repairTrial struct {
	result       publicationResult
	source       string
	layout       exportpdf.Repairs
	patches      []session.Patch
	passes       int
	needsRecheck bool
	unresolved   map[int]bool // Original block IDs, independent of page numbers.
	unverified   map[int]bool // The attempted layout crossed the proof boundary.
}

type publicationRepair struct {
	changes        []repairChange
	manual         map[int]bool // Failed decisions retained across checkbox changes in this review.
	plan           panelScan[[]repairChange]
	render         panelScan[repairTrial]
	trial          repairTrial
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
	if p.err != nil {
		return nil
	}
	r := p.request
	canEdit := !r.Rich && !p.selection && s.mode != readMode && r.Offset == 0 && r.Source == r.Original
	var changes []repairChange
	type group struct {
		kind  string
		block int
	}
	grouped := make(map[group]int)
	for _, issue := range p.result.Issues {
		if issue.Generated {
			continue
		}
		var mode string
		key := group{issue.Kind, issue.Block}
		var tag string
		if issue.Block > 0 && issue.Block <= len(p.result.Proof.BlockTags) {
			tag = p.result.Proof.BlockTags[issue.Block-1]
		}
		switch issue.Kind {
		case "diagram-text":
			mode = p.result.Diagrams[issue.Block].Mode
			if mode == "" || issue.Start < 0 || p.applied != nil && p.applied.unresolved[issue.Block] {
				continue
			}
		case "wide-table":
			if tag != "table" || !p.result.Proof.Tables[issue.Block].Previewed || p.applied != nil && p.applied.unresolved[issue.Block] {
				continue
			}
			mode = "wide-table"
		case "punctuation":
			if !canEdit || !repairablePunctuation(r.Source, issue) {
				continue
			}
			mode = "dedupe"
			key.block = issue.Start
		case "wide-code":
			if tag != "pre" || issue.Page == 0 {
				continue
			}
			mode = "wrap88"
		case "orphan-heading", "orphan-line":
			// A landscape table already moves to a new sheet with its header.
			if _, planned := grouped[group{"wide-table", issue.Block}]; planned {
				continue
			}
			if p.applied != nil && p.applied.unresolved[issue.Block] {
				continue
			}
			mode = paginationMode(tag)
		case "glyph":
			block := p.result.Proof.KeyLabelBlocks[rune(issue.Number)]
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
			changes[i].count += max(1, issue.CodeLines)
			continue
		}
		grouped[key] = len(changes)
		changes = append(changes, repairChange{issue: issue, count: max(1, issue.CodeLines), mode: mode, selected: true})
	}
	return changes
}

func paginationMode(tag string) string {
	if tag == "p" {
		return "balance"
	}
	return "next"
}

func repairablePunctuation(source string, issue publication.Issue) bool {
	return issue.Kind == "punctuation" && !issue.Generated && issue.Start >= 0 && issue.End > issue.Start && issue.End <= len(source) && utf8.RuneCountInString(issue.Replacement) == 1 && strings.Contains("，。、！？：；", issue.Replacement) && source[issue.Start:issue.End] == issue.Replacement+issue.Replacement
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
				changes = append(changes, repairChange{issue: issue})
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
	p.result.nameChanges(changes)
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
		if trial.err == nil {
			if review.manual == nil {
				review.manual = make(map[int]bool)
			}
			for _, change := range review.changes {
				if change.needsVerification() && change.selected {
					delete(review.manual, change.issue.Block)
				}
			}
			maps.Copy(review.manual, review.trial.unresolved)
			review.updateAddedFindings(&p.result)
		}
	}
}

type proofTitle struct {
	strings.Builder
	baseline float64
}

func (title *proofTitle) add(op exportpdf.ProofItem) {
	if op.Text == "" {
		return
	}
	if title.Len() > 0 && op.Y != title.baseline {
		last, _ := utf8.DecodeLastRuneInString(title.String())
		next, _ := utf8.DecodeRuneInString(op.Text)
		if unicode.Is(unicode.Latin, last) && unicode.Is(unicode.Latin, next) {
			title.WriteByte(' ')
		}
	}
	title.WriteString(op.Text)
	title.baseline = op.Y
}

// Use the preceding heading to distinguish similar diagrams in the local list.
// Scan the proof once even when hundreds of diagrams need attention.
func (out *publicationResult) nameChanges(changes []repairChange) {
	targets := make(map[int]*repairChange)
	for i, change := range changes {
		switch change.issue.Kind {
		case "diagram-text", "wide-table":
			targets[change.issue.Block] = &changes[i]
		case "orphan-heading":
			changes[i].title = out.headingTitle(change.issue)
		}
	}
	var heading int
	var title proofTitle
	for _, page := range out.Proof.Pages {
		if len(targets) == 0 {
			break
		}
		for _, op := range page {
			if op.Running || op.Block <= 0 {
				continue
			}
			if op.Heading {
				if op.Block != heading {
					heading = op.Block
					title.Reset()
				}
				title.add(op)
			} else if target := targets[op.Block]; target != nil {
				target.title = strings.TrimSpace(title.String())
				delete(targets, op.Block)
			}
		}
	}
}

// Heading text is only needed for the local review, never in the provider payload.
func (out *publicationResult) headingTitle(issue publication.Issue) string {
	if issue.Kind != "orphan-heading" || issue.Page < 1 || issue.Page > len(out.Proof.Pages) {
		return ""
	}
	var title proofTitle
	for _, op := range out.Proof.Pages[issue.Page-1] {
		if op.Heading && op.Block == issue.Block {
			title.add(op)
		}
	}
	return strings.TrimSpace(title.String())
}

// Offer new page breaks as independent, unchecked decisions. Do not resurrect
// findings from previous rounds or from the next batch of a capped list.
func (review *publicationRepair) updateAddedFindings(before *publicationResult) {
	after := &review.trial.result
	known := make(map[int]bool)
	keep := review.changes[:0]
	for i, change := range review.changes {
		if change.added && !change.selected && !after.Stranded[change.issue.Block] {
			if i < review.active {
				review.active--
			}
			continue
		}
		if change.pagination() || change.issue.Kind == "wide-table" {
			known[change.issue.Block] = true
		}
		keep = append(keep, change)
	}
	review.changes = keep
	review.active = min(review.active, len(keep)-1)
	for _, issue := range after.Issues {
		if len(review.changes) >= publication.MaxIssues {
			break
		}
		id := issue.Block
		if issue.Generated || id < 1 || id > len(after.Proof.BlockTags) || before.Stranded[id] || known[id] {
			continue
		}
		change := repairChange{issue: issue, count: 1, added: true}
		if !change.pagination() {
			continue
		}
		change.mode = paginationMode(after.Proof.BlockTags[id-1])
		change.title = after.headingTitle(issue)
		review.changes = append(review.changes, change)
		known[id] = true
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
	review.part = 0
	review.detailPosition = 0
	review.trial = repairTrial{}
	review.err = nil
	if count, _ := review.selectedCounts(); count == 0 {
		return
	}
	review.skippedAll = false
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
	maps.Copy(layout.Blocks, r.Repairs.Blocks)
	maps.Copy(layout.KeyLabels, r.Repairs.KeyLabels)
	layout.BalanceParagraphs = r.Repairs.BalanceParagraphs
	layout.CodepointLabels = r.Repairs.CodepointLabels
	var patches []session.Patch
	var output strings.Builder
	last := 0
	for _, change := range changes {
		if !change.selected {
			continue
		}
		issue := change.issue
		block := layout.Blocks[issue.Block]
		switch change.mode {
		case "dedupe":
			if r.Rich || r.Offset != 0 || r.Original != r.Source || issue.Start < last || !repairablePunctuation(r.Source, issue) {
				return repairTrial{}, workspace.ErrConflict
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
			block.Orientation = change.orientation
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
			return repairTrial{}, errors.New("invalid publication repair")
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
func recheckPagination(ctx context.Context, r publicationRequest, layout exportpdf.Repairs, changes []repairChange, patches []session.Patch) (repairTrial, error) {
	trial := repairTrial{
		source: r.Source, patches: patches, layout: layout,
		unresolved: make(map[int]bool), unverified: make(map[int]bool),
	}
	original := r.Repairs.Blocks
	for {
		if err := ctx.Err(); err != nil {
			return repairTrial{}, err
		}
		r.Repairs = trial.layout
		result, err := r.render(ctx)
		if err != nil {
			return repairTrial{}, err
		}
		trial.result = result
		trial.passes++
		if !trial.checkPagination(changes, original) {
			return trial, nil
		}
	}
}

// Each retry removes only rules that actually failed. Retain earlier edits
// to the same block (for example, soft wrapping) and all successful rules.
func (trial *repairTrial) checkPagination(changes []repairChange, original map[int]exportpdf.BlockRepair) bool {
	const maxPasses = 3
	retry := false
	for _, change := range changes {
		id := change.issue.Block
		if !change.selected || !change.needsVerification() || trial.unresolved[id] {
			continue
		}
		if trial.outsideProof(change) {
			trial.unverified[id] = true
		} else if change.issue.Kind == "wide-table" {
			if trial.result.Proof.Tables[id].FitsLandscape() {
				continue
			}
		} else if change.issue.Kind == "diagram-text" {
			if trial.result.Diagrams[id].Pt >= publication.MinimumDiagramPt {
				continue
			}
		} else if !trial.result.Stranded[id] {
			continue
		}
		trial.unresolved[id] = true
		if trial.passes >= maxPasses {
			// This PDF still contains a failed rule. Never install it.
			trial.needsRecheck = true
			continue
		}
		block := trial.layout.Blocks[id]
		if change.issue.Kind == "wide-table" {
			block.LandscapeTable = original[id].LandscapeTable
		} else if change.issue.Kind == "diagram-text" {
			block.CompactDiagram = original[id].CompactDiagram
			block.Orientation = original[id].Orientation
		} else {
			block.Balance, block.BreakBefore = original[id].Balance, original[id].BreakBefore
		}
		if block == (exportpdf.BlockRepair{}) {
			delete(trial.layout.Blocks, id)
		} else {
			trial.layout.Blocks[id] = block
		}
		retry = true
	}
	return retry
}

func (change repairChange) pagination() bool {
	return change.issue.Kind == "orphan-heading" || change.issue.Kind == "orphan-line"
}

func (change repairChange) needsVerification() bool {
	return change.pagination() || change.issue.Kind == "diagram-text" || change.issue.Kind == "wide-table"
}

func (trial *repairTrial) outsideProof(change repairChange) bool {
	id := change.issue.Block
	if change.issue.Kind == "wide-table" {
		return trial.unverified[id] || !trial.result.Proof.Tables[id].Previewed
	}
	if change.issue.Kind == "diagram-text" {
		return trial.unverified[id] || trial.result.Diagrams[id].Pt <= 0
	}
	return change.pagination() && (trial.unverified[id] || trial.result.Proof.Truncated && id > trial.result.VerifiedThrough)
}

func (trial *repairTrial) pending(change repairChange) bool {
	return change.selected && change.needsVerification() && (trial.unresolved[change.issue.Block] || trial.outsideProof(change))
}

func (review *publicationRepair) effectiveCount() int {
	count := 0
	for _, change := range review.changes {
		if change.selected && !review.trial.pending(change) {
			count++
		}
	}
	return count
}

// Install exactly the bytes already reviewed. An automatic save may have
// advanced p.request.revision since the worker started, so retain that revision.
func (p *publicationPanel) acceptRepairs(s *model) {
	review := p.repair
	if review == nil || !review.ready() || review.trial.needsRecheck || review.effectiveCount() == 0 {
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
		textChanged: len(trial.patches) > 0, page: p.page, scroll: p.scroll,
	}
	if p.applied != nil {
		maps.Copy(undo.unresolved, p.applied.unresolved)
	}
	maps.Copy(undo.unresolved, review.manual)
	maps.Copy(undo.unresolved, trial.unresolved)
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
		p.request.Source, p.request.Original = trial.source, trial.source
		undo.revision = d.Editor.TrackEdits()
		s.resetDocumentView()
	}
	if review.active >= 0 && review.active < len(review.changes) {
		change := review.changes[review.active]
		if change.selected && change.needsVerification() && !trial.pending(change) {
			if first, last := repairRange(&trial.result, change.issue); first >= 0 {
				p.page = min(first+review.part, last)
			}
		}
	}
	p.request.Repairs = trial.layout
	p.result = trial.result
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

package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"markstack/internal/exporthtml"
	"markstack/internal/exportpdf"
	"markstack/internal/publication"
)

func TestPublicationRepairRechecksActualPDF(t *testing.T) {
	s, _ := testDriver(t)
	defer s.shutdownBackground()
	code := strings.Repeat("i", 137)
	src := "# 快捷键\n\n按 ⌃ 键。\n\n~~~go\n" + code + "\n" + code + "\n~~~\n\n- [ ] 待确认\n"
	doc := s.session.Current()
	doc.Replace(src)
	r, err := newPublicationRequest(s, publication.DefaultSettings(s.preferences), false)
	if err != nil {
		t.Fatal(err)
	}
	before, err := r.Render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	count := map[string]int{}
	var block int
	for _, issue := range before.Issues {
		count[issue.Kind]++
		if issue.Kind == "wide-code" {
			block = issue.Block
		}
		if issue.Page < 1 || issue.Block < 1 {
			t.Errorf("missing proof location: %+v", issue)
		}
	}
	if count["wide-code"] != 2 || count["glyph"] != 1 || block == 0 {
		t.Fatalf("unexpected issues %+v", before.Issues)
	}
	r.Repairs = exportpdf.Repairs{Blocks: map[int]exportpdf.BlockRepair{block: {CodeColumns: 72}}, KeyLabels: map[rune]bool{'⌃': true}}
	after, err := r.Render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Issues) != 1 || after.Issues[0].Kind != "task" || bytes.Equal(before.Data, after.Data) || doc.Text() != src {
		t.Fatalf("wrong recheck: %+v", after.Issues)
	}
}

func TestPublicationRepairBatchIsReviewedAndUndoable(t *testing.T) {
	s, driver := testDriver(t)
	defer s.shutdownBackground()
	src := "正文，，第二处。。\r\n\r\n行内示例 \x60code，，\x60。\n\n- [ ] 检查\r\n"
	path := filepath.Join(canonicalTestDir(t), "校对.md")
	if err := os.WriteFile(path, []byte("\ufeff"+src), 0600); err != nil {
		t.Fatal(err)
	}
	if !s.openFile(path) {
		t.Fatal(s.message)
	}
	s.mode = editMode
	doc := s.session.Current()
	openPublication(s)
	p := &s.panels.publication
	pumpAIUntil(t, driver, func() bool { return p.scan.ready == nil })
	p.beginRepair(s, true)
	pumpAIUntil(t, driver, func() bool { return p.repair != nil && p.repair.ready() })
	if len(p.repair.changes) != 2 || doc.Text() != src || doc.Dirty() {
		t.Fatal("review changed draft or targeted code")
	}
	if len(p.repair.trial.Result.Issues) != 1 {
		t.Fatalf("candidate issues %+v", p.repair.trial.Result.Issues)
	}
	candidate := p.repair.trial.Result.Data
	p.acceptRepairs(s)
	want := strings.NewReplacer("，，第二", "，第二", "处。。", "处。").Replace(src)
	if doc.Text() != want || !bytes.Equal(candidate, p.result.Data) || p.repair != nil || p.verify(s) != nil {
		t.Fatalf("applied unexpected text %q %v", doc.Text(), p.err)
	}
	output := filepath.Join(t.TempDir(), "校样.pdf")
	if err := p.save(s, func(app.SaveFileOptions) (string, error) { return output, nil }); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(output); err != nil || !bytes.Equal(b, candidate) {
		t.Fatal("export differed from the proof that was accepted")
	}
	p.undoRepairs(s)
	pumpAIUntil(t, driver, func() bool { return p.scan.ready == nil })
	if doc.Text() != src || doc.Dirty() {
		t.Fatalf("revert changed source: %q", doc.Text())
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "\ufeff"+src {
		t.Fatal("disk modified")
	}
}

func TestPublicationRepairFromPreflight(t *testing.T) {
	for _, size := range []int{740, 1200} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			s, d := testDriver(t)
			defer s.shutdownBackground()
			src := "# 书稿\n\n正文，，保留。。\n\n~~~go\n" + strings.Repeat(strings.Repeat("i", 133)+"\n", 3) + "~~~\n\n按 ⌃ 切换。\n"
			doc := s.session.Current()
			doc.Replace(src)
			s.mode = editMode
			if err := d.Resize(size, 500+(size-740)/2); err != nil {
				t.Fatal(err)
			}
			clickID(t, d, topExportMenuID)
			clickID(t, d, publicationOpenID)
			p := &s.panels.publication
			pumpAIUntil(t, d, func() bool { return p.open && p.scan.ready == nil })
			if len(p.result.Issues) != 6 {
				t.Fatalf("checks %+v", p.result.Issues)
			}
			clickID(t, d, publicationRepairStart)
			pumpAIUntil(t, d, func() bool { return p.repair != nil && p.repair.ready() })
			if len(p.repair.changes) != 4 || len(p.repair.trial.Result.Issues) != 0 {
				t.Fatalf("fixes=%d remaining=%+v", len(p.repair.changes), p.repair.trial.Result.Issues)
			}
			if _, ok := findHitBounds(d, publicationSave); ok {
				t.Fatal("export exposed during review")
			}
			clickID(t, d, publicationRepairSelect.At(0))
			pumpAIUntil(t, d, p.repair.ready)
			if len(p.repair.trial.Result.Issues) != 1 || doc.Text() != src {
				t.Fatal("toggle affected the draft or did not recheck")
			}
			clickID(t, d, publicationRepairViews.At(1))
			if p.repair.view != 1 {
				t.Fatal("missing before view")
			}
			clickID(t, d, publicationRepairViews.At(2))
			if p.repair.view != 2 {
				t.Fatal("missing after view")
			}
			if err := d.Key(gfx.KeyEscape, 0); err != nil {
				t.Fatal(err)
			}
			if !p.open || p.repair != nil || doc.Text() != src {
				t.Fatal("escape lost preview or modified text")
			}
			clickID(t, d, publicationRepairStart)
			pumpAIUntil(t, d, func() bool { return p.repair != nil && p.repair.ready() })
			clickID(t, d, publicationRepairApply)
			if p.repair != nil || !strings.Contains(doc.Text(), "正文，保留。") || len(p.result.Issues) != 0 {
				t.Fatal("not applied", p.message)
			}
			clickID(t, d, publicationTools.At(10))
			pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
			if p.applied == nil || len(p.result.Issues) != 0 {
				t.Fatal("refresh discarded the accepted layout or the undo action")
			}
			clickID(t, d, publicationRepairUndo)
			pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
			if doc.Text() != src || len(p.result.Issues) != 6 {
				t.Fatal("undo did not restore proof and source")
			}
			clickID(t, d, publicationClose)
			if p.open {
				t.Fatal("close button did not dismiss the preview")
			}
		})
	}
}

func TestPublicationRepairStaleDocumentAndReadMode(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.mode = editMode
	path := filepath.Join(canonicalTestDir(t), "原文.md")
	const src = "注意，，附图。\n\n![图](missing.png)\n"
	if err := os.WriteFile(path, []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	if !s.openFile(path) {
		t.Fatal(s.message)
	}
	openPublication(s)
	p := &s.panels.publication
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	doc := s.session.Current()
	s.mode = readMode
	if len(p.repairChoices(s)) != 0 {
		t.Fatal("read mode offered source edits")
	}
	s.mode = editMode
	p.beginRepair(s, true)
	pumpAIUntil(t, d, func() bool { return p.repair != nil && p.repair.ready() })
	if err := os.WriteFile(path, []byte("external change"), 0600); err != nil {
		t.Fatal(err)
	}
	p.acceptRepairs(s)
	if doc.Text() != src || p.repair == nil || p.repair.err == nil || doc.Dirty() {
		t.Fatal("overwrote external modification")
	}
	p.stopRepair()
	doc.Replace("updated draft")
	p.drain(s)
	if p.repair != nil || p.err == nil {
		t.Fatal("accepted stale result")
	}
}

func TestPublicationRepairReflowsFollowingPages(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.preferences.HidePDFTOC = true
	paragraph := "第一行\n第二行\n\n"
	src := strings.Repeat("Line\n", 39) + "\n## Heading\n\n" + strings.Repeat(paragraph, 56)
	s.session.Current().Replace(src)
	openPublication(s)
	p := &s.panels.publication
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	if len(p.repairChoices(s)) == 0 {
		t.Fatalf("expected a split paragraph, got %+v", p.result.Issues)
	}
	p.beginRepair(s, false)
	pumpAIUntil(t, d, func() bool { return p.repair != nil && p.repair.ready() })
	// A changed page boundary can strand a different paragraph. Only apply
	// the extra layout rules once the user has reviewed the additional rows.
	review := p.repair
	if !hasText(d, "复检新增") || len(review.changes) != 4 {
		t.Fatal("newly stranded paragraphs were not offered for review")
	}
	for _, change := range review.changes[2:] {
		if !change.Added || change.Selected || review.trial.Layout.Blocks[change.Issue.Block].Balance {
			t.Fatal("newly discovered layout was applied before confirmation")
		}
	}
	for i := 0; i < 3 && len(review.trial.Result.Issues) > 0; i++ {
		for j, change := range review.changes {
			if change.Added {
				review.changes[j].Selected = true
			}
		}
		review.reflow(s, p.request)
		pumpAIUntil(t, d, review.ready)
	}
	if issues := review.trial.Result.Issues; len(issues) > 0 {
		t.Fatalf("reflow stranded additional lines: %+v", issues)
	}
	p.acceptRepairs(s)
	if p.applied == nil || p.request.Source != src {
		t.Fatal("layout changed the original")
	}
	if err := d.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, d, publicationTools.At(2))
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	if p.applied != nil || len(p.request.Repairs.Blocks) != 0 || p.options.Paper == "A4" {
		t.Error("different paper retained the previous pagination fixes")
	}
}

func TestPublicationRecheckFollowsHeadingsBeyondFindingLimit(t *testing.T) {
	var result publication.Result
	var source strings.Builder
	for i := 0; i <= publication.MaxIssues+1; i++ {
		result.Starts = append(result.Starts, source.Len())
		source.WriteString("## Heading\n")
		result.Proof.Pages = append(result.Proof.Pages, []exportpdf.ProofItem{{Block: i + 1, Heading: true, Text: "Heading"}})
	}
	result.PageFindings(source.String())
	if len(result.Issues) != publication.MaxIssues || result.FindingCount() != publication.MaxIssues+1 {
		t.Fatal("the list limit obscured remaining findings")
	}
	if !result.Stranded[publication.MaxIssues+1] {
		t.Fatal("the last unresolved title disappeared when earlier problems filled the list")
	}
}

func TestPublicationRepairRechecksPaginationAfterMovingFigures(t *testing.T) {
	s, _ := testDriver(t)
	defer s.shutdownBackground()
	s.preferences.HidePDFTOC = true
	src := strings.Repeat("Intro\n", 30) + "\n## First\n\n~~~mermaid\nflowchart TD\n"
	for i := range 6 {
		src += fmt.Sprintf("A%d --> A%d\n", i, i+1)
	}
	// Moving the first figure leaves the last line of this paragraph alone.
	src += "~~~\n\n" + strings.Repeat("Text line\n", 9) + "\n## Second\n\n~~~mermaid\nsequenceDiagram\n" + strings.Repeat("A->>B: message\n", 30) + "~~~\n"
	s.session.Current().Replace(src)
	r, err := newPublicationRequest(s, publication.DefaultSettings(s.preferences), false)
	if err != nil {
		t.Fatal(err)
	}
	before, err := r.Render(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if before.Stranded[2] || before.Stranded[5] {
		t.Fatalf("the initial proof should keep both figures with their headings: %v", before.Issues)
	}
	// Force the original two decisions to exercise rechecking without relying
	// on initial orphan detection to overlook the figures.
	changes := []publication.RepairChange{
		{Issue: publication.Issue{Kind: "orphan-heading", Block: 2}, Mode: "next", Selected: true},
		{Issue: publication.Issue{Kind: "orphan-heading", Block: 5}, Mode: "next", Selected: true},
	}
	trial, err := r.RenderRepairTrial(t.Context(), changes)
	if err != nil || trial.Source != src || trial.Layout.Blocks[4].Balance || len(trial.Layout.Blocks) > 2 {
		t.Fatalf("recheck silently added an unselected block: %+v %v", trial.Layout, err)
	}
	changes[1].Selected = false
	trial, err = r.RenderRepairTrial(t.Context(), changes)
	if err != nil || trial.Layout.Blocks[changes[1].Issue.Block].BreakBefore {
		t.Fatal("a later pass overrode the unchecked heading", err)
	}
}

func TestPublicationRepairDropsIneffectiveBreak(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.mode = editMode
	s.preferences.HidePDFTOC = true
	const src = "Intro，，then。。\n\n## Section\n\n# Forced chapter\n\nText"
	s.session.Current().Replace(src)
	opts := publication.DefaultSettings(s.preferences)
	r, err := newPublicationRequest(s, opts, false)
	if err != nil {
		t.Fatal(err)
	}
	r.Profile.BreakH1 = true
	p := &s.panels.publication
	p.open, p.options = true, opts
	p.start(s, r)
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	if len(p.result.Issues) != 3 || len(p.result.Proof.Pages) != 2 {
		t.Fatalf("unexpected initial proof: %v", p.result.Issues)
	}
	p.beginRepair(s, false)
	pumpAIUntil(t, d, func() bool { return p.repair != nil && p.repair.ready() })
	clickID(t, d, publicationRepairSelect.At(1))
	pumpAIUntil(t, d, p.repair.ready)
	trial := p.repair.trial
	if len(trial.Result.Proof.Pages) != 2 || len(trial.Result.Issues) != 2 || trial.Layout.Blocks[2].BreakBefore || len(trial.Patches) != 1 || trial.Passes != 2 {
		t.Errorf("a failed break changed pagination or lost the source fix: pages=%d issues=%v", len(trial.Result.Proof.Pages), trial.Result.Issues)
	}
	if !hasText(d, "Section") || !hasText(d, "需手动调整") || !hasText(d, "应用有效项 · 1") {
		t.Error("review does not identify the unresolved heading and effective selection")
	}
	clickID(t, d, publicationRepairSelect.At(0))
	pumpAIUntil(t, d, p.repair.ready)
	p.acceptRepairs(s)
	if p.applied != nil || p.repair == nil || s.session.Current().Text() != src {
		t.Fatal("an ineffective proposal was applied")
	}
	clickID(t, d, publicationRepairSelect.At(0))
	pumpAIUntil(t, d, p.repair.ready)
	// An explicit recheck must retain the status of the excluded title.
	p.repair.trial.NeedsRecheck = true
	s.invalidator.Invalidate()
	if err := d.Pump(); err != nil {
		t.Fatal(err)
	}
	if !hasText(d, "复检有效项") {
		t.Fatal("missing recheck action")
	}
	clickID(t, d, publicationRepairApply)
	pumpAIUntil(t, d, func() bool { return p.repair != nil && p.repair.ready() })
	if p.repair.changes[2].Selected || s.session.Current().Text() != src {
		t.Fatal("recheck applied an edit or retried the failed title")
	}
	if !hasText(d, "需手动调整") {
		t.Error("excluded title lost its manual status after rechecking")
	}
	clickID(t, d, publicationRepairApply)
	if !hasText(d, "需手动调整") {
		t.Error("remaining manual issue is not identified on the proof")
	}
	clickID(t, d, publicationRepairStart)
	pumpAIUntil(t, d, func() bool { return p.repair != nil && p.repair.ready() })
	if len(p.repair.changes) != 1 || p.repair.changes[0].Issue.Kind != "punctuation" {
		t.Fatal("manual adjustment was retried")
	}
	clickID(t, d, publicationRepairApply)
	if len(p.repairChoices(s)) != 0 || !p.applied.unresolved[2] || len(p.result.Issues) != 1 {
		t.Fatal("second round lost the previous manual adjustment")
	}
	if !hasText(d, "需手动调整") {
		t.Fatal("manual status disappeared after a second round")
	}
}

func TestPublicationRepairOnlyInstallsVerifiedLayout(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.mode = editMode
	s.preferences.HidePDFTOC = true
	// Paragraphs containing an inline equation cannot use the text-only balancer.
	src := "Intro，，$x$\n" + strings.Repeat("Line\n", 43)
	s.session.Current().Replace(src)
	openPublication(s)
	p := &s.panels.publication
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	p.beginRepair(s, false)
	pumpAIUntil(t, d, func() bool { return p.repair != nil && p.repair.ready() })
	trial := p.repair.trial
	if !trial.Unresolved[1] || p.repair.effectiveCount() != 1 || trial.Passes > 3 {
		t.Fatalf("unexpected review: %+v, %d passes", trial.Unresolved, trial.Passes)
	}
	p.acceptRepairs(s)
	if p.applied == nil || p.request.Repairs.Blocks[1] != (exportpdf.BlockRepair{}) || p.request.Repairs.BalanceParagraphs {
		t.Fatalf("unverified layout escaped into the PDF: %+v", p.request.Repairs)
	}
	if s.session.Current().Text() != strings.Replace(src, "，，", "，", 1) || !bytes.Equal(trial.Result.Data, p.result.Data) {
		t.Fatal("accepted output diverged from review")
	}
}

func TestPublicationRepairCascadingFailuresPreserveVerifiedBlock(t *testing.T) {
	trial := publication.RepairTrial{
		Layout: exportpdf.Repairs{Blocks: map[int]exportpdf.BlockRepair{
			1: {BreakBefore: true}, 2: {Balance: true}, 3: {BreakBefore: true},
		}},
		Unresolved: make(map[int]bool), Unverified: make(map[int]bool),
	}
	changes := []publication.RepairChange{
		{Issue: publication.Issue{Kind: "orphan-heading", Block: 1}, Selected: true},
		{Issue: publication.Issue{Kind: "orphan-line", Block: 2}, Selected: true},
		{Issue: publication.Issue{Kind: "orphan-heading", Block: 3}, Selected: true},
	}
	for pass := 1; pass <= 3; pass++ {
		trial.Passes = pass
		trial.Result.Stranded = map[int]bool{1: true, 2: pass >= 2}
		if retry := trial.CheckPagination(changes, nil); retry != (pass < 3) {
			t.Fatalf("pass %d retry=%v", pass, retry)
		}
	}
	if len(trial.Unresolved) != 2 || trial.Unresolved[3] || !trial.Layout.Blocks[3].BreakBefore || len(trial.Layout.Blocks) != 1 || trial.NeedsRecheck {
		t.Fatalf("wrong decisions after three passes: %+v, manual=%v", trial.Layout, trial.Unresolved)
	}
	trial.Result.Stranded[3] = true
	if trial.CheckPagination(changes, nil) || !trial.NeedsRecheck {
		t.Fatal("a new failure on the last pass must require review before applying")
	}
}

func TestPublicationRepairUnseenBlockIsNotVerified(t *testing.T) {
	page := []exportpdf.ProofItem{{Block: 1, Text: "One", Y: 25}, {Block: 1, Text: "Two", Y: 31}}
	result := publication.Result{}
	result.ProofFindings = publication.ProofFindings{Starts: []int{0, 9}, Proof: exportpdf.Proof{Truncated: true, TotalPages: 3, Pages: [][]exportpdf.ProofItem{page, page[:1]}}}
	result.PageFindings("One\nTwo\n\n## Heading")
	if len(result.Issues) != 0 {
		t.Fatal("a partial page cannot establish a single trailing line")
	}
	change := publication.RepairChange{Issue: publication.Issue{Kind: "orphan-heading", Block: 2, Page: 1}, Selected: true}
	review := publicationRepair{changes: []publication.RepairChange{change}, trial: publication.RepairTrial{Source: "doc", Result: result}}
	if publication.RepairPage(&result, change.Issue) >= 0 || review.effectiveCount() != 0 {
		t.Fatal("a heading beyond the display list was reported as resolved")
	}
	result.Proof.Pages[1] = []exportpdf.ProofItem{{Block: 2, Text: "Heading", Heading: true}}
	result.PageFindings("One\nTwo\n\n## Heading")
	review.trial.Result = result
	if result.VerifiedThrough != 1 || review.effectiveCount() != 0 {
		t.Fatal("a title at the truncated boundary lacks evidence of its following content")
	}
}

func TestPublicationRepairKeepsPageWhenActiveFindingIsUnverified(t *testing.T) {
	s, _ := testDriver(t)
	defer s.shutdownBackground()
	s.mode = editMode
	s.session.Current().Replace("Intro，，\n\n## Heading")
	r, err := newPublicationRequest(s, publication.DefaultSettings(s.preferences), false)
	if err != nil {
		t.Fatal(err)
	}
	p := &s.panels.publication
	p.open, p.request, p.options, p.page = true, r, r.Options, 1
	p.result, err = r.Render(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	changes := p.repairChoices(s)
	if len(changes) != 1 || changes[0].Mode != "dedupe" {
		t.Fatal("expected one punctuation change")
	}
	trial, err := r.RenderRepairTrial(t.Context(), changes)
	if err != nil {
		t.Fatal(err)
	}
	trial.Result.Proof = exportpdf.Proof{TotalPages: 3, Truncated: true, Pages: make([][]exportpdf.ProofItem, 2)}
	changes = append(changes, publication.RepairChange{Issue: publication.Issue{Kind: "orphan-heading", Block: 2}, Selected: true})
	trial.Layout.Blocks[2] = exportpdf.BlockRepair{BreakBefore: true}
	if !trial.CheckPagination(changes, nil) || !trial.Unverified[2] || !trial.Unresolved[2] || len(trial.Layout.Blocks) != 0 {
		t.Fatal("unseen layout not removed before rerender")
	}
	if trial.CheckPagination(changes, nil) {
		t.Fatal("already removed rule requested another pass")
	}
	p.repair = &publicationRepair{changes: changes, trial: trial, active: 1}
	p.acceptRepairs(s)
	if p.applied == nil || p.page != 1 || len(p.request.Repairs.Blocks) != 0 || s.session.Current().Text() != "Intro，\n\n## Heading" {
		t.Errorf("lost the reading position or verified edit, page=%d", p.page)
	}
}

func TestPublicationRepairTextUndoRequiresItsOwnHistory(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.mode = editMode
	doc := s.session.Current()
	doc.Replace("引言，，例子")
	openPublication(s)
	p := &s.panels.publication
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	p.beginRepair(s, false)
	pumpAIUntil(t, d, func() bool { return p.repair != nil && p.repair.ready() })
	p.acceptRepairs(s)
	if p.applied == nil || !p.applied.textChanged {
		t.Fatal("expected a source change")
	}
	doc.Replace("other text")
	if !doc.Editor.Undo() || doc.Text() != "引言，例子" || p.verify(s) != nil {
		t.Fatal("failed to restore the reviewed text")
	}
	p.undoRepairs(s)
	if p.applied == nil || doc.Text() != "引言，例子" || p.message == "" {
		t.Fatal("unrelated editor history was undone")
	}
}

func TestPublicationRepairLayoutUndoAfterSourceRoundTrip(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.mode = editMode
	src := "~~~go\n" + strings.Repeat("x", 160) + "\n~~~\n"
	doc := s.session.Current()
	doc.Replace(src)
	openPublication(s)
	p := &s.panels.publication
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	p.beginRepair(s, false)
	pumpAIUntil(t, d, func() bool { return p.repair != nil && p.repair.ready() })
	p.acceptRepairs(s)
	if p.applied == nil || p.applied.textChanged {
		t.Fatal("expected a layout-only change")
	}
	doc.Replace(src + "tail")
	if !doc.Editor.Undo() || doc.Text() != src || p.verify(s) != nil {
		t.Fatal("failed to restore the reviewed content")
	}
	p.undoRepairs(s)
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	if p.applied != nil || doc.Text() != src || len(p.request.Repairs.Blocks) != 0 {
		t.Fatal("layout undo was rejected or changed the source")
	}
}

func TestPrintPreviewKeepsDiagramWithHeading(t *testing.T) {
	s, _ := testDriver(t)
	defer s.shutdownBackground()
	s.preferences.HidePDFTOC = true
	const intro = "Intro\n\n## First\n\n~~~mermaid\nflowchart TD\nA --> B\n~~~\n\n"
	src := intro + "## Second\n\n~~~mermaid\nsequenceDiagram\n" + strings.Repeat("A->>B: message\n", 30) + "~~~\n"
	s.session.Current().Replace(src)
	r, err := newPublicationRequest(s, publication.DefaultSettings(s.preferences), false)
	if err != nil {
		t.Fatal(err)
	}
	proof, err := r.Render(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "export.pdf")
	s.exportPDFWithPicker(func(app.SaveFileOptions) (string, error) { return path, nil })
	waitForDirectExport(t, s, nil)
	direct, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	opened := false
	printPreviewWithOpener(s, func(path string) error {
		opened = true
		defer os.RemoveAll(filepath.Dir(path))
		pdf, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for name, data := range map[string][]byte{"print": pdf, "preview": proof.Data, "export": direct} {
			pages := inspectExportedPDF(t, data).pageTexts
			if len(pages) != 2 || !strings.Contains(strings.Join(pages[0], ""), "First") || !strings.Contains(strings.Join(pages[1], ""), "Second") || !strings.Contains(strings.Join(pages[1], ""), "message") {
				t.Errorf("%s stranded the second heading or moved a small figure needlessly", name)
			}
		}
		return nil
	})
	if !opened || s.session.Current().Text() != src {
		t.Fatal("print preview failed or edited the source", s.message)
	}
}

func TestPublicationRequestSameLayoutIncludesRenderedInputs(t *testing.T) {
	base := publication.Build{Source: "same", Title: "title", Options: publication.Settings{Target: publication.PDF, Paper: "A4", Preset: "standard", Mode: 0}}
	if !base.SameLayout(publication.Build{Source: "same", Title: "title", Options: base.Options, Repairs: exportpdf.Repairs{Blocks: map[int]exportpdf.BlockRepair{1: {Balance: true}}}}) {
		t.Fatal("a fresh request should accept the previously applied candidate")
	}
	changed := base
	changed.Title = "changed"
	if base.SameLayout(changed) {
		t.Fatal("title change reused the previous proof")
	}
	changed = base
	changed.HTML.Theme = &exporthtml.ThemeSnapshot{Paper: 1}
	if base.SameLayout(changed) {
		t.Fatal("HTML output change reused the previous proof")
	}
}

func TestPublicationHeaderAvoidsWindowControls(t *testing.T) {
	s := newModel()
	defer s.shutdownBackground()
	config := newConfig(s)
	// Simulate both inset layouts without also drawing the host's window buttons.
	config.WindowMode = app.WindowTitled
	paint := config.Paint
	var leading, trailing float32
	config.Paint = func(c *gfx.Canvas, size gfx.Size) {
		c.SetTitlebarInsets(leading, trailing)
		paint(c, size)
	}
	var canvas gfx.Canvas
	d, err := app.NewDriver(config, &canvas)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	s.mode = editMode
	s.session.Current().Replace("正文，，末尾。")
	check := func(ids ...gfx.ID) {
		t.Helper()
		for _, insets := range [][2]float32{{0, 3 * app.WindowControlWidth}, {70, 0}} {
			leading, trailing = insets[0], insets[1]
			for _, width := range []int{740, 1200} {
				if err := d.Resize(width, 500); err != nil {
					t.Fatal(err)
				}
				for _, id := range ids {
					hit, ok := findHitBounds(d, id)
					if !ok || hit.Bounds.Y < topBarHeight && (hit.Bounds.X < leading || hit.Bounds.Right() > float32(width)-trailing) {
						t.Errorf("%d px, insets %v: missing or obscured control %v at %+v", width, insets, id, hit.Bounds)
					}
				}
			}
		}
	}
	openPublication(s)
	p := &s.panels.publication
	pumpAIUntil(t, d, func() bool { return p.open && p.scan.ready == nil })
	controls := []gfx.ID{publicationClose}
	for i := range publication.Targets {
		controls = append(controls, publicationTargets.At(i))
	}
	check(controls...)
	clickID(t, d, publicationRepairStart)
	pumpAIUntil(t, d, func() bool { return p.repair != nil && p.repair.ready() })
	check(publicationRepairCancel, publicationRepairViews.At(1), publicationRepairViews.At(2))
}

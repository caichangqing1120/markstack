package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"markstack/internal/exportpdf"
	"markstack/internal/publication"
)

func longPublicationSequence(messages int) string {
	var s strings.Builder
	s.WriteString("~~~mermaid\nsequenceDiagram\nautonumber\nactor A as Editor\nparticipant B as Printer\nparticipant C as Queue\nparticipant D as Disk\nparticipant E as Audit\nparticipant F as Viewer\nA->>+B: start\nalt success\npar render\nloop repeat\n")
	for i := 0; i < messages; i++ {
		fmt.Fprintf(&s, "B-->>C: row%03d\n", i)
	}
	s.WriteString("end\nand cleanup\nC->>D: 保存资料\nend\nelse error\nD->>D: retry\nend\nB-->>-A: complete\n~~~\n\n")
	return s.String()
}

func TestPublicationSequenceAIFromPreflight(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.mode = editMode
	doc := s.session.Current()
	src := "# PrivateHeading\n\n" + longPublicationSequence(36) + "## Appendix\n\nEnd.\n"
	doc.Replace(src)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		prompt := string(body)
		if strings.Contains(prompt, "PrivateHeading") || strings.Contains(prompt, "Printer") || strings.Contains(prompt, "row016") || strings.Contains(prompt, "保存资料") || !strings.Contains(prompt, "sequence-pages") || !strings.Contains(prompt, "diagramPt") || !strings.Contains(prompt, "sequence-landscape") || !strings.Contains(prompt, "diagramWidth") || !strings.Contains(prompt, "diagramHeight") {
			t.Error("invalid AI disclosure or missing layout action")
		}
		answer, _ := json.Marshal("[{\"id\":1,\"action\":\"sequence-landscape\"}]")
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\ndata: [DONE]\n\n", answer)
	}))
	defer server.Close()
	configureAIAssistantTest(s, server.URL)
	p := &s.panels.publication
	openPublication(s)
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	if len(p.result.Issues) != 1 || p.result.Issues[0].Kind != "diagram-text" || !m3HasHit(d, publicationRepairStart) || calls.Load() != 0 {
		t.Fatalf("AI must remain available with only a sequence warning: %+v", p.result.Issues)
	}
	clickID(t, d, publicationRepairStart)
	pumpAIUntil(t, d, func() bool { return p.repair != nil && p.repair.ready() })
	review := p.repair
	after := review.trial.Result
	if review.fallback || calls.Load() != 1 || review.effectiveCount() != 1 || len(after.Issues) != 0 || len(after.Proof.Diagrams) != 1 {
		t.Fatalf("failed sequence review %+v fallback=%t", after.Issues, review.fallback)
	}
	metric := after.Proof.Diagrams[0]
	if !metric.Landscape || metric.Pt < 8 || metric.LastPage <= metric.FirstPage || doc.Text() != src {
		t.Fatalf("bad metric or source %+v", metric)
	}
	clickID(t, d, publicationRepairApply)
	if p.applied == nil || p.page != metric.FirstPage-1 {
		t.Fatal("incorrect landing", p.page)
	}
	dest := filepath.Join(t.TempDir(), "print.pdf")
	if err := p.save(s, func(app.SaveFileOptions) (string, error) { return dest, nil }); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(b, after.Data) {
		t.Fatal("export differs from reviewed PDF")
	}
	clickID(t, d, publicationRepairUndo)
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	if p.applied != nil || len(p.result.Issues) != 1 || doc.Text() != src || calls.Load() != 1 {
		t.Fatal("undo failed or started extra AI call")
	}
}

func TestPublicationMixedTableSequenceAndCode(t *testing.T) {
	s, _ := testDriver(t)
	defer s.shutdownBackground()
	s.mode = editMode
	src := "# Report\n\nIntro，，hello\n\n## Table\n\n| Ref |" + strings.Repeat(" 代号 |", 18) + "\n|---|" + strings.Repeat("---|", 18) + "\n" + strings.Repeat("| value |"+strings.Repeat(" 12 |", 18)+"\n", 43) + "\n## Diagram\n\n" + longPublicationSequence(40) + "## Code\n\n~~~go\n" + strings.Repeat("x", 173) + "\n~~~\n\nEnd.\n"
	doc := s.session.Current()
	doc.Replace(src)
	r, err := newPublicationRequest(s, publication.DefaultSettings(s.preferences), false)
	if err != nil {
		t.Fatal(err)
	}
	base, err := r.Render(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	p := &publicationPanel{request: r, result: base}
	choices := p.repairChoices(s)
	kinds := map[string]int{}
	for _, choice := range choices {
		kinds[choice.Issue.Kind]++
	}
	for _, kind := range []string{"punctuation", "diagram-text", "wide-code", "wide-table"} {
		if kinds[kind] != 1 {
			t.Fatalf("missing %s in %+v", kind, kinds)
		}
	}
	trial, err := r.RenderRepairTrial(t.Context(), choices)
	if err != nil {
		t.Fatal(err)
	}
	if len(trial.Result.Issues) != 0 || len(trial.Unresolved) != 0 || trial.Source != strings.Replace(src, "，，", "，", 1) || doc.Text() != src {
		t.Fatalf("unresolved %+v %v", trial.Result.Issues, trial.Unresolved)
	}
	var joined strings.Builder
	for _, page := range inspectExportedPDF(t, trial.Result.Data).pageTexts {
		joined.WriteString(strings.Join(page, ""))
	}
	if strings.Count(joined.String(), "value") != 43 || !strings.Contains(joined.String(), "row039") || !strings.Contains(joined.String(), "End.") {
		t.Fatal("content lost")
	}
}

func TestPublicationUsesMeasuredTableWidth(t *testing.T) {
	for _, tc := range []struct {
		name, paper     string
		columns, margin int
		content         string
		wantWarning     bool
	}{
		{"compactNumbers", "A4", 11, 0, "12", false},
		{"narrowEight", "A5", 8, 30, "说明文字", true},
		{"narrowMany", "A4", 20, 0, "说明文字", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := testDriver(t)
			defer s.shutdownBackground()
			src := "## Table\n\n|" + strings.Repeat(" A |", tc.columns) + "\n|" + strings.Repeat("---|", tc.columns) + "\n|" + strings.Repeat(" "+tc.content+" |", tc.columns) + "\n"
			s.session.Current().Replace(src)
			o := publication.DefaultSettings(s.preferences)
			o.Paper, o.Margin = tc.paper, tc.margin
			if tc.paper == "A5" {
				o.BodyPt = 16
			}
			r, err := newPublicationRequest(s, o, false)
			if err != nil {
				t.Fatal(err)
			}
			before, err := r.Render(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			p := publicationPanel{request: r, result: before}
			choices := p.repairChoices(s)
			if (len(choices) > 0) != tc.wantWarning {
				t.Fatalf("wrong decision %+v issues %+v", before.Proof.Tables, before.Issues)
			}
			if !tc.wantWarning {
				return
			}
			if len(choices) != 1 || choices[0].Mode != "wide-table" || choices[0].Issue.Line != 3 {
				t.Fatal(choices)
			}
			trial, err := r.RenderRepairTrial(t.Context(), choices)
			if err != nil || trial.Pending(choices[0]) || !trial.Result.Proof.Tables[2].FitsLandscape() || len(trial.Result.Issues) != 0 {
				t.Fatal(err, trial.Result.Proof.Tables, trial.Result.Issues)
			}
		})
	}
}

func TestPublicationGuidanceRemainsVisibleForManualIssues(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.mode = editMode
	s.session.Current().Replace("# Draft\n\n- [ ] task\n\nTODO\n")
	if err := d.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	p := &s.panels.publication
	openPublication(s)
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	if !m3HasHit(d, publicationRepairStart) {
		t.Fatal("manual issues hid the repair entry")
	}
	clickID(t, d, publicationRepairStart)
	if !hasText(d, "处理建议") || m3HasHit(d, publicationRepairLocal) {
		t.Fatal("no guidance for manual checks")
	}
	if err := d.Key(gfx.KeyEscape, 0); err != nil || !p.open || p.repair != nil {
		t.Fatal("could not return to preview")
	}
}

func TestPublicationSequencePageNavigationAndSheetOverride(t *testing.T) {
	for _, w := range []int{740, 1200} {
		t.Run(fmt.Sprint(w), func(t *testing.T) {
			s, d := testDriver(t)
			defer s.shutdownBackground()
			s.mode = editMode
			s.preferences.HidePDFTOC = true
			if err := d.Resize(w, 500+(w-740)/2); err != nil {
				t.Fatal(err)
			}
			doc := s.session.Current()
			src := "## First\n\n" + longPublicationSequence(42) + "## Second\n\n" + longPublicationSequence(37)
			doc.Replace(src)
			p := &s.panels.publication
			openPublication(s)
			pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
			clickID(t, d, publicationRepairStart)
			pumpAIUntil(t, d, func() bool { return p.repair != nil && p.repair.ready() })
			review := p.repair
			if len(review.changes) != 2 || review.effectiveCount() != 2 {
				t.Fatal(review.trial.Result.Issues)
			}
			if review.changes[0].Title != "First" || review.changes[1].Title != "Second" {
				t.Fatal("expected chapter names for similar diagrams", review.changes)
			}
			clickID(t, d, publicationDetail)
			if !review.detail || review.detailExtent <= 0 || m3HasHit(d, publicationRepairSelect.At(0)) {
				t.Fatal("detail view did not expand")
			}
			start := review.detailPosition
			p.scrollBy(gfx.ScrollEvent{X: p.viewport.X + 100, Y: p.viewport.Y + 70, DeltaY: 1})
			if review.detailPosition <= start || review.scroll != 0 {
				t.Fatal("detail scrolling moved the list instead of the proof")
			}
			clickID(t, d, publicationRepairViews.At(1))
			if review.view != 1 || review.detailPosition <= start {
				t.Fatal("lost scroll position")
			}
			if err := d.Key(gfx.KeyPageDown, 0); err != nil || review.active != 0 {
				t.Fatal("paging enlarged proof should not change selection")
			}
			if err := d.Key(gfx.KeyEscape, 0); err != nil || p.repair != review || review.detail || review.view != 0 {
				t.Fatal("Escape should return to review")
			}
			clickID(t, d, publicationPartNext)
			if review.part != 1 {
				t.Fatal("could not inspect continuation")
			}
			if err := d.Key(gfx.KeyLeft, 0); err != nil || review.part != 0 {
				t.Fatal("keyboard previous part failed")
			}
			clickID(t, d, publicationDiagramModes.At(2))
			pumpAIUntil(t, d, review.ready)
			first, second := review.trial.Result.Proof.Diagrams[0], review.trial.Result.Proof.Diagrams[1]
			if !first.Landscape || second.Landscape || first.Pt < 8 || first.LastPage <= first.FirstPage {
				t.Fatal(first, second)
			}
			clickID(t, d, publicationPartNext)
			clickID(t, d, publicationRepairRows.At(1))
			if review.part != 0 || review.active != 1 {
				t.Fatal("wrong part after switching figures")
			}
			clickID(t, d, publicationRepairSelect.At(1))
			pumpAIUntil(t, d, review.ready)
			if review.effectiveCount() != 1 || len(review.trial.Result.Issues) != 1 {
				t.Fatalf("wrong mixed state %+v", review.trial.Result.Issues)
			}
			clickID(t, d, publicationRepairRows.At(0))
			clickID(t, d, publicationPartNext)
			clickID(t, d, publicationRepairApply)
			if p.page != first.FirstPage || p.repair != nil || !m3HasHit(d, publicationRepairStart) || !m3HasHit(d, publicationRepairUndo) {
				t.Fatal("failed to keep reviewed part or next action", p.page, first.FirstPage)
			}
			for _, mode := range []int{1, 2, 0} {
				p.options.Mode = mode
				p.page = first.FirstPage - 1
				p.previousPage = -1
				s.invalidator.Invalidate()
				if err := d.Pump(); err != nil {
					t.Fatal(err)
				}
				if mode == 2 {
					proof := &p.result.Proof
					expected := float32(12)
					for i := range proof.Pages {
						pw, ph := proof.PageSize(i)
						expected += (p.viewport.Width-32)*float32(ph/pw) + 16
					}
					if delta := p.extent - max(0, expected-p.viewport.Height); delta > 1 || delta < -1 {
						t.Fatal("continuous display stretched landscape sheets", delta)
					}
				}
			}
			clickID(t, d, publicationRepairStart)
			pumpAIUntil(t, d, func() bool { return p.repair != nil && p.repair.ready() })
			if len(p.repair.changes) != 1 || len(p.repair.trial.Result.Issues) > 0 || !p.repair.trial.Result.Proof.Diagrams[0].Landscape {
				t.Fatal("failed to preserve previously accepted layout")
			}
			clickID(t, d, publicationRepairApply)
			for range 2 {
				clickID(t, d, publicationRepairUndo)
				pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
			}
			if len(p.result.Issues) != 2 || doc.Text() != src || p.applied != nil {
				t.Fatal("unable to undo both rounds")
			}
		})
	}
}

func TestPublicationSequenceRetainsRangeAfterUndoInContinuousMode(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.mode = editMode
	s.preferences.HidePDFTOC = true
	doc := s.session.Current()
	src := "## Chart\n\n" + longPublicationSequence(145)
	doc.Replace(src)
	p := &s.panels.publication
	openPublication(s)
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	p.options.Mode = 2
	p.beginRepair(s, false)
	pumpAIUntil(t, d, func() bool { return p.repair != nil && p.repair.ready() })
	p.acceptRepairs(s)
	if p.applied == nil || len(p.result.Proof.Pages) < 4 {
		t.Fatal("expected long review")
	}
	p.page = len(p.result.Proof.Pages) - 1
	p.previousPage = -1
	s.invalidator.Invalidate()
	if err := d.Pump(); err != nil {
		t.Fatal(err)
	}
	p.undoRepairs(s)
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	if p.page < 0 || p.page >= len(p.result.Proof.Pages) || p.applied != nil || doc.Text() != src {
		t.Fatal("stale page after undo")
	}
}

func TestPublicationSequenceAIHonorsChoiceAndRejectsForeignAction(t *testing.T) {
	changes := []publication.RepairChange{
		{Issue: publication.Issue{Kind: "diagram-text"}, Mode: "sequence-pages", Selected: true},
		{Issue: publication.Issue{Kind: "wide-table"}, Mode: "wide-table", Selected: true},
		{Issue: publication.Issue{Kind: "diagram-text"}, Mode: "fit-diagram", Selected: true},
	}
	answer := "[{\"id\":1,\"action\":\"sequence-pages\"},{\"id\":2,\"action\":\"wide-table\"},{\"id\":3,\"action\":\"wide-sheet\"}]"
	if result, err := publication.DecodeRepairPlan(answer, changes); err != nil || len(result) != 3 || result[2].Mode != "fit-diagram" || result[2].Orientation != exportpdf.DiagramLandscape {
		t.Fatal("valid action rejected", err)
	}
	landscape := strings.Replace(answer, "sequence-pages", "sequence-landscape", 1)
	if result, err := publication.DecodeRepairPlan(landscape, changes); err != nil || result[0].Mode != "sequence-pages" || result[0].Orientation != exportpdf.DiagramLandscape || changes[0].Orientation != exportpdf.DiagramAuto {
		t.Fatal("invalid orientation choice", err)
	}
	for _, value := range []string{strings.Replace(answer, "wide-sheet", "sequence-landscape", 1), strings.Replace(answer, "sequence-pages", "wide-table", 1), strings.Replace(answer, "wide-sheet", "compact-flow", 1), strings.Replace(answer, "wide-table", "wide-sheet", 1), strings.Replace(answer, "sequence-pages", "dedupe", 1), strings.Replace(answer, "wide-sheet", "wrap72", 1)} {
		if _, err := publication.DecodeRepairPlan(value, changes); err == nil {
			t.Error("foreign action accepted")
		}
	}
}

func TestPublicationFailedDiagramOffersActionableNextStep(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.mode = editMode
	doc := s.session.Current()
	src := publicationFlowchart("LR", 55)
	doc.Replace(src)
	p := &s.panels.publication
	openPublication(s)
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	clickID(t, d, publicationRepairStart)
	pumpAIUntil(t, d, func() bool { return p.repair != nil && p.repair.ready() })
	if p.repair.effectiveCount() != 0 || !hasText(d, "处理建议") {
		t.Fatal("an unfixable diagram should have a next step")
	}
	clickID(t, d, publicationRepairApply)
	if p.repair == nil || !p.repair.guidance || p.applied != nil || doc.Text() != src {
		t.Fatal("failed layout applied or missing guidance")
	}
	if err := d.Key(gfx.KeyEscape, 0); err != nil || p.repair == nil || p.repair.guidance || !p.repair.ready() {
		t.Fatal("failed to restore comparison")
	}
	clickID(t, d, publicationRepairApply)
	clickID(t, d, publicationLocate)
	if p.open || doc.Text() != src {
		t.Fatal("did not reveal original source")
	}
}

func TestPublicationAISkippedAllOffersLocalTrial(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.mode = editMode
	doc := s.session.Current()
	src := "## Report\n\n" + longPublicationSequence(40)
	doc.Replace(src)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		answer, _ := json.Marshal("[{\"id\":1,\"action\":\"skip\"}]")
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\ndata: [DONE]\n\n", answer)
	}))
	defer server.Close()
	configureAIAssistantTest(s, server.URL)
	p := &s.panels.publication
	openPublication(s)
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	clickID(t, d, publicationRepairStart)
	pumpAIUntil(t, d, func() bool { return p.repair != nil && p.repair.plan.ready == nil })
	if p.repair.ready() || !hasText(d, "本地修复") {
		t.Fatal("no local path after model skipped every item")
	}
	clickID(t, d, publicationRepairApply)
	pumpAIUntil(t, d, func() bool { return p.repair != nil && p.repair.ready() })
	if p.applied != nil || doc.Text() != src || calls.Load() != 1 || p.repair.effectiveCount() != 1 || p.repair.provider != "" {
		t.Fatal("local trial must be reviewable without another provider call")
	}
}

func TestPublicationLayoutErrorRetainsLocalGuidance(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.mode = editMode
	src := "## Wide records\n\n|" + strings.Repeat(" Title |", 60) + "\n|" + strings.Repeat(" --- |", 60) + "\n|" + strings.Repeat(" x |", 60) + "\n\nText，，tail\n"
	doc := s.session.Current()
	doc.Replace(src)
	p := &s.panels.publication
	openPublication(s)
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	if p.err == nil || len(p.result.Issues) == 0 {
		t.Fatal("expected failed layout and findings", p.err, p.result.Issues)
	}
	if !m3HasHit(d, publicationRepairStart) || !hasText(d, "处理建议") {
		t.Fatal("error left no next step")
	}
	clickID(t, d, publicationRepairStart)
	if p.repair == nil || !p.repair.guidance || p.repair.plan.ready != nil || p.repair.render.ready != nil {
		t.Fatal("failed proof should only offer local guidance")
	}
	clickID(t, d, publicationLocate)
	if p.open || doc.Text() != src {
		t.Fatal("failed proof changed the original or blocked navigation")
	}
}

func TestPublicationUnverifiedGuidanceAndDetailCancellation(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.mode = editMode
	doc := s.session.Current()
	src := "## Report\n\n" + longPublicationSequence(32)
	doc.Replace(src)
	p := &s.panels.publication
	openPublication(s)
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	clickID(t, d, publicationRepairStart)
	pumpAIUntil(t, d, func() bool { return p.repair != nil && p.repair.ready() })
	review := p.repair
	id := review.changes[0].Issue.Block
	review.trial.Unverified[id] = true
	review.trial.Result.Proof.Truncated = true
	review.trial.NeedsRecheck = true
	s.invalidator.Invalidate()
	if err := d.Pump(); err != nil {
		t.Fatal(err)
	}
	if review.effectiveCount() != 0 {
		t.Fatal("unverified sheet offered")
	}
	clickID(t, d, publicationRepairApply)
	if p.repair == nil || !p.repair.guidance || len(p.repair.changes) != 1 || !hasText(d, "超出预览范围，无法确认") {
		t.Fatal("invalid guidance")
	}
	clickID(t, d, publicationRepairCancel)
	clickID(t, d, publicationDetail)
	clickID(t, d, publicationClose)
	if !p.open || p.repair != nil || doc.Text() != src || p.applied != nil {
		t.Fatal("cancel did not discard entire preview")
	}
}

func TestPublicationPortraitTableKeepsOrphanCheck(t *testing.T) {
	out := publication.Result{}
	out.ProofFindings = publication.ProofFindings{Starts: []int{0}, Proof: exportpdf.Proof{BlockTags: []string{"table"}, Pages: [][]exportpdf.ProofItem{{{Block: 1, Text: "Header", Y: 260}}, {{Block: 1, Text: "First row", Y: 20}, {Block: 1, Text: "Next row", Y: 35}}}}}
	out.PageFindings("| Header |\n|---|\n| First row |\n| Next row |")
	if len(out.Issues) != 1 || out.Issues[0].Kind != "orphan-line" {
		t.Fatal("stranded table header went unnoticed")
	}
}

func TestPublicationSameSectionKeepsIssueKinds(t *testing.T) {
	s, _ := testDriver(t)
	defer s.shutdownBackground()
	out := publication.Result{}
	out.ProofFindings = publication.ProofFindings{Proof: exportpdf.Proof{Pages: [][]exportpdf.ProofItem{{
		{Heading: true, Block: 1, Y: 10, Text: "Report"}, {Heading: true, Block: 1, Y: 20, Text: "summary"}, {Block: 2, Text: "Row"}, {Block: 3, Text: "Then"}, {Block: 4, Text: "Figure"},
	}}}}
	changes := []publication.RepairChange{{Issue: publication.Issue{Kind: "wide-table", Block: 2}, Mode: "wide-table"}, {Issue: publication.Issue{Kind: "diagram-text", Block: 4}, Mode: "sequence-pages"}}
	out.NameChanges(changes)
	if changes[0].Title != "Report summary" || changes[1].Title != "Report summary" {
		t.Fatal("wrapped heading unreadable", changes)
	}
	if changes[0].Name(s.effectiveLocale()) != "表格 · Report summary" || changes[1].Name(s.effectiveLocale()) != "时序图 · Report summary" {
		t.Fatal("type was hidden", changes)
	}
}

func TestPublicationLongCodeDoesNotHideOtherFixes(t *testing.T) {
	s, _ := testDriver(t)
	defer s.shutdownBackground()
	s.mode = editMode
	doc := s.session.Current()
	src := "## Commands\n\n~~~go\n" + strings.Repeat(strings.Repeat("x", 111)+"\n", 320) + strings.Repeat("y", 209) + "\n~~~\n\n## Review\n\n" + longPublicationSequence(40) + "## Appendix\n\n~~~go\n" + strings.Repeat("z", 160) + "\n~~~\n\nEnd.\n"
	doc.Replace(src)
	opts := publication.DefaultSettings(s.preferences)
	r, err := newPublicationRequest(s, opts, false)
	if err != nil {
		t.Fatal(err)
	}
	result, err := r.Render(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	p := publicationPanel{request: r, result: result, options: opts}
	changes := p.repairChoices(s)
	var code []int
	var diagrams int
	for _, change := range changes {
		switch change.Mode {
		case "wrap88":
			code = append(code, change.Count)
		case "sequence-pages":
			diagrams++
		}
	}
	if len(code) != 2 || code[0] != 321 || code[1] != 1 || diagrams != 1 {
		t.Fatalf("long code hid later checks: code %v, diagrams %d", code, diagrams)
	}
	trial, err := r.RenderRepairTrial(t.Context(), changes)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Text() != src || trial.Source != src || len(trial.Result.Proof.WrappedCode) != 2 {
		t.Fatal("lost code or changed source")
	}
	for _, issue := range trial.Result.Issues {
		if issue.Kind == "truncated" || issue.Kind == "diagram-text" || issue.Kind == "wide-code" {
			t.Fatal("stale finding after layout", issue)
		}
	}
}

func TestPublicationGanttEnlargesOnlySelectedVector(t *testing.T) {
	s, _ := testDriver(t)
	defer s.shutdownBackground()
	src := "## Schedule\n\n~~~mermaid\ngantt\ntitle Release\ndateFormat YYYY-MM-DD\nsection Writing\nDraft :done, g1, 2026-01-01, 5d\nReview :active, g2, after g1, 3d\n~~~\n\nEnd.\n"
	s.session.Current().Replace(src)
	o := publication.DefaultSettings(s.preferences)
	r, err := newPublicationRequest(s, o, false)
	if err != nil {
		t.Fatal(err)
	}
	base, err := r.Render(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	p := &publicationPanel{request: r, result: base}
	choices := p.repairChoices(s)
	if len(choices) != 1 || base.Proof.Diagrams[0].Pt >= 8 {
		t.Fatal(base.Issues)
	}
	for _, orientation := range []exportpdf.DiagramOrientation{exportpdf.DiagramAuto, exportpdf.DiagramLandscape} {
		action := "fit-diagram"
		if orientation == exportpdf.DiagramLandscape {
			action = "wide-sheet"
		}
		plan, err := publication.DecodeRepairPlan(fmt.Sprintf(`[{"id":1,"action":"%s"}]`, action), choices)
		if err != nil || plan[0].Mode != "fit-diagram" || plan[0].Orientation != orientation {
			t.Fatal("invalid chart decision", err, plan)
		}
		trial, err := r.RenderRepairTrial(t.Context(), plan)
		if err != nil {
			t.Fatal(err)
		}
		m := trial.Result.Proof.Diagrams[0]
		if m.Landscape != (orientation == exportpdf.DiagramLandscape) || m.Pt < 8 || trial.Pending(plan[0]) || trial.Source != src || len(trial.Result.Issues) != 0 {
			t.Fatal("unused sheet space or wrong orientation", m)
		}
		var text strings.Builder
		for _, pg := range inspectExportedPDF(t, trial.Result.Data).pageTexts {
			text.WriteString(strings.Join(pg, ""))
		}
		// The existing PDF text helper decodes the embedded UTF-16 font.
		// Duration labels use Courier and are verified on the printed scene.
		for _, pg := range trial.Result.Proof.Pages {
			for _, op := range pg {
				if op.Scene != nil {
					for _, label := range op.Scene.Ops {
						if label.Mono {
							text.WriteString(label.Text)
						}
					}
				}
			}
		}
		for _, word := range []string{"Release", "Draft", "Review", "5d", "3d", "End."} {
			if !strings.Contains(text.String(), word) {
				t.Fatal("missing chart text", word)
			}
		}
	}
}

func TestPublicationUndoSurvivesRefreshError(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.mode = editMode
	doc := s.session.Current()
	src := "Hello，，World\n"
	doc.Replace(src)
	p := &s.panels.publication
	openPublication(s)
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	clickID(t, d, publicationRepairStart)
	pumpAIUntil(t, d, func() bool { return p.repair != nil && p.repair.ready() })
	clickID(t, d, publicationRepairApply)
	if p.applied == nil || doc.Text() == src {
		t.Fatal("missing source edit")
	}
	p.err = exportpdf.ErrLayout
	p.result = publication.Result{}
	s.invalidator.Invalidate()
	if err := d.Pump(); err != nil {
		t.Fatal(err)
	}
	if !m3HasHit(d, publicationRepairUndo) {
		t.Fatal("recheck failure removed undo")
	}
	clickID(t, d, publicationRepairUndo)
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	if p.err != nil || p.applied != nil || doc.Text() != src {
		t.Fatal("could not undo reviewed edit")
	}
}

func TestPublicationCodepointPreviewIsExplicitAndUndoable(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.mode = editMode
	src := "## Release 🚀\n\n正文 \U0002000B 和 \U0001E2FF\n\n~~~text\n🎉\n~~~\n\n" + longPublicationSequence(32)
	doc := s.session.Current()
	doc.Replace(src)
	p := &s.panels.publication
	openPublication(s)
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	if p.err == nil || !m3HasHit(d, publicationCodepoints) || p.request.Repairs.CodepointLabels || !hasText(d, "检查未完成") {
		t.Fatal("strict failure should offer a compatibility preview", p.err)
	}
	clickID(t, d, publicationCodepoints)
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	if p.err != nil || !p.request.Repairs.CodepointLabels || doc.Text() != src || s.preferences.PDFEmojiFallback || p.applied == nil {
		t.Fatal("compatible proof", p.err)
	}
	clickID(t, d, publicationTools.At(10))
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	if p.err != nil || !p.request.Repairs.CodepointLabels || !m3HasHit(d, publicationRepairUndo) {
		t.Fatal("refresh lost the approved layout in the same preview")
	}
	clickID(t, d, publicationRepairStart)
	pumpAIUntil(t, d, func() bool { return p.repair != nil && p.repair.ready() })
	clickID(t, d, publicationRepairApply)
	if !p.request.Repairs.CodepointLabels || p.result.Proof.Diagrams[0].Pt < 8 {
		t.Fatal("second repair lost the approved labels")
	}
	var text strings.Builder
	for _, pg := range inspectExportedPDF(t, p.result.Data).pageTexts {
		text.WriteString(strings.Join(pg, ""))
	}
	for _, label := range []string{"[U+1F680]", "[U+2000B]", "[U+1E2FF]", "[U+1F389]"} {
		if !strings.Contains(text.String(), label) {
			t.Errorf("missing codepoint %s", label)
		}
	}
	for round := 0; round < 2; round++ {
		clickID(t, d, publicationRepairUndo)
		pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
		if round == 0 && (p.err != nil || !p.request.Repairs.CodepointLabels) {
			t.Fatal("first undo should retain labels")
		}
	}
	if p.err == nil || p.request.Repairs.CodepointLabels || p.applied != nil || doc.Text() != src || s.preferences.PDFEmojiFallback {
		t.Fatal("did not restore strict mode")
	}
	for _, change := range []string{"paper", "reopen", "source"} {
		clickID(t, d, publicationCodepoints)
		pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
		switch change {
		case "paper":
			p.options.Paper = "Letter"
			p.refresh(s)
		case "reopen":
			p.close(s, false)
			openPublication(s)
		case "source":
			doc.Replace(src + "\nChanged\n")
			p.refresh(s)
		}
		pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
		if p.err == nil || p.request.Repairs.CodepointLabels || p.applied != nil {
			t.Fatalf("%s reused a previous export choice", change)
		}
		if err := p.save(s, func(app.SaveFileOptions) (string, error) { t.Fatal("opened picker before review"); return "", nil }); err == nil {
			t.Fatal("strict failure must prevent exporting")
		}
	}
}

func TestPublicationMeasuredTableLocationsStayUnique(t *testing.T) {
	table := exportpdf.TableMetric{FirstPage: 1, LastPage: 1, Columns: 8, Previewed: true, Narrow: true}
	out := publication.Result{}
	out.ProofFindings = publication.ProofFindings{Starts: []int{0, 4, 4, 9}, Proof: exportpdf.Proof{BlockTags: []string{"table", "table", "table", "p"}, Tables: map[int]exportpdf.TableMetric{1: table, 2: table, 3: table}},
		Issues: []publication.Issue{{Kind: "wide-table", Start: 4, CheckedStart: 4}, {Kind: "task", Start: 9, CheckedStart: 9}}}
	out.LocateProofIssues("one\ntwo!\nlast")
	if len(out.Issues) != 3 || out.Issues[0].Block != 1 || out.Issues[1].Start != 4 || out.Issues[1].Block != 0 || out.Issues[2].Kind != "task" {
		t.Fatalf("duplicate or reordered findings: %+v", out.Issues)
	}
}

func TestPublicationNestedTableKeepsItsOwnWarning(t *testing.T) {
	s, _ := testDriver(t)
	defer s.shutdownBackground()
	wide := "|" + strings.Repeat(" 列名 |", 19) + "\n|" + strings.Repeat("---|", 19) + "\n|" + strings.Repeat(" 数据 |", 19) + "\n"
	small := "| A | B |\n|---|---|\n| 1 | 2 |\n"
	src := "> " + strings.ReplaceAll(wide+"\n"+small, "\n", "\n> ")
	s.session.Current().Replace(src)
	req, err := newPublicationRequest(s, publication.DefaultSettings(s.preferences), false)
	if err != nil {
		t.Fatal(err)
	}
	result, err := req.Render(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	p := publicationPanel{request: req, result: result}
	found := false
	for _, issue := range result.Issues {
		found = found || issue.Kind == "wide-table"
	}
	if !found {
		t.Fatal("later nested table cleared earlier wide table")
	}
	if m := result.Proof.Tables[1]; m.Columns != 19 || !m.Narrow || m.Fits() {
		t.Fatalf("measurements did not retain the wider table: %+v", m)
	}
	for _, change := range p.repairChoices(s) {
		if change.Issue.Kind == "wide-table" {
			t.Fatal("nested table cannot use a top-level-only layout")
		}
	}
}

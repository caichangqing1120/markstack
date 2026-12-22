package main

import (
	"fmt"
	"strings"
	"testing"

	"markstack/internal/exportpdf"
	"markstack/internal/publication"
	"markstack/internal/vectorrender"
)

func publicationFlowchart(direction string, nodes int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "~~~mermaid\nflowchart %s\n", direction)
	for i := 1; i < nodes; i++ {
		fmt.Fprintf(&b, "Node%d --> Node%d\n", i-1, i)
	}
	b.WriteString("~~~\n\n")
	return b.String()
}

func TestPublicationDiagramReadabilityAndRepair(t *testing.T) {
	s, _ := testDriver(t)
	defer s.shutdownBackground()
	s.preferences.HidePDFTOC = false
	doc := s.session.Current()
	src := "# 图示\r\n\r\n" + strings.ReplaceAll(publicationFlowchart("LR", 13)+publicationFlowchart("TB", 2)+"$$\nx^{2^3}\n$$\n", "\n", "\r\n")
	doc.Replace(src)
	r, err := newPublicationRequest(s, publication.DefaultSettings(s.preferences), false)
	if err != nil {
		t.Fatal(err)
	}
	before, err := r.Render(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var issues []publication.Issue
	for _, issue := range before.Issues {
		if issue.Kind == "diagram-text" {
			issues = append(issues, issue)
		}
	}
	if len(issues) != 1 || issues[0].Page < 1 || issues[0].Line != 3 || issues[0].Block != 2 {
		t.Fatalf("expected only a wide diagram at line 3, got %+v", before.Issues)
	}
	panel := publicationPanel{request: r, result: before}
	choices := panel.repairChoices(s)
	if len(choices) != 1 || choices[0].Mode != "compact-flow" {
		t.Fatal("no compact layout", choices)
	}
	if actions := before.RepairMeasurements(r.Source, choices)[0].Actions; len(actions) != 1 || actions[0] != "compact-flow" {
		t.Fatal("incorrect AI action", actions)
	}
	trial, err := r.RenderRepairTrial(t.Context(), choices)
	if err != nil {
		t.Fatal(err)
	}
	if trial.Pending(choices[0]) || trial.Source != src || doc.Text() != src || len(trial.Patches) > 0 || len(trial.Result.Issues) != 0 {
		t.Fatalf("bad reflow: %+v", trial.Result.Issues)
	}
	measure := func(result publication.Result) (float64, []string) {
		minPt := 100.0
		var labels []string
		for _, page := range result.Proof.Pages {
			for _, item := range page {
				if item.Block != 2 || item.Scene == nil {
					continue
				}
				for _, op := range item.Scene.Ops {
					if op.Kind == vectorrender.Text {
						labels = append(labels, op.Text)
						minPt = min(minPt, op.Size*item.W/item.Scene.Width*72/25.4)
					}
				}
			}
		}
		return minPt, labels
	}
	small, original := measure(before)
	large, after := measure(trial.Result)
	if small >= 5 || large < 8 || len(original) != 13 || strings.Join(original, ",") != strings.Join(after, ",") {
		t.Fatalf("%.2f→%.2f %v %v", small, large, original, after)
	}
	t.Logf("PDF minimum text %.2f → %.2f pt, %d labels", small, large, len(after))
	choices[0].Selected = false
	skipped, err := r.RenderRepairTrial(t.Context(), choices)
	if err != nil {
		t.Fatal(err)
	}
	if pt, _ := measure(skipped.Result); pt != small {
		t.Error("deselected graph changed")
	}
}

func TestPublicationDiagramRejectsUnreadableTrial(t *testing.T) {
	s, _ := testDriver(t)
	defer s.shutdownBackground()
	s.preferences.HidePDFTOC = true
	src := publicationFlowchart("RL", 43) + "~~~mermaid\nsequenceDiagram\n" + strings.Repeat("A->>B: message\n", 50) + "~~~\n"
	s.session.Current().Replace(src)
	r, err := newPublicationRequest(s, publication.DefaultSettings(s.preferences), false)
	if err != nil {
		t.Fatal(err)
	}
	before, err := r.Render(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	panel := publicationPanel{request: r, result: before}
	choices := panel.repairChoices(s)
	if len(choices) != 2 || choices[0].Issue.Kind != "diagram-text" || choices[1].Mode != "sequence-pages" || len(before.Issues) != 2 {
		t.Fatalf("expected a flowchart and a sequence warning. %+v", before.Issues)
	}
	trial, err := r.RenderRepairTrial(t.Context(), choices)
	if err != nil {
		t.Fatal(err)
	}
	if !trial.Pending(choices[0]) || trial.Pending(choices[1]) || len(trial.Layout.Blocks) != 1 || !trial.Layout.Blocks[choices[1].Issue.Block].CompactDiagram || trial.Passes != 2 || trial.Source != src {
		t.Fatal("unreadable layout offered as verified")
	}
}

func TestPublicationDiagramApplyAndUndo(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.preferences.HidePDFTOC = true
	src := "## 流程\n\n" + publicationFlowchart("RL", 13)
	doc := s.session.Current()
	doc.Replace(src)
	s.mode = editMode
	openPublication(s)
	p := &s.panels.publication
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	if len(p.result.Issues) != 1 {
		t.Fatal(p.result.Issues)
	}
	orig := p.result.Issues[0]
	clickID(t, d, publicationRepairStart)
	pumpAIUntil(t, d, func() bool { return p.repair != nil && p.repair.ready() })
	review := p.repair
	if review.effectiveCount() != 1 || review.trial.Result.Diagrams[orig.Block].Pt < 8 {
		t.Fatal("layout not verified")
	}
	before, after := review.excerpts(s, p, review.changes[0], 0, 0)
	if !strings.Contains(before, "pt") || !strings.Contains(after, "pt") {
		t.Fatal(before, after)
	}
	candidate := string(review.trial.Result.Data)
	clickID(t, d, publicationRepairApply)
	if p.applied == nil || p.repair != nil || candidate != string(p.result.Data) || doc.Text() != src {
		t.Fatal("review result not applied")
	}
	p.undoRepairs(s)
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	if len(p.result.Issues) != 1 || p.result.Issues[0].DiagramPt != orig.DiagramPt || doc.Text() != src {
		t.Fatal("did not restore figure")
	}
}

func TestPublicationDiagramTextLayoutTextUndo(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.preferences.HidePDFTOC = true
	src := "开头，，\n\n" + publicationFlowchart("LR", 13) + "末尾。。\n"
	doc := s.session.Current()
	doc.Replace(src)
	s.mode = editMode
	openPublication(s)
	p := &s.panels.publication
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	var before []string
	for _, mode := range []string{"dedupe", "compact-flow", "dedupe"} {
		before = append(before, doc.Text())
		changes := p.repairChoices(s)
		found := false
		for i, c := range changes {
			changes[i].Selected = !found && c.Mode == mode
			found = found || changes[i].Selected
		}
		if !found {
			t.Fatal("missing choice", mode)
		}
		trial, err := p.request.RenderRepairTrial(t.Context(), changes)
		if err != nil {
			t.Fatal(err)
		}
		p.repair = &publicationRepair{changes: changes, trial: trial}
		p.acceptRepairs(s)
		if p.repair != nil {
			t.Fatal("apply failed", mode, p.repair.err)
		}
	}
	for i := len(before) - 1; i >= 0; i-- {
		p.undoRepairs(s)
		pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
		if doc.Text() != before[i] {
			t.Fatal("undo", i, p.message)
		}
	}
	if p.applied != nil || len(p.result.Issues) != 3 {
		t.Fatal("incomplete restore")
	}
}

func TestPublicationDiagramOutsidePreviewWarnsWithoutUnseenChanges(t *testing.T) {
	s, _ := testDriver(t)
	defer s.shutdownBackground()
	result := publication.Result{}
	result.ProofFindings = publication.ProofFindings{Starts: []int{0}, Proof: exportpdf.Proof{Truncated: true, BlockTags: []string{"markstack-vector"}, Diagrams: []exportpdf.DiagramMetric{{Block: 1, Page: 5000, Pt: 3.5, Flowchart: true}}}}
	result.DiagramFindings("~~~mermaid\n")
	panel := publicationPanel{result: result}
	if len(result.Issues) != 1 || result.Issues[0].Page != 5000 || len(panel.repairChoices(s)) != 0 {
		t.Fatal("unexpected unpreviewed change", result.Issues)
	}
	change := publication.RepairChange{Mode: "compact-flow", Issue: result.Issues[0], Selected: true}
	trial := publication.RepairTrial{Result: result, Layout: exportpdf.Repairs{Blocks: map[int]exportpdf.BlockRepair{1: {CompactDiagram: true}}}, Unverified: map[int]bool{}, Unresolved: map[int]bool{}}
	if !trial.CheckPagination([]publication.RepairChange{change}, nil) || !trial.OutsideProof(change) || len(trial.Layout.Blocks) != 0 {
		t.Fatal("unseen diagram repair kept")
	}
}

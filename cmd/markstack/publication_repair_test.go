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
	r, err := newPublicationRequest(s, defaultPublicationSettings(s.preferences), false)
	if err != nil {
		t.Fatal(err)
	}
	before, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	count := map[string]int{}
	var block int
	for _, issue := range before.issues {
		count[issue.Kind]++
		if issue.Kind == "wide-code" {
			block = issue.Block
		}
		if issue.Page < 1 || issue.Block < 1 {
			t.Errorf("missing proof location: %+v", issue)
		}
	}
	if count["wide-code"] != 2 || count["glyph"] != 1 || block == 0 {
		t.Fatalf("unexpected issues %+v", before.issues)
	}
	r.repairs = exportpdf.Repairs{Blocks: map[int]exportpdf.BlockRepair{block: {CodeColumns: 72}}, KeyLabels: map[rune]bool{'⌃': true}}
	after, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(after.issues) != 1 || after.issues[0].Kind != "task" || bytes.Equal(before.data, after.data) || doc.Text() != src {
		t.Fatalf("wrong recheck: %+v", after.issues)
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
	if len(p.repair.trial.result.issues) != 1 {
		t.Fatalf("candidate issues %+v", p.repair.trial.result.issues)
	}
	candidate := p.repair.trial.result.data
	p.acceptRepairs(s)
	want := strings.NewReplacer("，，第二", "，第二", "处。。", "处。").Replace(src)
	if doc.Text() != want || !bytes.Equal(candidate, p.result.data) || p.repair != nil || p.verify(s) != nil {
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
			if len(p.result.issues) != 6 {
				t.Fatalf("checks %+v", p.result.issues)
			}
			clickID(t, d, publicationRepairStart)
			pumpAIUntil(t, d, func() bool { return p.repair != nil && p.repair.ready() })
			if len(p.repair.changes) != 4 || len(p.repair.trial.result.issues) != 0 {
				t.Fatalf("fixes=%d remaining=%+v", len(p.repair.changes), p.repair.trial.result.issues)
			}
			if _, ok := findHitBounds(d, publicationSave); ok {
				t.Fatal("export exposed during review")
			}
			clickID(t, d, publicationRepairSelect.At(0))
			pumpAIUntil(t, d, p.repair.ready)
			if len(p.repair.trial.result.issues) != 1 || doc.Text() != src {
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
			if p.repair != nil || !strings.Contains(doc.Text(), "正文，保留。") || len(p.result.issues) != 0 {
				t.Fatal("not applied", p.message)
			}
			clickID(t, d, publicationTools.At(10))
			pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
			if p.applied == nil || len(p.result.issues) != 0 {
				t.Fatal("refresh discarded the accepted layout or the undo action")
			}
			clickID(t, d, publicationRepairUndo)
			pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
			if doc.Text() != src || len(p.result.issues) != 6 {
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
		t.Fatalf("expected a split paragraph, got %+v", p.result.issues)
	}
	p.beginRepair(s, false)
	pumpAIUntil(t, d, func() bool { return p.repair != nil && p.repair.ready() })
	if issues := p.repair.trial.result.issues; len(issues) > 0 {
		t.Errorf("reflow stranded additional lines: %+v", issues)
	}
	p.acceptRepairs(s)
	if p.applied == nil || p.request.source != src {
		t.Fatal("layout changed the original")
	}
	if err := d.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, d, publicationTools.At(2))
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	if p.applied != nil || len(p.request.repairs.Blocks) != 0 || p.options.Paper == "A4" {
		t.Error("different paper retained the previous pagination fixes")
	}
}

func TestPublicationRequestSameLayoutIncludesRenderedInputs(t *testing.T) {
	base := publicationRequest{source: "same", title: "title", options: publicationSettings{Target: publication.PDF, Paper: "A4", Preset: "standard", Mode: 0}}
	if !base.sameLayout(publicationRequest{source: "same", title: "title", options: base.options, repairs: exportpdf.Repairs{Blocks: map[int]exportpdf.BlockRepair{1: {Balance: true}}}}) {
		t.Fatal("a fresh request should accept the previously applied candidate")
	}
	changed := base
	changed.title = "changed"
	if base.sameLayout(changed) {
		t.Fatal("title change reused the previous proof")
	}
	changed = base
	changed.html.Theme = &exporthtml.ThemeSnapshot{Paper: 1}
	if base.sameLayout(changed) {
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
	for i := range publicationTargetsList {
		controls = append(controls, publicationTargets.At(i))
	}
	check(controls...)
	clickID(t, d, publicationRepairStart)
	pumpAIUntil(t, d, func() bool { return p.repair != nil && p.repair.ready() })
	check(publicationRepairCancel, publicationRepairViews.At(1), publicationRepairViews.At(2))
}

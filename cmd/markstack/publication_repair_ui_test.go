package main

import (
	"context"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"markstack/internal/publication"
)

func TestPublicationRepairGroupAndReviewChanges(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.mode = editMode
	doc := s.session.Current()
	const src = "# 计划书\n\n代码，，段落。。\n\n- [ ] task\n"
	doc.Replace(src)
	if err := d.Resize(1260, 820); err != nil {
		t.Fatal(err)
	}
	openPublication(s)
	p := &s.panels.publication
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	if p.err != nil {
		t.Fatal(p.err)
	}
	groups := groupedIssues(p.result.issues)
	if len(groups) != 2 || len(groups[0].indices) != 2 || len(p.repairChoices(s)) != 2 {
		t.Fatalf("wrong groups: %+v", groups)
	}
	if m3HasHit(d, publicationRows.At(0)) {
		t.Fatal("initially cluttered list")
	}
	clickID(t, d, publicationGroups.At(0))
	if !m3HasHit(d, publicationRows.At(0)) || !m3HasHit(d, publicationRows.At(1)) {
		t.Fatal("cannot inspect grouped lines")
	}
	clickID(t, d, publicationRepairStart)
	pumpAIUntil(t, d, func() bool { return p.repair != nil && p.repair.ready() })
	if got := p.repair.trial.source; got != strings.ReplaceAll(strings.ReplaceAll(src, "，，", "，"), "。。", "。") {
		t.Fatal(got)
	}
	if !hasText(d, "修复前") || !hasText(d, "修复后") || !hasText(d, "代码，，段落。。") || !hasText(d, "代码，段落。") {
		t.Fatal("missing before/after text")
	}
	if err := d.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	if p.repair.active != 1 || doc.Text() != src {
		t.Fatal("selection should only move the comparison")
	}
	clickID(t, d, publicationRepairAll)
	if !hasText(d, "勾选建议即可查看效果") {
		t.Fatal("missing empty selection state")
	}
	clickID(t, d, publicationRepairAll)
	pumpAIUntil(t, d, p.repair.ready)
	clickID(t, d, publicationClose)
	if !p.open || p.repair != nil || doc.Text() != src {
		t.Fatal("cancel must return to preflight")
	}
}

func TestPublicationRepairReadModeAndProtectedRanges(t *testing.T) {
	s, _ := testDriver(t)
	defer s.shutdownBackground()
	doc := s.session.Current()
	doc.Replace("正文，，\n\n`⌃`\n\n~~~\n⌃\n~~~\n")
	s.mode = readMode
	r, err := newPublicationRequest(s, defaultPublicationSettings(s.preferences), false)
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	p := &publicationPanel{request: r, result: out, options: r.options}
	if len(out.issues) == 0 || len(p.repairChoices(s)) != 0 {
		t.Fatalf("read-only source or code offered as editable: %+v", p.repairChoices(s))
	}
	s.mode = editMode
	p.selection = true
	if len(p.repairChoices(s)) != 0 {
		t.Fatal("offered source edits on a partial selection")
	}
	p.selection = false
	p.result.issues = []publication.Issue{{Kind: "punctuation", Start: 6, End: 12, Replacement: "，", Generated: true}}
	if len(p.repairChoices(s)) != 0 {
		t.Fatal("offered generated content as a fix")
	}
}

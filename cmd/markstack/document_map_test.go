package main

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"markstack/cmd/markstack/structureview"
	"markstack/internal/i18n"
	"strings"
	"testing"
)

const mapArticle = "# 开篇\n\n初稿在这里继续写。\n\n## 观察\n\n- 线索\n  - 核实\n  - 走访\n\n## 观察\n\n结尾。\n\n### 附录\n\n示例。\n"

func mapFixture(t *testing.T) (*model, *app.Driver) {
	t.Helper()
	s, d := testDriver(t)
	t.Cleanup(s.shutdownBackground)
	s.session.Current().ResetCleanContent("访谈手记.md", mapArticle)
	s.resetDocumentView()
	s.mode = renderedMode
	s.panes.Sidebar = false
	s.panes.Outline = false
	referenceFrame(t, d, 1480, 820)
	clickID(t, d, renderedRows.At(1))
	if err := d.SelectText(3, 3); err != nil {
		t.Fatal(err)
	}
	return s, d
}
func openMap(t *testing.T, s *model, d *app.Driver) {
	t.Helper()
	s.preferences.Labs.DocumentMap = true
	s.cmdReg().execute(cmdIDViewDocumentMap)
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	rp := &s.panels.refPane
	if rp.chart == nil || !rp.open || rp.chart.View == nil {
		t.Fatal("map missing")
	}
}
func TestDocumentMapLabsAndHistory(t *testing.T) {
	s, d := mapFixture(t)
	doc := s.session.Current()
	original := longDocumentCaret(s, doc)
	s.cmdReg().execute(cmdIDViewDocumentMap)
	if s.cmdReg().visible(cmdIDViewDocumentMap) || s.panels.refPane.open {
		t.Fatal("experiment visible by default")
	}
	openMap(t, s, d)
	rp := &s.panels.refPane
	v := rp.chart.View
	if rp.rect.X >= rp.mainBounds.X || !s.cmdReg().visible(cmdIDViewDocumentMap) || len(v.Nodes) != 5 || v.Active != 1 {
		t.Fatalf("wrong initial view %+v %+v active %d nodes %d", rp.rect, rp.mainBounds, v.Active, len(v.Nodes))
	}
	clickID(t, d, mapControls.At(structureview.NodeButton(3)))
	if !s.rich.active || s.rich.index != 6 || v.Active != 3 {
		t.Fatalf("did not land on second repeated heading: %d, active=%v map=%d", s.rich.index, s.rich.active, v.Active)
	}
	clickID(t, d, mapControls.At(structureview.BackButton))
	if !s.rich.active || s.rich.index != 1 || longDocumentCaret(s, doc) != original {
		t.Fatalf("did not return to original sentence, active=%v index %d offset %d want %d", s.rich.active, s.rich.index, longDocumentCaret(s, doc), original)
	}
	clickID(t, d, mapControls.At(structureview.ListButton))
	if !v.Lists || len(v.Nodes) != 8 {
		t.Fatalf("no list hierarchy %+v", v.Nodes)
	}
	clickID(t, d, mapControls.At(structureview.FitButton))
	clickID(t, d, mapControls.At(structureview.NodeButton(4)))
	if !s.rich.active || s.rich.index != 4 || v.Active != 4 {
		t.Fatalf("did not land on child item %d %d", s.rich.index, v.Active)
	}
	if doc.Dirty() || doc.Text() != mapArticle {
		t.Fatal("view mutated saved document")
	}
	prev := s.preferences.Labs
	s.preferences.Labs.DocumentMap = false
	s.syncLabsLifecycle(prev, false)
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if rp.open || rp.chart != nil || upgradeHasHit(d, mapControls.At(structureview.ListButton)) {
		t.Fatal("map still active after experiment disabled")
	}
}
func TestDocumentMapGesturesAndEdit(t *testing.T) {
	s, d := mapFixture(t)
	openMap(t, s, d)
	rp := &s.panels.refPane
	v := rp.chart.View
	b := hitBounds(t, d, mapControls.At(structureview.FoldButton(1)))
	clickID(t, d, mapControls.At(structureview.FoldButton(1)))
	after := hitBounds(t, d, mapControls.At(structureview.FoldButton(1)))
	if after.X != b.X || after.Y != b.Y || !v.Collapsed[1] || upgradeHasHit(d, mapControls.At(structureview.NodeButton(2))) {
		t.Fatal("collapse drift or hidden node actionable")
	}
	clickID(t, d, mapControls.At(structureview.FoldButton(1)))
	clickID(t, d, mapControls.At(structureview.FocusButton))
	if v.Root != 1 {
		t.Fatal("branch focus")
	}
	clickID(t, d, mapControls.At(structureview.BranchButton))
	zoom, origin, font := v.Zoom, v.Origin, s.preferences.ReadingSize
	point := v.Center(2)
	x, y := rp.bodyRect.X+point.X, rp.bodyRect.Y+point.Y
	if err := d.Scroll(gfx.ScrollEvent{X: x, Y: y, DeltaY: -46, Modifiers: primaryModifier(), Precise: true}); err != nil {
		t.Fatal(err)
	}
	if v.Zoom <= zoom || font != s.preferences.ReadingSize {
		t.Fatal("zoom leaked into writing area")
	}
	if err := d.Press(x, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := d.Move(x+12, y+31); err != nil {
		t.Fatal(err)
	}
	if err := d.Release(x+12, y+31, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if v.Origin == origin || v.CanBack() {
		t.Fatal("drag must pan, never navigate")
	}
	if err := d.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if d.Snapshot().Focused != richInputID {
		t.Fatalf("Esc did not return to original edit input %v", d.Snapshot().Focused)
	}
	if err := d.Type("新"); err != nil {
		t.Fatal(err)
	}
	if got := s.session.Current().Text(); got != strings.Replace(mapArticle, "初稿在", "初稿在新", 1) {
		t.Fatalf("typing moved %q", got)
	}
	clickID(t, d, mapControls.At(structureview.FitButton))
	if err := d.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	m1Shortcut(t, d, primaryModifier(), 'z')
	if s.session.Current().Text() != mapArticle {
		t.Fatalf("undo must undo only actual typing, got %q", s.session.Current().Text())
	}
}
func TestDocumentMapAcrossFilesAndReference(t *testing.T) {
	s, d := mapFixture(t)
	doc := s.session.Current()
	s.pinCurrentToReferencePane()
	referenceFrame(t, d, 1330, 810)
	rp := &s.panels.refPane
	old := rp.layout
	openMap(t, s, d)
	a := rp.chart.View
	clickID(t, d, mapControls.At(structureview.StyleButton))
	clickID(t, d, mapControls.At(structureview.StyleFirst+2))
	if a.Style != 2 {
		t.Fatal("style picker")
	}
	b := s.session.NewDocument()
	b.ResetCleanContent("另一个.md", "# 另一篇\n\n段落")
	s.resetDocumentView()
	referenceFrame(t, d, 1330, 810)
	if rp.chart == nil || rp.chart.View == a || len(rp.chart.View.Nodes) != 2 || rp.chart.View.Style != 0 {
		t.Fatal("state leaked across tabs")
	}
	for i, tab := range s.session.Tabs {
		if tab == doc {
			s.session.Active = i
		}
	}
	s.resetDocumentView()
	referenceFrame(t, d, 1330, 810)
	if rp.chart.View != a || a.Style != 2 {
		t.Fatal("lost tab state")
	}
	clickID(t, d, mapControls.At(structureview.CloseButton))
	if !rp.open || rp.chart != nil || rp.Document != doc || rp.layout != old || rp.Source != mapArticle {
		t.Fatal("previous reference was not restored")
	}
}
func TestDocumentMapNativeLanguages(t *testing.T) {
	for _, loc := range []i18n.Locale{i18n.ZhCN, i18n.ZhTW, i18n.English, i18n.Japanese, i18n.Korean} {
		s, d := mapFixture(t)
		s.preferences.Language = string(loc)
		openMap(t, s, d)
		for _, w := range []int{1260, 760, 540} {
			referenceFrame(t, d, w, 660)
			for _, button := range []int{structureview.CloseButton, structureview.ListButton, structureview.FitButton, structureview.StyleButton} {
				hitBounds(t, d, mapControls.At(button))
			}
		}
	}
}

func TestDocumentMapAccessPress(t *testing.T) {
	s, d := mapFixture(t)
	original := longDocumentCaret(s, s.session.Current())
	openMap(t, s, d)
	v := s.panels.refPane.chart.View
	press := func(i int) {
		t.Helper()
		hitBounds(t, d, mapControls.At(i))
		handled, err := d.PerformAccess(app.AccessRequest{Node: mapControls.At(i), Action: app.AccessPress})
		if err != nil || !handled {
			t.Fatalf("access press %d: %v, %v", i, handled, err)
		}
		if err := d.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	press(structureview.NodeButton(3))
	if !s.rich.active || s.rich.index != 6 || v.Active != 3 || !v.CanBack() {
		t.Fatalf("accessible activation of duplicate heading had no effect: editor row %d, active node %d", s.rich.index, v.Active)
	}
	press(structureview.BackButton)
	if longDocumentCaret(s, s.session.Current()) != original || v.CanBack() {
		t.Fatal("return did not recover original writing position exactly once")
	}
	press(structureview.FoldButton(1))
	if !v.Collapsed[1] || upgradeHasHit(d, mapControls.At(structureview.NodeButton(2))) {
		t.Fatal("failed to fold with access press")
	}
	clickID(t, d, mapControls.At(structureview.FoldButton(1)))
	if v.Collapsed[1] {
		t.Fatal("pointer press toggled twice")
	}
	press(structureview.ListButton)
	if !v.Lists || len(v.Nodes) != 8 {
		t.Fatal("list toggle did not fire once")
	}
	press(structureview.StyleButton)
	press(structureview.StyleFirst + 3)
	if v.Style != 3 {
		t.Fatal("style choice lost")
	}
	press(structureview.CloseButton)
	if s.panels.refPane.open || s.session.Current().Dirty() || s.session.Current().Text() != mapArticle {
		t.Fatal("close was ineffective or changed draft")
	}
}

func TestDocumentMapAccessIgnoresIME(t *testing.T) {
	s, d := mapFixture(t)
	openMap(t, s, d)
	if err := d.Compose("nihao"); err != nil {
		t.Fatal(err)
	}
	if !s.rich.richComposing() {
		t.Fatal("expected marked text")
	}
	_, err := d.PerformAccess(app.AccessRequest{Node: mapControls.At(structureview.ListButton), Action: app.AccessPress})
	if err != nil {
		t.Fatal(err)
	}
	if !s.rich.richComposing() || s.panels.refPane.chart.View.Lists || s.session.Current().Text() != mapArticle {
		t.Fatal("access action intercepted marked text")
	}
}

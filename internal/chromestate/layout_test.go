package chromestate

import "testing"

func TestTabViewportKeepsManualPanUntilAnActivationOrResize(t *testing.T) {
	var s State[string, string]
	s.SetTabViewport(8, 7, 4)
	if s.TabStart != 4 || s.PanTabs(8, 1) || !s.PanTabs(8, -1) {
		t.Fatal(s.TabStart)
	}
	s.SetTabViewport(8, 7, 4)
	if s.TabStart != 3 {
		t.Fatal("repaint undid manual pan", s.TabStart)
	}
	s.SetTabViewport(8, 7, 2)
	if s.TabStart != 6 {
		t.Fatal("narrower tabs hid active", s.TabStart)
	}
	s.SetTabViewport(8, 1, 2)
	if s.TabStart != 1 {
		t.Fatal("did not follow active", s.TabStart)
	}
	s.SetTabViewport(1, 0, 0)
	if s.TabStart != 0 || s.PanTabs(1, -1) {
		t.Fatal("stale offset on hidden bar")
	}
}

func TestPaneLayoutKeepsIndependentRightPanePreferences(t *testing.T) {
	p := Panes{Sidebar: true, Outline: true}
	if left, right := p.Widths(1050, false); left != 224 || right != 184 {
		t.Fatal(left, right)
	}
	if _, right := p.Widths(994, false); right != 0 {
		t.Fatal("outline crossed minimum", right)
	}
	if _, right := p.Widths(844, true); right != 0 {
		t.Fatal("chat crossed minimum", right)
	}
	p.ResizeRight(826, 342, true)
	p.ResizeRight(826, 400, false)
	if p.ChatWidth != 342 || p.OutlineWidth != 326 {
		t.Fatal(p)
	}
	p.ResizeSidebar(740, 305)
	if l, r := p.Widths(740, true); l != 240 || r != 0 {
		t.Fatal(l, r)
	}
	if l, r := p.Widths(1600, true); l != 240 || r != 342 {
		t.Fatal(l, r)
	}
	p.Sidebar = false
	if l, r := p.Widths(1600, false); l != 0 || r != 326 {
		t.Fatal(l, r)
	}
}

func TestMergedOutlineUsesSidebarOnlyForOutlineTab(t *testing.T) {
	p := Panes{Sidebar: true, Outline: true, OutlineInSidebar: true, RightPane: "outline"}
	if left, right := p.Widths(1200, false); left == 0 || right != 0 {
		t.Fatalf("outline should live in the left sidebar: %v %v", left, right)
	}
	p.RightPane = "backlinks"
	if _, right := p.Widths(1200, false); right == 0 {
		t.Fatal("backlinks must keep the right pane when outline is merged")
	}
}

func TestScrollFocusOnlyReturnsToItsOriginalEditor(t *testing.T) {
	var f ScrollFocus[int]
	f.Observe(true, false)
	f.Begin(1, 3)
	f.Observe(false, false)
	if f.Restore(1, 3, false, true) || !f.Restore(1, 3, true, true) {
		t.Fatal("temporary offscreen editor")
	}
	f.Observe(true, false)
	if f.Restore(1, 3, true, false) || f.Pending() {
		t.Fatal("restoration did not settle")
	}
	for _, reset := range []func(){
		func() { f.Observe(false, true) },
		func() { f.Cancel() },
		func() { f.Restore(2, 3, false, true) },
		func() { f.Restore(1, 4, false, true) },
	} {
		f.Observe(true, false)
		f.Begin(1, 3)
		f.Observe(false, false)
		reset()
		if f.Pending() || f.Restore(1, 3, true, false) {
			t.Fatal("stale restoration")
		}
	}
}

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func writingReference(t *testing.T, same bool) (*model, *app.Driver, *referencePaneState) {
	t.Helper()
	s, d := testDriver(t)
	t.Cleanup(s.shutdownBackground)
	s.mode = renderedMode
	s.panes.Sidebar = false
	s.panes.Outline = false
	article := "# 沿河散步\n\n记录清晨的路线。\n\n"
	notes := "## 访谈记录\n\n步道尽头，灯还未熄。\n\nThe **riverside** walk opens at dawn.\n\n" + strings.Repeat("旧码头旁边有一排梧桐树。\n\n", 125)
	if same {
		article += notes
	}
	doc := s.session.Current()
	doc.Replace(article)
	referenceFrame(t, d, 1380, 800)
	clickID(t, d, renderedRows.At(1))
	s.rich.input.MoveTo(2, false)
	if same {
		clickID(t, d, refPaneToggleID)
	} else {
		path := filepath.Join(t.TempDir(), "访谈记录.md")
		if err := os.WriteFile(path, []byte(notes), 0600); err != nil {
			t.Fatal(err)
		}
		if !s.openPathInReferencePane(path) {
			t.Fatal(s.message)
		}
	}
	referenceFrame(t, d, 1380, 801)
	if !s.panels.refPane.open {
		t.Fatal("reference did not open")
	}
	return s, d, &s.panels.refPane
}

func writingPoint(t *testing.T, rp *referencePaneState, index, n int) (float32, float32) {
	t.Helper()
	pt, ok := rp.preview.blocks[index].view.CaretAt(n)
	if !ok || pt.Y < rp.bodyRect.Y || pt.Y >= rp.bodyRect.Bottom() {
		t.Fatalf("point unavailable %+v, pane %+v", pt, rp.bodyRect)
	}
	return pt.X, pt.Y + 4
}

func TestReferenceWorkflowEditAtPoint(t *testing.T) {
	for _, same := range []bool{false, true} {
		t.Run(map[bool]string{false: "two", true: "one"}[same], func(t *testing.T) {
			s, d, rp := writingReference(t, same)
			main := s.session.Current()
			old := main.CommittedText()
			target := 1
			if same {
				target = 3
			}
			x, y := writingPoint(t, rp, target, len("步道尽头，"))
			if err := d.Click(x, y); err != nil {
				t.Fatal(err)
			}
			if s.session.Current() != main || !s.rich.active || s.rich.input.Caret() != 2 {
				t.Fatal("reading stole insertion point")
			}
			clickID(t, d, refPaneOpenTabID)
			if !s.rich.active || s.rich.index != target || s.rich.input.Caret() != 5 {
				t.Fatalf("click then Edit here opened block %d at caret %d, want block %d at 5", s.rich.index, s.rich.input.Caret(), target)
			}
			if err := d.Type("路"); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(s.session.Current().Text(), "步道尽头，路灯还未熄。") || !same && main.Text() != old {
				t.Fatal("wrong text or document")
			}
			clickID(t, d, refPaneOpenTabID)
			if s.session.Current() != main || !s.rich.active || s.rich.input.Caret() != 2 {
				t.Fatal("did not restore the writing position")
			}
		})
	}
}

func TestReferenceWorkflowCopyAndResume(t *testing.T) {
	s, d, rp := writingReference(t, false)
	main := s.session.Current()
	x, y := writingPoint(t, rp, 2, len("The river"))
	if err := d.DoubleClick(x, y); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	if got := d.Clipboard(); got != "riverside" {
		t.Fatalf("double click copied %q", got)
	}
	if err := d.ClickCount(x, y, 3); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	if got := d.Clipboard(); got != "The riverside walk opens at dawn." {
		t.Fatalf("triple click copied %q", got)
	}
	if err := d.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if !rp.open || d.Snapshot().Focused != richInputID || !rp.reading.Selection.Empty() {
		t.Fatal("Escape did not return focus to the draft")
	}
	if err := d.Type("沿岸"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(main.Text(), "记录沿岸清晨的路线。") {
		t.Fatal("did not resume writing at the insertion point")
	}
}

func TestReferenceWorkflowReferenceKeys(t *testing.T) {
	s, d, rp := writingReference(t, false)
	clickID(t, d, refPaneBodyID)
	for _, key := range []gfx.Key{gfx.KeyDown, gfx.KeyEnd, gfx.KeyUp, gfx.KeyHome} {
		old := rp.scroll
		if err := d.Key(key, 0); err != nil {
			t.Fatal(err)
		}
		if s.previewScroll != 0 || key == gfx.KeyDown && old >= rp.scroll || key == gfx.KeyEnd && rp.scroll < rp.extent-1 || key == gfx.KeyUp && old <= rp.scroll || key == gfx.KeyHome && rp.scroll > 1 {
			t.Errorf("key %v moved %.1f to %.1f / %.1f", key, old, rp.scroll, rp.extent)
		}
	}
}

func TestReferenceWorkflowScrollbar(t *testing.T) {
	s, d, rp := writingReference(t, false)
	main := s.session.Current()
	x, y := rp.bodyRect.Right()-4, rp.bodyRect.Y+9
	if err := d.Press(x, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := d.Move(x-90, rp.bodyRect.Bottom()-2); err != nil {
		t.Fatal(err)
	}
	if err := d.Release(x-90, rp.bodyRect.Bottom()-2, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if rp.extent < 1000 || rp.scroll < rp.extent-2 || !rp.reading.Selection.Empty() || rp.reading.Dragging || s.previewScroll != 0 || main != s.session.Current() {
		t.Fatalf("scrollbar ended %.2f/%.2f, selection %+v", rp.scroll, rp.extent, rp.reading.Selection)
	}
	if err := d.Type("沿岸"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(main.Text(), "记录沿岸清晨的路线。") {
		t.Fatal("scrollbar stole editor focus")
	}
}

func TestReferenceWorkflowWheel(t *testing.T) {
	s, d, rp := writingReference(t, false)
	s.viewport.Enabled = true
	referenceFrame(t, d, 1380, 803)
	ev := gfx.ScrollEvent{X: rp.left + 15, Y: rp.bodyRect.Y + 38, DeltaY: 128}
	if err := d.Scroll(ev); err != nil {
		t.Fatal(err)
	}
	if err := d.Advance(time.Second / 60); err != nil {
		t.Fatal(err)
	}
	if rp.scroll <= 0 || rp.scroll >= 128 {
		t.Errorf("wheel should glide like main pane, got %.1f", rp.scroll)
	}
	for range 30 {
		if err := d.Advance(time.Second / 60); err != nil {
			t.Fatal(err)
		}
	}
	if rp.scroll < 127.5 || rp.scroll > 128.5 || s.previewScroll != 0 {
		t.Errorf("unexpected resting position %.1f", rp.scroll)
	}
	ev.Precise, ev.DeltaY = true, 31
	if err := d.Scroll(ev); err != nil {
		t.Fatal(err)
	}
	if rp.scroll < 158.5 || rp.scroll > 159.5 {
		t.Errorf("precise scroll should be direct, got %.1f", rp.scroll)
	}
}

func TestReferenceWorkflowLayoutRetainsWritingFocus(t *testing.T) {
	for _, tc := range []struct {
		name string
		id   gfx.ID
	}{{"swap", refPaneSwapID}, {"vertical", refPaneLayoutID}, {"align", refPaneAlignID}, {"divider", refPaneDividerID}} {
		t.Run(tc.name, func(t *testing.T) {
			s, d, _ := writingReference(t, false)
			main := s.session.Current()
			clickID(t, d, tc.id)
			if tc.id == refPaneDividerID {
				if err := d.Key(gfx.KeyEscape, 0); err != nil {
					t.Fatal(err)
				}
			}
			if d.Snapshot().Focused != richInputID {
				t.Fatalf("lost focus to %v", d.Snapshot().Focused)
			}
			if err := d.Type("沿岸"); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(main.Text(), "记录沿岸清晨的路线。") {
				t.Fatal("layout command lost insertion point")
			}
		})
	}
}

func TestReferenceWorkflowBrowseFromTree(t *testing.T) {
	s, d := testDriver(t)
	t.Cleanup(s.shutdownBackground)
	dir := t.TempDir()
	for _, name := range []string{"稿件.md", "来源.md"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("# "+name+"\n\n记录清晨的路线。"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m5OpenWorkspace(t, d, dir)
	m5OpenFile(t, d, filepath.Join(dir, "稿件.md"))
	s.mode = renderedMode
	referenceFrame(t, d, 1380, 800)
	clickID(t, d, renderedRows.At(1))
	s.rich.input.MoveTo(2, false)
	original := s.session.Current()
	for _, item := range d.Snapshot().Hits {
		if _, ok := item.ID.In(fileRows); !ok || !strings.HasSuffix(item.Hint, "来源.md") {
			continue
		}
		if err := d.Move(item.Bounds.X+39, item.Bounds.Y+9); err != nil {
			t.Fatal(err)
		}
		for _, act := range d.Snapshot().Hits {
			if strings.Contains(act.Hint, "在旁边打开") || strings.Contains(act.Hint, "Open to the Side") {
				if act.Bounds.Y < item.Bounds.Y || act.Bounds.Bottom() > item.Bounds.Bottom() {
					continue
				}
				clickID(t, d, act.ID)
				if s.session.Current() != original || !strings.HasSuffix(s.panels.refPane.Path, "来源.md") || d.Snapshot().Focused != richInputID {
					t.Fatalf("hover action replaced draft or lost focus: %q %v", s.panels.refPane.Path, d.Snapshot().Focused)
				}
				return
			}
		}
		t.Fatal("no visible open-beside action on the Markdown row")
	}
	t.Fatal("missing Markdown row")
}

func TestReferenceWorkflowPaletteDiscoverability(t *testing.T) {
	s, d, _ := writingReference(t, false)
	if _, err := d.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'p'); err != nil {
		t.Fatal(err)
	}
	if err := d.Type("#沿河"); err != nil {
		t.Fatal(err)
	}
	if len(s.palette.results) != 1 {
		t.Fatal("one matching heading required")
	}
	found := false
	for _, txt := range d.Snapshot().Texts {
		if txt.Value == "⌥↵" || txt.Value == "Alt+Enter" {
			found = true
		}
	}
	if !found {
		t.Error("no open-beside key in footer")
	}
	action, ok := findHitBounds(d, refPaletteButtons.At(0))
	if !ok || primaryModifier() == gfx.ModifierMeta && !strings.Contains(action.Hint, "⌥") {
		t.Errorf("shortcut hint does not use platform keys: %q", action.Hint)
	}
}

func TestReferenceWorkflowSafetyAndZoom(t *testing.T) {
	s, d, rp := writingReference(t, false)
	doc := s.session.Current()
	body := doc.CommittedText()
	if err := d.Compose("zhong"); err != nil {
		t.Fatal(err)
	}
	x, y := writingPoint(t, rp, 1, 6)
	if err := d.Click(x, y); err != nil {
		t.Fatal(err)
	}
	if s.pendingCompositionFocus() != richInputID || doc.CommittedText() != body || !rp.reading.Selection.Empty() || d.Snapshot().Focused != richInputID {
		t.Fatal("composing editor lost focus")
	}
	if err := d.Type("中"); err != nil {
		t.Fatal(err)
	}
	body = strings.Replace(body, "记录", "记录中", 1)
	if doc.CommittedText() != body {
		t.Fatalf("input committed to unexpected place: %q", doc.CommittedText())
	}
	size := s.preferences.ReadingSize
	if err := d.Scroll(gfx.ScrollEvent{X: x, Y: y, DeltaY: -48, Modifiers: primaryModifier()}); err != nil {
		t.Fatal(err)
	}
	if s.preferences.ReadingSize <= size || rp.scroll != 0 || doc.CommittedText() != body {
		t.Fatalf("zoom failed: %v -> %v, scroll: %.1f, draft: %q", size, s.preferences.ReadingSize, rp.scroll, doc.CommittedText())
	}
}

func TestReferenceWorkflowClickWithMarkup(t *testing.T) {
	s, d, rp := writingReference(t, false)
	x, y := writingPoint(t, rp, 2, len("The river"))
	if err := d.DoubleClick(x, y); err != nil {
		t.Fatal(err)
	}
	clickID(t, d, refPaneOpenTabID)
	if !s.rich.active || s.rich.index != 2 || s.rich.input.Caret() != len("The riverside") || s.rich.input.Selection().Start != s.rich.input.Selection().End {
		t.Fatal("edit at end of copied word without selecting its source")
	}
	if err := d.Type("s"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.session.Current().Text(), "riverside") {
		t.Fatal("copied word was overwritten")
	}
}

func TestReferenceWorkflowEndOfDocument(t *testing.T) {
	s, d, rp := writingReference(t, true)
	doc := s.session.Current()
	doc.Replace("# 采写笔记\n\n" + strings.Repeat("第一段正文。\n\n", 54) + "## 终稿核对\n\n逐个检查名字。")
	at := strings.Index(doc.Text(), "## 终稿核对")
	if !s.referenceDocument(doc, at) {
		t.Fatal("open final heading")
	}
	referenceFrame(t, d, 1320, 810)
	if rp.scroll <= 0 || rp.scroll < rp.extent-1 || !hasText(d, "参考 · 终稿核对") {
		t.Errorf("expected last heading, actual position %d, heading %q", rp.position().Byte, rp.sectionTitle(rp.position().Byte))
	}
	clickID(t, d, refPaneCloseID)
	clickID(t, d, refPaneToggleID)
	clickID(t, d, refPaneLayoutID)
	if !hasText(d, "参考 · 终稿核对") {
		t.Errorf("reflow lost the section")
	}
	clickID(t, d, refPaneOpenTabID)
	if !s.rich.active || s.rich.input.String() != "终稿核对" {
		t.Fatalf("activated wrong paragraph %v", s.rich.index)
	}
}

func TestReferenceWorkflowDropRespectsDestination(t *testing.T) {
	s, d, rp := writingReference(t, false)
	doc := s.session.Current()
	n := len(s.session.Tabs)
	dir := t.TempDir()
	path := filepath.Join(dir, "另一份笔记.md")
	if err := os.WriteFile(path, []byte("# 另一份笔记"), 0600); err != nil {
		t.Fatal(err)
	}
	x, y := rp.left+52, rp.bodyRect.Y+66
	if ok, err := d.Drop(gfx.FileDropEvent{Phase: gfx.FileDropOver, X: x, Y: y}); err != nil || !ok || !hasText(d, "拖入一份 Markdown") {
		t.Errorf("missing drop destination %v %v", ok, err)
	}
	if ok, err := dropAt(d, x, y, path); err != nil || !ok || s.session.Current() != doc || rp.Source != "# 另一份笔记" || len(s.session.Tabs) != n || d.Snapshot().Focused != richInputID {
		t.Fatalf("drop changed active document, focus or tabs: %v %v %s", ok, err, s.session.Current().Title)
	}
	if hasText(d, "拖入一份 Markdown") {
		t.Error("drop hint stuck")
	}
	for _, paths := range [][]string{{dir}, {path, path}, {filepath.Join(dir, "missing.md")}} {
		if ok, err := dropAt(d, x, y, paths...); err != nil || ok || rp.Source != "# 另一份笔记" || s.session.Current() != doc || s.session.Pending() != nil {
			t.Fatalf("invalid drop affected document: %v %v", ok, err)
		}
	}
	clickID(t, d, refPaneSwapID)
	x, y = rp.left+15, rp.bodyRect.Y+10
	if ok, err := dropAt(d, x, y, path); err != nil || !ok || s.session.Current() != doc {
		t.Fatalf("swapped destination failed %v %v", ok, err)
	}
}

func TestReferenceWorkflowHeaderAndPalette(t *testing.T) {
	s, d, _ := writingReference(t, true)
	if !hasText(d, "编辑 · 沿河散步") {
		t.Error("missing editing label")
	}
	if _, err := d.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'p'); err != nil {
		t.Fatal(err)
	}
	if err := d.Type("#访谈记录"); err != nil {
		t.Fatal(err)
	}
	if len(s.palette.results) != 1 || s.palette.list.Height != paletteRowHeight {
		t.Fatalf("one result consumed %.1f px", s.palette.list.Height)
	}
}

func TestReferenceWorkflowDropImageNeverMutatesDraft(t *testing.T) {
	s, d := testDriver(t)
	dir := t.TempDir()
	doc := filepath.Join(dir, "稿件.md")
	original := "# 原稿\n\n改写这里。"
	if err := os.WriteFile(doc, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	img := filepath.Join(dir, "临时图.png")
	writeTinyBadgePNG(t, filepath.Join(dir, "临时图.png"))
	m5OpenFile(t, d, doc)
	s.mode = renderedMode
	referenceFrame(t, d, 1250, 800)
	clickID(t, d, refPaneToggleID)
	rp := &s.panels.refPane
	if ok, err := dropAt(d, rp.left+20, rp.bodyRect.Y+20, img); err != nil || ok || s.session.Current().Text() != original || s.session.Current().Dirty() {
		t.Fatalf("image drop on read-only side was routed to writer: %t %v", ok, err)
	}
}

func TestReferenceWorkflowSeparatePointerTargets(t *testing.T) {
	s, d, rp := writingReference(t, false)
	s.panes.Sidebar = true
	s.panes.Outline = true
	for _, width := range []int{1500, 740} {
		for _, stack := range []bool{false, true} {
			for _, leading := range []bool{false, true} {
				rp.layout.Stacked, rp.layout.Leading = stack, leading
				referenceFrame(t, d, width, 730)
				lookup := func(id gfx.ID) gfx.Rect {
					t.Helper()
					hit, ok := findHitBounds(d, id)
					if !ok {
						t.Fatalf("missing hit %v", id)
					}
					return hit.Bounds
				}
				body, divider, bar := lookup(refPaneBodyID), lookup(refPaneDividerID), lookup(refPaneScrollID)
				overlaps := func(a, b gfx.Rect) bool {
					return min(a.Right(), b.Right())-max(a.X, b.X) > .01 && min(a.Bottom(), b.Bottom())-max(a.Y, b.Y) > .01
				}
				if overlaps(body, divider) || overlaps(bar, divider) || overlaps(body, bar) {
					t.Errorf("width %d, stacked %t, leading %t: body, divider, scrollbar overlap %+v %+v %+v", width, stack, leading, body, divider, bar)
				}
				for _, id := range []gfx.ID{sidebarResizeID, outlineResizeID} {
					if h, ok := findHitBounds(d, id); ok && (overlaps(h.Bounds, divider) || overlaps(h.Bounds, body) || overlaps(h.Bounds, bar)) {
						t.Errorf("sidebar and reading targets overlap at %v, %d / %v / %v", id, width, stack, leading)
					}
				}
			}
		}
	}
}

// With window controls on the right, the reading toggle sits directly above
// the text column. A partially visible paragraph must not cover the toolbar.
func TestReferenceReadingHitsStayInViewport(t *testing.T) {
	s := newModel()
	t.Cleanup(s.shutdownBackground)
	config := newConfig(s)
	paint := config.Paint
	config.Paint = func(c *gfx.Canvas, z gfx.Size) {
		c.SetTitlebarInsets(0, 3*app.WindowControlWidth)
		paint(c, z)
	}
	d, err := app.NewDriver(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	s.mode = readMode
	s.panes.Sidebar = false
	s.session.Current().Replace(strings.Repeat(strings.Repeat("长文阅读，段落在改变宽度时会重新换行。", 14)+"\n\n", 55))
	referenceFrame(t, d, 1350, 800)
	s.previewScroll = s.preview.blocks[17].top
	old := s.currentReferenceAnchor()
	s.invalidator.Invalidate()
	if err := d.Pump(); err != nil {
		t.Fatal(err)
	}
	for _, h := range d.Snapshot().Hits {
		if _, ok := h.ID.In(readingRows); ok && (h.Bounds.Y < s.previewRect.Y-.01 || h.Bounds.Bottom() > s.previewRect.Bottom()+.01) {
			t.Errorf("row leaves the reading viewport: %v in %v", h.Bounds, s.previewRect)
		}
	}
	clickID(t, d, refPaneToggleID)
	rp := &s.panels.refPane
	if !rp.open || rp.position().Byte != old.Byte || s.currentReferenceAnchor().Byte != old.Byte {
		t.Fatalf("toggle did not open at the same passage: open=%v, want %d, got %d", rp.open, old.Byte, rp.position().Byte)
	}
}

// Try a drag inside the top edge of the handle, where the last line of a
// partially visible paragraph also lies.
func TestReferenceStackedDividerAboveDocument(t *testing.T) {
	s, d, rp := writingReference(t, true)
	s.panes.Sidebar = true
	referenceFrame(t, d, 740, 500)
	if !rp.geometry.Stacked {
		t.Fatal("expected a stacked layout")
	}
	for _, mode := range []viewMode{renderedMode, readMode} {
		s.cmdReg().setViewMode(mode)
		referenceFrame(t, d, 740, 500)
		h, ok := findHitBounds(d, refPaneDividerID)
		if !ok {
			t.Fatal("missing stacked divider")
		}
		i := 12
		middle := s.preview.blocks[i].top + s.preview.blocks[i].height/2
		s.previewScroll = middle + previewTopInset - s.previewRect.Height + 1
		s.invalidator.Invalidate()
		if err := d.Pump(); err != nil {
			t.Fatal(err)
		}
		x, y := h.Bounds.X+h.Bounds.Width/2, h.Bounds.Y+1
		if err := d.Press(x, y, gfx.PointerButtonPrimary); err != nil {
			t.Fatal(err)
		}
		if s.chrome.paneDragging != refPaneDividerID {
			t.Errorf("mode %s: paragraph intercepted the divider", mode)
		}
		if err := d.Release(x, y, gfx.PointerButtonPrimary); err != nil {
			t.Fatal(err)
		}
	}
}

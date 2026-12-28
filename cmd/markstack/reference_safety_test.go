package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"

	"markstack/internal/workspace"
)

func TestReferenceScrollDoesNotRestoreOffscreenSelection(t *testing.T) {
	s, d := testDriver(t)
	s.mode = renderedMode
	a := s.session.Current()
	a.Replace("保留这行的原文。\n\n" + referenceChapters())
	referenceFrame(t, d, 1320, 760)
	clickID(t, d, renderedRows.At(0))
	s.rich.input.MoveTo(0, false)
	s.rich.input.MoveTo(2, true)
	if !s.referenceDocument(a, strings.Index(a.Text(), "## 第 60 题")) {
		t.Fatal("show second spot")
	}
	referenceFrame(t, d, 1320, 760)
	clickID(t, d, refPaneOpenTabID)
	rp := &s.panels.refPane
	if err := d.Scroll(gfx.ScrollEvent{X: rp.left + 40, Y: rp.bodyRect.Y + 100, Precise: true, DeltaY: 1480}); err != nil {
		t.Fatal(err)
	}
	at := rp.position().Byte
	if at < 120 {
		t.Fatalf("scroll failed, byte %d", at)
	}
	clickID(t, d, refPaneOpenTabID)
	if !s.rich.active || s.rich.index <= 0 || s.rich.block.Start < 100 {
		t.Fatalf("offscreen selection restored: index %d, scroll byte %d", s.rich.index, at)
	}
	if err := d.Type("新"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(a.Text(), "保留这行的原文。") || !strings.Contains(a.Text()[100:], "新") {
		t.Fatal("typing went to old location")
	}
}

func TestReferenceDoesNotUndoPrimaryDocument(t *testing.T) {
	s, d := testDriver(t)
	s.mode = renderedMode
	a := s.session.Current()
	a.Replace("主稿")
	b := s.session.NewDocument()
	b.Replace("另一篇")
	s.selectDocumentTab(0)
	if !s.referenceDocument(b, 0) {
		t.Fatal("show B")
	}
	referenceFrame(t, d, 1320, 760)
	clickID(t, d, renderedRows.At(0))
	if err := d.Type("甲"); err != nil {
		t.Fatal(err)
	}
	before := a.Text()
	clickID(t, d, refPaneBodyID)
	if d.Snapshot().Focused != refPaneBodyID {
		t.Fatal("missing focus")
	}
	for _, combo := range []struct {
		k rune
		m gfx.Modifiers
	}{{'z', primaryModifier()}, {'z', primaryModifier() | gfx.ModifierShift}, {'y', primaryModifier()}} {
		if _, err := d.ShortcutChord(combo.m, combo.k); err != nil {
			t.Fatal(err)
		}
		if a.Text() != before || b.Text() != "另一篇" {
			t.Fatalf("history changed %q to %q", before, a.Text())
		}
	}
}

func TestReferenceModalWheel(t *testing.T) {
	s, d := testDriver(t)
	s.mode = renderedMode
	s.session.Current().Replace(referenceChapters())
	referenceFrame(t, d, 1320, 740)
	clickID(t, d, refPaneToggleID)
	rp := &s.panels.refPane
	prev := rp.scroll
	clickID(t, d, refPaneFindID)
	if s.palette.query == nil || len(s.palette.results) < 12 {
		t.Fatal("need a scrollable list")
	}
	p := s.palette.list
	if err := d.Scroll(gfx.ScrollEvent{X: p.Right() - 30, Y: p.Y + 40, Precise: true, DeltaY: 240}); err != nil {
		t.Fatal(err)
	}
	if rp.scroll != prev || s.palette.first == 0 {
		t.Fatalf("wheel bled through: ref %.1f -> %.1f, list %d", prev, rp.scroll, s.palette.first)
	}
}

func TestReferenceAltClickHeadingAndLocalLink(t *testing.T) {
	for _, test := range []string{"outline", "link", "readlink", "toc"} {
		t.Run(test, func(t *testing.T) {
			s, d := testDriver(t)
			s.mode = renderedMode
			s.panes.Sidebar = false
			a := s.session.Current()
			a.Replace("[查看解析](#answer)\n\n## 题目\n\n" + strings.Repeat("练习\n\n", 24) + "## Answer\n\n" + strings.Repeat("解析\n\n", 32))
			a.Editor.MoveTo(0, false)
			s.chrome.view.InPaperTOCHidden = false
			s.preferences.EditorWidth = "normal"
			if test == "outline" {
				s.panes.Outline = true
				s.panes.RightPane = "outline"
			}
			if test == "readlink" {
				s.mode = readMode
			}
			referenceFrame(t, d, 1530, 780)
			s.previewScroll = 0
			referenceFrame(t, d, 1530, 780)
			if err := d.KeyDown(gfx.KeyAltLeft, ""); err != nil {
				t.Fatal(err)
			}
			switch test {
			case "outline":
				clickID(t, d, outlineRows.At(1))
			case "toc":
				clickID(t, d, inPaperTOCRows.At(1))
			default:
				if len(s.previewLinkHits) == 0 {
					t.Fatal("link is not visible")
				}
				r := s.previewLinkHits[0].bounds
				if err := d.Click(r.X+r.Width/2, r.Y+r.Height/2); err != nil {
					t.Fatal(err)
				}
			}
			if err := d.KeyUp(gfx.KeyAltLeft, ""); err != nil {
				t.Fatal(err)
			}
			referenceFrame(t, d, 1530, 780)
			rp := &s.panels.refPane
			if !rp.open || rp.position().Byte != strings.Index(a.Text(), "## Answer") || s.previewScroll > 50 || s.viewport.PendingAnchor >= 0 {
				t.Fatalf("alt-click: open=%t ref=%+v main=%.1f pending=%d", rp.open, rp.position(), s.previewScroll, s.viewport.PendingAnchor)
			}
		})
	}
}

func TestReferenceSingleDocumentBoundary(t *testing.T) {
	s, d := testDriver(t)
	root := workspace.CleanResolvedPath(t.TempDir())
	sub := filepath.Join(root, "notes")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	a, b := filepath.Join(sub, "a.md"), filepath.Join(root, "b.md")
	for _, p := range []string{a, b} {
		if err := os.WriteFile(p, []byte(p), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s.preferences.SingleDocumentMode = true
	m5OpenWorkspace(t, d, root)
	m5OpenFile(t, d, a)
	s.mode = renderedMode
	if !s.openPathInReferencePane(b) {
		t.Fatal(s.message)
	}
	referenceFrame(t, d, 1320, 760)
	clickID(t, d, refPaneOpenTabID)
	if s.session.Current().Path != b || s.panels.refPane.Path != a {
		t.Fatal("handoff")
	}
	// Replace the original path by a symlink after the old clean tab closed.
	outsideDir := t.TempDir()
	outside := filepath.Join(outsideDir, "a.md")
	if err := os.WriteFile(outside, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(sub, sub+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideDir, sub); err != nil {
		t.Skip(err)
	}
	s.closeReferencePane()
	s.toggleReferencePane()
	if s.panels.refPane.Source == "outside" {
		t.Fatal("lost the original workspace boundary")
	}
}

package main

import (
	"github.com/vivaui/viva/gfx"
	"markstack/cmd/markstack/vivaapp"
	"strings"
	"testing"
)

func TestWritingHardBreakRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		prefix, body string
		a, b         int
		left, right  string
	}{
		{"", "第一行第二行", 3, 3, "第一行", "第二行"},
		{"## ", "第一行第二行", 3, 3, "第一行", "第二行"},
		{"# ", "甲乙", 2, 2, "甲乙", ""},
		{"", "甲乙", 0, 0, "", "甲乙"},
		{"", "甲乙丙丁", 1, 3, "甲", "丁"},
		{"> ", "甲乙", 1, 1, "甲", "乙"},
	} {
		for _, native := range []bool{false, true} {
			t.Run(tc.prefix+tc.body, func(t *testing.T) {
				s, d := testDriver(t)
				defer s.shutdownBackground()
				doc := s.session.Current()
				tail := "\r\n\r\n尾部\r\n"
				src := tc.prefix + tc.body + tail
				doc.Replace(src)
				clickID(t, d, renderedModeID)
				clickID(t, d, renderedRows.At(0))
				if err := d.SelectText(tc.a, tc.b); err != nil {
					t.Fatal(err)
				}
				if native {
					if _, err := s.onRenderedTextEvent(vivaapp.TextEvent{Kind: vivaapp.TextCommandEvent, Command: vivaapp.TextInsertLineBreak}); err != nil {
						t.Fatal(err)
					}
					if err := d.Paint(); err != nil {
						t.Fatal(err)
					}
				} else if err := d.Key(gfx.KeyEnter, gfx.ModifierShift); err != nil {
					t.Fatal(err)
				}
				want := tc.prefix + tc.left + "<br>" + tc.right + tail
				if doc.Text() != want || s.rich.input == nil || s.rich.input.String() != tc.left+"\n"+tc.right || s.rich.input.Caret() != tc.a+1 {
					t.Fatalf("native=%t src=%q want=%q text=%q active=%t message=%s", native, doc.Text(), want, s.rich.block.Visible, s.rich.active, s.message)
				}
				if err := d.Type("新"); err != nil {
					t.Fatal(err)
				}
				if doc.Text() != strings.Replace(want, "<br>", "<br>新", 1) {
					t.Fatalf("continuation %q", doc.Text())
				}
				m1Shortcut(t, d, primaryModifier(), 'z')
				m1Shortcut(t, d, primaryModifier(), 'z')
				if doc.Text() != src {
					t.Fatalf("undo %q", doc.Text())
				}
			})
		}
	}
}

func TestWritingBreakDuringComposition(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	src := "中文尾段"
	s.session.Current().Replace(src)
	clickID(t, d, renderedModeID)
	clickID(t, d, renderedRows.At(0))
	if err := d.SelectText(2, 2); err != nil {
		t.Fatal(err)
	}
	s.onRenderedTextEvent(vivaapp.TextEvent{Kind: vivaapp.TextSetMarked, Text: "候选"})
	(eventRouter{s}).dispatchRichInputKey(gfx.KeyEvent{Target: richInputID, Key: gfx.KeyEnter, Modifiers: gfx.ModifierShift})
	s.onRenderedTextEvent(vivaapp.TextEvent{Kind: vivaapp.TextCommandEvent, Command: vivaapp.TextInsertLineBreak})
	if !s.rich.richComposing() || s.session.Current().Text() != src || s.rich.input.String() != "中文候选尾段" {
		t.Fatalf("preedit changed %q %q", s.session.Current().Text(), s.rich.input.String())
	}
	s.onRenderedTextEvent(vivaapp.TextEvent{Kind: vivaapp.TextCancelComposition})
	if s.rich.input.String() != src || s.session.Current().Text() != src {
		t.Fatal("cancel changed source")
	}
}

func TestWritingBreakMeasuredRows(t *testing.T) {
	for _, prefix := range []string{"## ", "", "> ", "- "} {
		t.Run(prefix+"换行", func(t *testing.T) {
			s, d := testDriver(t)
			defer s.shutdownBackground()
			s.session.Current().Replace(prefix + "第一行<br>第二行<br />第三行\n\n尾部")
			clickID(t, d, renderedModeID)
			b := &s.preview.blocks[0]
			if b.height < 2.8*b.lineHeight {
				t.Errorf("preview collapses hard breaks: height %.1f line %.1f", b.height, b.lineHeight)
			}
			clickID(t, d, renderedRows.At(0))
			var y float32
			for _, i := range []int{1, 5, 9} {
				if err := d.SelectText(i, i); err != nil {
					t.Fatal(err)
				}
				pos, ok := s.rich.CaretBounds()
				if !ok || pos.Y <= y+5 {
					t.Errorf("caret #%d at %+v after %.1f", i, pos, y)
				}
				y = pos.Y
			}
		})
	}
}

func TestWritingTableFirstClick(t *testing.T) {
	for _, cell := range []int{2, 3, 4, 5} {
		for _, side := range []int{0, 1} {
			s, d := testDriver(t)
			t.Cleanup(s.shutdownBackground)
			s.session.Current().Replace("上文\n\n| 甲 | 乙 |\n| --- | --- |\n| 编辑 | 二 |\n|  | abc |\n\n下文")
			clickID(t, d, renderedModeID)
			b := hitBounds(t, d, renderedTableCells.At(cell))
			if err := d.Click(b.X+2+float32(side)*(b.Width-4), b.Y+b.Height/2); err != nil {
				t.Fatal(err)
			}
			if !s.table.active || s.table.row != cell/2 || s.table.column != cell%2 || s.table.input == nil {
				t.Errorf("click #%d side %d landed on (%d,%d) active=%t", cell, side, s.table.row, s.table.column, s.table.active)
				continue
			}
			if s.table.input.Caret() != side*s.table.input.RuneCount() {
				t.Errorf("click #%d side %d caret=%d end=%d", cell, side, s.table.input.Caret(), s.table.input.RuneCount())
			}
		}
	}
}

func TestWritingImageAfterBackspace(t *testing.T) {
	for _, end := range []string{"", "\n\n尾部\n"} {
		s, d := testDriver(t)
		t.Cleanup(s.shutdownBackground)
		doc := s.session.Current()
		const pic = "![封面](assets/cover.png)"
		doc.Replace(pic + "\n\n字" + end)
		clickID(t, d, renderedModeID)
		clickID(t, d, renderedRows.At(1))
		if err := d.SelectText(1, 1); err != nil {
			t.Fatal(err)
		}
		for n := 0; n < 2; n++ {
			if err := d.Key(gfx.KeyBackspace, 0); err != nil {
				t.Fatal(err)
			}
			if n == 1 && doc.Text() != pic+end {
				t.Errorf("empty line after image not removed: %q", doc.Text())
			}
			if !strings.HasPrefix(doc.Text(), pic) || strings.Contains(doc.Text(), "字") || !strings.HasSuffix(doc.Text(), end) {
				t.Errorf("step %d after image %q", n, doc.Text())
				break
			}
			if n == 1 && s.sourceLocation != nil {
				t.Errorf("jumped to source after empty line: %q", doc.Text())
			}
		}
		if !s.rich.active && !s.selection.active {
			t.Errorf("lost focus after deleting empty line: %q msg=%q", doc.Text(), s.message)
		}
		m1Shortcut(t, d, primaryModifier(), 'z')
		if doc.Text() != pic+"\n\n"+end {
			t.Errorf("undo did not restore the image gap: %q", doc.Text())
		}
		m1Shortcut(t, d, primaryModifier()|gfx.ModifierShift, 'z')
		if doc.Text() != pic+end || s.sourceLocation != nil {
			t.Errorf("redo did not restore gap removal: %q", doc.Text())
		}
	}
}

func TestWritingClickParagraphGap(t *testing.T) {
	for _, prefix := range []string{"", "- ", "1. "} {
		for i, ratio := range []float32{.22, .78} {
			s, d := testDriver(t)
			t.Cleanup(s.shutdownBackground)
			s.session.Current().Replace(prefix + "前一段\n\n" + prefix + "后一段\n\n最后")
			clickID(t, d, renderedModeID)
			a, b := s.preview.blocks[0], s.preview.blocks[1]
			gap := b.top - a.top - a.height
			if gap < 1 {
				continue
			}
			x, _ := s.markdownColumn(s.previewRect)
			y := s.previewRect.Y + previewTopInset - s.previewScroll + a.top + a.height + gap*ratio
			if err := d.Click(x+40, y); err != nil {
				t.Fatal(err)
			}
			if !s.rich.active || s.rich.index != i {
				t.Errorf("gap %.1f prefix=%q want %d active=%v got %d", gap, prefix, i, s.rich.active, s.rich.index)
			}
		}
	}
}
func TestWritingClickWithinCell(t *testing.T) {
	for _, alignment := range []string{"---", ":---:", "---:"} {
		s, d := testDriver(t)
		t.Cleanup(s.shutdownBackground)
		s.session.Current().Replace("| 甲 | 乙 |\n| " + alignment + " | --- |\n| abcdef | 不变 |\n")
		clickID(t, d, renderedModeID)
		cell := s.preview.blocks[0].table.cells[2]
		caret, ok := cell.view.CaretAt(2)
		if !ok {
			t.Fatalf("no position in %s", alignment)
		}
		if err := d.Click(caret.X, caret.Y+3); err != nil {
			t.Fatal(err)
		}
		if !s.table.active || s.table.input.Caret() != 2 {
			t.Errorf("wrong first click %s active=%t caret %d", alignment, s.table.active, s.table.input.Caret())
		}
	}
}
func TestWritingLongFoldViewport(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	doc := s.session.Current()
	src := "# 重名\n\n" + strings.Repeat("段落 **重点** 文本。\n\n", 1300) + "# 重名\n\n尾部\n"
	doc.ResetCleanContent("长文.md", src)
	s.resetDocumentView()
	s.mode = renderedMode
	if err := d.Resize(850, 550); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		s.previewScroll = s.preview.blocks[len(s.preview.blocks)-2].top
		if err := d.Paint(); err != nil {
			t.Fatal(err)
		}
		if !toggleSectionFold(s, 0) {
			t.Fatal("cannot fold")
		}
		if err := d.Paint(); err != nil {
			t.Fatal(err)
		}
		if s.previewScroll > s.preview.height || s.preview.blocks[1].height != 0 || s.preview.blocks[1301].folded {
			t.Fatalf("stale viewport %.1f/%.1f", s.previewScroll, s.preview.height)
		}
		hitBounds(t, d, renderedRows.At(1301))
		if !toggleSectionFold(s, 0) {
			t.Fatal("cannot expand")
		}
		if err := d.Paint(); err != nil {
			t.Fatal(err)
		}
		if doc.Dirty() || doc.Text() != src || s.preview.blocks[1].folded {
			t.Fatal("changed source or lost expanded rows")
		}
	}
}

func TestWritingToolbarFollowsPartialSelection(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.session.Current().Replace(strings.Repeat("abcdefghijk\n\n", 60))
	if err := d.Resize(1030, 740); err != nil {
		t.Fatal(err)
	}
	clickID(t, d, renderedModeID)
	a, _ := s.preview.blocks[0].view.CaretAt(1)
	b, _ := s.preview.blocks[9].view.CaretAt(6)
	if err := d.Press(a.X, a.Y+4, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := d.Move(b.X, b.Y+4); err != nil {
		t.Fatal(err)
	}
	if err := d.Release(b.X, b.Y+4, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if !s.selection.active || s.selection.last != 9 {
		t.Fatalf("expected a long selection but got %d:%d", s.selection.first, s.selection.last)
	}
	s.previewScroll = s.preview.blocks[4].top + previewTopInset
	s.invalidator.Invalidate()
	if err := d.Pump(); err != nil {
		t.Fatal(err)
	}
	b, ok := s.preview.blocks[9].view.CaretAt(s.selection.lastOffset)
	if !ok {
		t.Fatal("last block not visible")
	}
	button := hitBounds(t, d, selectionFormatButtons.At(0))
	if button.Y < b.Y+b.Height || button.Y > b.Y+b.Height+24 {
		t.Errorf("toolbar covered selected paragraph or drifted: %+v end %+v", button, b)
	}
}
func TestWritingToolbarFollowsTableText(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.session.Current().Replace("前文\n\n| 甲 | 乙 |\n| --- | --- |\n| abcdef | 不变 |\n\n后文")
	if err := d.Resize(1500, 840); err != nil {
		t.Fatal(err)
	}
	clickID(t, d, renderedModeID)
	clickID(t, d, renderedTableCells.At(2))
	if err := d.SelectText(0, 2); err != nil {
		t.Fatal(err)
	}
	caret, _ := s.table.CaretBounds()
	if !upgradeHasHit(d, selectionFormatButtons.At(0)) {
		t.Fatal("no table toolbar")
	}
	first := hitBounds(t, d, selectionFormatButtons.At(0))
	if first.X > caret.X+30 {
		t.Errorf("toolbar starts at %.1f, away from selected text at %.1f", first.X, caret.X)
	}
}

func TestWritingRepeatingIMEOnResize(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	doc := s.session.Current()
	const before = "一行内容很长的文稿，右边是还没有确认的拼音。"
	doc.ResetCleanContent("候选框.md", before)
	s.resetDocumentView()
	s.mode = renderedMode
	if err := d.Resize(850, 600); err != nil {
		t.Fatal(err)
	}
	clickID(t, d, renderedRows.At(0))
	if err := d.SelectText(len([]rune(before)), len([]rune(before))); err != nil {
		t.Fatal(err)
	}
	marked := strings.Repeat("nihaowomen", 12)
	for _, w := range []int{820, 620, 990, 670} {
		if err := d.Resize(w, 640); err != nil {
			t.Fatal(err)
		}
		if err := d.Compose(marked); err != nil {
			t.Fatal(err)
		}
		a, ok := s.rich.CaretBounds()
		if err := d.Compose(marked); err != nil {
			t.Fatal(err)
		}
		b, ok2 := s.rich.CaretBounds()
		if !ok || !ok2 || a != b || !s.rich.richComposing() || s.rich.input.String() != before+marked || doc.Text() != before || doc.Dirty() {
			t.Fatalf("w=%d marked drift or source change a=%+v b=%+v text=%q", w, a, b, doc.Text())
		}
		if a.Y <= s.rich.rect.Y+4 || a.X < s.rich.rect.X-2 || a.X > s.rich.rect.Right()+2 {
			t.Errorf("candidate outside wrapped row %+v rect %+v", a, s.rich.rect)
		}
	}
	s.onRenderedTextEvent(vivaapp.TextEvent{Kind: vivaapp.TextCancelComposition})
	if doc.Dirty() || doc.Text() != before || s.rich.input.String() != before {
		t.Fatal("cancel changed committed content")
	}
	m1Shortcut(t, d, primaryModifier(), 'z')
	if doc.Text() != before || doc.Dirty() {
		t.Fatal("preedit polluted history")
	}
}

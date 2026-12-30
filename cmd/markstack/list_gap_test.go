package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
)

// must not require one key per invisible source separator.
func TestListDeleteGapSingleKey(t *testing.T) {
	for _, tc := range []struct{ name, head, visible, gap, tail string }{
		{"extra", "前文", "前文", "\n\n\n\n", "\n\n## 后文\n"},
		{"ordered", "1. 第一项\n2. **第二项**，结束。", "第二项，结束。", "\n\n\n", "\n\n### 尾部\n"},
		{"heading", "## 标题", "标题", "\n\n", "\n- 保留\n  - 子项\n"},
		{"plain", "前文", "前文", "\n\n", "\n\n尾段\n"},
		{"long", "正文", "正文", "\n\n", "\n- 保留\n  - 子项\n\n## 记录\n\n" + strings.Repeat("- 长文保留的项目及其内容。\n", 1300)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prefix := tc.head + tc.gap
			s, d, path, _ := renderedSourceCollisionFixture(t, prefix+"- "+tc.tail, false, 960)
			defer s.shutdownBackground()
			doc := s.session.Current()
			row := strings.Count(tc.head, "\n") + 1
			clickID(t, d, renderedRows.At(row))
			old := doc.Text()
			listDeleteKey(t, d, gfx.KeyBackspace)
			mid := doc.Text()
			if !s.rich.active || !s.rich.virtual || s.rich.block.Kind != markdownedit.Paragraph || strings.Contains(mid, "- \r\n") {
				t.Fatalf("not on cleared marker: row=%d %q", s.rich.index, s.message)
			}
			listDeleteKey(t, d, gfx.KeyBackspace)
			// separating our surrounding blocks.
			suffix := tc.tail
			if strings.HasPrefix(suffix, "\n\n") {
				suffix = suffix[2:]
			} else {
				suffix = suffix[1:]
			}
			want := strings.ReplaceAll(prefix+suffix, "\n", "\r\n")
			if got := doc.Text(); got != want || s.rich.virtual || !s.rich.active || s.rich.index != row-1 || s.rich.input.String() != tc.visible || s.rich.input.Caret() != utf8.RuneCountInString(tc.visible) || d.Snapshot().Focused != richInputID || s.sourceLocation != nil {
				t.Fatalf("one key should return to previous visible row: row=%d virtual=%t caret=%d len=%d wantLen=%d message=%q", s.rich.index, s.rich.virtual, s.rich.input.Caret(), len(got), len(want), s.message)
			}
			if s.rich.locatorCache.builds != 0 {
				t.Errorf("restoring the end of the preceding row built %d whole-document locators", s.rich.locatorCache.builds)
			}
			m1Shortcut(t, d, primaryModifier(), 'z')
			if doc.Text() != mid || !s.rich.virtual {
				t.Fatal("undo lost gap")
			}
			listDeleteKey(t, d, gfx.KeyBackspace)
			if doc.Text() != want || s.rich.virtual {
				t.Fatal("undo then backspace failed")
			}
			m1Shortcut(t, d, primaryModifier(), 'z')
			m1Shortcut(t, d, primaryModifier(), 'z')
			if doc.Text() != old {
				t.Fatal("undo did not restore original bytes")
			}
			m1Shortcut(t, d, primaryModifier()|gfx.ModifierShift, 'z')
			m1Shortcut(t, d, primaryModifier()|gfx.ModifierShift, 'z')
			expectRenderedCollisionSave(t, s, d, path, []byte("\ufeff"+want))
		})
	}
}

// Blinking, selection and preedit must not turn it into an unbounded reflow.
func TestListDeleteGapRepaint(t *testing.T) {
	for _, tail := range []string{"\n\n## 尾段\n", "\n\n## 尾段\n\n" + strings.Repeat("- 需要保留的长篇文字\n", 1700)} {
		s, d, _, _ := renderedSourceCollisionFixture(t, "上段\n\n- "+tail, false, 960)
		doc := s.session.Current()
		clickID(t, d, renderedRows.At(1))
		listDeleteKey(t, d, gfx.KeyBackspace)
		if !s.rich.needsPlaceholder(&s.parsed) {
			t.Fatal("missing virtual row")
		}
		mid := doc.Text()
		stable := func(label string) {
			t.Helper()
			if err := d.Paint(); err != nil {
				t.Fatal(err)
			}
			y, h, rect, n := s.preview.blocks[1].top, s.preview.height, s.rich.rect, s.preview.perf.fullParseCount
			for range 6 {
				if err := d.Paint(); err != nil {
					t.Fatal(err)
				}
				if s.preview.height != h || s.preview.blocks[1].top != y || s.rich.rect != rect || doc.Text() != mid || d.Snapshot().Focused != richInputID {
					t.Fatalf("%s drifted: top %v->%v height %v->%v rect %v->%v", label, y, s.preview.blocks[1].top, h, s.preview.height, rect, s.rich.rect)
				}
			}
			if s.preview.perf.fullParseCount != n {
				t.Errorf("%s caused %d repeated parses", label, s.preview.perf.fullParseCount-n)
			}
		}
		stable("idle")
		initial, top, n := s.rich.rect, s.preview.blocks[1].top, s.preview.perf.fullParseCount
		if err := d.Compose(strings.Repeat("pin'yin", 45)); err != nil {
			t.Fatal(err)
		}
		stable("wrapped")
		if s.rich.rect.Height <= initial.Height || s.preview.blocks[1].top <= top {
			t.Fatalf("preedit overlap: %v->%v", initial, s.rich.rect)
		}
		if err := d.Compose("pin"); err != nil {
			t.Fatal(err)
		}
		stable("short")
		if s.preview.blocks[1].top != top || s.rich.rect != initial {
			t.Fatalf("shorter preedit left a gap: %v -> %v", top, s.preview.blocks[1].top)
		}
		if _, err := s.onRenderedTextEvent(app.TextEvent{Kind: app.TextCancelComposition}); err != nil {
			t.Fatal(err)
		}
		pumpAndSync(t, s, d)
		stable("cancelled")
		if s.preview.perf.fullParseCount != n {
			t.Errorf("preedit reparsed unchanged committed text %d times", s.preview.perf.fullParseCount-n)
		}
		if err := d.Resize(680, 660); err != nil {
			t.Fatal(err)
		}
		stable("resized")
		if s.rich.rect.Width >= initial.Width {
			t.Fatalf("width stale: %v -> %v", initial, s.rich.rect)
		}
		if err := d.Resize(960, 780); err != nil {
			t.Fatal(err)
		}
		stable("restored")
		if s.preview.blocks[1].top != top || s.rich.rect != initial {
			t.Fatal("width round trip left stale layout")
		}
		listDeleteKey(t, d, gfx.KeyBackspace)
		if s.rich.virtual || s.preview.blocks[1].top >= top {
			t.Fatal("removed row left extra space")
		}
		m1Shortcut(t, d, primaryModifier(), 'z')
		stable("undo")
		if s.preview.blocks[1].top != top {
			t.Fatal("missing gap after undo")
		}
		m1Shortcut(t, d, primaryModifier()|gfx.ModifierShift, 'z')
		if s.rich.virtual || s.preview.blocks[1].top >= top {
			t.Fatal("extra gap after redo")
		}
		s.shutdownBackground()
	}
}

// Test both the normal and technical Markdown projections.
func TestListDeleteGapProjection(t *testing.T) {
	for _, suffix := range []string{"", "\n\n## $x^2$\n\n~~~go\nvar x = 1\n~~~\n"} {
		src := "首行\n\n- \n- 剩下\n  - 子项\n\n" + strings.Repeat("- **保留** [链接](demo.md)\n", 1300) + suffix
		s, d, _, _ := renderedSourceCollisionFixture(t, src, false, 960)
		clickID(t, d, renderedRows.At(1))
		for step := range 2 {
			listDeleteKey(t, d, gfx.KeyBackspace)
			snap := s.rich.commandSnapshot
			if snap == nil || !bytesEqualString(snap.Source, s.session.Current().Text()) || snap != s.preview.sourceSnapshot || len(s.preview.sourceBlocks) == 0 || &s.preview.sourceBlocks[0] != &snap.Blocks[0] {
				t.Errorf("step %d (technical=%t) discarded verified command projection", step, suffix != "")
			}
		}
		s.shutdownBackground()
	}
}

func TestListDeleteGapBetweenCodeBlocks(t *testing.T) {
	for _, fence := range []string{"~~~go", "\x60\x60\x60go"} {
		first, last := fence+"\nx := 1\n"+fence[:3], fence+"\nx := 2\n"+fence[:3]
		src := first + "\n\n- \n\n## 隔开\n\n" + last + "\n"
		s, d, _, _ := renderedSourceCollisionFixture(t, src, false, 960)
		doc := s.session.Current()
		clickID(t, d, renderedRows.At(1))
		listDeleteKey(t, d, gfx.KeyBackspace)
		want := strings.ReplaceAll(strings.Replace(src, "- ", "", 1), "\n", "\r\n")
		if doc.Text() != want || !s.rich.active || s.rich.index != 1 || !s.rich.virtual || s.codeBlock.active || s.sourceLocation != nil {
			t.Fatalf("lost marker position: row %d, code %t/%d, drawer %t, selection %t, source %q", s.rich.index, s.codeBlock.active, s.codeBlock.renderedIndex, s.sourceLocation != nil, s.selection.active, doc.Text())
		}
		listDeleteKey(t, d, gfx.KeyBackspace)
		if doc.Text() != want || !s.selection.active || s.selection.first != 0 || s.codeBlock.active {
			t.Fatalf("previous code not protected: %+v", s.selection)
		}
		m1Shortcut(t, d, primaryModifier(), 'z')
		if doc.Text() != strings.ReplaceAll(src, "\n", "\r\n") {
			t.Fatal("undo changed code")
		}
		s.shutdownBackground()
	}
}

func TestListDeleteGapAfterEditingAndNavigation(t *testing.T) {
	for _, scenario := range []string{"clear", "navigation", "save", "undo", "enter", "mode", "whitespace"} {
		t.Run(scenario, func(t *testing.T) {
			head := "前文\n\n\n\n"
			if scenario == "whitespace" {
				head = "前文\n  \n \n"
			}
			const tail = "\n\n### 尾段\n"
			s, d, path, _ := renderedSourceCollisionFixture(t, head+"- "+tail, false, 960)
			defer s.shutdownBackground()
			doc := s.session.Current()
			clickID(t, d, renderedRows.At(1))
			listDeleteKey(t, d, gfx.KeyBackspace)
			mid := doc.Text()
			if scenario != "whitespace" {
				if err := d.Type("临"); err != nil {
					t.Fatal(err)
				}
				if scenario == "undo" {
					m1Shortcut(t, d, primaryModifier(), 'z')
				} else {
					listDeleteKey(t, d, gfx.KeyBackspace)
				}
			}
			switch scenario {
			case "navigation":
				name := filepath.Join(filepath.Dir(path), "second.md")
				if err := os.WriteFile(name, []byte("另外的文稿"), 0600); err != nil {
					t.Fatal(err)
				}
				first := s.session.Active
				s.openFile(name)
				pumpAndSync(t, s, d)
				s.selectDocumentTab(first)
				pumpAndSync(t, s, d)
			case "mode":
				clickID(t, d, editModeID)
				clickID(t, d, renderedModeID)
			case "save":
				m1Shortcut(t, d, primaryModifier(), 's')
			case "enter":
				listDeleteKey(t, d, gfx.KeyEnter)
				listDeleteKey(t, d, gfx.KeyBackspace)
			}
			if doc.Text() != mid || !s.rich.virtual || !s.rich.active || s.rich.index != 1 || d.Snapshot().Focused != richInputID {
				t.Fatalf("lost empty paragraph: %q %v", doc.Text(), s.message)
			}
			listDeleteKey(t, d, gfx.KeyBackspace)
			want := strings.ReplaceAll(head+"### 尾段\n", "\n", "\r\n")
			if doc.Text() != want || s.rich.virtual || s.rich.index != 0 || s.rich.input.Caret() != 2 {
				t.Fatalf("after navigation: %q row=%d virtual=%t message=%q", doc.Text(), s.rich.index, s.rich.virtual, s.message)
			}
			m1Shortcut(t, d, primaryModifier(), 'z')
			if doc.Text() != mid || !s.rich.virtual {
				t.Fatal("undo lost row")
			}
			listDeleteKey(t, d, gfx.KeyBackspace)
			if doc.Text() != want {
				t.Fatalf("repeat after undo: %q", doc.Text())
			}
		})
	}
}

func TestListDeleteGapBeforeAdjacentText(t *testing.T) {
	for _, tail := range []string{"尾部", "**尾部**", "[尾部](a) 结束", "尾部 $x$"} {
		for _, mark := range []string{"- ", "1. "} {
			t.Run(mark+tail, func(t *testing.T) {
				s, d, path, _ := renderedSourceCollisionFixture(t, "正文\n\n"+mark+"\n"+tail+"\n", false, 960)
				defer s.shutdownBackground()
				doc := s.session.Current()
				if len(s.parsed.Blocks) != 3 || len(s.preview.mapping) != 3 || s.preview.mapping[1] != 1 || s.preview.mapping[2] != 2 || markdownview.Plain(&s.parsed, 1) != "" {
					t.Fatalf("visual item swallowed the following paragraph, mapping %v", s.preview.mapping)
				}
				clickID(t, d, renderedRows.At(1))
				if !s.rich.active || s.rich.input.String() != "" || s.rich.input.Caret() != 0 {
					t.Fatal("clicked wrong row")
				}
				listDeleteKey(t, d, gfx.KeyBackspace)
				listDeleteKey(t, d, gfx.KeyBackspace)
				if err := d.Type("续"); err != nil {
					t.Fatal(err)
				}
				want := "正文续\r\n\r\n" + tail + "\r\n"
				if doc.Text() != want || s.rich.index != 0 || s.sourceLocation != nil {
					t.Fatalf("wrong continuation: %q", doc.Text())
				}
				expectRenderedCollisionSave(t, s, d, path, []byte("\ufeff"+want))
			})
		}
	}
}

func TestListDeleteGapTypeBeforeParagraph(t *testing.T) {
	for _, tail := range []string{"尾部", "**尾部**", "[尾部](a) 结束", "尾部 $x$"} {
		for _, mark := range []string{"- ", "1. "} {
			t.Run(mark+tail, func(t *testing.T) {
				head := "正文\n\n" + mark
				s, d, path, _ := renderedSourceCollisionFixture(t, head+"\n"+tail+"\n", false, 960)
				defer s.shutdownBackground()
				doc := s.session.Current()
				start := doc.Text()
				clickID(t, d, renderedRows.At(1))
				if err := d.Compose("pin"); err != nil {
					t.Fatal(err)
				}
				if doc.Text() != start {
					t.Fatal("preedit written to source")
				}
				if err := d.Type("拼"); err != nil {
					t.Fatal(err)
				}
				want := strings.ReplaceAll(head+"拼\n\n"+tail+"\n", "\n", "\r\n")
				if doc.Text() != want || !s.rich.active || s.rich.index != 1 || s.rich.input.Caret() != 1 || s.sourceLocation != nil || len(s.parsed.Blocks) != 3 || len(markdownedit.Parse([]byte(doc.Text()))) != 3 {
					t.Fatalf("typing changed the paragraph boundary: %q row=%d count=%d", doc.Text(), s.rich.index, len(s.parsed.Blocks))
				}
				m1Shortcut(t, d, primaryModifier(), 'z')
				if doc.Text() != start {
					t.Fatalf("split history: %q", doc.Text())
				}
				m1Shortcut(t, d, primaryModifier()|gfx.ModifierShift, 'z')
				expectRenderedCollisionSave(t, s, d, path, []byte("\ufeff"+want))
			})
		}
	}
}

// the caret changes. Extra source spacing and following markup must survive.
func TestListDeleteGapBothDirections(t *testing.T) {
	for _, next := range []string{"接着写", "## 接着写", "1. 接着写", "- 接着写", "- [x] 接着写", "> 接着写", "**接着写**", "[接着写](a) 结束"} {
		for _, key := range []gfx.Key{gfx.KeyDelete, gfx.KeyBackspace} {
			t.Run(next, func(t *testing.T) {
				pre := "上文\n\n"
				start := pre + "- \n\n\n\n" + next + "\n"
				s, d, path, _ := renderedSourceCollisionFixture(t, start, false, 960)
				defer s.shutdownBackground()
				clickID(t, d, renderedRows.At(1))
				listDeleteKey(t, d, key)
				if !s.rich.virtual || s.rich.index != 1 || s.rich.block.Kind != markdownedit.Paragraph {
					t.Fatal("marker removal lost row")
				}
				listDeleteKey(t, d, key)
				if !s.rich.active || s.rich.virtual || s.selection.active || s.sourceLocation != nil {
					t.Fatal("lost destination")
				}
				want := pre + "\n\n" + next + "\n"
				if key == gfx.KeyBackspace {
					want = strings.Replace(want, "上文", "上文续", 1)
				} else {
					want = strings.Replace(want, "接着写", "续接着写", 1)
				}
				if err := d.Type("续"); err != nil {
					t.Fatal(err)
				}
				want = strings.ReplaceAll(want, "\n", "\r\n")
				if got := s.session.Current().Text(); got != want {
					t.Fatalf("wrong gap or destination (%v): %q, want %q", key, got, want)
				}
				expectRenderedCollisionSave(t, s, d, path, []byte("\ufeff"+want))
			})
		}
	}
}

// Exercise the same document through creation, editing, a reversed range,
// native history and a second deletion. Testing these commands in isolation
// misses which kind of empty paragraph survives a full edit cycle.
func TestListDeleteGapContinuousWorkflow(t *testing.T) {
	for _, ordered := range []bool{false, true} {
		for _, reverse := range []bool{false, true} {
			s, d, path, _ := renderedSourceCollisionFixture(t, "上文\n\n采访\n\n## 返程\n\n- [x] 保留\n", false, 1000)
			doc := s.session.Current()
			s.preferences.HideFormatBar = false
			pumpAndSync(t, s, d)
			clickID(t, d, renderedRows.At(1))
			listDeleteKey(t, d, gfx.KeyEnd)
			if s.rich.index != 1 || !s.rich.active {
				t.Fatalf("expected active row 1, got %d", s.rich.index)
			}
			picker := formatBulletPickerID
			if ordered {
				picker = formatOrderedPickerID
			}
			clickID(t, d, picker)
			clickID(t, d, listStyleCards.At(1))
			key := func(k gfx.Key) { t.Helper(); listDeleteKey(t, d, k) }
			shift := func(k gfx.Key) {
				t.Helper()
				if err := d.Key(k, gfx.ModifierShift); err != nil {
					t.Fatal(err)
				}
			}
			write := func(v string) {
				t.Helper()
				if err := d.Type(v); err != nil {
					t.Fatal(err)
				}
			}
			key(gfx.KeyEnd)
			for _, value := range []string{"录音", "听潮声"} {
				key(gfx.KeyEnter)
				key(gfx.KeyTab)
				write(value)
			}
			shift(gfx.KeyTab)
			key(gfx.KeyTab)
			original := doc.Text()
			shift(gfx.KeyEnter)
			pending := doc.Text()
			if err := d.Compose("he"); err != nil {
				t.Fatal(err)
			}
			if doc.Text() != pending {
				t.Fatal("preedit touched source")
			}
			write("核对时间")
			if !s.rich.active || s.rich.index != 3 || s.rich.block.List == nil || s.rich.block.List.Depth != 2 || !strings.Contains(doc.Text(), "核对时间") || s.sourceLocation != nil {
				t.Fatalf("lost nested continuation: %q, %q", doc.Text(), s.message)
			}
			undo := func() { m1Shortcut(t, d, primaryModifier(), 'z') }
			undo()
			undo()
			if doc.Text() != original {
				t.Fatalf("undo after continuation: %q", doc.Text())
			}
			clickID(t, d, renderedRows.At(0))
			a, b := listDragPoints(t, d, 1, 3, true, reverse)
			listDragMove(t, d, a, b)
			listDragUp(t, d, b)
			if !s.selection.active || s.selection.visible != "采访\n录音\n听潮声" {
				t.Fatalf("wrong range %q", s.selection.visible)
			}
			if reverse {
				key(gfx.KeyDelete)
			} else {
				key(gfx.KeyBackspace)
			}
			mid := doc.Text()
			if !s.rich.virtual || s.rich.index != 1 {
				t.Fatal("range did not leave an editable paragraph")
			}
			undo()
			if doc.Text() != original {
				t.Fatal("range undo lost nesting")
			}
			m1Shortcut(t, d, primaryModifier()|gfx.ModifierShift, 'z')
			if doc.Text() != mid {
				t.Fatal("range redo lost selection")
			}
			key(gfx.KeyBackspace)
			if s.rich.virtual || !s.rich.active || s.rich.index != 0 || s.rich.input.Caret() != 2 {
				t.Fatalf("range redo lost gap ownership: %q", doc.Text())
			}
			write("续写")
			want := "上文续写\r\n\r\n## 返程\r\n\r\n- [x] 保留\r\n"
			expectRenderedCollisionSave(t, s, d, path, []byte("\ufeff"+want))
			s.shutdownBackground()
		}
	}
}

func TestListStylePopoverAvoidsActiveRenderedBlock(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.preferences.HideFormatBar = false
	s.session.Current().Replace("# 标题\n\n- 一级\n  - 二级\n")
	clickID(t, d, renderedModeID)
	clickID(t, d, renderedRows.At(1))
	clickID(t, d, formatBulletPickerID)
	hit, ok := findHitBounds(d, listStyleCards.At(0))
	if !ok {
		t.Fatal("list style card is not visible")
	}
	anchor, ok := findHitBounds(d, formatBulletPickerID)
	if !ok {
		t.Fatal("list style anchor is not visible")
	}
	if hit.Bounds.Y < anchor.Bounds.Y+anchor.Bounds.Height && hit.Bounds.Y+hit.Bounds.Height > anchor.Bounds.Y {
		t.Fatalf("list style popover overlaps the active toolbar: card=%+v anchor=%+v", hit, anchor)
	}
}

func TestEmptyRenderedRowHidesGutterInsertPlus(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.session.Current().Replace("前文\n\n- \n\n后文\n")
	clickID(t, d, renderedModeID)
	clickID(t, d, renderedRows.At(1))
	listDeleteKey(t, d, gfx.KeyBackspace)
	if !s.rich.virtual {
		t.Fatalf("expected virtual empty row: active=%t row=%d kind=%s source=%q", s.rich.active, s.rich.index, s.rich.block.Kind, s.session.Current().Text())
	}
	if hit, ok := findHitBounds(d, gutterAddHandleIDs.At(1)); ok && hit.Bounds.Width > 0 && hit.Bounds.Height > 0 {
		t.Fatalf("empty row still exposes gutter insert plus: %+v", hit)
	}
}

func TestTaskToggleRefreshesRenderedTaskAndAXState(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.session.Current().Replace("- [ ] 待办\n")
	clickID(t, d, renderedModeID)
	clickID(t, d, taskChecks.At(0))
	if got := s.session.Current().Text(); got != "- [x] 待办\n" {
		t.Fatalf("task source was not toggled: %q", got)
	}
	if !s.preview.taskMarkers[0].checked {
		t.Fatal("preview task marker stayed unchecked")
	}
	if hit, ok := findHitBounds(d, taskChecks.At(0)); !ok || !hit.Checked {
		t.Fatal("task checkbox hit did not expose checked state")
	}
}

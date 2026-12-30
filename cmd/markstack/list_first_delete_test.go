package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"

	"markstack/internal/markdownedit"
	"markstack/internal/session"
)

func TestListDeleteFirstMarkerBackspaceDoesNotRestoreIt(t *testing.T) {
	for _, mark := range []string{"- ", "+ ", "* ", "1. ", "9) "} {
		for _, first := range []struct {
			name string
			key  gfx.Key
		}{{"backspace", gfx.KeyBackspace}, {"forward", gfx.KeyDelete}} {
			t.Run(strings.TrimSpace(mark)+"/"+first.name, func(t *testing.T) {
				const head = "前文"
				const tail = "\n\n后文\n\n~~~go\nx := 1\n~~~\n"
				s, d, path, _ := renderedSourceCollisionFixture(t, head+"\n\n"+mark+"甲"+tail, false, 960)
				defer s.shutdownBackground()
				doc := s.session.Current()
				crlf := func(v string) string { return strings.ReplaceAll(v, "\n", "\r\n") }
				start := doc.Text()
				clickID(t, d, renderedRows.At(1))
				if first.key == gfx.KeyDelete {
					if err := d.SelectText(0, 0); err != nil {
						t.Fatal(err)
					}
				} else {
					listDeleteKey(t, d, gfx.KeyEnd)
				}
				check := func(want string, idx int, kind markdownedit.Kind) {
					t.Helper()
					if doc.Text() != want || s.mode != renderedMode || !s.rich.active || s.rich.index != idx || s.rich.block.Kind != kind || s.sourceLocation != nil || d.Snapshot().Focused != richInputID {
						t.Fatalf("got row=%d kind=%s, text=%q, message=%q, want row=%d %s %q", s.rich.index, s.rich.block.Kind, doc.Text(), s.message, idx, kind, want)
					}
				}
				listDeleteKey(t, d, first.key)
				empty := crlf(head + "\n\n" + mark + tail)
				check(empty, 1, markdownedit.ListItem)
				listDeleteKey(t, d, first.key)
				gap := crlf(head + "\n\n" + tail)
				check(gap, 1, markdownedit.Paragraph)
				listDeleteKey(t, d, gfx.KeyBackspace)
				joined := crlf(head + tail)
				check(joined, 0, markdownedit.Paragraph)
				if s.rich.input.Caret() != 2 {
					t.Fatal("caret did not return to preceding paragraph")
				}
				for _, step := range []struct {
					want string
					kind markdownedit.Kind
				}{{gap, markdownedit.Paragraph}, {empty, markdownedit.ListItem}, {start, markdownedit.ListItem}} {
					m1Shortcut(t, d, primaryModifier(), 'z')
					check(step.want, 1, step.kind)
				}
				for _, step := range []struct {
					want string
					kind markdownedit.Kind
				}{{empty, markdownedit.ListItem}, {gap, markdownedit.Paragraph}} {
					m1Shortcut(t, d, primaryModifier()|gfx.ModifierShift, 'z')
					check(step.want, 1, step.kind)
				}
				listDeleteKey(t, d, gfx.KeyBackspace)
				check(joined, 0, markdownedit.Paragraph)
				if err := d.Type("续"); err != nil {
					t.Fatal(err)
				}
				want := crlf(head + "续" + tail)
				check(want, 0, markdownedit.Paragraph)
				expectRenderedCollisionSave(t, s, d, path, []byte("\ufeff"+want))
				fresh, err := session.New().Open(path)
				if err != nil || fresh.Text() != want {
					t.Fatalf("reopen mismatch: %v", err)
				}
			})
		}
	}
}

func TestListDeleteFirstItemKeepsFollowingStructure(t *testing.T) {
	for _, tc := range []struct{ name, head, mark, tail, want string }{
		{"end", "前文\n\n", "- ", "", "前文"},
		{"ordered", "前文\n\n", "1. ", "\n2. 乙\n3. 丙\n", "前文\n\n2. 乙\n3. 丙\n"},
		{"bullet", "前文\n\n", "- ", "\n- 乙\n  - 子项\n", "前文\n\n- 乙\n  - 子项\n"},
		{"heading", "## 前文\n", "1. ", "\n\n尾段\n", "## 前文\n\n尾段\n"},
		{"code", "前文\n\n", "- ", "\n\n~~~\n正文\n~~~\n", "前文\n\n~~~\n正文\n~~~\n"},
		{"top", "", "- ", "\n- 乙\n", "\n- 乙\n"},
		{"only", "", "1. ", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, d := testDriver(t)
			defer s.shutdownBackground()
			doc := s.session.Current()
			doc.Replace(tc.head + tc.mark + tc.tail)
			clickID(t, d, renderedModeID)
			row := 0
			if tc.head != "" {
				row = 1
			}
			clickID(t, d, renderedRows.At(row))
			listDeleteKey(t, d, gfx.KeyBackspace)
			if !s.rich.active || s.rich.block.Kind != markdownedit.Paragraph {
				t.Fatal("marker not removed")
			}
			listDeleteKey(t, d, gfx.KeyBackspace)
			if doc.Text() != tc.want || s.mode != renderedMode || !s.rich.active || s.rich.index != 0 || s.sourceLocation != nil {
				t.Fatalf("got %q at row=%d msg=%q, want %q", doc.Text(), s.rich.index, s.message, tc.want)
			}
		})
	}
}

func TestListDeleteFirstAfterRemovingAllChildren(t *testing.T) {
	for _, mark := range []string{"- ", "1. "} {
		t.Run(strings.TrimSpace(mark), func(t *testing.T) {
			const prefix = "保留前文"
			const suffix = "\n\n## 标题\n\n~~~go\nvar x int\n~~~\n"
			s, d := testDriver(t)
			defer s.shutdownBackground()
			doc := s.session.Current()
			doc.Replace(prefix + "\n\n" + mark + "甲" + suffix)
			clickID(t, d, renderedModeID)
			clickID(t, d, renderedRows.At(1))
			listDeleteKey(t, d, gfx.KeyEnd)
			for _, v := range []string{"乙", "丙", "丁", "戊"} {
				listDeleteKey(t, d, gfx.KeyEnter)
				listDeleteKey(t, d, gfx.KeyTab)
				if err := d.Type(v); err != nil {
					t.Fatal(err)
				}
			}
			for row := 5; row > 0; row-- {
				listDeleteKey(t, d, gfx.KeyBackspace)
				if !s.rich.active || s.rich.index != row || s.rich.block.Kind != markdownedit.ListItem || s.rich.input.String() != "" {
					t.Fatalf("row %d lost its marker: %q", row, doc.Text())
				}
				listDeleteKey(t, d, gfx.KeyBackspace)
				if row > 1 && (!s.rich.active || s.rich.index != row-1 || s.rich.input.Caret() != 1) {
					t.Fatalf("bad collapse at row %d: %q", row, doc.Text())
				}
			}
			if got := doc.Text(); got != prefix+"\n\n"+suffix {
				t.Fatalf("marker not removed: %q", got)
			}
			listDeleteKey(t, d, gfx.KeyBackspace)
			if got := doc.Text(); got != prefix+suffix || !s.rich.active || s.rich.index != 0 || s.rich.input.Caret() != 4 || s.sourceLocation != nil {
				t.Fatalf("first marker came back: %q", got)
			}
			if err := d.Compose("xu"); err != nil {
				t.Fatal(err)
			}
			if doc.Text() != prefix+suffix {
				t.Fatal("composition changed the document")
			}
			if err := d.Type("续"); err != nil {
				t.Fatal(err)
			}
			if doc.Text() != prefix+"续"+suffix {
				t.Fatalf("typing shifted: %q", doc.Text())
			}
		})
	}
}

func TestListDeleteFirstFromStylePicker(t *testing.T) {
	for _, ordered := range []bool{false, true} {
		s, d := testDriver(t)
		defer s.shutdownBackground()
		s.preferences.HideFormatBar = false
		doc := s.session.Current()
		doc.Replace("前文\n\n甲\n\n后文")
		clickID(t, d, renderedModeID)
		clickID(t, d, renderedRows.At(1))
		id, mark := formatBulletPickerID, "- "
		if ordered {
			id, mark = formatOrderedPickerID, "1. "
		}
		clickID(t, d, id)
		clickID(t, d, listStyleCards.At(1))
		if doc.Text() != "前文\n\n"+mark+"甲\n\n后文" {
			t.Fatalf("bad fixture: %q", doc.Text())
		}
		listDeleteKey(t, d, gfx.KeyEnd)
		for i := 0; i < 3; i++ {
			listDeleteKey(t, d, gfx.KeyBackspace)
		}
		if got := doc.Text(); got != "前文\n\n后文" || s.rich.index != 0 || s.rich.input.Caret() != 2 {
			t.Fatalf("picker-created list returned: %q", got)
		}
	}
}

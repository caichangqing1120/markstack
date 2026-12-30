package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"

	"markstack/internal/session"
)

func TestListDeepTabBeforeAnotherEmptyItem(t *testing.T) {
	for _, marker := range []string{"1. ", "- "} {
		t.Run(strings.TrimSpace(marker), func(t *testing.T) {
			var body strings.Builder
			for i, v := range []string{"1", "2", "3", "4", "1", "ewqeqw", "eqwe", "qweq"} {
				body.WriteString(strings.Repeat(" ", len(marker)*min(i, 4)) + marker + v + "\n")
			}
			card, child, next := "ordered-alpha", "b.", "2."
			if marker == "- " {
				card, child, next = "star", "✧", "✦"
			}
			trailing := "2. "
			if marker == "- " {
				trailing = marker
			}
			tail := trailing + "\n\n## 语法高亮代码块\n\n~~~go\nx := 1\n~~~\n"
			s, d, path, _ := renderedSourceCollisionFixture(t, body.String()+tail, false, 1060)
			defer s.shutdownBackground()
			doc := s.session.Current()
			s.settingsStore = &session.PreferencesStore{Path: filepath.Join(t.TempDir(), "prefs", "settings.json")}
			clickID(t, d, listMarkerButtons.At(0))
			clickID(t, d, listStyleCards.At(3))
			for i := 5; i <= 7; i++ {
				clickID(t, d, renderedRows.At(i))
				for n := 4; n < i; n++ {
					if err := d.Key(gfx.KeyTab, 0); err != nil {
						t.Fatal(err)
					}
					if s.rich.index != i || s.parsed.Blocks[i].Level != n+1 {
						t.Fatalf("row=%d depth=%d: %q", i, n+1, doc.Text())
					}
				}
			}
			if err := d.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			if s.rich.index != 8 || s.preview.lists.Label(8) != child || s.preview.lists.Label(9) != next {
				t.Fatalf("misplaced marker: %s %s %#v", s.preview.lists.Label(8), s.preview.lists.Label(9), s.rich.index)
			}
			for depth := 6; depth >= 0; depth-- {
				if err := d.Key(gfx.KeyTab, gfx.ModifierShift); err != nil {
					t.Fatal(err)
				}
				if s.rich.index != 8 || s.parsed.Blocks[8].Level != depth {
					t.Fatalf("outdent to %d displaced caret: %q", depth, doc.Text())
				}
			}
			for i := 1; i <= 7; i++ {
				if err := d.Key(gfx.KeyTab, 0); err != nil {
					t.Fatal(err)
				}
				if s.rich.index != 8 || s.parsed.Blocks[8].Level != i {
					t.Fatalf("reindent to %d: %q", i, doc.Text())
				}
			}
			if err := d.Type("续写"); err != nil {
				t.Fatal(err)
			}
			suffix := strings.ReplaceAll("续写\n"+tail, "\n", "\r\n")
			if !strings.HasSuffix(doc.Text(), suffix) {
				t.Fatalf("wrong insertion point: %q", doc.Text())
			}
			if err := s.session.Save(s.session.Active, ""); err != nil {
				t.Fatal(err)
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != "\xef\xbb\xbf"+doc.Text() {
				t.Fatalf("file changed: %v %q", err, data)
			}
			fresh, err := session.New().Open(path)
			if err != nil {
				t.Fatal(err)
			}
			v := fresh.ListView(s.settingsStore, s.preferences, nil)
			if fresh.Text() != doc.Text() || v.Style(0) != card || v.Items[8].Depth != 7 || v.Items[9].Depth != 0 {
				t.Fatalf("incorrect levels or style after reopen: %+v", v.Choices)
			}
		})
	}
}

func TestListDeepTabAndReturnToParent(t *testing.T) {
	for _, style := range []string{"ordered-alpha", "chinese", "ordered-dot", "star", "disc"} {
		t.Run(style, func(t *testing.T) {
			s, d := testDriver(t)
			defer s.shutdownBackground()
			s.preferences.OrderedListStyle = style
			s.preferences.UnorderedListStyle = style
			marker := "1. "
			if style == "star" || style == "disc" {
				marker = "- "
			}
			doc := s.session.Current()
			const tail = "\n\n## 语法高亮代码块\n\n文末"
			doc.Replace(marker + "1" + tail)
			clickID(t, d, renderedModeID)
			clickID(t, d, renderedRows.At(0))
			check := func(row, depth int) {
				t.Helper()
				if !s.rich.active || s.rich.index != row || row >= len(s.parsed.Blocks) || s.parsed.Blocks[row].Level != depth || s.preview.lists.Label(row) == "" || !strings.HasSuffix(doc.Text(), tail) {
					t.Fatalf("wanted row %d level %d, focus=%d msg=%q source=%q", row, depth, s.rich.index, s.message, doc.Text())
				}
			}
			key := func(k gfx.Key, mod gfx.Modifiers) {
				t.Helper()
				if err := d.Key(k, mod); err != nil {
					t.Fatal(err)
				}
			}
			for i, txt := range []string{"2", "3", "4", "1", "ewqeqw", "eqwe", "qweq"} {
				key(gfx.KeyEnter, 0)
				check(i+1, i)
				key(gfx.KeyTab, 0)
				check(i+1, i+1)
				if err := d.Type(txt); err != nil {
					t.Fatal(err)
				}
				check(i+1, i+1)
			}
			key(gfx.KeyEnter, 0)
			check(8, 7)
			if style == "ordered-alpha" && s.preview.lists.Label(8) != "b." {
				t.Fatal("lost same-level continuation")
			}
			for depth := 6; depth >= 0; depth-- {
				if depth%2 == 0 {
					key(gfx.KeyTab, gfx.ModifierShift)
				} else {
					key(gfx.KeyEnter, 0)
				}
				check(8, depth)
			}
			if style == "ordered-alpha" && s.preview.lists.Label(8) != "2." {
				t.Fatal("lost top-level numbering")
			}
			key(gfx.KeyTab, 0)
			check(8, 1)
			for depth := 2; depth <= 8; depth++ {
				key(gfx.KeyTab, 0)
				check(8, depth)
			}
			before := doc.Text()
			for n := 0; n < 3; n++ {
				key(gfx.KeyTab, 0)
				check(8, 8)
			}
			if doc.Text() != before || s.message != "" {
				t.Fatalf("unexpected changes when no deeper parent is available: %q", s.message)
			}
			key(gfx.KeyTab, gfx.ModifierShift)
			check(8, 7)
			m1Shortcut(t, d, primaryModifier(), 'z')
			if doc.Text() != before {
				t.Fatal("repeated Tab added an undo entry")
			}
			check(8, 8)
			m1Shortcut(t, d, primaryModifier()|gfx.ModifierShift, 'z')
			check(8, 7)
			if err := d.Type("继续"); err != nil {
				t.Fatal(err)
			}
			if strings.Count(doc.Text(), "继续") != 1 || !strings.HasSuffix(doc.Text(), "继续"+tail) {
				t.Fatalf("typing went to wrong row: %q", doc.Text())
			}
		})
	}
}

package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
	"markstack/internal/session"
)

func TestListEnterMixedBranchesAndHistory(t *testing.T) {
	head := "- 一级\n  - 二级\n    - \u00a0三级，。"
	tail := "\n\n   2. \n9. \n### 代码\n\n~~~go\nx := 1\n~~~\n"
	s, d, path, _ := renderedSourceCollisionFixture(t, head+tail, false, 1060)
	defer s.shutdownBackground()
	doc := s.session.Current()
	crlf := func(v string) string { return strings.ReplaceAll(v, "\n", "\r\n") }
	check := func(mid string, row, depth int) {
		t.Helper()
		if doc.Text() != crlf(head+mid+tail) || !s.rich.active || s.rich.index != row || s.rich.block.List == nil || s.rich.block.List.Depth != depth || s.sourceLocation != nil {
			t.Fatalf("expected depth %d on row %d, got row %d, %q: %q", depth, row, s.rich.index, s.message, doc.Text())
		}
		for i, label := range []string{"2.", "9."} {
			j := len(s.parsed.Blocks) - 4 + i
			if got := s.preview.lists.Label(j); got != label || s.parsed.Blocks[j].Level != 1-i {
				t.Fatalf("row %d after %q: label=%q depth=%d, want %q at %d", j, mid, got, s.parsed.Blocks[j].Level, label, 1-i)
			}
		}
	}
	clickID(t, d, renderedRows.At(2))
	listDeleteKey(t, d, gfx.KeyEnd)
	listDeleteKey(t, d, gfx.KeyEnter)
	const sibling = "\n    - "
	check(sibling, 3, 2)
	m1Shortcut(t, d, primaryModifier(), 'z')
	check("", 2, 2)
	m1Shortcut(t, d, primaryModifier()|gfx.ModifierShift, 'z')
	check(sibling, 3, 2)
	listDeleteKey(t, d, gfx.KeyBackspace)
	check("", 2, 2)
	listDeleteKey(t, d, gfx.KeyEnter)
	check(sibling, 3, 2)
	listDeleteKey(t, d, gfx.KeyTab)
	check("\n\n      - ", 3, 3)
	if err := d.Key(gfx.KeyTab, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	check("\n"+sibling, 3, 2)
	m1Shortcut(t, d, primaryModifier(), 'z')
	m1Shortcut(t, d, primaryModifier(), 'z')
	check(sibling, 3, 2)
	if err := d.Type("续写"); err != nil {
		t.Fatal(err)
	}
	check(sibling+"续写", 3, 2)
	listDeleteKey(t, d, gfx.KeyEnter)
	check(sibling+"续写"+sibling, 4, 2)
	// Saving an unfilled sibling must keep the next two lists separate.
	expectRenderedCollisionSave(t, s, d, path, []byte("\ufeff"+doc.Text()))
	fresh, err := session.New().Open(path)
	if err != nil {
		t.Fatal(err)
	}
	b := markdownedit.Parse([]byte(fresh.Text()))
	if fresh.Text() != doc.Text() || len(b) != 9 || b[4].List == nil || b[4].List.Depth != 2 || b[5].List == nil || b[5].List.Ordinal != 2 || b[5].List.Depth != 1 || b[6].List == nil || b[6].List.Ordinal != 9 || b[6].List.Depth != 0 {
		t.Fatalf("wrong hierarchy on reopen: %q", fresh.Text())
	}
	listDeleteKey(t, d, gfx.KeyEnter)
	check(sibling+"续写\n  - ", 4, 1)
}

func TestListEnterKeepsCompositionOnMarkerRow(t *testing.T) {
	for _, tc := range []struct{ head, marker, label string }{
		{"- parent\n  - middle\n    - leaf", "    - ", "▪"},
		{"1. parent\n   1. middle\n      1. leaf", "      2. ", "1.1.2"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			tail := "\n\n   2. \n9. \n### End\n"
			if tc.label != "▪" {
				tail = "\n\n   2. parent peer\n2. end\n### End\n"
			}
			s, d, _, _ := renderedSourceCollisionFixture(t, tc.head+tail, false, 760)
			defer s.shutdownBackground()
			doc := s.session.Current()
			clickID(t, d, renderedRows.At(2))
			listDeleteKey(t, d, gfx.KeyEnd)
			listDeleteKey(t, d, gfx.KeyEnter)
			at := s.rich.rect
			original := doc.Text()
			below := s.preview.blocks[4].top
			check := func(stage string, wrap bool) {
				t.Helper()
				after := s.rich.rect
				if doc.Text() != original || s.rich.index != 3 || s.rich.needsPlaceholder(&s.parsed) || s.preview.lists.Label(3) != tc.label ||
					after.X != at.X || after.Y != at.Y || !wrap && s.preview.blocks[4].top != below || wrap && after.Height <= at.Height {
					t.Fatalf("%s moved composition: rect %+v -> %+v, next top %v -> %v, marker %q, source changed %v", stage, at, after, below, s.preview.blocks[4].top, s.preview.lists.Label(3), doc.Text() != original)
				}
				if tc.label == "▪" && (s.parsed.Blocks[4].Level != 1 || s.preview.lists.Label(4) != "2." || s.preview.lists.Label(5) != "9.") {
					t.Errorf("%s shifted following numbers: level %d, labels %q %q", stage, s.parsed.Blocks[4].Level, s.preview.lists.Label(4), s.preview.lists.Label(5))
				}
			}
			for _, v := range []string{"p", "pin", strings.Repeat("pinyin", 30), "ping"} {
				if err := d.Compose(v); err != nil {
					t.Fatal(err)
				}
				if !s.rich.richComposing() || s.rich.input.String() != v {
					t.Fatal("missing marked input")
				}
				check("preview", len(v) > 100)
			}
			if _, err := s.onRenderedTextEvent(app.TextEvent{Kind: app.TextCancelComposition}); err != nil {
				t.Fatal(err)
			}
			pumpAndSync(t, s, d)
			check("cancel", false)
			if s.rich.richComposing() || s.rich.input.String() != "" {
				t.Fatal("preedit left behind")
			}
			if err := d.Compose("han"); err != nil {
				t.Fatal(err)
			}
			if err := d.Type("汉"); err != nil {
				t.Fatal(err)
			}
			want := strings.ReplaceAll(tc.head+"\n"+tc.marker+"汉"+tail, "\n", "\r\n")
			if doc.Text() != want || s.rich.richComposing() || s.rich.index != 3 {
				t.Fatalf("commit went to wrong row: %q", doc.Text())
			}
		})
	}
}

func TestListEnterMixedLevelsDoNotHideStyledPreedit(t *testing.T) {
	const src = "before **bold** after *italicword* tail\n\n- root\n  - middle\n    - leaf\n    - \n\n   2. \n9. \n"
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.session.Current().Replace(src)
	clickID(t, d, renderedModeID)
	clickID(t, d, renderedRows.At(0))
	value := s.rich.input.String()
	s.rich.input.MoveTo(strings.Index(value, "bold")+2, false)
	s.rich.input.MoveTo(strings.Index(value, "italicword")+6, true)
	if err := d.Compose("pin"); err != nil {
		t.Fatal(err)
	}
	if s.session.Current().Text() != src || markdownview.Plain(&s.parsed, 0) != "before bopinword tail" || s.parsed.Blocks[5].Level != 1 {
		t.Fatalf("preedit %q, next list depth %d", markdownview.Plain(&s.parsed, 0), s.parsed.Blocks[5].Level)
	}
}

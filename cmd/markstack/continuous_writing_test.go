package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestContinuousNestedPairs(t *testing.T) {
	for _, seq := range []string{"(**bold**)", "（**中文**）", "【*说明*】", "(~~old~~)", "(`go`)", "(**bold**)后", "（「原文」）", "***"} {
		t.Run(seq, func(t *testing.T) {
			s, d, _, _ := renderedSourceCollisionFixture(t, "", false, 1020)
			defer s.shutdownBackground()
			s.preferences.AutoPairs = true
			for _, r := range seq {
				if err := d.Type(string(r)); err != nil {
					t.Fatal(err)
				}

			}
			got := s.session.Current().Text()
			if seq == "***" {
				if s.rich.input == nil || s.rich.input.String() != seq {
					t.Fatalf("extra closer: %q", got)
				}
				return
			}
			if got != seq {
				t.Fatalf("expected %q, got %q", seq, got)
			}
		})
	}
}

func TestContinuousColumnAcrossShortParagraph(t *testing.T) {
	for _, src := range []string{"ABCDEFGHIJKLMN", "一二三四五六七八九十十一十二", "abc一二三defg中文789"} {
		s, d := testDriver(t)
		t.Cleanup(s.shutdownBackground)
		s.session.Current().Replace(src + "\n\nX\n\n" + src)
		clickID(t, d, renderedModeID)
		clickID(t, d, renderedRows.At(0))
		if err := d.SelectText(10, 10); err != nil {
			t.Fatal(err)
		}
		for n, key := range []gfx.Key{gfx.KeyDown, gfx.KeyDown, gfx.KeyUp, gfx.KeyUp, gfx.KeyLeft, gfx.KeyDown, gfx.KeyDown} {
			if err := d.Key(key, 0); err != nil {
				t.Fatal(err)
			}
			want := []int{1, 10, 1, 10, 9, 1, 9}[n]
			if !s.rich.active || s.rich.input.Caret() != want {
				t.Errorf("source=%q step %d caret=%d want=%d", src, n, s.rich.input.Caret(), want)
			}
		}
	}
}

func TestContinuousWrapFollowsFence(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	doc := s.session.Current()
	body := "~~~go\n" + strings.Repeat("println(1) ", 36) + "\n~~~\n"
	doc.Replace("前言\n\n" + body + "\n" + body)
	clickID(t, d, renderedModeID)
	clickID(t, d, renderedRows.At(1))
	clickID(t, d, codeWrapButtons.At(1))
	check := func(label string) {
		t.Helper()
		if s.codeWrapEnabled(1) || !s.codeWrapEnabled(2) {
			t.Errorf("%s: wrap changed first=%v second=%v", label, s.codeWrapEnabled(1), s.codeWrapEnabled(2))
		}
	}
	check("initial")
	clickID(t, d, renderedRows.At(0))
	if err := d.Type("新"); err != nil {
		t.Fatal(err)
	}
	check("insert")
	m1Shortcut(t, d, primaryModifier(), 'z')
	check("undo")
	m1Shortcut(t, d, primaryModifier()|gfx.ModifierShift, 'z')
	check("redo")
}

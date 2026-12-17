package main

import (
	"github.com/vivaui/viva/gfx"
	"markstack/internal/markdownedit"
	"testing"
)

func TestExperienceInlineChinesePunctuationSelection(t *testing.T) {
	state, d, _, _ := renderedSourceCollisionFixture(t, "前中文后\n", false, 1200)
	state.preferences.AutoPairs = true
	clickID(t, d, renderedRows.At(0))
	if err := d.SelectText(1, 3); err != nil {
		t.Fatal(err)
	}
	if err := d.Type("《"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "前《中文》后\r\n" {
		t.Fatalf("wrapped source = %q", got)
	}
	m1Shortcut(t, d, primaryModifier(), 'z')
	if got := state.session.Current().Text(); got != "前中文后\r\n" {
		t.Fatalf("undo = %q", got)
	}
}

func TestExperienceInlineChineseNestedStyles(t *testing.T) {
	for _, seq := range [][]formatCommand{{cmdUnderline, cmdBold, cmdHighlight, cmdItalic}, {cmdBold, cmdUnderline, cmdItalic, cmdHighlight}} {
		state, d, path, original := renderedSourceCollisionFixture(t, "前中文后\n", true, 1000)
		clickID(t, d, renderedRows.At(0))
		if err := d.SelectText(1, 3); err != nil {
			t.Fatal(err)
		}
		var previous string
		firstScroll := state.previewScroll
		for _, cmd := range seq {
			previous = state.session.Current().Text()
			if !state.runRenderedInline(cmd) || state.session.Current().Text() == previous {
				t.Fatalf("cmd %v refused on %q: %s", cmd, previous, state.message)
			}
		}
		src := state.session.Current().Text()
		wrapped := []byte(src)
		for _, kind := range []string{"strong", "emphasis", "highlight", "underline"} {
			found := false
			for _, span := range markdownedit.ParseInlines(wrapped) {
				if span.Kind == kind {
					found = true
				}
			}
			if !found {
				t.Fatalf("missing %s in %q", kind, src)
			}
		}
		if state.previewScroll != firstScroll || state.focusRequest != richInputID && d.Snapshot().Focused != richInputID {
			t.Fatalf("lost reading position or focus")
		}
		expectRenderedCollisionSave(t, state, d, path, append(append([]byte{}, original[:3]...), wrapped...))
		blocks := markdownedit.Parse(wrapped)
		if len(blocks) != 1 || blocks[0].Visible != "前中文后" {
			t.Fatalf("reparse %q", src)
		}
		m1Shortcut(t, d, primaryModifier(), 'z')
		if state.session.Current().Text() != previous {
			t.Fatalf("undo %q want %q", state.session.Current().Text(), previous)
		}
	}
}

func TestExperienceInlineChineseLeaveFormat(t *testing.T) {
	for _, how := range []string{"end", "right", "mouse", "paragraph"} {
		t.Run(how, func(t *testing.T) {
			state, d, _, _ := renderedSourceCollisionFixture(t, "**正文**\n\n下一段\n", false, 1000)
			clickID(t, d, renderedRows.At(0))
			if err := d.SelectText(2, 2); err != nil {
				t.Fatal(err)
			}
			var err error
			want := "**正文**外\r\n\r\n下一段\r\n"
			switch how {
			case "end":
				err = d.Key(gfx.KeyEnd, 0)
			case "right":
				err = d.Key(gfx.KeyRight, 0)
			case "mouse":
				r, ok := state.rich.caretBoundsAt(len("正文"), false)
				if !ok {
					t.Fatal("missing caret")
				}
				err = d.Click(r.X+6, r.Y+r.Height/2)
			case "paragraph":
				clickID(t, d, renderedRows.At(1))
				err = d.SelectText(0, 0)
				want = "**正文**\r\n\r\n外下一段\r\n"
			}
			if err != nil {
				t.Fatal(err)
			}
			if err = d.Compose("wai"); err != nil {
				t.Fatal(err)
			}
			if state.session.Current().Text() != "**正文**\r\n\r\n下一段\r\n" {
				t.Fatal("preedit changed bytes")
			}
			if err = d.Type("外"); err != nil {
				t.Fatal(err)
			}
			if state.session.Current().Text() != want {
				t.Fatalf("after %s: %q", how, state.session.Current().Text())
			}
		})
	}
}

package main

import (
	"fmt"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"markstack/internal/markdownedit"
	"markstack/internal/session"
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
	seq := []formatCommand{cmdUnderline, cmdBold, cmdHighlight, cmdItalic}
	var permute func(int)
	permute = func(index int) {
		if index < len(seq) {
			for i := index; i < len(seq); i++ {
				seq[i], seq[index] = seq[index], seq[i]
				permute(index + 1)
				seq[i], seq[index] = seq[index], seq[i]
			}
			return
		}
		t.Run(fmt.Sprint(seq), func(t *testing.T) {
			state, d, path, original := renderedSourceCollisionFixture(t, "前中文后\n", true, 1000)
			clickID(t, d, renderedRows.At(0))
			if err := d.SelectText(1, 3); err != nil {
				t.Fatal(err)
			}
			var history []string
			firstScroll := state.previewScroll
			for _, cmd := range seq {
				previous := state.session.Current().Text()
				history = append(history, previous)
				if !state.runRenderedInline(cmd) || state.session.Current().Text() == previous {
					t.Fatalf("cmd %v refused on %q: %s", cmd, previous, state.message)
				}
				if err := d.Pump(); err != nil {
					t.Fatal(err)
				}
				if state.previewScroll != firstScroll || d.Snapshot().Focused != richInputID {
					t.Fatalf("lost reading position or editor focus after %v", cmd)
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
			expectRenderedCollisionSave(t, state, d, path, append(append([]byte{}, original[:3]...), wrapped...))
			reopened, err := session.New().Open(path)
			if err != nil || reopened.Text() != src {
				t.Fatalf("reopen %q failed: %v", src, err)
			}
			blocks := markdownedit.Parse([]byte(reopened.Text()))
			if len(blocks) != 1 || blocks[0].Visible != "前中文后" {
				t.Fatalf("reparse %q", src)
			}
			for i := len(history) - 1; i >= 0; i-- {
				m1Shortcut(t, d, primaryModifier(), 'z')
				if state.session.Current().Text() != history[i] || d.Snapshot().Focused != richInputID || state.previewScroll != firstScroll {
					t.Fatalf("undo step %d: %q want %q, focus=%v", i, state.session.Current().Text(), history[i], d.Snapshot().Focused)
				}
			}
		})
	}
	permute(0)
}

func TestExperienceInlineChineseLeaveFormat(t *testing.T) {
	for _, how := range []string{"end", "right", "mouse", "far", "inside", "paragraph"} {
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
			case "mouse", "far", "inside":
				r, ok := state.rich.caretBoundsAt(len("正文"), false)
				if !ok {
					t.Fatal("missing caret")
				}
				distance := float32(6)
				if how == "far" {
					distance = 180
				}
				if how == "inside" {
					distance = -1
					want = "**正文外**\r\n\r\n下一段\r\n"
				}
				err = d.Click(r.X+distance, r.Y+r.Height/2)
			case "paragraph":
				clickID(t, d, renderedRows.At(1))
				err = d.SelectText(0, 0)
				want = "**正文**\r\n\r\n外下一段\r\n"
			}
			if err != nil {
				t.Fatal(err)
			}
			if how != "paragraph" {
				if sel := state.rich.input.Selection(); sel.Start != 2 || sel.End != 2 {
					t.Fatalf("unexpected caret before platform echo: %+v", sel)
				}
				// A platform can repeat the current range before IME composition.
				if err := d.SelectText(2, 2); err != nil {
					t.Fatal(err)
				}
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

func TestExperienceInlineChinesePartialBoldWithinItalic(t *testing.T) {
	for _, tc := range []struct {
		start, end int
		want       string
	}{
		{1, 2, "前***中**文段*后"},
		{2, 3, "前*中**文**段*后"},
		{3, 4, "前*中文**段***后"},
	} {
		state, d, _, _ := renderedSourceCollisionFixture(t, "前*中文段*后\n", false, 1000)
		clickID(t, d, renderedRows.At(0))
		if err := d.SelectText(tc.start, tc.end); err != nil {
			t.Fatal(err)
		}
		m1Shortcut(t, d, primaryModifier(), 'b')
		if got := state.session.Current().Text(); got != tc.want+"\r\n" {
			t.Errorf("bold %d:%d = %q (%s)", tc.start, tc.end, got, state.message)
			continue
		}
		m1Shortcut(t, d, primaryModifier(), 'z')
		if state.session.Current().Text() != "前*中文段*后\r\n" {
			t.Fatal("undo failed")
		}
	}
}

func TestExperienceInlineChineseSelectionWrapBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, source, want string
		start, end         int
	}{
		{"replacement", "前中文后", "前《中文》后", 1, 3},
		{"ime", "前中文后", "前《中文》后", 1, 3},
		{"disabled", "前中文后", "前《后", 1, 3},
		{"selection-disabled", "前中文后", "前《后", 1, 3},
		{"through-open", "前**中文**后", "《前**中》文**后", 0, 2},
		{"through-close", "前**中文**后", "前**中《文**后》", 2, 4},
		{"ime-through-close", "前**中文**后", "前**中《文**后》", 2, 4},
		{"cancel", "前中文后", "前中文后", 1, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, d, _, _ := renderedSourceCollisionFixture(t, tc.source+"\n", false, 1000)
			state.preferences.AutoPairs = tc.name != "disabled"
			state.preferences.DisableSelectionWrap = tc.name == "selection-disabled"
			clickID(t, d, renderedRows.At(0))
			if err := d.SelectText(tc.start, tc.end); err != nil {
				t.Fatal(err)
			}
			event := app.TextEvent{Kind: app.TextInsert, Text: "《"}
			switch tc.name {
			case "replacement":
				event.HasReplacement = true
				event.Replacement = app.TextRange{Start: tc.start, End: tc.end}
			case "ime", "ime-through-close", "cancel":
				if err := d.Compose("shu"); err != nil {
					t.Fatal(err)
				}
				if state.session.Current().Text() != tc.source+"\r\n" {
					t.Fatal("marked input changed source")
				}
				marked, composing := state.rich.input.Composition()
				if !composing {
					t.Fatal("missing composition")
				}
				event.HasReplacement = true
				event.Replacement = app.TextRange{Start: marked.Start, End: marked.End}
				if tc.name == "cancel" {
					event = app.TextEvent{Kind: app.TextCancelComposition}
				}
			}
			if _, err := state.onRenderedTextEvent(event); err != nil {
				t.Fatal(err)
			}
			state.syncRendered(state.session.Current())
			if err := d.Pump(); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got != tc.want+"\r\n" {
				t.Fatalf("got %q want %q", got, tc.want)
			}
			if tc.name != "cancel" {
				m1Shortcut(t, d, primaryModifier(), 'z')
				if state.session.Current().Text() != tc.source+"\r\n" {
					t.Fatal("undo changed surrounding markup")
				}
			}
		})
	}
}

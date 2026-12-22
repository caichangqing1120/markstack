package main

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"markstack/internal/markdownedit"
)

func TestMultilineInlineRevealParagraphAndQuote(t *testing.T) {
	cases := []struct {
		name          string
		source        string
		row           int
		revealNeedle  string
		collapsePos   int
		wantRevealed  string
		wantCollapsed string
		typeText      string
		wantSaved     string
	}{
		{
			name:          "multiline paragraph reveals line2 bold around caret",
			source:        "# Title\n\nline one\nline two **bold** tail\n\nEnd\n",
			row:           1,
			revealNeedle:  "bo",
			collapsePos:   0,
			wantRevealed:  "line one\nline two **bold** tail",
			wantCollapsed: "line one\nline two bold tail",
			typeText:      "X",
			wantSaved:     "# Title\n\nline one\nline two **boXld** tail\n\nEnd\n",
		},
		{
			name:          "single-line quote reveals italic around caret",
			source:        "# Title\n\n> quote *italic* end\n\nEnd\n",
			row:           1,
			revealNeedle:  "ita",
			collapsePos:   0,
			wantRevealed:  "quote *italic* end",
			wantCollapsed: "quote italic end",
			typeText:      "Z",
			wantSaved:     "# Title\n\n> quote *itaZlic* end\n\nEnd\n",
		},
		{
			name:          "multiline quote BOM+CRLF preserves prefix on edit and undo",
			source:        "\xef\xbb\xbf# Title\r\n\r\n> first `code` part\r\n> second *focus* part\r\n\r\nTail\r\n",
			row:           1,
			revealNeedle:  "foc",
			collapsePos:   0,
			wantRevealed:  "first code part\nsecond *focus* part",
			wantCollapsed: "first code part\nsecond focus part",
			typeText:      "Y",
			wantSaved:     "\xef\xbb\xbf# Title\r\n\r\n> first `code` part\r\n> second *focYus* part\r\n\r\nTail\r\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace(tc.source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(tc.row))
			if !state.rich.active || state.mode != renderedMode {
				t.Fatalf("row %d did not activate cleanly: active=%v mode=%v msg=%s", tc.row, state.rich.active, state.mode, state.message)
			}

			// Caret on plain text collapses markers.
			state.rich.input.MoveTo(tc.collapsePos, false)
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if state.rich.markers == nil {
				t.Fatal("expected marker view on styled multiline/quote block")
			}
			if got := state.rich.markers.projection.Value; got != tc.wantCollapsed {
				t.Fatalf("collapsed projection = %q, want %q", got, tc.wantCollapsed)
			}

			// Move caret into inline token on target line -> reveals markers.
			vis := state.rich.input.String()
			off := strings.Index(vis, tc.revealNeedle)
			if off < 0 {
				t.Fatalf("missing needle %q in %q", tc.revealNeedle, vis)
			}
			runePos := utf8.RuneCountInString(vis[:off+len(tc.revealNeedle)])
			state.rich.input.MoveTo(runePos, false)
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if state.rich.markers == nil || state.rich.markers.projection.Value != tc.wantRevealed {
				var got string
				if state.rich.markers != nil {
					got = state.rich.markers.projection.Value
				}
				t.Fatalf("revealed projection = %q, want %q", got, tc.wantRevealed)
			}

			// Typing inside the revealed span preserves markers, quote prefixes, BOM & CRLF.
			if err := driver.Type(tc.typeText); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got != tc.wantSaved {
				t.Fatalf("source after typing = %q, want %q", got, tc.wantSaved)
			}

			// Undo restores original source losslessly.
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got != tc.source {
				t.Fatalf("source after Undo = %q, want %q", got, tc.source)
			}

			// Redo reapplies edit losslessly.
			if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'z'); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got != tc.wantSaved {
				t.Fatalf("source after Redo = %q, want %q", got, tc.wantSaved)
			}
		})
	}
}

func TestBuildInlineRevealMapsMultilineQuoteAndParagraphExactOffsets(t *testing.T) {
	src := "# H\n\n> one `a`\n> two *bc*\n"
	blocks := markdownedit.Parse([]byte(src))
	inlines := markdownedit.ParseInlines([]byte(src))
	q := blocks[len(blocks)-1]
	caret := strings.Index(src, "bc") + 1
	p := markdownedit.BuildInlineReveal(src, q, inlines, caret, true)
	if p == nil {
		t.Fatal("expected inlineReveal for multiline quote")
	}
	if p.Value != "one a\ntwo *bc*" {
		t.Fatalf("projection value = %q, want %q", p.Value, "one a\ntwo *bc*")
	}
	if got := p.SourceAt(p.ViewAt(caret), false); got != caret {
		t.Fatalf("round-trip offset = %d, want %d", got, caret)
	}
	_ = app.TextEvent{}
}

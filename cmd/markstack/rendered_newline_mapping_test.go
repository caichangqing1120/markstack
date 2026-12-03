package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func TestRenderedStyledEnterSplitsVerifiedSourceIntervals(test *testing.T) {
	for _, scenario := range []struct {
		name      string
		fragment  string
		caret     int
		split     string
		continued string
	}{
		{"plain-control", "abcd", 2, "ab\n\ncd", "ab\n\nQcd"},
		{"bold", "**abcd**", 2, "**ab**\n\n**cd**", "**ab**\n\n**Qcd**"},
		{"italic", "_abcd_", 2, "_ab_\n\n_cd_", "_ab_\n\n_Qcd_"},
		{"strike", "~~abcd~~", 2, "~~ab~~\n\n~~cd~~", "~~ab~~\n\n~~Qcd~~"},
		{"plain-after-bold", "**ab** cdef", 5, "**ab** cd\n\nef", "**ab** cd\n\nQef"},
		{"mixed-bold", "left **abcd** right", 7, "left **ab**\n\n**cd** right", "left **ab**\n\n**Qcd** right"},
		{"adjacent-styles", "**ab**_cd_", 2, "**ab**\n\n_cd_", "**ab**\n\n_Qcd_"},
		{"unicode-bold", "**\u4e2d\u6587**", 1, "**\u4e2d**\n\n**\u6587**", "**\u4e2d**\n\n**Q\u6587**"},
		{"heading", "## \u524d **\u4e2d\u6587** \u540e", 3, "## \u524d **\u4e2d**\n\n**\u6587** \u540e", "## \u524d **\u4e2d**\n\n**Q\u6587** \u540e"},
	} {
		for _, dark := range []bool{false, true} {
			for _, width := range []int{740, 1200} {
				test.Run(fmt.Sprintf("%s/dark-%v/width-%d", scenario.name, dark, width), func(context *testing.T) {
					prefix, suffix := "<!-- untouched -->\n\n", "\n\nTail **keep** &amp; <!-- opaque -->\n"
					state, driver, filename, original := renderedSourceCollisionFixture(context, prefix+scenario.fragment+suffix, dark, width)
					clickID(context, driver, renderedRows.At(1))
					if !state.rich.active || state.mode != renderedMode {
						context.Fatal("supported styled paragraph did not activate")
					}
					state.rich.input.MoveTo(scenario.caret, false)
					if err := driver.Key(gfx.KeyEnter, 0); err != nil {
						context.Fatal(err)
					}
					wantedSource := strings.ReplaceAll(prefix+scenario.split+suffix, "\n", "\r\n")
					if current := state.session.Current().Text(); current != wantedSource {
						context.Fatalf("Enter modified the wrong source interval: %q, want %q", current, wantedSource)
					}
					if state.mode != renderedMode || !state.rich.active || state.rich.input.Caret() != 0 {
						context.Fatalf("verified styled split abandoned editing: mode=%v active=%v", state.mode, state.rich.active)
					}
					wanted := append([]byte{0xef, 0xbb, 0xbf}, []byte(wantedSource)...)
					expectRenderedCollisionSave(context, state, driver, filename, wanted)
					if err := driver.Type("Q"); err != nil {
						context.Fatal(err)
					}
					continued := append([]byte{0xef, 0xbb, 0xbf}, []byte(strings.ReplaceAll(prefix+scenario.continued+suffix, "\n", "\r\n"))...)
					expectRenderedCollisionSave(context, state, driver, filename, continued)
					for _, step := range []struct {
						command rune
						bytes   []byte
					}{{'z', wanted}, {'z', original}, {'y', wanted}, {'y', continued}, {'z', wanted}, {'z', original}} {
						if _, err := driver.ShortcutChord(primaryModifier(), step.command); err != nil {
							context.Fatal(err)
						}
						expectRenderedCollisionSave(context, state, driver, filename, step.bytes)
					}
				})
			}
		}
	}
}

func TestRenderedEnterSelectionAndProtectedLinkBoundaries(test *testing.T) {
	for _, scenario := range []struct {
		name     string
		fragment string
		target   text.Range
	}{
		{"plain-control", "abcd", text.Range{Start: 1, End: 3}},
		{"bold-selection", "**abcd**", text.Range{Start: 1, End: 3}},
		{"cross-style-selection", "**abcd** efgh", text.Range{Start: 2, End: 7}},
		{"partial-link", "[abcd](https://example.invalid/raw?a=1&b=2)", text.Range{Start: 2, End: 2}},
		{"partial-link-cross-refused", "[abcd](https://example.invalid/raw?a=1&b=2) tail", text.Range{Start: 2, End: 7}},
		{"nested-cross-refused", "**ab *cd* ef** tail", text.Range{Start: 1, End: 10}},
		{"bold-start", "**abcd**", text.Range{Start: 0, End: 0}},
		{"bold-start-selection", "**abcd**", text.Range{Start: 0, End: 2}},
		{"bold-end-selection", "**abcd**", text.Range{Start: 2, End: 4}},
		{"bold-all", "**abcd**", text.Range{Start: 0, End: 4}},
	} {
		for _, dark := range []bool{false, true} {
			for _, width := range []int{740, 1200} {
				test.Run(fmt.Sprintf("%s/dark-%v/width-%d", scenario.name, dark, width), func(context *testing.T) {
					prefix, suffix := "<!-- untouched -->\n\n", "\n\nTail **keep** &amp; <!-- opaque -->\n"
					state, driver, filename, original := renderedSourceCollisionFixture(context, prefix+scenario.fragment+suffix, dark, width)
					clickID(context, driver, renderedRows.At(1))
					if !state.rich.active || state.mode != renderedMode {
						context.Fatal("supported fallback fixture did not activate")
					}
					state.rich.input.SetSelection(scenario.target)
					if err := driver.Key(gfx.KeyEnter, 0); err != nil {
						context.Fatal(err)
					}
					supported := map[string]string{
						"plain-control": "a\n\nd", "partial-link": "[ab](https://example.invalid/raw?a=1&b=2)\n\n[cd](https://example.invalid/raw?a=1&b=2)", "partial-link-cross-refused": "[ab](https://example.invalid/raw?a=1&b=2)\n\nil", "bold-selection": "**a**\n\n**d**", "cross-style-selection": "**ab**\n\ngh",
						"nested-cross-refused": "**a**\n\nail", "bold-start": "\n\n**abcd**", "bold-start-selection": "\n\n**cd**",
						"bold-end-selection": "**ab**\n\n", "bold-all": "\n",
					}
					if body, ok := supported[scenario.name]; ok {
						want := strings.ReplaceAll(prefix+body+suffix, "\n", "\r\n")
						if state.session.Current().Text() != want || state.mode != renderedMode {
							context.Fatalf("split got %q want %q", state.session.Current().Text(), want)
						}
						if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
							context.Fatal(err)
						}
						expectRenderedCollisionSave(context, state, driver, filename, original)
						return
					}

					wantSource := strings.ReplaceAll(prefix+scenario.fragment+suffix, "\n", "\r\n")
					current := state.session.Current()
					if state.mode != renderedMode || !state.rich.active || state.rich.input.Selection() != scenario.target ||
						current.Text() != wantSource || current.Editor.CanUndo() || current.Dirty() ||
						driver.Snapshot().Focused != richInputID || !strings.Contains(state.message, "源码") {
						context.Fatalf("unsupported Enter changed source or mode: mode=%v source=%q message=%q", state.mode, current.Text(), state.message)
					}
					expectRenderedCollisionSave(context, state, driver, filename, original)
				})
			}
		}
	}
}

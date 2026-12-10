package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"markstack/internal/workspace"
)

func TestRenderedPasteInlineMarkdownIntoEmptyDocument(t *testing.T) {
	state, driver, filename, _ := renderedSourceCollisionFixture(t, "", false, 740)
	clickID(t, driver, richInputID)
	driver.SetClipboard("**beta**")
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "**beta**" || state.mode != renderedMode || !state.rich.active || state.rich.input.String() != "beta" {
		t.Fatalf("rendered paste: source=%q, mode=%v, editor=%q, message=%q", got, state.mode, state.rich.input.String(), state.message)
	}
	expectRenderedCollisionSave(t, state, driver, filename, append([]byte{0xef, 0xbb, 0xbf}, []byte("**beta**")...))
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != "" || state.mode != renderedMode {
		t.Fatalf("undo pasted Markdown: source=%q, mode=%v", state.session.Current().Text(), state.mode)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != "**beta**" || state.mode != renderedMode || state.rich.input.String() != "beta" {
		t.Fatalf("redo pasted Markdown: source=%q, mode=%v, editor=%q", state.session.Current().Text(), state.mode, state.rich.input.String())
	}
}

func TestRenderedPasteFencedMarkdownIntoEmptyDocument(t *testing.T) {
	state, driver := testDriver(t)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, richInputID)
	const fragment = "```go\nprintln(\"hello\")\n```"
	driver.SetClipboard(fragment)
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != fragment || state.mode != renderedMode || !state.codeBlock.active || state.codeBlock.input.String() != "println(\"hello\")" {
		t.Fatalf("fenced paste: source=%q, mode=%v, active=%v, message=%q", got, state.mode, state.codeBlock.active, state.message)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != "" || state.mode != renderedMode {
		t.Fatalf("undo fenced paste: source=%q, mode=%v", state.session.Current().Text(), state.mode)
	}
	if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'z'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != fragment || state.mode != renderedMode {
		t.Fatalf("redo fenced paste: source=%q, mode=%v", state.session.Current().Text(), state.mode)
	}
}

func TestRenderedPasteStandaloneStructureIntoEmptyDocument(t *testing.T) {
	for _, scenario := range []struct {
		name, fragment, visible string
	}{
		{"heading", "# Weekly", "Weekly"},
		{"task", "- [ ] 本周任务", "本周任务"},
		{"quote", "> Quoted", "Quoted"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			state, driver := testDriver(t)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, richInputID)
			driver.SetClipboard(scenario.fragment)
			if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
				t.Fatal(err)
			}
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			visible := ""
			if state.rich.input != nil {
				visible = state.rich.input.String()
			}
			if got := state.session.Current().Text(); got != scenario.fragment || state.mode != renderedMode || !state.rich.active || visible != scenario.visible {
				t.Fatalf("structural paste: source=%q, mode=%v, visible=%q, message=%q", got, state.mode, visible, state.message)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
				t.Fatal(err)
			}
			if state.session.Current().Text() != "" || state.mode != renderedMode {
				t.Fatalf("undo structural paste: source=%q, mode=%v", state.session.Current().Text(), state.mode)
			}
			if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'z'); err != nil {
				t.Fatal(err)
			}
			if state.session.Current().Text() != scenario.fragment || state.mode != renderedMode {
				t.Fatalf("redo structural paste: source=%q, mode=%v", state.session.Current().Text(), state.mode)
			}
		})
	}
}

func TestRenderedPasteStandaloneStructurePreservesBOMOnReopen(t *testing.T) {
	state, driver, filename, _ := renderedSourceCollisionFixture(t, "", false, 740)
	clickID(t, driver, richInputID)
	driver.SetClipboard("- [ ] 本周任务")
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	expected := append([]byte{0xef, 0xbb, 0xbf}, []byte("- [ ] 本周任务")...)
	expectRenderedCollisionSave(t, state, driver, filename, expected)
	reopened, reopenedDriver := testDriver(t)
	if !reopened.openFile(filename) {
		t.Fatal(reopened.message)
	}
	clickID(t, reopenedDriver, renderedModeID)
	clickID(t, reopenedDriver, renderedRows.At(0))
	if got, err := os.ReadFile(filename); err != nil || !bytes.Equal(got, expected) || reopened.mode != renderedMode || !reopened.rich.active || reopened.rich.input.String() != "本周任务" {
		t.Fatalf("reopened task: bytes=%q, mode=%v, visible=%q, err=%v", got, reopened.mode, reopened.rich.input.String(), err)
	}
}

func TestRenderedPasteMultiBlockMarkdownIntoEmptyDocument(t *testing.T) {
	state, driver := testDriver(t)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, richInputID)
	const fragment = "## Notes\n\n- [ ] Task\n  - [x] Child\n\nParagraph with **bold**"
	driver.SetClipboard(fragment)
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	visible := ""
	if state.rich.input != nil {
		visible = state.rich.input.String()
	}
	if got := state.session.Current().Text(); got != fragment || state.mode != renderedMode || !state.rich.active || visible != "Paragraph with bold" {
		t.Fatalf("multi-block paste: source=%q, mode=%v, visible=%q, message=%q", got, state.mode, visible, state.message)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != "" || state.mode != renderedMode {
		t.Fatalf("undo multi-block paste: source=%q, mode=%v", state.session.Current().Text(), state.mode)
	}
	if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'z'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != fragment || state.mode != renderedMode {
		t.Fatalf("redo multi-block paste: source=%q, mode=%v", state.session.Current().Text(), state.mode)
	}
}

func TestRenderedPasteDocumentFragmentsPreserveSource(t *testing.T) {
	for _, scenario := range []struct{ name, fragment string }{
		{"unclosed fence", "```go\nbody\n"},
		{"raw HTML", "# Heading\n\n<div>opaque</div>\n"},
		{"reference definition", "[ref]: https://example.com\n\n# Heading\n"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			state, driver := testDriver(t)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, richInputID)
			driver.SetClipboard(scenario.fragment)
			if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
				t.Fatal(err)
			}
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			want := scenario.fragment
			if scenario.name == "unclosed fence" {
				want += "```"
			}
			if state.session.Current().Text() != want || state.mode != renderedMode {
				t.Fatalf("fragment paste %q want %q", state.session.Current().Text(), want)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
				t.Fatal(err)
			}
			if state.session.Current().Text() != "" {
				t.Fatal("fragment did not undo atomically")
			}

		})
	}
}

func TestRenderedPasteRejectsCRLFExpansionBeyondDocumentLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty-crlf.md")
	if err := os.WriteFile(path, []byte("a\r\nb\r\n"), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	current := state.session.Current()
	if err := current.EditRange(0, len(current.Text()), ""); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, richInputID)
	if current.Newline() != "\r\n" || !state.rich.active || !state.rich.virtual {
		t.Fatal("fixture did not retain empty CRLF rendered editor")
	}
	fragment := "# Heading\n" + strings.Repeat("A\n", workspace.MaxDocumentSize/3+1)
	if !current.FitsSavedSize(len(fragment)) {
		t.Fatal("fixture exceeds the limit before CRLF expansion")
	}
	if current.FitsSavedSize(len(strings.ReplaceAll(fragment, "\n", "\r\n"))) {
		t.Fatal("fixture does not exceed the limit after CRLF expansion")
	}
	if _, err := state.onRenderedTextEvent(app.TextEvent{Kind: app.TextPaste, Text: fragment}); err != nil {
		t.Fatal(err)
	}
	if current.Text() != "" || state.mode != renderedMode || !strings.Contains(state.message, "大小限制") {
		t.Fatalf("oversized CRLF paste changed source or mode: bytes=%d, mode=%v, message=%q", len(current.Text()), state.mode, state.message)
	}
}

func TestRenderedPasteStandaloneStructureAtDocumentEnd(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Before\n\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	before := state.session.Current().Text()
	at := state.rich.virtualBlock.start
	if !state.rich.active || !state.rich.virtual || state.rich.virtualBlock.end != len(before) || at < 0 || !strings.HasSuffix(before[:at], "\n\n") || before[at:] != state.rich.virtualBlock.suffix {
		t.Fatalf("fixture did not open an empty document-end paragraph: source=%q, start=%d, end=%d, suffix=%q", before, at, state.rich.virtualBlock.end, state.rich.virtualBlock.suffix)
	}
	const fragment = "## Next\n\n- [ ] Task"
	driver.SetClipboard(fragment)
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	want := before[:at] + fragment + before[at:]
	visible := ""
	if state.rich.input != nil {
		visible = state.rich.input.String()
	}
	if got := state.session.Current().Text(); got != want || state.mode != renderedMode || !state.rich.active || visible != "Task" {
		t.Fatalf("document-end paste: source=%q, want=%q, mode=%v, visible=%q, message=%q", got, want, state.mode, visible, state.message)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != before || state.mode != renderedMode {
		t.Fatalf("undo document-end paste: source=%q, mode=%v", state.session.Current().Text(), state.mode)
	}
	if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'z'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != want || state.mode != renderedMode {
		t.Fatalf("redo document-end paste: source=%q, mode=%v", state.session.Current().Text(), state.mode)
	}
}

func TestRenderedPasteAtDocumentEndPreservesCRLFAndBOM(t *testing.T) {
	state, driver, filename, _ := renderedSourceCollisionFixture(t, "Before\n\n", false, 740)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	before := state.session.Current().Text()
	at := state.rich.virtualBlock.start
	const fragment = "## Next\n\n- [ ] Task"
	driver.SetClipboard(fragment)
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	want := before[:at] + strings.ReplaceAll(fragment, "\n", "\r\n") + before[at:]
	if got := state.session.Current().Text(); got != want || state.mode != renderedMode || !state.rich.active || state.rich.input.String() != "Task" {
		t.Fatalf("CRLF document-end paste: source=%q, want=%q, mode=%v, message=%q", got, want, state.mode, state.message)
	}
	expected := append([]byte{0xef, 0xbb, 0xbf}, []byte(want)...)
	expectRenderedCollisionSave(t, state, driver, filename, expected)
	reopened, reopenedDriver := testDriver(t)
	if !reopened.openFile(filename) {
		t.Fatal(reopened.message)
	}
	clickID(t, reopenedDriver, renderedModeID)
	if data, err := os.ReadFile(filename); err != nil || !bytes.Equal(data, expected) || reopened.mode != renderedMode {
		t.Fatalf("reopened CRLF paste: data=%q, err=%v, mode=%v", data, err, reopened.mode)
	}
}

func TestRenderedPasteInMiddleVirtualParagraphPreservesFollowingContent(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Before\n\nTail\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	before := state.session.Current().Text()
	at := state.rich.virtualBlock.start
	if !state.rich.active || !state.rich.virtual || state.rich.virtualBlock.end >= len(before) {
		t.Fatal("fixture requires an empty paragraph before unchanged content")
	}
	const fragment = "## Next\n\n- [ ] Task"
	driver.SetClipboard(fragment)
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	want := before[:at] + fragment + before[at:]
	visible := ""
	if state.rich.input != nil {
		visible = state.rich.input.String()
	}
	if got := state.session.Current().Text(); got != want || state.mode != renderedMode || !state.rich.active || visible != "Task" {
		t.Fatalf("middle paste: source=%q, want=%q, mode=%v, visible=%q, message=%q", got, want, state.mode, visible, state.message)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != before || state.mode != renderedMode {
		t.Fatalf("undo middle paste: source=%q, mode=%v", state.session.Current().Text(), state.mode)
	}
	if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'z'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != want || state.mode != renderedMode {
		t.Fatalf("redo middle paste: source=%q, mode=%v", state.session.Current().Text(), state.mode)
	}
}

func TestRenderedPasteFencedCodeAtDocumentEnd(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Before\n\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	before := state.session.Current().Text()
	at := state.rich.virtualBlock.start
	const fragment = "```go\nprintln(\"hello\")\n```"
	driver.SetClipboard(fragment)
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	want := before[:at] + fragment + before[at:]
	if got := state.session.Current().Text(); got != want || state.mode != renderedMode || !state.codeBlock.active || state.codeBlock.input.String() != "println(\"hello\")" {
		t.Fatalf("document-end code paste: source=%q, want=%q, mode=%v, active=%v, message=%q", got, want, state.mode, state.codeBlock.active, state.message)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != before || state.mode != renderedMode {
		t.Fatalf("undo appended code: source=%q, mode=%v", state.session.Current().Text(), state.mode)
	}
}

func TestRenderedPasteBeforeOpaqueBlockPreservesSource(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Before\n\n<div>opaque</div>\n\nTail\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	before := state.session.Current().Text()
	at := state.rich.virtualBlock.start
	driver.SetClipboard("## Next")
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	want := before[:at] + "## Next" + before[at:]
	if got := state.session.Current().Text(); got != want || state.mode != renderedMode || !state.rich.active || state.rich.input.String() != "Next" {
		t.Fatalf("paste before opaque block: source=%q, want=%q, mode=%v, message=%q", got, want, state.mode, state.message)
	}
}

func TestRenderedPasteBeforeFirstBlockPreservesFollowingContent(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Tail\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(0, false)
	const fragment = "## Next\n\n- [ ] Task"
	driver.SetClipboard(fragment)
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	want := fragment + "\n\nTail\n"
	visible := ""
	if state.rich.input != nil {
		visible = state.rich.input.String()
	}
	if got := state.session.Current().Text(); got != want || state.mode != renderedMode || !state.rich.active || visible != "Task" {
		t.Fatalf("document-start paste: source=%q, want=%q, mode=%v, visible=%q, message=%q", got, want, state.mode, visible, state.message)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "Tail\n" || state.mode != renderedMode {
		t.Fatalf("undo document-start paste: source=%q, mode=%v", got, state.mode)
	}
	if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != want || state.mode != renderedMode {
		t.Fatalf("redo document-start paste: source=%q, mode=%v", got, state.mode)
	}
}

func TestRenderedPasteIntoFirstEmptyParagraphPreservesFollowingContent(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Tail\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(0, false)
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if before := state.session.Current().Text(); before != "\n\nTail\n" || !state.rich.active || !state.rich.virtual || state.rich.virtualBlock.start != 0 || state.mode != renderedMode {
		t.Fatalf("leading empty paragraph: source=%q, mode=%v, virtual=%v, message=%q", before, state.mode, state.rich.virtual, state.message)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if len(state.preview.blocks) == 0 || state.preview.blocks[0].top <= state.virtualParagraphTop() {
		t.Fatalf("leading paragraph overlaps following block: virtual top=%v, next top=%v", state.virtualParagraphTop(), state.preview.blocks[0].top)
	}
	const fragment = "## Next\n\n- [ ] Task"
	driver.SetClipboard(fragment)
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	want := fragment + "\n\nTail\n"
	if got := state.session.Current().Text(); got != want || state.mode != renderedMode || !state.rich.active || state.rich.input.String() != "Task" {
		t.Fatalf("paste in leading paragraph: source=%q, want=%q, mode=%v, message=%q", got, want, state.mode, state.message)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "\n\nTail\n" || state.mode != renderedMode {
		t.Fatalf("undo paste in leading paragraph: source=%q, mode=%v", got, state.mode)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "Tail\n" || state.mode != renderedMode {
		t.Fatalf("undo leading paragraph: source=%q, mode=%v", got, state.mode)
	}
}

func TestRenderedNewlineBeforeFirstHeadingAndStyledParagraph(t *testing.T) {
	for _, source := range []string{"# Heading\n\nTail\n", "**Bold**\n\nTail\n"} {
		t.Run(source, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace(source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			state.rich.input.MoveTo(0, false)
			if err := driver.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got != "\n\n"+source || state.mode != renderedMode || !state.rich.virtual {
				t.Fatalf("leading newline: source=%q, mode=%v, virtual=%v, message=%q", got, state.mode, state.rich.virtual, state.message)
			}
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if len(state.preview.blocks) == 0 || state.preview.blocks[0].top <= state.virtualParagraphTop() {
				t.Fatalf("leading paragraph overlaps first block: virtual top=%v, next top=%v", state.virtualParagraphTop(), state.preview.blocks[0].top)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got != source || state.mode != renderedMode {
				t.Fatalf("undo leading newline: source=%q, mode=%v", got, state.mode)
			}
		})
	}
}

func TestRenderedNewlineBeforeFirstBlockPreservesCRLFAndBOM(t *testing.T) {
	state, driver, filename, _ := renderedSourceCollisionFixture(t, "Tail\n", false, 740)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(0, false)
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	const want = "\r\n\r\nTail\r\n"
	if got := state.session.Current().Text(); got != want || state.mode != renderedMode || !state.rich.virtual {
		t.Fatalf("CRLF leading newline: source=%q, mode=%v, virtual=%v, message=%q", got, state.mode, state.rich.virtual, state.message)
	}
	expected := append([]byte{0xef, 0xbb, 0xbf}, []byte(want)...)
	expectRenderedCollisionSave(t, state, driver, filename, expected)
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "Tail\r\n" || state.mode != renderedMode {
		t.Fatalf("undo CRLF leading newline: source=%q, mode=%v", got, state.mode)
	}
}

func TestRenderedPasteBeforeFirstBlockPreservesCRLFAndBOM(t *testing.T) {
	state, driver, filename, _ := renderedSourceCollisionFixture(t, "Tail\n", false, 740)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(0, false)
	const fragment = "## Next\n\n- [ ] Task"
	driver.SetClipboard(fragment)
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	want := strings.ReplaceAll(fragment+"\n\nTail\n", "\n", "\r\n")
	if got := state.session.Current().Text(); got != want || state.mode != renderedMode || !state.rich.active || state.rich.input.String() != "Task" {
		t.Fatalf("CRLF document-start paste: source=%q, want=%q, mode=%v, message=%q", got, want, state.mode, state.message)
	}
	expected := append([]byte{0xef, 0xbb, 0xbf}, []byte(want)...)
	expectRenderedCollisionSave(t, state, driver, filename, expected)
	reopened, reopenedDriver := testDriver(t)
	if !reopened.openFile(filename) {
		t.Fatal(reopened.message)
	}
	clickID(t, reopenedDriver, renderedModeID)
	if data, err := os.ReadFile(filename); err != nil || !bytes.Equal(data, expected) || reopened.mode != renderedMode {
		t.Fatalf("reopened CRLF paste: data=%q, err=%v, mode=%v", data, err, reopened.mode)
	}
}

func TestRenderedPasteInlineMarkdownIntoPlainParagraph(t *testing.T) {
	state, driver, filename, original := renderedSourceCollisionFixture(t, "Alpha  tail\n\n<div>opaque</div>\n", false, 740)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 6); err != nil {
		t.Fatal(err)
	}
	driver.SetClipboard("[beta](https://example.com)")
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	const want = "Alpha [beta](https://example.com) tail\n\n<div>opaque</div>\n"
	if got := state.session.Current().Text(); got != strings.ReplaceAll(want, "\n", "\r\n") || state.mode != renderedMode || !state.rich.active || state.rich.input.String() != "Alpha beta tail" {
		t.Fatalf("rendered link paste: source=%q, mode=%v, editor=%q, message=%q", got, state.mode, state.rich.input.String(), state.message)
	}
	expectRenderedCollisionSave(t, state, driver, filename, append([]byte{0xef, 0xbb, 0xbf}, []byte(strings.ReplaceAll(want, "\n", "\r\n"))...))
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filename); err != nil || !bytes.Equal(got, original) || state.mode != renderedMode {
		t.Fatalf("undo/save changed original bytes: %q, err=%v, mode=%v", got, err, state.mode)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != strings.ReplaceAll(want, "\n", "\r\n") || state.mode != renderedMode {
		t.Fatalf("redo pasted link: source=%q, mode=%v", state.session.Current().Text(), state.mode)
	}
}

func TestRenderedPasteInlineMarkdownReplacesSelectionAndReopens(t *testing.T) {
	const source = "Alpha beta tail\n\n<div>opaque</div>\n"
	state, driver, filename, original := renderedSourceCollisionFixture(t, source, false, 740)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	driver.SetClipboard("[next](https://example.com/a)")
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	const edited = "Alpha [next](https://example.com/a) tail\n\n<div>opaque</div>\n"
	wantSource := strings.ReplaceAll(edited, "\n", "\r\n")
	wantBytes := append([]byte{0xef, 0xbb, 0xbf}, []byte(wantSource)...)
	if got := state.session.Current().Text(); got != wantSource || state.mode != renderedMode || !state.rich.active || state.rich.input.String() != "Alpha next tail" {
		t.Fatalf("selected link paste: source=%q, mode=%v, editor=%q, message=%q", got, state.mode, state.rich.input.String(), state.message)
	}
	expectRenderedCollisionSave(t, state, driver, filename, wantBytes)
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != strings.ReplaceAll(source, "\n", "\r\n") || state.mode != renderedMode {
		t.Fatalf("undo selected link paste: source=%q, mode=%v", got, state.mode)
	}
	expectRenderedCollisionSave(t, state, driver, filename, original)
	if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != wantSource || state.mode != renderedMode || !state.rich.active || state.rich.input.String() != "Alpha next tail" {
		t.Fatalf("redo selected link paste: source=%q, mode=%v, editor=%q", got, state.mode, state.rich.input.String())
	}
	expectRenderedCollisionSave(t, state, driver, filename, wantBytes)
	reopened, reopenedDriver := testDriver(t)
	if !reopened.openFile(filename) {
		t.Fatal(reopened.message)
	}
	clickID(t, reopenedDriver, renderedModeID)
	clickID(t, reopenedDriver, renderedRows.At(0))
	if got := reopened.session.Current().Text(); got != wantSource || reopened.mode != renderedMode || !reopened.rich.active || reopened.rich.input.String() != "Alpha next tail" {
		t.Fatalf("reopened selected link paste: source=%q, mode=%v, editor=%q, message=%q", got, reopened.mode, reopened.rich.input.String(), reopened.message)
	}
	if got, err := os.ReadFile(filename); err != nil || !bytes.Equal(got, wantBytes) {
		t.Fatalf("reopened source bytes: %q, want %q, err=%v", got, wantBytes, err)
	}
}

func TestRenderedPasteStructuralMarkdownAtParagraphEnd(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Existing\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	driver.SetClipboard("# Heading\n\nNext")
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != "Existing\n\n# Heading\n\nNext\n" || state.mode != renderedMode {
		t.Fatalf("structural paste changed source or mode: %q, mode=%v, message=%q", state.session.Current().Text(), state.mode, state.message)
	}
}

package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/internal/markdownedit"
)

func TestRenderedContextInlineFormatInSafeStructuredBlocks(t *testing.T) {
	for _, test := range []struct {
		name, source, want string
	}{
		{"quote", "> Alpha beta\n", "> Alpha **beta**\n"},
		{"heading", "# Alpha beta\n", "# Alpha **beta**\n"},
		{"list item", "- Alpha beta\n", "- Alpha **beta**\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace(test.source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			if err := driver.SelectText(6, 10); err != nil {
				t.Fatal(err)
			}
			openRenderedContextForTest(t, state, driver, richInputID)
			clickID(t, driver, renderedContextItems.At(renderedContextBold))
			if got := state.session.Current().Text(); got != test.want || state.mode != renderedMode {
				t.Fatalf("context Bold = %q, mode=%v, want %q", got, state.mode, test.want)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != test.source {
				t.Fatalf("Undo = %q, %v", state.session.Current().Text(), err)
			}
		})
	}
}

func TestRenderedContextInlineEditableHeadingCode(t *testing.T) {
	state, driver := testDriver(t)
	defer state.shutdownBackground()
	const source = "# Alpha beta\r\n\r\n下一段"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	openRenderedContextForTest(t, state, driver, richInputID)
	clickID(t, driver, renderedContextItems.At(renderedContextInlineCode))
	want := "# Alpha `beta`\r\n\r\n下一段"
	if state.session.Current().Text() != want || state.mode != renderedMode || !state.rich.active || !state.rich.block.Editable {
		t.Fatalf("heading did not stay editable, source %q", state.session.Current().Text())
	}
	if err := driver.SelectText(8, 8); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("新"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != strings.Replace(want, "beta", "be新ta", 1) {
		t.Fatalf("typed into heading code: %q", got)
	}
	for _, expected := range []string{want, source} {
		m1Shortcut(t, driver, primaryModifier(), 'z')
		if got := state.session.Current().Text(); got != expected {
			t.Fatalf("undo %q expected %q", got, expected)
		}
	}
}

func TestRenderedContextInlineHidesUnsafeHeadingCode(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Alpha<br>beta\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(2, 8); err != nil {
		t.Fatal(err)
	}
	caret, ok := state.rich.caretBoundsAt(3, false)
	if !ok {
		t.Fatal("missing multiline selection")
	}
	if err := driver.ClickButton(caret.X, caret.Y+8, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	contextMenuHit(t, driver, renderedContextItems.At(renderedContextSelectAll))
	if state.renderedContext.selection.Start != 2 || state.renderedContext.selection.End != 8 {
		t.Fatal("multiline selection was lost")
	}
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == renderedContextItems.At(renderedContextInlineCode) {
			t.Fatal("heading offered an inline code action that would expose a literal break tag")
		}
	}
	if result := performRenderedContextAction(state, state.renderedContext, renderedContextInlineCode); !result.Handled || state.session.Current().Text() != "# Alpha<br>beta\n" {
		t.Fatalf("unsafe code action changed source or was not handled: %+v", result)
	}
	if state.mode != renderedMode {
		t.Fatal("unsafe code action left rendered mode")
	}
}

func TestRenderedContextLinkReportsStaleSource(t *testing.T) {
	state, driver := testDriver(t)
	const source = "> Alpha beta\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	openRenderedContextForTest(t, state, driver, richInputID)
	clickID(t, driver, renderedContextItems.At(renderedContextLink))
	if !state.chrome.linkOpen {
		t.Fatal("link editor did not open")
	}
	state.chrome.linkInput.Editor = text.NewEditor("https://example.com")
	state.session.Current().Replace(source + "Tail\n")
	state.applyLinkBlock()
	if state.chrome.linkOpen || state.mode != renderedMode || state.session.Current().Text() != source+"Tail\n" || !strings.Contains(state.message, state.local("变化", "changed")) {
		t.Fatalf("stale link did not report safe refusal: open=%v mode=%v source=%q message=%q", state.chrome.linkOpen, state.mode, state.session.Current().Text(), state.message)
	}
}

func TestRenderedContextInlineHidesCrossStyleParagraphCommands(t *testing.T) {
	for _, test := range []struct {
		name   string
		action int
	}{
		{"bold", renderedContextBold},
		{"italic", renderedContextItalic},
		{"code", renderedContextInlineCode},
		{"link", renderedContextLink},
	} {
		t.Run(test.name, func(t *testing.T) {
			state, driver := testDriver(t)
			const source = "before **bold** after\n"
			state.session.Current().Replace(source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			if err := driver.SelectText(5, 12); err != nil {
				t.Fatal(err)
			}
			openRenderedContextForTest(t, state, driver, richInputID)
			selection := state.rich.input.Selection()
			for _, hit := range driver.Snapshot().Hits {
				if hit.ID == renderedContextItems.At(test.action) && !hit.Disabled {
					t.Fatalf("cross-style selection offered an action that cannot safely apply: %d", test.action)
				}
			}
			performRenderedContextAction(state, state.renderedContext, test.action)
			if state.session.Current().Text() != source || state.mode != renderedMode || state.chrome.linkOpen || state.rich.input.Selection() != selection {
				t.Fatalf("unsafe action %d changed document, mode or selection: source=%q mode=%v selection=%+v", test.action, state.session.Current().Text(), state.mode, state.rich.input.Selection())
			}
		})
	}
}

func TestRenderedContextCutSupportsMixedLinkedSelection(t *testing.T) {
	state, driver := testDriver(t)
	const source = "before **bold** [link](https://example.invalid/preserved) tail\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	block := markdownedit.Parse([]byte(source))[0]
	if !block.Editable {
		t.Fatal("fixture requires editable mixed paragraph")
	}
	if err := driver.SelectText(len("before "), len(block.Visible)-len(" tail")); err != nil {
		t.Fatal(err)
	}
	openRenderedContextForTest(t, state, driver, richInputID)
	cut, copy := false, false
	for _, hit := range driver.Snapshot().Hits {
		switch hit.ID {
		case renderedContextItems.At(renderedContextCut):
			cut = true
			if hit.Disabled {
				t.Fatal("command-backed mixed selection disabled Cut")
			}
		case renderedContextItems.At(renderedContextCopy):
			copy = true
			if hit.Disabled {
				t.Fatal("unsafe linked selection disabled Copy")
			}
		}
	}
	if !cut || !copy {
		t.Fatal("expected Cut and Copy menu entries")
	}
	result := performRenderedContextAction(state, state.renderedContext, renderedContextCut)
	if result.ClipboardText != "bold link" || state.session.Current().Text() != "before  tail\n" || state.mode != renderedMode {
		t.Fatalf("mixed Cut: source=%q clipboard=%q", state.session.Current().Text(), result.ClipboardText)
	}
	state.closeRenderedContextMenu()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != source {
		t.Fatal("mixed Cut did not undo")
	}

}

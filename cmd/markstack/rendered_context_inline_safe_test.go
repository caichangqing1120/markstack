package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vivaui/viva/text"

	"markstack/internal/markdownedit"
)

func TestSafeRenderedInlinePatchPreservesBlocks(t *testing.T) {
	for _, test := range []struct {
		name, source, selected, destination, expected string
		command                                       formatCommand
		block                                         int
	}{
		{"heading code", "# Alpha beta\n", "beta", "", "# Alpha `beta`\n", cmdInlineCode, 0},
		{"heading bold", "# Alpha beta\n", "beta", "", "# Alpha **beta**\n", cmdBold, 0},
		{"quote italic", "> Alpha beta\n", "beta", "", "> Alpha *beta*\n", cmdItalic, 0},
		{"list code", "- Alpha beta\n", "beta", "", "- Alpha `beta`\n", cmdInlineCode, 0},
		{"nested list bold", "- Parent\n  - Alpha beta\n", "beta", "", "- Parent\n  - Alpha **beta**\n", cmdBold, 1},
		{"quote link", "> Alpha beta\n", "beta", "https://example.com", "> Alpha [beta](https://example.com)\n", cmdLink, 0},
		{"CRLF BOM", "\xef\xbb\xbf- Alpha beta\r\n\r\nTail\r\n", "beta", "", "\xef\xbb\xbf- Alpha **beta**\r\n\r\nTail\r\n", cmdBold, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			block := markdownedit.Parse([]byte(test.source))[test.block]
			position := strings.Index(block.Visible, test.selected)
			if position < 0 {
				t.Fatal("invalid test selection")
			}
			selection := text.Range{Start: utf8.RuneCountInString(block.Visible[:position]), End: utf8.RuneCountInString(block.Visible[:position+len(test.selected)])}
			patch, ok := safeRenderedInlinePatch(test.source, block, selection, test.command, test.destination)
			if !ok {
				t.Fatal("safe plain-text selection was rejected")
			}
			if got := test.source[:patch.Start] + patch.Text + test.source[patch.End:]; got != test.expected {
				t.Fatalf("patch = %q; want %q", got, test.expected)
			}
		})
	}
}

func TestSafeRenderedInlineContextActionUndo(t *testing.T) {
	for _, test := range []struct {
		name, source, expected string
		command                formatCommand
	}{
		{"heading bold", "# Alpha beta\n", "# Alpha **beta**\n", cmdBold},
		{"quote italic", "> Alpha beta\n", "> Alpha *beta*\n", cmdItalic},
		{"list code", "- Alpha beta\n", "- Alpha `beta`\n", cmdInlineCode},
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
			context := state.renderedContext
			if !state.canSafeRenderedContextInline(context, test.command) {
				t.Fatal("safe selected text did not offer inline formatting")
			}
			state.performSafeRenderedContextInline(context, test.command)
			if got := state.session.Current().Text(); got != test.expected || state.mode != renderedMode {
				t.Fatalf("format = %q, mode=%v, want %q", got, state.mode, test.expected)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != test.source || state.mode != renderedMode {
				t.Fatalf("undo = %q, mode=%v, err=%v", state.session.Current().Text(), state.mode, err)
			}
		})
	}
}

func TestSafeRenderedInlineContextLinkSaveReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "note.md")
	const source = "\xef\xbb\xbf- Alpha beta\r\n\r\nTail\r\n"
	if err := os.WriteFile(path, []byte(source), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	openRenderedContextForTest(t, state, driver, richInputID)
	context := state.renderedContext
	if !state.canSafeRenderedContextInline(context, cmdLink) {
		t.Fatal("simple list link was not offered")
	}
	state.performSafeRenderedContextInline(context, cmdLink)
	if !state.chrome.linkOpen {
		t.Fatal("link editor did not open")
	}
	state.chrome.linkInput.Editor = text.NewEditor("https://example.com")
	state.applyLinkBlock()
	const expected = "- Alpha [beta](https://example.com)\r\n\r\nTail\r\n"
	if got := state.session.Current().Text(); got != expected || state.mode != renderedMode || state.chrome.linkOpen {
		t.Fatalf("link = %q, mode=%v, open=%v", got, state.mode, state.chrome.linkOpen)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "\xef\xbb\xbf"+expected {
		t.Fatalf("saved = %q, err=%v", data, err)
	}
	if !state.session.RequestClose(state.session.Active) {
		t.Fatal("saved document did not close")
	}
	state.openFile(path)
	if got := state.session.Current().Text(); got != expected || state.mode != renderedMode {
		t.Fatalf("reopened = %q, mode=%v", got, state.mode)
	}
}

func TestSafeRenderedInlineContextRejectsStaleAndPreedit(t *testing.T) {
	for _, name := range []string{"stale selection", "preedit", "stale link source"} {
		t.Run(name, func(t *testing.T) {
			state, driver := testDriver(t)
			const source = "> Alpha beta\n"
			state.session.Current().Replace(source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			if err := driver.SelectText(6, 10); err != nil {
				t.Fatal(err)
			}
			openRenderedContextForTest(t, state, driver, richInputID)
			context := state.renderedContext
			switch name {
			case "stale selection":
				state.rich.input.SetSelection(text.Range{Start: 0, End: 5})
				state.performSafeRenderedContextInline(context, cmdBold)
			case "preedit":
				state.rich.input.SetMarkedText("pin", text.Range{})
				state.performSafeRenderedContextInline(context, cmdBold)
			case "stale link source":
				state.performSafeRenderedContextInline(context, cmdLink)
				state.chrome.linkInput.Editor = text.NewEditor("https://example.com")
				state.session.Current().Replace(source + "Tail\n")
				state.applyLinkBlock()
			}
			if name != "stale link source" && state.session.Current().Text() != source ||
				name == "stale link source" && state.session.Current().Text() != source+"Tail\n" || state.mode != renderedMode {
				t.Fatalf("unsafe action changed source or mode: %q, mode=%v", state.session.Current().Text(), state.mode)
			}
		})
	}
}

func TestSafeRenderedInlineContextRejectsUnmappedHeadingLink(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Alpha beta\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	openRenderedContextForTest(t, state, driver, richInputID)
	if state.canSafeRenderedContextInline(state.renderedContext, cmdLink) {
		t.Fatal("heading link would become read-only")
	}
	if state.mode != renderedMode || state.session.Current().Text() != "# Alpha beta\n" {
		t.Fatal("preflight changed document")
	}
}

func TestSafeRenderedInlinePatchRejectsUncertainMarkup(t *testing.T) {
	for _, test := range []struct {
		name, source string
		command      formatCommand
	}{
		{"styled quote", "> Alpha **beta**\n", cmdItalic},
		{"multiline quote", "> Alpha\n> beta\n", cmdBold},
		{"missing link URL", "> Alpha beta\n", cmdLink},
		{"unsafe link URL", "> Alpha beta\n", cmdLink},
		{"heading link stays read-only", "# Alpha beta\n", cmdLink},
		{"heading code stays read-only", "# Alpha beta\n", cmdInlineCode},
		{"heading code cannot swallow a line break", "# Alpha<br>beta\n", cmdInlineCode},
		{"task checkbox stays read-only", "- [ ] Alpha beta\n", cmdBold},
		{"list parent with children", "- Alpha beta\n  - Child\n", cmdBold},
	} {
		t.Run(test.name, func(t *testing.T) {
			blocks := markdownedit.Parse([]byte(test.source))
			block := blocks[0]
			destination := ""
			if test.name == "unsafe link URL" {
				destination = "javascript:alert(1)"
			} else if test.name == "heading link stays read-only" {
				destination = "https://example.com"
			}
			selection := text.Range{Start: 0, End: utf8.RuneCountInString(block.Visible)}
			if _, ok := safeRenderedInlinePatch(test.source, block, selection, test.command, destination); ok {
				t.Fatal("unsafe or unmapped source was accepted")
			}
		})
	}
}

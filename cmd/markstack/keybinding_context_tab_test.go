package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/text"

	"markstack/internal/keybindings"
)

func contextTabAction(t *testing.T, id string) keybindings.Action {
	t.Helper()
	action, ok := keybindings.ParseAction(id)
	if !ok {
		t.Fatalf("missing shortcut action %s", id)
	}
	return action
}

func bindContextTab(t *testing.T, state *model, id string, key gfx.Key) {
	t.Helper()
	changed, err := state.preferences.Shortcuts.Bind(contextTabAction(t, id), keymap.Chord{Key: key})
	if err != nil {
		t.Fatal(err)
	}
	state.preferences.Shortcuts = changed
}

func TestRenderedListIndentAndOutdentReleaseTabAfterRebinding(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("- A\n- B\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	bindContextTab(t, state, "format.list_indent", gfx.KeyF5)
	bindContextTab(t, state, "format.list_outdent", gfx.KeyF6)
	if result := state.onKey(gfx.KeyEvent{Target: richInputID, Key: gfx.KeyTab}); result.Handled || state.session.Current().Text() != "- A\n- B\n" {
		t.Fatalf("old Tab still indented rendered list: result=%+v source=%q", result, state.session.Current().Text())
	}
	if err := driver.Key(gfx.KeyF5, 0); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "- A\n  - B\n" {
		t.Fatalf("new list-indent shortcut = %q", got)
	}
	if result := state.onKey(gfx.KeyEvent{Target: richInputID, Key: gfx.KeyTab, Modifiers: gfx.ModifierShift}); result.Handled || state.session.Current().Text() != "- A\n  - B\n" {
		t.Fatalf("old Shift+Tab still outdented list: result=%+v source=%q", result, state.session.Current().Text())
	}
	if err := driver.Key(gfx.KeyF6, 0); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "- A\n- B\n" {
		t.Fatalf("new list-outdent shortcut = %q", got)
	}
}

func TestSourceListIndentRebindPreservesMarkdownFocusTab(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("- A\n- B\n")
	clickID(t, driver, sourceID)
	state.session.Current().Editor.MoveTo(len("- A\n- B"), false)
	bindContextTab(t, state, "format.list_indent", gfx.KeyF5)
	if err := driver.Key(gfx.KeyTab, 0); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got == "- A\n  - B\n" {
		t.Fatalf("old Tab still ran structural list indent: %q", got)
	}
	state.session.Current().Replace("- A\n- B\n")
	clickID(t, driver, sourceID)
	state.session.Current().Editor.MoveTo(len("- A\n- B"), false)
	if err := driver.Key(gfx.KeyF5, 0); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "- A\n  - B\n" {
		context := state.formatContext()
		t.Fatalf("rebound source list indent = %q mode=%v focus=%v block=%v list=%v caret=%d", got, state.mode, driver.Snapshot().Focused, context.block.Kind, context.block.List != nil, context.caret)
	}
	state.session.Current().Replace("plain\n")
	clickID(t, driver, sourceID)
	state.session.Current().Editor.MoveTo(len("plain"), false)
	if err := driver.Key(gfx.KeyTab, 0); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "plain\n" {
		t.Fatalf("ordinary Markdown Source Tab edited text: %q", got)
	}
}

func TestCodeIndentAndOutdentCanRebindWithoutOldTab(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("```go\nline\n```\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	bindContextTab(t, state, "code.indent", gfx.KeyF5)
	bindContextTab(t, state, "code.outdent", gfx.KeyF6)
	if result := state.onKey(gfx.KeyEvent{Target: codeInputID, Key: gfx.KeyTab}); result.Handled || state.session.Current().Text() != "```go\nline\n```\n" {
		t.Fatalf("old code Tab still indents: %+v, %q", result, state.session.Current().Text())
	}
	state.codeBlock.input.MoveTo(0, false)
	if err := driver.Key(gfx.KeyF5, 0); err != nil || state.session.Current().Text() != "```go\n\tline\n```\n" {
		t.Fatalf("rebound code indent = %q, %v", state.session.Current().Text(), err)
	}
	if result := state.onKey(gfx.KeyEvent{Target: codeInputID, Key: gfx.KeyTab, Modifiers: gfx.ModifierShift}); result.Handled || state.session.Current().Text() != "```go\n\tline\n```\n" {
		t.Fatalf("old code Shift+Tab still outdents: %+v, %q", result, state.session.Current().Text())
	}
	if err := driver.Key(gfx.KeyF6, 0); err != nil || state.session.Current().Text() != "```go\nline\n```\n" {
		t.Fatalf("rebound code outdent = %q, %v", state.session.Current().Text(), err)
	}
}

func TestMarkdownTableCellNavigationRebindKeepsLastCellRow(t *testing.T) {
	const source = "| A | B |\n| --- | --- |\n| one | two |\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(2))
	bindContextTab(t, state, "table.cell_next", gfx.KeyF5)
	bindContextTab(t, state, "table.cell_previous", gfx.KeyF6)
	if result := state.onKey(gfx.KeyEvent{Target: tableInputID, Key: gfx.KeyTab}); result.Handled || state.table.column != 0 || state.session.Current().Text() != source {
		t.Fatalf("old Tab still navigates table: %+v, column=%d, source=%q", result, state.table.column, state.session.Current().Text())
	}
	if err := driver.Key(gfx.KeyF5, 0); err != nil || state.table.column != 1 || state.table.row != 1 {
		t.Fatalf("rebound next cell did not navigate: %v, row=%d column=%d", err, state.table.row, state.table.column)
	}
	if result := state.onKey(gfx.KeyEvent{Target: tableInputID, Key: gfx.KeyTab, Modifiers: gfx.ModifierShift}); result.Handled || state.table.column != 1 {
		t.Fatalf("old Shift+Tab still navigates table: %+v, column=%d", result, state.table.column)
	}
	if err := driver.Key(gfx.KeyF6, 0); err != nil || state.table.column != 0 || state.table.row != 1 {
		t.Fatalf("rebound previous cell did not navigate: %v, row=%d column=%d", err, state.table.row, state.table.column)
	}
	clickID(t, driver, renderedTableCells.At(3))
	if err := driver.Key(gfx.KeyF5, 0); err != nil || state.table.row != 2 || !strings.Contains(state.session.Current().Text(), "|   |   |") {
		t.Fatalf("rebound last-cell shortcut did not add row: %v, source=%q", err, state.session.Current().Text())
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != source {
		t.Fatalf("undo of rebound table row = %q, %v", state.session.Current().Text(), err)
	}
}

func TestHTMLTableNavigationRebindKeepsLastCellRow(t *testing.T) {
	const source = "<table><tbody><tr><td>A</td><td>B</td></tr></tbody></table>\n<!--keep-->"
	state, driver := openTableNavFixture(t, source)
	clickID(t, driver, htmlLeafRows.At(0))
	bindContextTab(t, state, "html_table.cell_next", gfx.KeyF5)
	bindContextTab(t, state, "html_table.cell_previous", gfx.KeyF6)
	if result := state.onKey(gfx.KeyEvent{Target: htmlInputID, Key: gfx.KeyTab}); result.Handled || state.html.blockIndex != 0 || state.session.Current().Text() != source {
		t.Fatalf("old HTML Tab still navigates: %+v, block=%d source=%q", result, state.html.blockIndex, state.session.Current().Text())
	}
	if err := driver.Key(gfx.KeyF5, 0); err != nil || state.html.blockIndex != 1 {
		t.Fatalf("rebound HTML next cell did not navigate: %v, block=%d", err, state.html.blockIndex)
	}
	if result := state.onKey(gfx.KeyEvent{Target: htmlInputID, Key: gfx.KeyTab, Modifiers: gfx.ModifierShift}); result.Handled || state.html.blockIndex != 1 {
		t.Fatalf("old HTML Shift+Tab still navigates: %+v, block=%d", result, state.html.blockIndex)
	}
	if err := driver.Key(gfx.KeyF6, 0); err != nil || state.html.blockIndex != 0 {
		t.Fatalf("rebound HTML previous cell did not navigate: %v, block=%d", err, state.html.blockIndex)
	}
	clickID(t, driver, htmlLeafRows.At(1))
	if err := driver.Key(gfx.KeyF5, 0); err != nil || !strings.Contains(state.session.Current().Text(), "<tr><td><br></td><td><br></td></tr>") {
		t.Fatalf("rebound HTML last-cell shortcut did not add row: %v, %q", err, state.session.Current().Text())
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != source {
		t.Fatalf("undo of rebound HTML row = %q, %v", state.session.Current().Text(), err)
	}
}

func TestListMenuHintsFollowReboundAndDisabledTabActions(t *testing.T) {
	state, _ := testDriver(t)
	indent := contextTabAction(t, "format.list_indent")
	outdent := contextTabAction(t, "format.list_outdent")
	for _, sample := range []struct {
		command formatCommand
		action  keybindings.Action
	}{
		{cmdIndent, indent}, {cmdOutdent, outdent},
	} {
		if got := state.menuCtrl().formatMenuItem(paragraphItems.At(18), "列表", "List", sample.command).option.Shortcut; got != state.preferences.Shortcuts.Label(sample.action) {
			t.Fatalf("default menu hint %v = %q", sample.command, got)
		}
		bindContextTab(t, state, sample.action.ID(), gfx.KeyF5)
		if got := state.menuCtrl().formatMenuItem(paragraphItems.At(18), "列表", "List", sample.command).option.Shortcut; got != state.preferences.Shortcuts.Label(sample.action) {
			t.Fatalf("rebound menu hint %v = %q", sample.command, got)
		}
		var err error
		state.preferences.Shortcuts, err = state.preferences.Shortcuts.Disable(sample.action)
		if err != nil {
			t.Fatal(err)
		}
		if got := state.menuCtrl().formatMenuItem(paragraphItems.At(18), "列表", "List", sample.command).option.Shortcut; got != "" {
			t.Fatalf("disabled menu hint %v still shows %q", sample.command, got)
		}
		state.preferences.Shortcuts = state.preferences.Shortcuts.Reset(sample.action)
	}
}

func TestPrintableContextTabShortcutRunsOnlyInItsEditor(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("| A | B |\n| --- | --- |\n| one | two |\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(2))
	action := contextTabAction(t, "table.cell_next")
	custom := keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 'j'}
	bound, err := state.preferences.Shortcuts.Bind(action, custom)
	if err != nil {
		t.Fatal(err)
	}
	state.preferences.Shortcuts = bound
	if _, err := driver.ShortcutChord(custom.Modifiers, 'j'); err != nil || state.table.column != 1 {
		t.Fatalf("printable table shortcut did not navigate: %v, column=%d", err, state.table.column)
	}
	if result := state.onShortcut(gfx.KeyEvent{Target: renderedModeID, Modifiers: custom.Modifiers, Text: "j"}); result.Handled || state.mode != renderedMode || state.session.Current().Text() != "| A | B |\n| --- | --- |\n| one | two |\n" {
		t.Fatalf("table shortcut escaped its context: %+v, source=%q", result, state.session.Current().Text())
	}
}

func TestContextTabShortcutsDoNotDisplaceActiveIME(t *testing.T) {
	for _, sample := range []struct {
		name, source, action string
		activate             func(*testing.T, *model, *app.Driver)
		active               func(*model) bool
	}{
		{"code", "```go\nline\n```\n", "code.indent", func(t *testing.T, state *model, driver *app.Driver) {
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
		}, func(state *model) bool { return state.codeBlock.codeBlockComposing() }},
		{"table", "| A | B |\n| --- | --- |\n| one | two |\n", "table.cell_next", func(t *testing.T, state *model, driver *app.Driver) {
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedTableCells.At(2))
		}, func(state *model) bool { return state.table.tableComposing() && state.table.column == 0 }},
	} {
		t.Run(sample.name, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace(sample.source)
			sample.activate(t, state, driver)
			bindContextTab(t, state, sample.action, gfx.KeyF5)
			if err := driver.Compose("ni"); err != nil {
				t.Fatal(err)
			}
			if err := driver.Key(gfx.KeyF5, 0); err != nil || state.session.Current().Text() != sample.source || !sample.active(state) {
				t.Fatalf("rebound action changed pending composition: %v, source=%q", err, state.session.Current().Text())
			}
			if err := driver.Key(gfx.KeyTab, 0); err != nil || state.session.Current().Text() != sample.source || !sample.active(state) {
				t.Fatalf("native Tab changed pending composition: %v, source=%q", err, state.session.Current().Text())
			}
		})
	}
}

func TestSettingsCanCaptureContextualTabAction(t *testing.T) {
	state, driver := testDriver(t)
	state.openSettingsSection(settingsShortcuts)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	action := contextTabAction(t, "code.indent")
	clickShortcutBinding(t, state, driver, action)
	if err := driver.Key(gfx.KeyF5, 0); err != nil || !state.preferences.Shortcuts.Matches(action, keybindingsEvent(gfx.KeyEvent{Key: gfx.KeyF5})) {
		t.Fatalf("contextual action was not captured in settings: %v", err)
	}
}

func TestHTMLTableReboundShortcutPreservesComposition(t *testing.T) {
	const source = "<table><tr><td>A</td><td>B</td></tr></table>"
	state, driver := openTableNavFixture(t, source)
	clickID(t, driver, htmlLeafRows.At(0))
	bindContextTab(t, state, "html_table.cell_next", gfx.KeyF5)
	if err := driver.Compose("pin"); err != nil {
		t.Fatal(err)
	}
	result := state.onShortcut(gfx.KeyEvent{Target: htmlInputID, Key: gfx.KeyF5})
	if !result.Handled || result.Focus != htmlInputID || state.html.blockIndex != 0 || state.session.Current().Text() != source || !state.html.htmlComposing() {
		t.Fatalf("HTML custom navigation displaced IME: result=%+v block=%d source=%q", result, state.html.blockIndex, state.session.Current().Text())
	}
}

func TestSourceSelectionIndentAndOutdentRebindKeepsCaretTab(t *testing.T) {
	for _, extension := range []string{".txt", ".go"} {
		t.Run(extension, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "source"+extension)
			if err := os.WriteFile(path, []byte("one\ntwo\n"), 0644); err != nil {
				t.Fatal(err)
			}
			state, driver := testDriver(t)
			if !state.openFile(path) {
				t.Fatal(state.message)
			}
			clickID(t, driver, sourceID)
			current := state.session.Current()
			current.Editor.SetSelection(text.Range{Start: 0, End: 7})
			bindContextTab(t, state, "source.indent_selection", gfx.KeyF5)
			bindContextTab(t, state, "source.outdent", gfx.KeyF6)
			if result := state.onKey(gfx.KeyEvent{Target: sourceID, Key: gfx.KeyTab}); result.Handled || current.Text() != "one\ntwo\n" {
				t.Fatalf("old selection Tab still indented: %+v, %q", result, current.Text())
			}
			if err := driver.Key(gfx.KeyTab, 0); err != nil || current.Text() != "one\ntwo\n" {
				t.Fatalf("released selection Tab changed text: %q, %v", current.Text(), err)
			}
			clickID(t, driver, sourceID)
			current.Editor.SetSelection(text.Range{Start: 0, End: 7})
			if err := driver.Key(gfx.KeyF5, 0); err != nil || current.Text() != "\tone\n\ttwo\n" {
				t.Fatalf("rebound selection indent = %q, %v", current.Text(), err)
			}
			current.Editor.SetSelection(text.Range{Start: 0, End: 9})
			if result := state.onKey(gfx.KeyEvent{Target: sourceID, Key: gfx.KeyTab, Modifiers: gfx.ModifierShift}); result.Handled || current.Text() != "\tone\n\ttwo\n" {
				t.Fatalf("old selection Shift+Tab still outdented: %+v, %q", result, current.Text())
			}
			if err := driver.Key(gfx.KeyTab, gfx.ModifierShift); err != nil || current.Text() != "\tone\n\ttwo\n" {
				t.Fatalf("released selection Shift+Tab changed text: %q, %v", current.Text(), err)
			}
			clickID(t, driver, sourceID)
			current.Editor.SetSelection(text.Range{Start: 0, End: 9})
			if err := driver.Key(gfx.KeyF6, 0); err != nil || current.Text() != "one\ntwo\n" {
				t.Fatalf("rebound selection outdent = %q, %v", current.Text(), err)
			}
			current.Replace("\tone\ntwo\n")
			current.Editor.MoveTo(1, false)
			if result := state.onKey(gfx.KeyEvent{Target: sourceID, Key: gfx.KeyTab, Modifiers: gfx.ModifierShift}); result.Handled || current.Text() != "\tone\ntwo\n" {
				t.Fatalf("old single-caret Shift+Tab still outdented: %+v, %q", result, current.Text())
			}
			if err := driver.Key(gfx.KeyF6, 0); err != nil || current.Text() != "one\ntwo\n" {
				t.Fatalf("rebound single-caret outdent = %q, %v", current.Text(), err)
			}
			current.Editor.MoveTo(3, false)
			if result := state.onKey(gfx.KeyEvent{Target: sourceID, Key: gfx.KeyF5}); result.Handled || current.Text() != "one\ntwo\n" {
				t.Fatalf("single-caret custom selection shortcut edited text: %+v, %q", result, current.Text())
			}
			if err := driver.Key(gfx.KeyTab, 0); err != nil || current.Text() != "one\t\ntwo\n" {
				t.Fatalf("single-caret native Tab no longer inserts text: %q, %v", current.Text(), err)
			}
		})
	}
}

func TestSourceSelectionShortcutDoesNotRunInMarkdownSource(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source.md")
	if err := os.WriteFile(path, []byte("plain\nsecond\n"), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	clickID(t, driver, sourceID)
	state.session.Current().Editor.SetSelection(text.Range{Start: 0, End: 12})
	bindContextTab(t, state, "source.indent_selection", gfx.KeyF5)
	if result := state.onKey(gfx.KeyEvent{Target: sourceID, Key: gfx.KeyF5}); result.Handled || state.session.Current().Text() != "plain\nsecond\n" {
		t.Fatalf("plain Markdown selection ran source-only indentation: %+v, %q", result, state.session.Current().Text())
	}
}

func TestSourceCaretOutdentRebindReleasesShiftTab(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source.go")
	if err := os.WriteFile(path, []byte("\tone\n"), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	clickID(t, driver, sourceID)
	current := state.session.Current()
	current.Editor.MoveTo(1, false)
	bindContextTab(t, state, "source.outdent", gfx.KeyF6)
	if result := state.onKey(gfx.KeyEvent{Target: sourceID, Key: gfx.KeyTab, Modifiers: gfx.ModifierShift}); result.Handled || current.Text() != "\tone\n" {
		t.Fatalf("old caret Shift+Tab still outdented: %+v, %q", result, current.Text())
	}
	if err := driver.Key(gfx.KeyF6, 0); err != nil || current.Text() != "one\n" {
		t.Fatalf("rebound caret outdent = %q, %v", current.Text(), err)
	}
}

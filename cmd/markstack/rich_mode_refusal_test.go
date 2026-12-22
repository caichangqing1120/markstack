package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
)

func TestRenderedStructuralLeadingSpacesKeepFormatAndSave(test *testing.T) {
	for _, scenario := range []struct {
		name, source, prefix string
		kind                 markdownedit.Kind
	}{
		{"file-title", "# 打撒说的\n\n尾段\n", "# ", markdownedit.Heading},
		{"heading", "## 本周任务\n\n尾段\n", "## ", markdownedit.Heading},
		{"task", "- [ ] 确认需求\n\n尾段\n", "- [ ] ", markdownedit.ListItem},
		{"paragraph", "本周任务\n\n尾段\n", "", markdownedit.Paragraph},
		{"quote", "> 本周任务\n\n尾段\n", "> ", markdownedit.Quote},
	} {
		test.Run(scenario.name, func(test *testing.T) {
			state, driver, filename, _ := renderedSourceCollisionFixture(test, scenario.source, false, 1200)
			current := state.session.Current()
			clickID(test, driver, renderedRows.At(0))
			state.rich.input.MoveTo(0, false)
			for range 4 {
				if err := driver.Type(" "); err != nil {
					test.Fatal(err)
				}
			}
			want := strings.ReplaceAll(scenario.prefix+strings.Repeat("\u00a0", 4)+strings.TrimPrefix(strings.Split(scenario.source, "\n")[0], scenario.prefix)+"\n\n尾段\n", "\n", "\r\n")
			if state.mode != renderedMode || !state.rich.active || driver.Snapshot().Focused != richInputID || !current.Dirty() || current.Text() != want || state.message != "" || state.rich.block.Kind != scenario.kind || !strings.HasPrefix(state.rich.input.String(), strings.Repeat("\u00a0", 4)) {
				test.Fatalf("leading spaces changed format or mode: mode=%v source=%q input=%q message=%q", state.mode, current.Text(), state.rich.input.String(), state.message)
			}
			expectRenderedCollisionSave(test, state, driver, filename, append([]byte{0xef, 0xbb, 0xbf}, []byte(want)...))
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
				test.Fatal(err)
			}
			if state.mode != renderedMode || current.Text() == want {
				test.Fatalf("undo failed: mode=%v source=%q", state.mode, current.Text())
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil {
				test.Fatal(err)
			}
			if state.mode != renderedMode || current.Text() != want {
				test.Fatalf("redo failed: mode=%v source=%q", state.mode, current.Text())
			}
			reopened, reopenedDriver := testDriver(test)
			if !reopened.openFile(filename) {
				test.Fatal(reopened.message)
			}
			if err := reopenedDriver.Resize(1200, 780); err != nil {
				test.Fatal(err)
			}
			clickID(test, reopenedDriver, renderedModeID)
			clickID(test, reopenedDriver, renderedRows.At(0))
			if reopened.mode != renderedMode || !reopened.rich.active || reopened.rich.block.Kind != scenario.kind || !strings.HasPrefix(reopened.rich.input.String(), strings.Repeat("\u00a0", 4)) {
				test.Fatalf("reopen lost block formatting: mode=%v active=%v plain=%q", reopened.mode, reopened.rich.active, markdownview.Plain(&reopened.parsed, 0))
			}
		})
	}
}

func TestRenderedStyledHeadingLeadingSpaceKeepsStyle(test *testing.T) {
	state, driver, filename, _ := renderedSourceCollisionFixture(test, "# **本周任务**\n\n正文\n", false, 1200)
	clickID(test, driver, renderedRows.At(0))
	if !state.rich.active {
		test.Fatal("styled heading did not activate")
	}
	state.rich.input.MoveTo(0, false)
	if err := driver.Type("  "); err != nil {
		test.Fatal(err)
	}
	want := "# \u00a0\u00a0**本周任务**\r\n\r\n正文\r\n"
	if state.mode != renderedMode || state.session.Current().Text() != want || !state.rich.active || state.rich.block.Kind != markdownedit.Heading || state.message != "" {
		test.Fatalf("styled heading changed source or mode: %q, %v, %q", state.session.Current().Text(), state.mode, state.message)
	}
	expectRenderedCollisionSave(test, state, driver, filename, append([]byte{0xef, 0xbb, 0xbf}, []byte(want)...))
	reopened, reopenedDriver := testDriver(test)
	if !reopened.openFile(filename) {
		test.Fatal(reopened.message)
	}
	if err := reopenedDriver.Resize(1200, 780); err != nil {
		test.Fatal(err)
	}
	clickID(test, reopenedDriver, renderedModeID)
	clickID(test, reopenedDriver, renderedRows.At(0))
	if reopened.mode != renderedMode || !reopened.rich.active || reopened.rich.block.Kind != markdownedit.Heading || reopened.rich.input.String() != "\u00a0\u00a0本周任务" {
		test.Fatalf("reopened styled heading lost layout or editability: mode=%v active=%v visible=%q", reopened.mode, reopened.rich.active, markdownview.Plain(&reopened.parsed, 0))
	}
	reopened.rich.input.MoveTo(2, false)
	for _, text := range []string{"# \u00a0**本周任务**\r\n\r\n正文\r\n", "# **本周任务**\r\n\r\n正文\r\n"} {
		if err := reopenedDriver.Key(gfx.KeyBackspace, 0); err != nil {
			test.Fatal(err)
		}
		if reopened.session.Current().Text() != text || !reopened.rich.active || reopened.rich.block.Kind != markdownedit.Heading || reopened.mode != renderedMode {
			test.Fatalf("deleting leading space changed styled heading: source=%q mode=%v", reopened.session.Current().Text(), reopened.mode)
		}
	}
}

func TestRenderedStructuralTextAllowsInteriorSpaceAfterLeadingSpace(test *testing.T) {
	for _, scenario := range []struct {
		name, source, want string
	}{
		{"heading", "## 本周任务\n", "## \u00a0X 本周任务\n"},
		{"task", "- [ ] 确认需求\n", "- [ ] \u00a0X 确认需求\n"},
	} {
		test.Run(scenario.name, func(test *testing.T) {
			state, driver, filename, _ := renderedSourceCollisionFixture(test, scenario.source, false, 1200)
			current := state.session.Current()
			clickID(test, driver, renderedRows.At(0))
			state.rich.input.MoveTo(0, false)
			if err := driver.Type(" "); err != nil {
				test.Fatal(err)
			}
			if err := driver.Type("X"); err != nil {
				test.Fatal(err)
			}
			state.rich.input.BreakUndoGroup()
			state.rich.input.MoveTo(2, false)
			if err := driver.Type(" "); err != nil {
				test.Fatal(err)
			}
			want := strings.ReplaceAll(scenario.want, "\n", "\r\n")
			if state.mode != renderedMode || !state.rich.active || state.message != "" || current.Text() != want {
				test.Fatalf("interior space did not remain editable: mode=%v source=%q message=%q", state.mode, current.Text(), state.message)
			}
			state.breakRenderedUndoGroup()
			state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
			if err := driver.Type(" "); err != nil {
				test.Fatal(err)
			}
			want = strings.ReplaceAll(strings.TrimSuffix(scenario.want, "\n")+" \n", "\n", "\r\n")
			if state.mode != renderedMode || !state.rich.active || state.message != "" || current.Text() != want {
				test.Fatalf("trailing space did not remain editable: mode=%v source=%q message=%q", state.mode, current.Text(), state.message)
			}
			expectRenderedCollisionSave(test, state, driver, filename, append([]byte{0xef, 0xbb, 0xbf}, []byte(want)...))
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
				test.Fatal(err)
			}
			if current.Text() == want || state.mode != renderedMode || !state.rich.active {
				test.Fatalf("undo lost the prior edit: mode=%v source=%q", state.mode, current.Text())
			}
		})
	}
}

func TestRenderedTrailingSpacesSaveReopenAndContinueTyping(test *testing.T) {
	for _, scenario := range []struct {
		name, prefix, opening, closing string
	}{
		{"heading", "## ", "", ""},
		{"task", "- [ ] ", "", ""},
		{"paragraph", "", "", ""},
		{"quote", "> ", "", ""},
		{"styled-heading", "## ", "**", "**"},
		{"styled-paragraph", "", "**", "**"},
		{"link", "", "[", "](https://example.com/path)"},
		{"inline-code", "", "`", "`"},
	} {
		for _, encoding := range []struct {
			name, newline, bom string
		}{
			{"LF", "\n", ""},
			{"LF-BOM", "\n", "\xef\xbb\xbf"},
			{"CRLF", "\r\n", ""},
			{"CRLF-BOM", "\r\n", "\xef\xbb\xbf"},
		} {
			test.Run(scenario.name+"/"+encoding.name, func(test *testing.T) {
				tail := encoding.newline + encoding.newline + "<!-- untouched -->" + encoding.newline
				raw := func(visible string) string {
					if scenario.opening != "" {
						return scenario.opening + "Task" + scenario.closing + strings.TrimPrefix(visible, "Task")
					}
					return visible
				}
				filename := filepath.Join(test.TempDir(), "spaces.md")
				original := []byte(encoding.bom + scenario.prefix + raw("Task") + tail)
				if err := os.WriteFile(filename, original, 0640); err != nil {
					test.Fatal(err)
				}
				state, driver := testDriver(test)
				if !state.openFile(filename) {
					test.Fatal(state.message)
				}
				if err := driver.Resize(1200, 780); err != nil {
					test.Fatal(err)
				}
				clickID(test, driver, renderedModeID)
				clickID(test, driver, renderedRows.At(0))
				current := state.session.Current()
				check := func(visible string) {
					test.Helper()
					want := scenario.prefix + raw(visible) + tail
					if state.mode != renderedMode || !state.rich.active || driver.Snapshot().Focused != richInputID || state.rich.input.String() != visible || current.Text() != want {
						test.Fatalf("space edit lost rendered/source state: visible=%q input=%q source=%q want=%q message=%q", visible, state.rich.input.String(), current.Text(), want, state.message)
					}
				}
				check("Task")
				for _, visible := range []string{"Task ", "Task  "} {
					if visible == "Task  " {
						state.breakRenderedUndoGroup()
					}
					if err := driver.Type(" "); err != nil {
						test.Fatal(err)
					}
					check(visible)
				}
				if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
					test.Fatal(err)
				}
				check("Task ")
				if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil {
					test.Fatal(err)
				}
				check("Task  ")
				state.breakRenderedUndoGroup()
				if err := driver.Type("n"); err != nil {
					test.Fatal(err)
				}
				check("Task  n")
				if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
					test.Fatal(err)
				}
				check("Task  ")
				expectRenderedCollisionSave(test, state, driver, filename, []byte(encoding.bom+current.Text()))
				reopened, reopenedDriver := testDriver(test)
				if !reopened.openFile(filename) {
					test.Fatal(reopened.message)
				}
				if err := reopenedDriver.Resize(1200, 780); err != nil {
					test.Fatal(err)
				}
				clickID(test, reopenedDriver, renderedModeID)
				clickID(test, reopenedDriver, renderedRows.At(0))
				if reopened.mode != renderedMode || !reopened.rich.active || reopened.rich.input.String() != "Task  " {
					test.Fatalf("reopen lost trailing spaces or editable mapping: rich=%+v message=%q", reopened.rich, reopened.message)
				}
				for _, character := range []string{"n", "e", "x", "t"} {
					if err := reopenedDriver.Type(character); err != nil {
						test.Fatal(err)
					}
				}
				want := scenario.prefix + raw("Task  next") + tail
				if got := reopened.session.Current().Text(); got != want || reopened.mode != renderedMode || !reopened.rich.active {
					test.Fatalf("typing after reopen lost spaces: source=%q want=%q message=%q", got, want, reopened.message)
				}
				reopened.rich.input.BreakUndoGroup()
				if err := reopenedDriver.Key(gfx.KeyBackspace, 0); err != nil {
					test.Fatal(err)
				}
				if got := reopened.session.Current().Text(); got != scenario.prefix+raw("Task  nex")+tail {
					test.Fatalf("Backspace changed preserved spaces: %q", got)
				}
				if _, err := reopenedDriver.ShortcutChord(primaryModifier(), 'z'); err != nil {
					test.Fatal(err)
				}
				if got := reopened.session.Current().Text(); got != want {
					test.Fatalf("Undo lost trailing spaces: %q", got)
				}
				if _, err := reopenedDriver.ShortcutChord(primaryModifier(), 'y'); err != nil {
					test.Fatal(err)
				}
				if got := reopened.session.Current().Text(); got != scenario.prefix+raw("Task  nex")+tail {
					test.Fatalf("Redo changed trailing spaces: %q", got)
				}
				expectRenderedCollisionSave(test, reopened, reopenedDriver, filename, []byte(encoding.bom+reopened.session.Current().Text()))
				if saved, err := os.ReadFile(filename); err != nil || !bytes.HasPrefix(saved, []byte(encoding.bom+scenario.prefix)) || !bytes.HasSuffix(saved, []byte(tail)) {
					test.Fatalf("save changed BOM or unknown tail: %q, %v", saved, err)
				}
			})
		}
	}
}

func TestRenderedSelectAllCutIncludesEditableTrailingSpace(test *testing.T) {
	const source = "First\n\nSolo \n\nLast\n"
	state, driver, filename, original := renderedSourceCollisionFixture(test, source, false, 1200)
	clickID(test, driver, renderedRows.At(1))
	if _, err := driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
		test.Fatal(err)
	}
	if selection := state.rich.input.Selection(); selection != (text.Range{Start: 0, End: 5}) {
		test.Fatalf("Select All omitted editable source whitespace: %+v", selection)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'x'); err != nil {
		test.Fatal(err)
	}
	want := strings.ReplaceAll("First\n\n\n\nLast\n", "\n", "\r\n")
	if current := state.session.Current(); current.Text() != want || state.mode != renderedMode || !state.rich.active || state.rich.input.String() != "" {
		test.Fatalf("cut did not remove selected trailing whitespace: source=%q mode=%v input=%q", current.Text(), state.mode, state.rich.input.String())
	}
	expectRenderedCollisionSave(test, state, driver, filename, append([]byte{0xef, 0xbb, 0xbf}, []byte(want)...))
	if err := driver.Type("New"); err != nil {
		test.Fatal(err)
	}
	want = strings.ReplaceAll("First\n\nNew\n\nLast\n", "\n", "\r\n")
	if got := state.session.Current().Text(); got != want {
		test.Fatalf("typing after cut restored selected whitespace: %q", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		test.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		test.Fatal(err)
	}
	expectRenderedCollisionSave(test, state, driver, filename, original)
}

func TestRenderedShiftSelectionCanRemoveTrailingSpace(test *testing.T) {
	const source = "**Text**  \n\n<!-- untouched -->\n"
	state, driver, filename, original := renderedSourceCollisionFixture(test, source, false, 1200)
	clickID(test, driver, renderedRows.At(0))
	state.rich.input.MoveTo(4, false)
	if err := driver.Key(gfx.KeyRight, gfx.ModifierShift); err != nil {
		test.Fatal(err)
	}
	if selection := state.rich.input.Selection(); selection != (text.Range{Start: 4, End: 5}) {
		test.Fatalf("Shift+Right did not select one trailing space: %+v", selection)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'x'); err != nil {
		test.Fatal(err)
	}
	want := strings.ReplaceAll("**Text** \n\n<!-- untouched -->\n", "\n", "\r\n")
	if current := state.session.Current(); current.Text() != want || state.mode != renderedMode || !state.rich.active {
		test.Fatalf("explicit trailing-space selection changed other source: %q mode=%v", current.Text(), state.mode)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		test.Fatal(err)
	}
	expectRenderedCollisionSave(test, state, driver, filename, original)
}

func TestRenderedCrossBlockTailSpaceUnsafePasteKeepsSource(test *testing.T) {
	const source = "# Title \n\nBody\n\n<!-- untouched -->\n"
	state, driver, filename, original := renderedSourceCollisionFixture(test, source, false, 1200)
	clickID(test, driver, renderedRows.At(0))
	if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
		test.Fatal(err)
	}
	if !state.selection.active {
		test.Fatal("cross-block selection was not active")
	}
	driver.SetClipboard("two\nlines")
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		test.Fatal(err)
	}
	if current := state.session.Current(); current.Text() != string(original[3:]) || current.Dirty() || state.mode != renderedMode || state.message == "" {
		test.Fatalf("cross-block paste changed source or mode: %q mode=%v message=%q", current.Text(), state.mode, state.message)
	}
	expectRenderedCollisionSave(test, state, driver, filename, original)
}

func TestRenderedReverseTailSpaceSelectionCannotEditHiddenAnchor(test *testing.T) {
	for _, scenario := range []struct {
		name, prefix string
	}{
		{"heading", "## "},
		{"task", "- [ ] "},
		{"paragraph", ""},
	} {
		for _, encoding := range []struct {
			name, newline, bom string
		}{
			{"LF", "\n", ""},
			{"CRLF-BOM", "\r\n", "\xef\xbb\xbf"},
		} {
			test.Run(scenario.name+"/"+encoding.name, func(test *testing.T) {
				body := "First" + encoding.newline + encoding.newline + scenario.prefix + "Tail " + encoding.newline + encoding.newline + "<!-- untouched -->" + encoding.newline
				filename := filepath.Join(test.TempDir(), "reverse.md")
				original := []byte(encoding.bom + body)
				if err := os.WriteFile(filename, original, 0640); err != nil {
					test.Fatal(err)
				}
				state, driver := testDriver(test)
				if !state.openFile(filename) {
					test.Fatal(state.message)
				}
				if err := driver.Resize(1200, 780); err != nil {
					test.Fatal(err)
				}
				clickID(test, driver, renderedModeID)
				clickID(test, driver, renderedRows.At(1))
				state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
				if err := driver.Key(gfx.KeyUp, gfx.ModifierShift); err != nil {
					test.Fatal(err)
				}
				if !state.selection.active {
					test.Fatal("reverse selection was not active")
				}
				state.selection.placeExtent = true
				state.selection.firstOffset = 0
				state.selection.lastOffset = len(markdownview.Plain(&state.parsed, 1))
				blocks := markdownedit.Parse([]byte(body))
				state.selection.refresh(&state.parsed, blocks, markdownview.Mapping(&state.parsed, blocks))
				if state.selection.editable || state.renderedSelectionEditSafe(state.selection, "") {
					test.Fatal("pointer extent re-enabled a hidden anchor")
				}
				if _, err := driver.ShortcutChord(primaryModifier(), 'x'); err != nil {
					test.Fatal(err)
				}
				if current := state.session.Current(); current.Text() != body || current.Dirty() || current.Editor.CanUndo() || state.mode != renderedMode {
					test.Fatalf("reverse Cut changed source or mode: %q mode=%v", current.Text(), state.mode)
				}
				if err := driver.Key(gfx.KeyEscape, 0); err != nil {
					test.Fatal(err)
				}
				if state.selection.active || !state.rich.active || state.rich.input == nil || state.rich.input.Caret() != state.rich.input.RuneCount() || driver.Snapshot().Focused != richInputID {
					test.Fatalf("Esc did not restore hidden tail caret: selection=%+v rich=%+v", state.selection, state.rich)
				}
				expectRenderedCollisionSave(test, state, driver, filename, original)
			})
		}
	}
}

func TestRenderedStyledTailSpacesKeepIMEProjectionAndCancellation(test *testing.T) {
	const source = "**Task**  \n\n<!-- untouched -->\n"
	state, driver, filename, original := renderedSourceCollisionFixture(test, source, false, 1200)
	clickID(test, driver, renderedRows.At(0))
	state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
	current := state.session.Current()
	apply := func(event app.TextEvent) {
		test.Helper()
		if _, err := state.onRenderedTextEvent(event); err != nil {
			test.Fatal(err)
		}
		state.syncRendered(current)
	}
	project := func() {
		test.Helper()
		state.parseEditableMarkdown(current.Text())
		state.projectRenderedComposition()
		if got := markdownview.Plain(&state.parsed, 0); got != "Task  中" {
			test.Fatalf("tail-space IME preedit was not projected: %q, input=%q", got, state.rich.input.String())
		}
		if !state.rich.activeMixedSpan(&state.parsed, &state.preview) {
			test.Fatal("tail-space IME projection lost inline styling")
		}
	}
	apply(app.TextEvent{Kind: app.TextSetMarked, Text: "中"})
	if state.rich.input.String() != "Task  中" || current.Text() != strings.ReplaceAll(source, "\n", "\r\n") || current.Dirty() || state.mode != renderedMode {
		test.Fatalf("preedit changed source or mode: input=%q source=%q mode=%v", state.rich.input.String(), current.Text(), state.mode)
	}
	project()
	apply(app.TextEvent{Kind: app.TextCancelComposition})
	if state.rich.input.String() != "Task  " || current.Dirty() || current.Text() != strings.ReplaceAll(source, "\n", "\r\n") || state.mode != renderedMode {
		test.Fatalf("cancel did not restore trailing spaces: input=%q source=%q", state.rich.input.String(), current.Text())
	}
	apply(app.TextEvent{Kind: app.TextSetMarked, Text: "中"})
	project()
	apply(app.TextEvent{Kind: app.TextUnmark})
	want := strings.ReplaceAll("**Task**  中\n\n<!-- untouched -->\n", "\n", "\r\n")
	if current.Text() != want || state.mode != renderedMode {
		test.Fatalf("IME commit lost styled tail spacing: %q message=%q", current.Text(), state.message)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		test.Fatal(err)
	}
	expectRenderedCollisionSave(test, state, driver, filename, original)
}

func TestRenderedTrailingBlankEnterKeepsWritableParagraph(test *testing.T) {
	const source = "# Title\n\n**Daily**；中文。\n\n\n"
	state, driver, filename, _ := renderedSourceCollisionFixture(test, source, false, 1200)
	current := state.session.Current()
	clickID(test, driver, renderedRows.At(1))
	caret := state.rich.input.RuneCount()
	state.rich.input.MoveTo(caret, false)
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		test.Fatal(err)
	}
	want := strings.ReplaceAll("# Title\n\n**Daily**；中文。\n\n\n\n\n", "\n", "\r\n")
	if state.mode != renderedMode || !state.rich.active || !state.rich.virtual || driver.Snapshot().Focused != richInputID || current.Text() != want {
		test.Fatalf("trailing blank Enter lost the writable paragraph: mode=%v source=%q message=%q", state.mode, current.Text(), state.message)
	}
	if err := driver.Type("X"); err != nil {
		test.Fatal(err)
	}
	want = strings.ReplaceAll("# Title\n\n**Daily**；中文。\n\nX\n\n\n", "\n", "\r\n")
	if current.Text() != want || state.mode != renderedMode || !state.rich.active {
		test.Fatalf("typing into trailing paragraph failed: mode=%v source=%q message=%q", state.mode, current.Text(), state.message)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		test.Fatal(err)
	}
	if current.Text() != strings.ReplaceAll("# Title\n\n**Daily**；中文。\n\n\n\n\n", "\n", "\r\n") || state.mode != renderedMode {
		test.Fatalf("undo lost the editable trailing paragraph: mode=%v source=%q", state.mode, current.Text())
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		test.Fatal(err)
	}
	if current.Text() != strings.ReplaceAll(source, "\n", "\r\n") || state.mode != renderedMode || current.Dirty() {
		test.Fatalf("undo changed the original source: mode=%v source=%q", state.mode, current.Text())
	}
	for range 2 {
		if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil {
			test.Fatal(err)
		}
	}
	if current.Text() != want || state.mode != renderedMode {
		test.Fatalf("redo failed after trailing Enter: mode=%v source=%q", state.mode, current.Text())
	}
	expectRenderedCollisionSave(test, state, driver, filename, append([]byte{0xef, 0xbb, 0xbf}, []byte(want)...))
	reopened, _ := testDriver(test)
	if !reopened.openFile(filename) {
		test.Fatal(reopened.message)
	}
	if reopened.session.Current().Text() != want {
		test.Fatalf("reopen lost trailing paragraph: source=%q message=%q", reopened.session.Current().Text(), reopened.message)
	}
}

func TestRenderedReadOnlyBlockClickKeepsViewAndSource(test *testing.T) {
	const source = "# Title\n\n<div>opaque</div>\n\nTail\n"
	state, driver, filename, original := renderedSourceCollisionFixture(test, source, false, 1200)
	state.preferences.HideFormatBar = false
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		test.Fatal(err)
	}
	current := state.session.Current()
	current.Editor.SetSelection(text.Range{Start: 2, End: 2})
	beforeSelection := current.Editor.Selection()
	clickID(test, driver, renderedRows.At(1))
	if state.mode != renderedMode || current.Text() != strings.ReplaceAll(source, "\n", "\r\n") || current.Dirty() || current.Editor.CanUndo() || current.Editor.Selection() != beforeSelection || state.sourceLocation == nil || driver.Snapshot().Focused == sourceID {
		test.Fatalf("read-only click switched mode or source: mode=%v source=%q message=%q", state.mode, current.Text(), state.message)
	}
	clickID(test, driver, formatBoldID)
	if current.Text() != strings.ReplaceAll(source, "\n", "\r\n") || current.Editor.Selection() != beforeSelection || current.Editor.CanUndo() || state.sourceLocation == nil {
		test.Fatalf("format tool used a hidden source caret after read-only click: source=%q message=%q", current.Text(), state.message)
	}
	expectRenderedCollisionSave(test, state, driver, filename, original)
}

func TestRenderedLeadingSpaceKeepsPriorEditHistory(test *testing.T) {
	const source = "## Task\n"
	state, driver, filename, original := renderedSourceCollisionFixture(test, source, false, 1200)
	state.preferences.HideFormatBar = false
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		test.Fatal(err)
	}
	current := state.session.Current()
	clickID(test, driver, renderedRows.At(0))
	if err := driver.Type("A"); err != nil {
		test.Fatal(err)
	}
	want := "## TaskA\r\n"
	if current.Text() != want || state.mode != renderedMode {
		test.Fatalf("safe edit failed: mode=%v source=%q", state.mode, current.Text())
	}
	state.rich.input.MoveTo(0, false)
	if err := driver.Type(" "); err != nil {
		test.Fatal(err)
	}
	if current.Text() != "## \u00a0TaskA\r\n" || state.mode != renderedMode || state.message != "" {
		test.Fatalf("leading space changed format or mode: mode=%v source=%q message=%q", state.mode, current.Text(), state.message)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		test.Fatal(err)
	}
	if current.Text() != want || state.mode != renderedMode || !state.rich.active {
		test.Fatalf("undo did not remove leading space: mode=%v source=%q", state.mode, current.Text())
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		test.Fatal(err)
	}
	if current.Text() != strings.ReplaceAll(source, "\n", "\r\n") || state.mode != renderedMode || !state.rich.active {
		test.Fatalf("undo lost prior safe edit: mode=%v source=%q", state.mode, current.Text())
	}
	expectRenderedCollisionSave(test, state, driver, filename, original)
}

// A visible input boundary also terminates the authoritative typing unit.
func (state *model) breakRenderedUndoGroup() {
	if state.rich.input != nil {
		state.rich.input.BreakUndoGroup()
	}
	if d := state.session.Current(); d != nil {
		d.Editor.BreakUndoGroup()
	}
}

package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestRenderedMixedHistorySharesSourceCapacity(test *testing.T) {
	const prefix = "<!-- untouched -->\n\n"
	const suffix = "\n\nTail **keep** &amp; <!-- opaque -->\n"
	state, driver, filename, _ := renderedSourceCollisionFixture(test, prefix+"abcd"+suffix, false, 1200)
	clickID(test, driver, renderedRows.At(1))
	state.rich.input.MoveTo(2, false)
	type stage struct {
		body  string
		row   int
		caret int
	}
	stages := []stage{{"abcd", 1, 2}}
	check := func(wanted stage) {
		test.Helper()
		if state.mode != renderedMode || !state.rich.active || state.rich.index != wanted.row || state.rich.input.Caret() != wanted.caret || driver.Snapshot().Focused != richInputID {
			test.Fatalf("capacity replay lost rendered position: mode=%v active=%v row=%d, want row=%d caret=%d", state.mode, state.rich.active, state.rich.index, wanted.row, wanted.caret)
		}
		source := strings.ReplaceAll(prefix+wanted.body+suffix, "\n", "\r\n")
		if state.session.Current().Text() != source {
			test.Fatalf("capacity replay changed source: %q, want %q", state.session.Current().Text(), source)
		}
	}
	record := func(body string, row, caret int) {
		test.Helper()
		wanted := stage{body, row, caret}
		check(wanted)
		stages = append(stages, wanted)
	}
	heading := ""
	for cycle := 0; cycle < 52; cycle++ {
		state.rich.input.MoveTo(2, false)
		if err := driver.Key(gfx.KeyEnter, 0); err != nil {
			test.Fatal(err)
		}
		record(heading+"ab\n\ncd", 2, 0)
		if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
			test.Fatal(err)
		}
		record(heading+"abcd", 1, 2)
		level := 1 + cycle%2
		state.runFormat(cmdParagraph + formatCommand(level))
		if err := driver.Pump(); err != nil {
			test.Fatal(err)
		}
		heading = strings.Repeat("#", level) + " "
		record(heading+"abcd", 1, 2)
		if err := driver.Type("P"); err != nil {
			test.Fatal(err)
		}
		record(heading+"abPcd", 1, 3)
		if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
			test.Fatal(err)
		}
		record(heading+"abcd", 1, 2)
	}
	for _, command := range []rune{'z', 'y'} {
		for operation := 1; operation <= 256; operation++ {
			if _, err := driver.ShortcutChord(primaryModifier(), command); err != nil {
				test.Fatal(err)
			}
			position := 260 - operation
			if command == 'y' {
				position = 4 + operation
			}
			check(stages[position])
		}
		if command == 'z' && state.session.Current().Editor.CanUndo() {
			test.Fatal("view metadata outlived source undo capacity")
		}
		if command == 'y' && state.session.Current().Editor.CanRedo() {
			test.Fatal("view metadata invented additional source redo units")
		}
		body := stages[260]
		if command == 'z' {
			body = stages[4]
		}
		wanted := append([]byte{0xef, 0xbb, 0xbf}, []byte(strings.ReplaceAll(prefix+body.body+suffix, "\n", "\r\n"))...)
		expectRenderedCollisionSave(test, state, driver, filename, wanted)
	}
}

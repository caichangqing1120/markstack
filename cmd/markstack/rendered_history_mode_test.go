package main

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vivaui/viva/markdown"

	"markstack/internal/markdownview"
)

func TestRenderedSpecialHistoryUnsupportedTargetKeepsRenderedMode(test *testing.T) {
	for _, editor := range []string{"table", "fence"} {
		test.Run(editor, func(test *testing.T) {
			state, driver, filename, original := renderedSourceCollisionFixture(test, specialHistoryPrefix(editor)+"## Target\n", false, 1200)
			current := state.session.Current()
			clickID(test, driver, editModeID)
			position := utf8.RuneCountInString(current.Text()[:strings.Index(current.Text(), "## Target")])
			current.Editor.MoveTo(position, false)
			if err := driver.Type("#"); err != nil {
				test.Fatal(err)
			}
			clickID(test, driver, renderedModeID)
			activateHistorySpecial(test, state, driver, editor)
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
				test.Fatal(err)
			}
			if state.mode != renderedMode || state.table.active || state.codeBlock.active {
				test.Fatalf("undo switched out of rendered mode: mode=%v focus=%v", state.mode, driver.Snapshot().Focused)
			}
			expectRenderedCollisionSave(test, state, driver, filename, original)
			for index, block := range state.parsed.Blocks {
				if block.Kind == markdown.Heading && markdownview.Plain(&state.parsed, index) == "Target" {
					clickID(test, driver, renderedRows.At(index))
					if state.mode != renderedMode || !state.rich.active {
						test.Fatal("undo left the rendered document unusable")
					}
					return
				}
			}
			test.Fatal("undo lost the target heading")
		})
	}
}

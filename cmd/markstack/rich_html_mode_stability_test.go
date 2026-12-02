package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestRichHTMLStructureHistoryWithMissingLeafStaysRendered(t *testing.T) {
	for _, command := range []app.TextCommand{app.TextUndo, app.TextRedo} {
		name := "undo"
		if command == app.TextRedo {
			name = "redo"
		}
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "structure.mh")
			if err := os.WriteFile(path, []byte("<p>BodyText</p>\n<!--keep-->"), 0644); err != nil {
				t.Fatal(err)
			}
			state, driver := testDriver(t)
			if !state.openFile(path) {
				t.Fatal(state.message)
			}
			if err := driver.Resize(1200, 780); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, htmlLeafRows.At(0))
			if err := driver.Key(gfx.KeyEnd, 0); err != nil {
				t.Fatal(err)
			}
			if err := driver.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			if !state.session.Current().Editor.CanUndo() {
				t.Fatal("split did not record a native history step")
			}
			if command == app.TextRedo {
				if _, err := state.onHTMLTextEvent(app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextUndo}); err != nil {
					t.Fatal(err)
				}
			}
			// View caches may be stale; native history restores source positions.
			state.html.leafIndex = 100
			current := state.session.Current()
			before := current.Text()

			if _, err := state.onHTMLTextEvent(app.TextEvent{Kind: app.TextCommandEvent, Command: command}); err != nil {
				t.Fatal(err)
			}
			if state.mode != renderedMode || !state.html.active || state.html.input == nil {
				t.Fatalf("invalid history target exited rendered editing: mode=%v active=%v", state.mode, state.html.active)
			}
			if current.Text() == before {
				t.Fatal("native history did not change source")
			}
			restored := current.Text()
			if err := driver.Type("X"); err != nil {
				t.Fatal(err)
			}
			if state.mode != renderedMode || !state.html.active || current.Text() == restored {
				t.Fatalf("cannot continue rendered editing after refusal: mode=%v source=%q", state.mode, current.Text())
			}
		})
	}
}

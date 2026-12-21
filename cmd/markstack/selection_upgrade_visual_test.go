package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"

	"markstack/internal/chromestate"
)

func TestSelectionUpgradeVisualArtifacts(t *testing.T) {
	directory := os.Getenv("MARKSTACK_SELECTION_ARTIFACT_DIR")
	if directory == "" {
		t.Skip("acceptance artifact directory not set")
	}
	if err := os.MkdirAll(directory, 0755); err != nil {
		t.Fatal(err)
	}
	keyboardAuditEnvironment(t)
	for _, width := range []int{740, 960} {
		for _, scenario := range []string{"color", "slash", "reading"} {
			t.Run(fmt.Sprintf("%s-%d", scenario, width), func(t *testing.T) {
				state := newModel()
				t.Cleanup(state.shutdownBackground)
				state.mode = renderedMode
				const source = "# 让写作回到文字本身\n\n中文优先的编辑体验，支持 **加粗**、链接和颜色。\n"
				if scenario != "slash" {
					state.session.Current().Replace(source)
				}
				if scenario == "reading" {
					state.mode = readMode
				}
				var canvas gfx.Canvas
				session, err := headless.Open(newConfig(state), &canvas, headless.Options{Scale: 1})
				if err != nil {
					t.Fatal(err)
				}
				defer session.Close()
				if err := session.Resize(width, 500); err != nil {
					t.Fatal(err)
				}
				driver := session.Driver()
				switch scenario {
				case "color":
					clickID(t, driver, renderedRows.At(1))
					state.rich.input.SetSelection(text.Range{End: state.rich.input.RuneCount()})
					openForegroundColor(state)
				case "slash":
					clickID(t, driver, richInputID)
					state.startSlashMenu(true)
					state.slash.query = "table"
				case "reading":
					state.reading.Source, state.reading.DocumentID = source, state.session.Current().ID
					state.reading.Selection.Select(chromestate.TextPoint{Surface: 1, Offset: 0}, chromestate.TextPoint{Surface: 1, Offset: len("中文优先的编辑体验")})
				}
				state.invalidator.Invalidate()
				if err := driver.Pump(); err != nil {
					t.Fatal(err)
				}
				if err := session.Screenshot(filepath.Join(directory, fmt.Sprintf("%s-%d.png", scenario, width))); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"

	"markstack/internal/markdownsyntax"
	"markstack/internal/markdownview"
)

func TestRenderedHeadingCanDeleteSelectedTextAndStyle(t *testing.T) {
	for _, centered := range []bool{false, true} {
		name := "plain"
		marker := ""
		if centered {
			name, marker = "centered", markdownsyntax.CenterHeadingMarker
		}
		t.Run(name, func(t *testing.T) {
			state, driver := testDriver(t)
			original := "# 标题" + marker + "\n\n正文\n"
			state.session.Current().Replace(original)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			if _, err := driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
				t.Fatal(err)
			}
			if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
				t.Fatal(err)
			}
			if state.mode != renderedMode || state.session.Current().Text() != "\n\n正文\n" || !state.rich.active || state.rich.input.String() != "" {
				t.Fatalf("delete heading: mode=%v source=%q active=%v message=%q", state.mode, state.session.Current().Text(), state.rich.active, state.message)
			}
			if err := driver.Type("新标题"); err != nil {
				t.Fatal(err)
			}
			if state.session.Current().Text() != "新标题\n\n正文\n" {
				t.Fatalf("typing after deletion: %q", state.session.Current().Text())
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
				t.Fatal(err)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
				t.Fatal(err)
			}
			if state.session.Current().Text() != original || state.mode != renderedMode {
				t.Fatalf("undo heading deletion: %q mode=%v", state.session.Current().Text(), state.mode)
			}
		})
	}
}

func TestRenderedHeadingBackspaceAtStartRemovesStyleWithoutSourceMode(t *testing.T) {
	state, driver, filename, _ := renderedSourceCollisionFixture(t, "# 标题"+markdownsyntax.CenterHeadingMarker+"\n\n正文\n", false, 1200)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(0, false)
	if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	want := "标题\r\n\r\n正文\r\n"
	if state.mode != renderedMode || state.session.Current().Text() != want || !state.rich.active || state.rich.input.String() != "标题" {
		t.Fatalf("backspace heading style: source=%q mode=%v active=%v message=%q", state.session.Current().Text(), state.mode, state.rich.active, state.message)
	}
	expectRenderedCollisionSave(t, state, driver, filename, append([]byte{0xef, 0xbb, 0xbf}, []byte(want)...))
	reopened, reopenedDriver := testDriver(t)
	if !reopened.openFile(filename) {
		t.Fatal(reopened.message)
	}
	clickID(t, reopenedDriver, renderedModeID)
	if len(reopened.parsed.Blocks) < 2 || markdownview.Plain(&reopened.parsed, 0) != "标题" || reopened.parsed.Blocks[0].Level != 0 || reopened.mode != renderedMode {
		t.Fatalf("reopened paragraph lost: %q", reopened.session.Current().Text())
	}
}

func TestSourceModeLongDocumentHasDraggableScrollbar(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace(strings.Repeat("a sufficiently long Markdown line\n", 240))
	clickID(t, driver, editModeID)
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	var bar gfx.Rect
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == sourceScrollbarID {
			bar = hit.Bounds
			break
		}
	}
	if bar.Height <= 0 || bar.Width <= 0 {
		t.Fatalf("source scrollbar missing in long document: %+v", bar)
	}
	if result := state.onPointer(gfx.PointerEvent{Target: sourceScrollbarID, Kind: gfx.PointerDown, Button: gfx.PointerButtonPrimary, X: bar.X + bar.Width/2, Y: bar.Y + bar.Height/2}); !result.Handled {
		t.Fatal("source scrollbar pointer down not handled")
	}
	if result := state.onPointer(gfx.PointerEvent{Kind: gfx.PointerMove, Button: gfx.PointerButtonPrimary, X: bar.X + bar.Width/2, Y: bar.Y + bar.Height - 1}); !result.Handled || !result.Repaint {
		t.Fatal("source scrollbar drag not handled")
	}
	state.onPointer(gfx.PointerEvent{Kind: gfx.PointerUp, Button: gfx.PointerButtonPrimary})
	if state.source.ScrollY() <= 0 {
		t.Fatal("source scrollbar did not move the long document")
	}
	if state.mode != editMode || !strings.HasPrefix(state.session.Current().Text(), "a sufficiently") {
		t.Fatal("scrollbar drag changed the source or view mode")
	}
}

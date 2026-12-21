package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"markstack/cmd/markstack/editoradapter"
)

func TestUnsupportedFenceClickStaysInRenderedMode(t *testing.T) {
	const source = "```go\nbody\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if state.mode != renderedMode || state.session.Current().Text() != source || state.codeBlock.active {
		t.Fatalf("unsupported fence changed mode or source: mode=%v source=%q", state.mode, state.session.Current().Text())
	}
	if !strings.Contains(state.message, "源码模式") || driver.Snapshot().Focused == sourceID {
		t.Fatalf("unsupported fence did not request an explicit mode change: message=%q focus=%v", state.message, driver.Snapshot().Focused)
	}
}

func TestUnsupportedFenceClickDoesNotKeepPreviousEditorFocused(t *testing.T) {
	const source = "Intro\n\n```go\nbody\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if !state.rich.active {
		t.Fatal("intro paragraph did not open for editing")
	}
	clickID(t, driver, renderedRows.At(1))
	if state.mode != renderedMode || state.rich.active || driver.Snapshot().Focused == richInputID {
		t.Fatalf("unsupported fence retained a previous editor: mode=%v rich=%v focus=%v", state.mode, state.rich.active, driver.Snapshot().Focused)
	}
	_ = driver.Type("X")
	if state.session.Current().Text() != source {
		t.Fatalf("typing after refused fence changed another block: %q", state.session.Current().Text())
	}
}

func TestUnsupportedFenceDoesNotRestorePriorEmptyParagraph(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Intro\n\n```go\nbody\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if !state.rich.active || !state.rich.virtual {
		t.Fatal("empty paragraph was not created")
	}
	before := state.session.Current().Text()
	clickID(t, driver, renderedRows.At(1))
	if state.mode != renderedMode || state.rich.active || state.codeBlock.active || driver.Snapshot().Focused == richInputID || state.session.Current().Text() != before {
		t.Fatalf("unsupported fence restored prior empty input: rich=%v code=%v mode=%v", state.rich.active, state.codeBlock.active, state.mode)
	}
}

func TestUnsafeFenceTextIsRefusedWithoutSwitchingOrWriting(t *testing.T) {
	const source = "```go\nbody\n```\n"
	path := filepath.Join(t.TempDir(), "fence.md")
	if err := os.WriteFile(path, []byte(source), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Type("\n```\nnext"); err != nil {
		t.Fatal(err)
	}
	current := state.session.Current()
	if current.Text() != source || current.Dirty() || state.mode != renderedMode || !state.codeBlock.active || state.codeBlock.input.String() != "body\n```\nnext" {
		t.Fatalf("unsafe code edit changed document or editor: source=%q mode=%v active=%v dirty=%v", current.Text(), state.mode, state.codeBlock.active, current.Dirty())
	}
	if strings.Contains(state.message, "源码模式") || !state.hasCardDraft() || driver.Snapshot().Focused != codeInputID {
		t.Fatalf("unsafe code edit lost rendered focus or guidance: message=%q focus=%v", state.message, driver.Snapshot().Focused)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	if current.Text() != "```go\nbodyX\n```\n" || state.mode != renderedMode {
		t.Fatalf("ordinary editing did not resume after refusal: source=%q mode=%v", current.Text(), state.mode)
	}
}

func TestPendingImagePasteKeepsRenderedMode(t *testing.T) {
	const source = "Simple paragraph\n"
	path := filepath.Join(t.TempDir(), "image.md")
	if err := os.WriteFile(path, []byte(source), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	current := state.session.Current()
	state.imageHost.paste = &pendingImagePaste{
		document: current, editor: editoradapter.Native(current.Editor), path: path, source: source,
		start: 6, end: 6, remoteURL: "https://cdn.example/image.png",
	}
	state.applyImagePaste()
	const want = "Simple![image](<https://cdn.example/image.png>) paragraph\n"
	if current.Text() != want || state.mode != renderedMode || state.focusRequest == sourceID || state.imageHost.paste != nil {
		t.Fatalf("image paste changed the view or missed insertion: source=%q mode=%v focus=%v", current.Text(), state.mode, state.focusRequest)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || driver.Snapshot().Focused == sourceID {
		t.Fatalf("image paste repaint switched to source: mode=%v focus=%v", state.mode, driver.Snapshot().Focused)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), "assets")); !os.IsNotExist(err) {
		t.Fatalf("remote image unexpectedly wrote local assets: %v", err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || current.Text() != source {
		t.Fatalf("image paste undo=%q, %v", current.Text(), err)
	}
	if current.Dirty() {
		t.Fatal("undo of image paste left the saved document dirty")
	}
}

func TestCodeSelectAllNeverChangesView(t *testing.T) {
	const source = "# Heading\n\n```go\nbody\n```\n\nTail\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	for range 2 {
		if _, err := driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
			t.Fatal(err)
		}
	}
	if state.mode != renderedMode || state.session.Current().Text() != source || state.codeBlock.active || !state.selection.active || driver.Snapshot().Focused != renderedSelectionID {
		t.Fatalf("select-all switched modes: mode=%v source=%q focus=%v", state.mode, state.session.Current().Text(), driver.Snapshot().Focused)
	}
	if state.selection.visible != "Heading\nbody\nTail" || state.selection.editable {
		t.Fatalf("select-all included hidden source or became editable: %+v", state.selection)
	}
}

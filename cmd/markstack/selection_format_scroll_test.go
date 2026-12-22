package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestRenderedSelectionBubbleDoesNotCoverNextBlockAfterScroll(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Heading\n\n**重点**\n\n```go\nfunc main() {}\n```\n\n" + strings.Repeat("More text.\n\n", 60))
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	if err := driver.SelectText(0, 2); err != nil {
		t.Fatal(err)
	}
	if !upgradeHasHit(driver, selectionFormatButtons.At(0)) {
		t.Fatal("fixture did not show the selection bubble")
	}
	state.previewScroll = previewTopInset + state.preview.blocks[1].top - 12
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	codeTop := state.previewRect.Y + previewTopInset - state.previewScroll + state.preview.blocks[2].top
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == selectionFormatButtons.At(0) && hit.Bounds.Y+hit.Bounds.Height > codeTop {
			t.Fatalf("selection bubble overlaps code block: button=%+v codeTop=%.1f", hit.Bounds, codeTop)
		}
	}
	if err := driver.Scroll(gfx.ScrollEvent{X: state.previewRect.X + 40, Y: state.previewRect.Y + 80, DeltaY: 500, Precise: true}); err != nil {
		t.Fatal(err)
	}
	if upgradeHasHit(driver, selectionFormatButtons.At(0)) {
		t.Fatal("selection bubble remains after its text scrolls offscreen")
	}
}

func TestRenderedSelectionBubbleRestoresFocusAfterScrollingBack(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Heading\n\n**重点**\n\n" + strings.Repeat("More text.\n\n", 60))
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	if err := driver.SelectText(0, 2); err != nil {
		t.Fatal(err)
	}
	if !upgradeHasHit(driver, selectionFormatButtons.At(0)) {
		t.Fatal("fixture did not show the selection bubble")
	}
	if err := driver.Scroll(gfx.ScrollEvent{X: state.previewRect.X + 40, Y: state.previewRect.Y + 80, DeltaY: 500, Precise: true}); err != nil {
		t.Fatal(err)
	}
	if upgradeHasHit(driver, selectionFormatButtons.At(0)) {
		t.Fatal("selection bubble remained while text was offscreen")
	}
	if err := driver.Scroll(gfx.ScrollEvent{X: state.previewRect.X + 40, Y: state.previewRect.Y + 80, DeltaY: -10000, Precise: true}); err != nil {
		t.Fatal(err)
	}
	if !upgradeHasHit(driver, selectionFormatButtons.At(0)) {
		t.Fatalf("selection bubble did not return with selected text: focus=%v selection=%+v scrollOwner=%v lastRichFocus=%v rect=%+v", driver.Snapshot().Focused, state.rich.input.Selection(), state.scrollFocus.Pending(), driver.Snapshot().Focused == richInputID, state.rich.rect)
	}
	if driver.Snapshot().Focused != richInputID {
		t.Fatalf("scroll return did not restore editor focus: %v", driver.Snapshot().Focused)
	}
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(state.session.Current().Text(), "**X**") {
		t.Fatalf("typing after scroll return did not replace the selection: %q", state.session.Current().Text())
	}
}

func TestRenderedEditableBlockRestoresFocusAfterScrollingBack(t *testing.T) {
	for _, test := range []struct {
		name, source, want string
		selectText         bool
	}{
		{name: "heading selection", source: "## Heading\n\n", want: "## X\n\n", selectText: true},
		{name: "task selection", source: "- [ ] Write a draft\n\n", want: "- [ ] X\n\n", selectText: true},
		{name: "paragraph caret", source: "Plain prose.\n\n", want: "Plain prose.X\n\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace(test.source + strings.Repeat("More text.\n\n", 60))
			if err := driver.Resize(1200, 780); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			if !state.rich.active || driver.Snapshot().Focused != richInputID {
				t.Fatalf("fixture did not focus rich editor: %v", driver.Snapshot().Focused)
			}
			if test.selectText {
				if err := driver.SelectText(0, state.rich.input.RuneCount()); err != nil {
					t.Fatal(err)
				}
			} else {
				state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
				state.invalidator.Invalidate()
				if err := driver.Pump(); err != nil {
					t.Fatal(err)
				}
			}
			wheel := gfx.ScrollEvent{X: state.previewRect.X + 40, Y: state.previewRect.Y + 80, DeltaY: 600, Precise: true}
			if err := driver.Scroll(wheel); err != nil {
				t.Fatal(err)
			}
			if driver.Snapshot().Focused == richInputID {
				t.Fatal("offscreen rich editor unexpectedly retained focus")
			}
			wheel.DeltaY = -10000
			if err := driver.Scroll(wheel); err != nil {
				t.Fatal(err)
			}
			if driver.Snapshot().Focused != richInputID {
				t.Fatalf("returning to rich editor did not restore focus: %v", driver.Snapshot().Focused)
			}
			if err := driver.Type("X"); err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(state.session.Current().Text(), test.want) {
				t.Fatalf("typing after scroll changed wrong source: %q", state.session.Current().Text())
			}
		})
	}
}

func TestRenderedSelectionBubbleDoesNotReturnAfterFocusLeaves(t *testing.T) {
	for _, target := range []string{"sidebar search", "sidebar blank", "settings"} {
		t.Run(target, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace("# Heading\n\n**重点**\n\n" + strings.Repeat("More text.\n\n", 60))
			if err := driver.Resize(1200, 780); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(1))
			if err := driver.SelectText(0, 2); err != nil {
				t.Fatal(err)
			}
			if err := driver.Scroll(gfx.ScrollEvent{X: state.previewRect.X + 40, Y: state.previewRect.Y + 80, DeltaY: 500, Precise: true}); err != nil {
				t.Fatal(err)
			}
			switch target {
			case "sidebar search":
				if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierAlt, 'f'); err != nil {
					t.Fatal(err)
				}
			case "sidebar blank":
				if err := driver.Click(state.tree.rect.X+10, state.tree.rect.Y+state.tree.rect.Height-10); err != nil {
					t.Fatal(err)
				}
			case "settings":
				clickID(t, driver, settingsToggleID)
				clickID(t, driver, settingsCloseID)
			}
			if err := driver.Scroll(gfx.ScrollEvent{X: state.previewRect.X + 40, Y: state.previewRect.Y + 80, DeltaY: -10000, Precise: true}); err != nil {
				t.Fatal(err)
			}
			if upgradeHasHit(driver, selectionFormatButtons.At(0)) {
				t.Fatal("selection bubble returned after focus moved elsewhere")
			}
			if driver.Snapshot().Focused == richInputID {
				t.Fatal("scroll return stole editor focus after another interaction")
			}
		})
	}
}

func TestRenderedScrollFocusOwnerClearsOnModeOrSelectionChange(t *testing.T) {
	for _, change := range []string{"mode switch", "cross-block selection"} {
		t.Run(change, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace("First paragraph.\n\nSecond paragraph.\n\n" + strings.Repeat("More text.\n\n", 60))
			if err := driver.Resize(1200, 780); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			if err := driver.Scroll(gfx.ScrollEvent{X: state.previewRect.X + 40, Y: state.previewRect.Y + 80, DeltaY: 600, Precise: true}); err != nil {
				t.Fatal(err)
			}
			if !state.scrollFocus.Pending() {
				t.Fatal("scroll did not retain its original editor owner")
			}
			switch change {
			case "mode switch":
				clickID(t, driver, editModeID)
				clickID(t, driver, renderedModeID)
			case "cross-block selection":
				if result := state.selectRendered(1); !result.Handled || !state.selection.active {
					t.Fatal("fixture did not enter a cross-block selection")
				}
				state.invalidator.Invalidate()
				if err := driver.Pump(); err != nil {
					t.Fatal(err)
				}
			}
			if state.scrollFocus.Pending() {
				t.Fatal("old scroll editor owner survived a context change")
			}
			if err := driver.Scroll(gfx.ScrollEvent{X: state.previewRect.X + 40, Y: state.previewRect.Y + 80, DeltaY: -10000, Precise: true}); err != nil {
				t.Fatal(err)
			}
			if driver.Snapshot().Focused == richInputID {
				t.Fatal("scroll return focused an editor after its context changed")
			}
		})
	}
}

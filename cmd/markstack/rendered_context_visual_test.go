package main

import (
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"

	"markstack/internal/keybindings"
)

func TestRenderedContextParagraphMenuShowsCurrentStyle(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("## Heading\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	openRenderedContextForTest(t, state, driver, richInputID)
	clickID(t, driver, renderedContextItems.At(renderedContextParagraph))

	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == renderedContextParagraphItems.At(2) {
			if !hit.Selected {
				t.Fatal("the active heading level has no selected indicator")
			}
			return
		}
	}
	t.Fatal("heading level is not visible in the submenu")
}

func TestRenderedContextMenuUsesCompactRowsAndShortcutHints(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Alpha beta\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	openRenderedContextForTest(t, state, driver, richInputID)

	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == renderedContextItems.At(renderedContextCopy) {
			if hit.Bounds.Height != 26 {
				t.Fatalf("context row height %v differs from MarkStack menus", hit.Bounds.Height)
			}
			if !hasText(driver, shortcutLabel("C")) {
				t.Fatal("Copy is missing its platform shortcut hint")
			}
			return
		}
	}
	t.Fatal("Copy is not visible in the context menu")
}

func TestRenderedContextMenuAlignsActionsWithFileMenu(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Alpha beta\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	openRenderedContextForTest(t, state, driver, richInputID)

	labels := map[string]bool{
		state.local("复制", "Copy"):       false,
		state.local("剪切", "Cut"):        false,
		state.local("粘贴", "Paste"):      false,
		state.local("全选", "Select All"): false,
	}
	for _, label := range driver.Snapshot().Labels {
		if _, wanted := labels[label.Value]; !wanted || label.Layer != 12 {
			continue
		}
		if label.FontSize != state.preferences.UISize(13) || label.Bounds.X < state.renderedContext.rootRect.X+28 {
			t.Fatalf("context action %q is unlike the file menu: size=%v x=%v menu=%+v", label.Value, label.FontSize, label.Bounds.X, state.renderedContext.rootRect)
		}
		labels[label.Value] = true
	}
	for label, found := range labels {
		if !found {
			t.Fatalf("context action %q not painted at menu density", label)
		}
	}
}

func TestRenderedContextMenuOmitsEmptySelectionActions(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Alpha beta\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	openRenderedContextForTest(t, state, driver, richInputID)

	visible := map[gfx.ID]bool{}
	for _, hit := range driver.Snapshot().Hits {
		visible[hit.ID] = true
	}
	if visible[renderedContextItems.At(renderedContextCopy)] || visible[renderedContextItems.At(renderedContextCut)] {
		t.Fatal("empty caret menu still leads with unusable Copy/Cut rows")
	}
	for _, action := range []int{renderedContextPaste, renderedContextSelectAll, renderedContextParagraph} {
		if !visible[renderedContextItems.At(action)] {
			t.Fatalf("caret menu lost relevant action %d", action)
		}
	}
}

func TestRenderedContextMenuShortcutFollowsCustomBinding(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Alpha beta\n")
	setShortcutForLabelTest(t, state, keybindings.FormatBold, keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 'k'})
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	openRenderedContextForTest(t, state, driver, richInputID)
	if label := state.preferences.Shortcuts.Label(keybindings.FormatBold); label == "" || !hasText(driver, label) {
		t.Fatalf("context menu did not display the custom Bold binding %q", label)
	}
}

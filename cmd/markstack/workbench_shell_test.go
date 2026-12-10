package main

import (
	"fmt"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/keymap"
)

func TestWorkbenchShellResponsiveEntryReachability(t *testing.T) {
	for _, size := range [][2]int{{740, 500}, {1200, 780}, {1600, 1000}} {
		for _, dark := range []bool{false, true} {
			for _, textSize := range []string{"small", "medium", "large"} {
				t.Run(fmt.Sprintf("%dx%d/dark=%t/%s", size[0], size[1], dark, textSize), func(t *testing.T) {
					state, driver := testDriver(t)
					state.dark, state.preferences.Dark = dark, dark
					state.preferences.UITextSize = textSize
					state.preferences.Labs.MCPServer = true
					if err := driver.Resize(size[0], size[1]); err != nil {
						t.Fatal(err)
					}
					for _, id := range []gfx.ID{fileMenuID, findDocumentID, settingsToggleID, outlineToggleID, aiChatToggleID, renderedModeID, editModeID, readModeID} {
						found := false
						for _, hit := range driver.Snapshot().Hits {
							if hit.ID == id {
								found = !hit.Disabled && hit.Label != "" && hit.Bounds.X >= 0 && hit.Bounds.Y >= 0 && hit.Bounds.X+hit.Bounds.Width <= float32(size[0]) && hit.Bounds.Y+hit.Bounds.Height <= topBarHeight
							}
						}
						if !found {
							t.Fatalf("titlebar control %v is unreachable", id)
						}
					}
					if err := driver.Chord(keymap.Primary, "p"); err != nil {
						t.Fatal(err)
					}
					if !m3HasHit(driver, paletteInputID) {
						t.Fatal("command palette cannot be opened from keyboard")
					}
					if err := driver.Key(gfx.KeyEscape, 0); err != nil {
						t.Fatal(err)
					}
					clickID(t, driver, settingsToggleID)
					for _, id := range []gfx.ID{settingsSearchID, settingsGeneralID, settingsWritingID, settingsShortcutsID, settingsImageHostID, settingsSyncID, settingsAIID, settingsMCPID, settingsLabsID, settingsAboutID, settingsCloseID} {
						found := false
						for _, hit := range driver.Snapshot().Hits {
							if hit.ID == id {
								found = !hit.Disabled && hit.Bounds.Y >= 0 && hit.Bounds.Y+hit.Bounds.Height <= float32(size[1])
							}
						}
						if !found {
							t.Fatalf("settings navigation %v is unreachable", id)
						}
					}
					assertAccessibleControlNames(t, driver, "settings")
					for _, problem := range headless.CheckLayout(driver.Snapshot()) {
						if problem.Kind == headless.LayoutOverlap || problem.Kind == headless.LayoutSpill {
							t.Fatalf("settings layout: %+v", problem)
						}
					}
				})
			}
		}
	}
}

func TestWorkbenchPaneChangesKeepDocumentIdentity(t *testing.T) {
	state, driver := testDriver(t)
	if err := driver.Resize(1600, 1000); err != nil {
		t.Fatal(err)
	}
	doc := state.session.Current()
	doc.Replace("# 原稿\r\n\r\n未经改写的 **段落**。\r\n")
	doc.Editor.Insert("下一句")
	doc.Editor.Undo()
	source, selection := doc.Text(), doc.Editor.Selection()
	dirty, undo, redo := doc.Dirty(), doc.Editor.CanUndo(), doc.Editor.CanRedo()
	generation := state.documentGeneration(doc)
	for _, id := range []gfx.ID{sidebarToggleID, sidebarToggleID, outlineToggleID, aiChatToggleID, aiChatToggleID} {
		clickID(t, driver, id)
	}
	for _, theme := range []string{"warm", "mist", "paper"} {
		state.preferences.ReadingTheme = theme
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	if state.session.Current() != doc || doc.Text() != source || doc.Editor.Selection() != selection || doc.Dirty() != dirty || doc.Editor.CanUndo() != undo || doc.Editor.CanRedo() != redo || state.documentGeneration(doc) != generation {
		t.Fatal("chrome or theme changes modified document identity, selection, or history")
	}
	doc.Editor.Redo()
	if doc.Text() != source+"下一句" {
		t.Fatalf("chrome changes damaged redo: %q", doc.Text())
	}
}

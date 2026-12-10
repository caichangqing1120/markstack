package main

import (
	"testing"

	"github.com/vivaui/viva/text"
)

func TestSelectionColorCommandsMatchEveryMenuCapability(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.preferences.Language = "en"
	state.session.Current().Replace("word\n")
	registry := commandRegistry{state: state}
	menus := menuBarController{state: state}
	check := func(enabled bool) {
		t.Helper()
		for _, id := range []commandID{cmdIDFormatForegroundColor, cmdIDFormatBackgroundColor, cmdIDFormatClearColors} {
			if registry.enabled(id) != enabled {
				t.Fatalf("command %s enabled=%v want=%v", id, registry.enabled(id), enabled)
			}
		}
		for index := 15; index < 18; index++ {
			found := false
			for _, item := range menus.inlineFormatMenuItems() {
				if item.option.ID == inlineFormatItems.At(index) {
					found = true
					if item.option.Disabled == enabled {
						t.Fatal("format dropdown disagreed with the actual selection capability")
					}
				}
			}
			if !found {
				t.Fatal("color command missing from format dropdown")
			}
		}
		for _, title := range []string{"Text color", "Background color", "Clear colors"} {
			item, ok := findRegistryNativeItem(menus.buildNativeMenus(), title)
			if !ok || item.Disabled == enabled {
				t.Fatalf("native command %q enabled differs: %+v", title, item)
			}
		}
	}
	check(false)
	state.session.Current().Editor.SetSelection(text.Range{Start: 0, End: 4})
	check(true)
	clickID(t, driver, renderedModeID)
	state.session.Current().Replace("```go\nword\n```\n")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	check(false)
}

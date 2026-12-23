package main

import (
	"reflect"
	"slices"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"markstack/internal/icons"
)

func TestPaletteKeepsCommandArtwork(t *testing.T) {
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	reg := state.cmdReg()
	for _, spec := range registeredCommandSpecs {
		if !spec.icon.HasContent() {
			continue
		}
		got := decoratedPaletteEntry(reg, spec.id)
		if !reflect.DeepEqual(got.icon, spec.icon) {
			t.Errorf("%s lost its menu icon in the command palette", spec.id)
		}
	}
}

func TestWorkbenchCommandsHaveDistinctIcons(t *testing.T) {
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	reg := state.cmdReg()
	for _, group := range [][]commandID{
		{cmdIDTableFormat, cmdIDTableRowDuplicate, cmdIDTableRowMoveUp, cmdIDTableRowMoveDown, cmdIDTableSortAsc, cmdIDTableSortDesc, cmdIDTableAppendSum, cmdIDTableAppendAvg},
		{cmdIDViewAIChat, cmdIDAIQuickPrompt, cmdIDMCPInsertResource, cmdIDFileTemplateNote},
		{cmdIDViewSidebar, cmdIDViewOutline, cmdIDViewSplit, cmdIDViewRendered, cmdIDViewSource, cmdIDViewRead},
		{cmdIDFileExportPDF, cmdIDFileExportDOCX, cmdIDFileExportHTML, cmdIDFileExportPNG, cmdIDFileExportShareCard},
		{cmdIDAppSettings, cmdIDAppSettingsImageHost, cmdIDAppSettingsSync, cmdIDAppLabs, cmdIDFileExportSettings},
	} {
		var artwork []gfx.Icon
		var labels []string
		for _, id := range group {
			entry := decoratedPaletteEntry(reg, id)
			if !entry.icon.HasContent() {
				t.Fatalf("%s has no icon", id)
			}
			artwork = append(artwork, entry.icon)
			labels = append(labels, string(id))
		}
		assertUniqueMenuIcons(t, "command palette", artwork, labels)
	}
}

func TestExportTilesFitIconAndTwoLabels(t *testing.T) {
	for _, tc := range []struct {
		width, height int
		zoom          int
		language      string
	}{
		{740, 500, 0, "zh-CN"},
		{740, 500, 18, "en"},
		{1200, 780, 18, "zh-CN"},
	} {
		state, driver := testDriver(t)
		state.preferences.UIZoom = tc.zoom
		state.preferences.Language = tc.language
		if err := driver.Resize(tc.width, tc.height); err != nil {
			t.Fatal(err)
		}
		clickID(t, driver, topExportMenuID)
		// Reserve the glyph, both lines at the user's text scale and vertical padding.
		needed := iconSizeMD + state.preferences.UISize(11.5+10) + 14
		var lastRight float32
		for _, id := range []gfx.ID{topExportPDFID, topExportDOCXID, topExportHTMLID} {
			hit, ok := findHitBounds(driver, id)
			if !ok || hit.Bounds.Height < needed || hit.Bounds.X < lastRight ||
				hit.Bounds.Right() > float32(tc.width) || hit.Bounds.Bottom() > float32(tc.height) {
				t.Errorf("window=%dx%d zoom=%d tile %q needs room for %.1f DIP, got %+v", tc.width, tc.height, tc.zoom, hit.Label, needed, hit.Bounds)
			}
			lastRight = hit.Bounds.Right()
		}
	}
}

func TestSettingsNavigationFitsLongLabelsAtLargeZoom(t *testing.T) {
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	state.preferences.Language = "en"
	state.preferences.UIZoom = 18
	state.preferences.Labs.MCPServer = true
	var canvas gfx.Canvas
	driver, err := app.NewDriver(newConfig(state), &canvas)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	if err := driver.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, settingsToggleID)
	hit, ok := findHitBounds(driver, settingsWritingID)
	if !ok {
		t.Fatal("missing writing settings")
	}
	labelW := canvas.TextWidthWeight(hit.Label, state.preferences.UISize(13), gfx.WeightSemibold)
	if available := hit.Bounds.Width - 48; available < min(labelW, 182) {
		t.Errorf("navigation leaves %.1f DIP for %q (%.1f DIP)", available, hit.Label, labelW)
	}
	for _, target := range []gfx.ID{settingsAIID, settingsMCPID, settingsWritingID} {
		before, ok := findHitBounds(driver, target)
		if !ok || before.Label == "" || before.Bounds.Height < 24 {
			t.Fatalf("missing or too small navigation hit: %+v", before)
		}
		clickID(t, driver, target)
		after, ok := findHitBounds(driver, target)
		if !ok || after.Bounds != before.Bounds || after.Label != before.Label {
			t.Fatalf("section selection moved or relabeled %q", before.Label)
		}
	}
}

func TestExportMenuClipsCustomRowsOnScroll(t *testing.T) {
	state, driver := testDriver(t)
	state.preferences.Language = "en"
	state.preferences.UIZoom = 18
	if err := driver.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, topExportMenuID)
	area := state.chrome.fileMenuRect
	if state.chrome.fileMenuScroll.MaxValue <= 0 {
		t.Fatal("expected a scrollable export menu")
	}
	check := func() {
		t.Helper()
		for _, id := range []gfx.ID{topExportPDFID, topExportDOCXID, topExportHTMLID,
			menuRichStyleClassicID, menuRichStyleBlueID, menuRichStyleEditorialID, menuRichStyleDarkID} {
			if hit, ok := findHitBounds(driver, id); ok && (hit.Bounds.Y < area.Y || hit.Bounds.Bottom() > area.Bottom()) {
				t.Errorf("%s escapes the menu: %+v outside %+v", hit.Label, hit.Bounds, area)
			}
		}
	}
	check()
	if err := driver.Scroll(gfx.ScrollEvent{X: area.X + 30, Y: area.Y + 100, DeltaY: 800}); err != nil {
		t.Fatal(err)
	}
	check()
	if _, ok := findHitBounds(driver, topExportSettingsID); !ok {
		t.Fatal("export settings unreachable after scrolling to the end")
	}
}

func TestWorkbenchMenuKeyboardOrder(t *testing.T) {
	for _, menu := range []struct {
		name     string
		button   gfx.ID
		controls []gfx.ID
	}{
		{"export", topExportMenuID, []gfx.ID{topExportPDFID, topExportDOCXID, topExportHTMLID, publicationOpenID, menuRichStyleClassicID, menuRichStyleBlueID, menuRichStyleEditorialID, menuRichStyleDarkID, topExportTOCID, topExportSettingsID}},
		{"file", fileMenuID, []gfx.ID{menuNewID, menuDailyNoteID, noteTemplateID, proposalTemplateID, openFileID}},
	} {
		t.Run(menu.name, func(t *testing.T) {
			state := newModel()
			t.Cleanup(state.shutdownBackground)
			var canvas gfx.Canvas
			driver, err := app.NewDriver(newConfig(state), &canvas)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(driver.Close)
			state.preferences.UIZoom = 18
			state.preferences.Language = "en"
			if err := driver.Resize(740, 500); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, menu.button)
			if !canvas.FocusVisible().IsZero() {
				t.Fatal("opening the menu with the pointer showed a keyboard focus ring")
			}
			scroll := &state.chrome.fileMenuScroll
			var seen []gfx.ID
			var enabled []gfx.ID
			for _, item := range scroll.Items {
				if !item.Disabled {
					enabled = append(enabled, item.ID)
				}
				if slices.Contains(menu.controls, item.ID) {
					seen = append(seen, item.ID)
				}
			}
			if !slices.Equal(seen, menu.controls) {
				t.Fatalf("wrong keyboard order: got %v, want %v", seen, menu.controls)
			}
			check := func(key gfx.Key, expected gfx.ID) {
				t.Helper()
				if err := driver.Key(key, 0); err != nil {
					t.Fatal(err)
				}
				if got := driver.Snapshot().Focused; got != expected {
					t.Fatalf("after key %v, focus=%v, want %v", key, got, expected)
				}
				if got := canvas.FocusVisible(); got != expected {
					t.Fatalf("after key %v, visible focus=%v, want %v", key, got, expected)
				}
				hit, ok := findHitBounds(driver, expected)
				if !ok || hit.Disabled || hit.Label == "" {
					t.Fatalf("focused item is missing or disabled: %+v", hit)
				}
				for _, item := range scroll.Items {
					if item.ID == expected && hit.Bounds.Height+0.1 < item.Height {
						t.Errorf("%s is partially hidden: %.2f of %.2f", hit.Label, hit.Bounds.Height, item.Height)
					}
				}
			}
			check(gfx.KeyHome, enabled[0])
			for _, next := range enabled[1:] {
				check(gfx.KeyDown, next)
			}
			check(gfx.KeyDown, enabled[0])
			check(gfx.KeyEnd, enabled[len(enabled)-1])
			for i := len(enabled) - 2; i >= 0; i-- {
				check(gfx.KeyUp, enabled[i])
			}
		})
	}
}

func TestExportSettingsIconMatchesItsDestination(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	clickID(t, driver, topExportMenuID)
	clickID(t, driver, topExportSettingsID)
	if !state.settingsOpen || state.settings.section != settingsWriting || !reflect.DeepEqual(state.cmdReg().mustSpec(cmdIDFileExportSettings).icon, icons.Writing) {
		t.Fatal("export settings must open Writing & Export and use the same pen nib as its sidebar entry")
	}
}

func TestContextAndPaletteSharePlainTextIcons(t *testing.T) {
	reg := commandRegistry{}
	for id, action := range map[commandID]int{
		cmdIDFormatCopyPlain:  renderedContextCopyPlain,
		cmdIDFormatPastePlain: renderedContextPastePlain,
	} {
		if !reflect.DeepEqual(reg.mustSpec(id).icon, renderedContextIcons[action]) {
			t.Errorf("plain text icon for %s differs across menus", id)
		}
	}
}

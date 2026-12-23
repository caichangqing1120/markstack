package main

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestSettingsNavigationExposesTabRolesAndSelectedState(t *testing.T) {
	state, driver := testDriver(t)
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, fileMenuID)
	clickID(t, driver, menuSettingsID)

	frame := driver.Snapshot()
	seen := map[gfx.ID]bool{}
	for _, hit := range frame.Hits {
		if hit.ID == settingsGeneralID || hit.ID == settingsWritingID || hit.ID == settingsLabsID {
			if hit.Role != gfx.RoleTab {
				t.Fatalf("settings navigation %v role=%v, want tab", hit.ID, hit.Role)
			}
			if hit.Value != hit.Label {
				t.Fatalf("settings navigation %q value=%q, want label value", hit.Label, hit.Value)
			}
			seen[hit.ID] = hit.Selected
		}
	}
	if selected, ok := seen[settingsGeneralID]; !ok || !selected {
		t.Fatalf("active General tab missing selected state: %+v", seen)
	}
	if selected, ok := seen[settingsWritingID]; !ok || selected {
		t.Fatalf("inactive Writing tab has wrong selected state: %+v", seen)
	}
	if state.settings.section != settingsGeneral {
		t.Fatalf("settings opened on %v, want General", state.settings.section)
	}
}

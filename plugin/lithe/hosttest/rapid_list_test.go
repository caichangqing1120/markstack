//go:build markstackintegration && vivahead

package workbench

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestMarkStackRapidListInput(t *testing.T) {
	for _, tc := range []struct {
		name, src, typed, want string
		at                     int
	}{
		{"end", "- 1123", "esa", "- 1123\n- esa", 4},
		{"middle", "- 中文", "😀试", "- 中\n- 😀试文", 1},
		{"new item", "- 1123\n- ", "esa\n下一项", "- 1123\n- esa\n- 下一项", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, d, _ := openMarkStack(t, tc.src, "light", "en")
			h.app.settings.DisableAutoSave = true
			field := "Edit 1"
			if tc.at == 0 {
				field = "Edit 2"
			}
			markStackEditField(t, h, field)
			if err := h.driver.SelectText(tc.at, tc.at); err != nil {
				t.Fatal(err)
			}
			// Type directly after Return without waiting for the host's response.
			if tc.at > 0 {
				if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
					t.Fatal(err)
				}
			}
			if err := h.driver.Type(tc.typed); err != nil {
				t.Fatal(err)
			}
			h.await("list after immediate typing", func() bool {
				return d.view.TextSnapshot().String() == tc.want && h.shows("Modified") && h.controlNamed("Edit paragraph")
			})
			h.clickLabeled("Save")
			h.await("save list", func() bool { return h.shows("Saved") && readText(t, d.path) == tc.want })
		})
	}
}

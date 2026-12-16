package main

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestSettingsDismissesSourceDrawerAndProtectsDraft(t *testing.T) {
	for _, tc := range []string{"image", "draft", "preedit"} {
		t.Run(tc, func(t *testing.T) {
			path, source := inlineImageFixture(t)
			s, d := testDriver(t)
			s.openFile(path)
			clickID(t, d, renderedModeID)
			clickID(t, d, renderedRows.At(1))
			if s.sourceLocation == nil || !m3HasHit(d, sourceLocationCloseID) {
				t.Fatal("missing drawer")
			}
			switch tc {
			case "draft":
				setEditorAllText(s.sourceLocation.editor, "未应用的修改")
			case "preedit":
				clickID(t, d, blockDrawerInputID)
				if err := d.Compose("pin"); err != nil {
					t.Fatal(err)
				}
			}
			clickID(t, d, settingsToggleID)
			if err := d.Pump(); err != nil {
				t.Fatal(err)
			}
			if !s.settingsOpen || m3HasHit(d, sourceLocationApplyID) || m3HasHit(d, blockDrawerInputID) || hasText(d, "原位局部源码抽屉") {
				t.Fatal("drawer leaked onto settings page")
			}
			if tc == "image" && s.sourceLocation != nil {
				t.Fatal("unmodified drawer was not dismissed")
			}
			if err := d.Key(gfx.KeyEscape, 0); err != nil {
				t.Fatal(err)
			}
			if s.settingsOpen {
				t.Fatal("did not leave settings")
			}
			if tc == "draft" && (s.sourceLocation == nil || s.sourceLocation.editor.String() != "未应用的修改") {
				t.Fatal("lost unapplied draft")
			}
			if tc == "preedit" && s.sourceLocation == nil {
				t.Fatal("lost drawer during composition")
			}
			if s.session.Current().Text() != source || s.session.Current().Dirty() {
				t.Fatal("settings changed the original")
			}
		})
	}
}

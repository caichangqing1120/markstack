package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"

	"markstack/cmd/markstack/vivaapp"
)

func TestUnwrapKeepsNeighboringParagraphsAndOriginalBytes(t *testing.T) {
	for _, tc := range []struct {
		name, prefix string
		row, caret   int
		cross        bool
		key          gfx.Key
	}{
		{"first", "", 0, 5, false, gfx.KeyDelete},
		{"second", "首段\n\n", 1, 5, false, gfx.KeyDelete},
		{"after-exit", "首段\n\n", 1, 5, true, gfx.KeyBackspace},
		{"far-block", strings.Repeat("前置内容🙂", 24) + "\n\n", 1, 5, false, gfx.KeyDelete},
		{"opening", "短\n\n", 1, 3, false, gfx.KeyDelete},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := tc.prefix + "前文 **粗体** 后文\n\n尾部 **保持**\n"
			state, driver, filename, original := renderedSourceCollisionFixture(t, source, false, 1000)
			clickID(t, driver, renderedRows.At(tc.row))
			if !state.rich.active || state.rich.block.Visible != "前文 粗体 后文" {
				t.Fatalf("target did not activate %q", state.rich.block.Visible)
			}
			if err := driver.SelectText(tc.caret, tc.caret); err != nil {
				t.Fatal(err)
			}
			if tc.cross {
				if err := driver.Key(gfx.KeyRight, 0); err != nil {
					t.Fatal(err)
				}
			}
			if err := driver.Key(tc.key, 0); err != nil {
				t.Fatal(err)
			}
			want := bytes.Replace(original, []byte("**粗体**"), []byte("粗体"), 1)
			if got := state.session.Current().Text(); got != string(want[3:]) {
				t.Fatalf("source %q want %q", got, string(want[3:]))
			}
			if sel := state.rich.input.Selection(); sel.Start != tc.caret || sel.End != tc.caret {
				t.Fatalf("caret moved %+v", sel)
			}
			expectRenderedCollisionSave(t, state, driver, filename, want)
			m1Shortcut(t, driver, primaryModifier(), 'z')
			expectRenderedCollisionSave(t, state, driver, filename, original)
			m1Shortcut(t, driver, primaryModifier()|gfx.ModifierShift, 'z')
			expectRenderedCollisionSave(t, state, driver, filename, want)
		})
	}
}

func TestOrdinaryDeleteDoesNotBuildDocumentMarkerCache(t *testing.T) {
	state, driver := liveTestDriver(t, strings.Repeat("导言 ", 40)+"\n\n普通段落文本\n\n尾注\n")
	clickID(t, driver, renderedRows.At(1))
	if !state.rich.active || state.rich.block.Visible != "普通段落文本" {
		t.Fatalf("target did not activate %q", state.rich.block.Visible)
	}
	if err := driver.SelectText(2, 2); err != nil {
		t.Fatal(err)
	}
	ctrl := activeSurfaceController{state: state}
	for _, cmd := range []vivaapp.TextCommand{vivaapp.TextDeleteBackward, vivaapp.TextDeleteForward} {
		state.rich.markerCache = renderedMarkerCache{}
		if _, handled := ctrl.unwrapRenderedInline(vivaapp.TextEvent{Kind: vivaapp.TextCommandEvent, Command: cmd}); handled {
			t.Fatal("claimed a plain edit as an unwrap")
		}
		if state.rich.markerCache.locator != nil {
			t.Fatalf("%v built a whole-document locator for a plain edit", cmd)
		}
	}
}

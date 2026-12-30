//go:build vivahead

package main

import (
	"github.com/vivaui/viva/gfx"
	"markstack/cmd/markstack/structureview"
	"testing"
)

func TestDocumentMapLabsControlAndOutline(t *testing.T) {
	s, hs, d, _ := openV05HeadlessSession(t, 1320, 830)
	s.preferences.Language = "zh-CN"
	s.panes.Outline = true
	s.panes.Sidebar = false
	s.session.Current().ResetCleanContent("采写.md", mapArticle)
	s.resetDocumentView()
	s.mode = renderedMode
	visible := func(want bool) {
		t.Helper()
		if menuContainsTitle(s.menuCtrl().buildNativeMenus(), "文档结构图") != want || paletteContainsTitle(s.paletteCtrl().commands(), "文档结构图") != want {
			t.Fatalf("native menu or palette visibility wanted %v", want)
		}
	}
	visible(false)
	s.openSettingsSection(settingsLabs)
	assertV05LayoutClean(t, hs, d, s, "document-map-setting")
	clickID(t, d, labDocumentMapToggleID)
	if !s.preferences.Labs.DocumentMap {
		t.Fatal("could not enable experiment")
	}
	s.settingsOpen = false
	s.panes.Outline = true
	s.panes.OutlineInSidebar = false
	referenceFrame(t, d, 1320, 830)
	visible(true)
	clickID(t, d, renderedRows.At(1))
	if err := d.Type("新"); err != nil {
		t.Fatal(err)
	}
	referenceFrame(t, d, 1320, 830)
	a, b := hitBounds(t, d, outlineMapID), hitBounds(t, d, outlineRecentID)
	if a.X < b.Right() && a.Right() > b.X && a.Y < b.Bottom() && a.Bottom() > b.Y {
		t.Errorf("map overlaps recent edits %+v %+v", a, b)
	}
	clickID(t, d, outlineMapID)
	if err := hs.Rest(); err != nil {
		t.Fatal(err)
	}
	if s.panels.refPane.chart == nil {
		t.Fatal("map not opened from outline")
	}
	hitBounds(t, d, mapControls.At(structureview.CloseButton))
	if err := d.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	clickID(t, d, outlineMapID)
	if err := hs.Rest(); err != nil {
		t.Fatal(err)
	}
	if s.panels.refPane.chart != nil {
		t.Fatal("map did not close from outline toggle")
	}
}

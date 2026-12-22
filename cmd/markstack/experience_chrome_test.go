package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"markstack/internal/markdownedit"
	"markstack/internal/workspace"
)

func TestExperienceChromePalette(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	dir := canonicalTestDir(t)
	title := "项目 Roadmap.md"
	a, b := filepath.Join(dir, "周报", title), filepath.Join(dir, "月报", title)
	if err := os.MkdirAll(filepath.Dir(a), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a, []byte("X"), 0600); err != nil {
		t.Fatal(err)
	}
	if !s.openFile(a) {
		t.Fatal(s.message)
	}
	s.session.Root = dir
	alias := filepath.Dir(a) + string(filepath.Separator) + "." + string(filepath.Separator) + title
	s.session.Nodes = []workspace.Node{{Name: title, Path: a}, {Name: title, Path: alias}, {Name: title, Path: b}}
	s.persistence.recents.Files = []string{a}
	s.paletteCtrl().open(true, gfx.ID{})
	s.palette.query.Insert("项目Rdm")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if len(s.palette.results) != 2 {
		t.Fatalf("duplicate or conflated same-name paths %v", s.palette.results)
	}
	if !hasText(d, "周报") || !hasText(d, "月报") {
		t.Fatal("duplicate names lack distinguishing path")
	}
	_, pal := s.look()
	high := 0
	for _, item := range d.Snapshot().Primitives {
		if item.Color == pal.accent.WithAlpha(.16) {
			high++
		}
	}
	if high < 2 {
		t.Fatal("missing matched characters")
	}
}

func TestExperienceChromeFrequentPaletteOnly(t *testing.T) {
	s, _ := testDriver(t)
	defer s.shutdownBackground()
	before := s.menuCtrl().buildFileMenuEntries()
	r := s.cmdReg()
	for range 2 {
		r.executeFromMenu(cmdIDViewSidebar)
	}
	cmd := decoratedPaletteEntry(r, cmdIDViewSidebar)
	list := s.paletteCtrl().entriesForMode(paletteModeDefault)
	if list[0].en != cmd.en {
		t.Fatalf("frequent menu action %q missing from the front of the palette: %q", cmd.en, list[0].en)
	}
	count := 0
	for _, e := range list {
		if e.en == cmd.en {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("command listed %d times", count)
	}
	after := s.menuCtrl().buildFileMenuEntries()
	for i, e := range before {
		if e.option.ID != after[i].option.ID {
			t.Fatalf("file menu moved item %d", i)
		}
	}
}

func TestExperienceChromeTitle(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.session.Current().Title = strings.Repeat("很长", 25) + "标题末尾.md"
	s.panes.Sidebar = false
	if err := d.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	r := s.tree.singleDocTitleRect
	if r.Width == 0 || d.PressAt(r.X+4, r.Y+4) != app.PressMove {
		t.Fatalf("title drag area lost %+v", r)
	}
	if err := d.Move(r.X+4, r.Y+4); err != nil {
		t.Fatal(err)
	}
	if err := d.Advance(650 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if !hasText(d, "标题末尾") {
		t.Fatal("missing long-title hint")
	}
	if err := d.Move(200, 400); err != nil {
		t.Fatal(err)
	}
	if hasText(d, "标题末尾") {
		t.Fatal("hint remained after pointer left")
	}
}

func TestExperienceChromeTable(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	const source = "| First | Second | Third |\n| --- | --- | --- |\n| one | two | three |\n| four | five | six |\n"
	s.session.Current().Replace(source)
	if err := d.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	clickID(t, d, renderedModeID)
	hit := tableControlHit(t, d.Snapshot().Hits, renderedTableCells.At(4))
	if err := d.Move(hit.Bounds.X+4, hit.Bounds.Y+4); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(hit.Hint, "2") {
		t.Fatalf("no row or column context %q", hit.Hint)
	}
	clickID(t, d, renderedTableCells.At(4))
	row := tableActions.At(int(markdownedit.RowBelow))
	r := tableControlHit(t, d.Snapshot().Hits, row).Bounds
	if err := d.Move(r.X+4, r.Y+4); err != nil {
		t.Fatal(err)
	}
	_, pal := s.look()
	found := false
	for _, p := range d.Snapshot().Primitives {
		if p.Bounds.Width > 150 && p.Bounds.Height == 2 && p.Color == pal.accent {
			found = true
		}
	}
	if !found {
		t.Fatal("missing row insertion guide")
	}
	clickID(t, d, row)
	if s.session.Current().Text() == source || !hasText(d, "已插入一行") {
		t.Fatal("missing insert confirmation")
	}
}

func TestExperienceChromeImageToolbar(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	dir := canonicalTestDir(t)
	path := filepath.Join(dir, "图片.md")
	src := "![first](one.png)\n\n![second](two.png)\n"
	if err := os.WriteFile(path, []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"one.png", "two.png"} {
		if err := os.WriteFile(filepath.Join(dir, name), imagePNG(t, 220, 90), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if !s.openFile(path) {
		t.Fatal(s.message)
	}
	if err := d.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	clickID(t, d, renderedModeID)
	target := tableControlHit(t, d.Snapshot().Hits, previewImages.At(1)).Bounds
	if err := d.Move(target.X+4, target.Y+4); err != nil {
		t.Fatal(err)
	}
	if _, ok := findHitBounds(d, imageToolbarButtons.At(9)); !ok {
		t.Fatal("image toolbar lacks attachment management")
	}
	clickID(t, d, imageToolbarButtons.At(9))
	if a := s.media.manager.documentAssets; a == nil || a.index != 1 || a.refs[a.index].Destination != "two.png" || s.session.Current().Text() != src {
		t.Fatal("image manager lost the selected reference")
	}
}

func TestExperienceChromeStatusPopover(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.session.Current().Replace("# 标题一\n\n## 标题二\n\n正文\n")
	if err := d.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	for _, id := range []gfx.ID{statusStatsID, statusTOCToggleID} {
		clickID(t, d, id)
		hit := tableControlHit(t, d.Snapshot().Hits, id)
		if !hit.Expanded || !hit.Selected {
			t.Fatalf("status trigger lacks expanded state: %+v", hit)
		}
		if err := d.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		if s.chrome.statsOpen || s.chrome.inPaperTOCPopover {
			t.Fatal("popover survived escape")
		}
	}
}

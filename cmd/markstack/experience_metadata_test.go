package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestExperienceMetadataSummaryAndRestore(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	const src = "---\ntitle: 初稿\ntags: [写作, 计划]\npublished: false\n---\n\n正文\n"
	s.session.Current().Replace(src)
	if err := d.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []gfx.ID{readModeID, renderedModeID, splitModeID} {
		clickID(t, d, mode)
		if len(s.preview.blocks) < 2 || s.preview.blocks[0].height > 42 {
			t.Fatalf("properties are not summarized in mode %v: %+v", s.mode, s.preview.blocks[0].height)
		}
		find := func(zh, en string) gfx.ID {
			t.Helper()
			for _, hit := range d.Snapshot().Hits {
				if hit.Label == s.local(zh, en) {
					return hit.ID
				}
			}
			t.Fatalf("action %q missing in mode %v", en, s.mode)
			return gfx.ID{}
		}
		clickID(t, d, find("展开文档属性", "Expand document properties"))
		if s.preview.blocks[0].height <= 42 {
			t.Fatal("no expanded rows")
		}
		clickID(t, d, find("隐藏文档属性", "Hide document properties"))
		if s.preview.blocks[0].height > 0 {
			t.Fatal("hidden properties reserve height")
		}
		clickID(t, d, find("显示文档属性", "Show document properties"))
		if s.preview.blocks[0].height < 25 || s.preview.blocks[0].height > 42 {
			t.Fatalf("summary not restored: mode=%d height=%f setting=%d", s.mode, s.preview.blocks[0].height, s.cards.metadata[s.session.Current().ID])
		}
		if s.session.Current().Text() != src {
			t.Fatal("changed document on visibility switch")
		}
	}
}

func TestExperienceMetadataReadModeGuards(t *testing.T) {
	s, driver := testDriver(t)
	defer s.shutdownBackground()
	const source = "---\ntitle: 草稿\npublished: false\n---\n\n正文\n"
	doc := s.session.Current()
	doc.ResetCleanContent("文章.md", source)
	s.resetDocumentView()
	clickID(t, driver, readModeID)
	for _, mode := range []string{"collapsed", "expanded"} {
		if mode == "expanded" {
			clickID(t, driver, propertyExpandID)
		}
		if m3HasHit(driver, propertySidebarID) || !m3HasHit(driver, frontmatterBoolIDs.At(1)) {
			t.Errorf("unexpected read mode property controls: %s", mode)
		}
	}
	openPropertySidebar(s)
	if doc.Dirty() || doc.Text() != source || propertySidebar(s) != nil {
		t.Fatal("read mode allowed property edit")
	}
	clickID(t, driver, renderedModeID)
	openPropertySidebar(s)
	loc := propertySidebar(s)
	if loc == nil {
		t.Fatal("missing sidebar")
	}
	loc.editor.Insert("新")
	s.mode = readMode
	if s.applyBlockSourceDrawer() || !loc.hasDraft() || doc.Dirty() {
		t.Fatal("locked document applied pending draft")
	}
}

func TestExperienceMetadataSidebarDraft(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	path := filepath.Join(t.TempDir(), "属性.md")
	const source = "---\r\ntitle: 初稿\r\ntags: [保留, 原文]\npublished: false\r\n---\r\n\r\n正文\n"
	if err := os.WriteFile(path, []byte("\ufeff"+source), 0600); err != nil {
		t.Fatal(err)
	}
	if !s.openFile(path) {
		t.Fatal(s.message)
	}
	if err := d.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	clickID(t, d, renderedModeID)
	doc := s.session.Current()
	var side gfx.ID
	for _, hit := range d.Snapshot().Hits {
		if hit.Label == s.local("在侧栏编辑文档属性", "Edit document properties in sidebar") {
			side = hit.ID
		}
	}
	if side.IsZero() {
		t.Fatal("missing sidebar editing")
	}
	clickID(t, d, side)
	if s.sourceLocation == nil || !m3HasHit(d, blockDrawerInputID) || s.sourceLocation.rect.X < 300 {
		t.Fatal("missing sidebar editor")
	}
	clickID(t, d, blockDrawerInputID)
	m12Select(t, d, 7, 9)
	if err := d.Compose("预编辑"); err != nil {
		t.Fatal(err)
	}
	if s.applyBlockSourceDrawer() || doc.Text() != source {
		t.Fatal("preedit applied")
	}
	if err := d.Type("新稿"); err != nil {
		t.Fatal(err)
	}
	if !s.sourceLocation.hasDraft() || doc.Text() != source {
		t.Fatal("unexpected premature mutation")
	}
	parent, _ := testDriver(t)
	defer parent.shutdownBackground()
	parent.runtime.detachedWindows = []detachedWindowEntry{{state: s}}
	quit := false
	parent.requestClose(func() { quit = true })
	if quit || !s.sourceLocation.hasDraft() {
		t.Fatal("parent ignored its detached window's properties draft")
	}
	clickID(t, d, sourceLocationCloseID)
	if s.sourceLocation == nil || !s.sourceLocation.hasDraft() {
		t.Fatal("close discarded draft")
	}
	closed := false
	s.requestClose(func() { closed = true })
	if closed || s.sourceLocation == nil || !s.sourceLocation.hasDraft() {
		t.Fatal("window close discarded metadata")
	}
	clickID(t, d, sourceLocationApplyID)
	want := strings.Replace(source, "初稿", "新稿", 1)
	if doc.Text() != want {
		t.Fatalf("metadata edit %q, want %q", doc.Text(), want)
	}
	if err := s.session.Save(s.session.Active, ""); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "\ufeff"+want {
		t.Fatalf("changed unedited bytes %q (%v)", data, err)
	}
	m12Chord(t, d, primaryModifier(), 'z')
	if doc.Text() != source {
		t.Fatalf("undo failed: %q", doc.Text())
	}
}

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
)

func TestExperienceRecentsPreview(t *testing.T) {
	dir := canonicalTestDir(t)
	name := filepath.Join(dir, "中文.md")
	source := "---\ntitle: SecretMetadata\n---\n\n# 读到这里\n\n" + strings.Repeat("真实内容", 2200) + "越界内容"
	if err := os.WriteFile(name, []byte("\ufeff"+source), 0600); err != nil {
		t.Fatal(err)
	}
	when := time.Date(2020, time.August, 11, 15, 34, 0, 0, time.Local)
	if err := os.Chtimes(name, when, when); err != nil {
		t.Fatal(err)
	}
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.persistence.recents.AddFile(name)
	s.openRecentPanel()
	if err := d.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50 && !hasText(d, "读到这里"); i++ {
		if err := d.Pump(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
	if !hasText(d, "读到这里") || !hasText(d, "2020-08-11") || hasText(d, "SecretMetadata") || hasText(d, "越界内容") {
		t.Fatal("missing bounded recent file text or date")
	}
	clickID(t, d, recentRowRemoveIDs.At(0))
	if hasText(d, "读到这里") || hasText(d, "2020-08-11") || len(s.persistence.recents.Files) > 0 {
		t.Fatal("removed recent file or snippet retained")
	}
}

func TestExperienceRecentsWorkspaceHeaderAndDrop(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	root := canonicalTestDir(t)
	m5OpenWorkspace(t, d, root)
	if err := d.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	hit, ok := findHitBounds(d, rootSelectID)
	if !ok {
		t.Fatal("missing header")
	}
	if err := d.Move(hit.Bounds.X+8, hit.Bounds.Y+8); err != nil {
		t.Fatal(err)
	}
	var closeID gfx.ID
	for _, h := range d.Snapshot().Hits {
		if h.Label == s.local("关闭工作区", "Close Workspace") {
			closeID = h.ID
		}
	}
	if closeID.IsZero() {
		t.Fatal("no close button on header hover")
	}
	draft := s.session.Current()
	draft.Replace("保留草稿")
	clickID(t, d, closeID)
	if s.session.Root != "" || s.session.Current() != draft || draft.Text() != "保留草稿" || !draft.Dirty() {
		t.Fatal("closing workspace altered draft")
	}
	r := s.tree.rect
	if handled, err := d.Drop(gfx.FileDropEvent{Phase: gfx.FileDropOver, X: r.X + 12, Y: r.Y + 18}); err != nil || !handled || !hasText(d, "拖入") {
		t.Fatalf("empty sidebar did not indicate drop target %v %v", handled, err)
	}
	doc := filepath.Join(root, "新文件.md")
	if err := os.WriteFile(doc, []byte("拖入成功"), 0600); err != nil {
		t.Fatal(err)
	}
	if accepted, err := dropAt(d, r.X+12, r.Y+18, doc); err != nil || !accepted || s.session.Current().Text() != "拖入成功" || draft.Text() != "保留草稿" {
		t.Fatalf("drop %v %v", accepted, err)
	}
}

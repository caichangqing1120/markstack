package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func referenceFrame(t *testing.T, d *app.Driver, w, h int) {
	t.Helper()
	if err := d.Resize(w, h); err != nil {
		t.Fatal(err)
	}
}

func referenceChapters() string {
	var s strings.Builder
	for i := 1; i <= 80; i++ {
		fmt.Fprintf(&s, "## 第 %d 题\n\n题干与说明 %d，文本。\n\n", i, i)
	}
	return s.String()
}

func TestReferenceUnnamedDraftUsesIdentityAndLiveText(t *testing.T) {
	s, d := testDriver(t)
	a := s.session.Current()
	a.Replace("未保存的问题")
	s.pinCurrentToReferencePane()
	a.Replace("未保存的问题＋修改")
	b := s.session.NewDocument()
	b.Title = a.Title
	b.Replace("另一个草稿")
	s.resetDocumentView()
	referenceFrame(t, d, 1280, 760)
	rp := &s.panels.refPane
	if !rp.open || rp.Source != a.CommittedText() {
		t.Fatalf("pinned content=%q, current=%q", rp.Source, b.Text())
	}
	s.pinCurrentToReferencePane()
	referenceFrame(t, d, 1280, 761)
	if !rp.open || rp.Source != b.Text() {
		t.Fatal("equal draft names collapsed different documents")
	}
	s.pinCurrentToReferencePane()
	if rp.open {
		t.Fatal("pinning the same draft twice should close")
	}
}

func TestReferenceRememberReadingPosition(t *testing.T) {
	s, d := testDriver(t)
	doc := s.session.Current()
	doc.Replace(referenceChapters())
	s.mode = readMode
	referenceFrame(t, d, 1300, 700)
	s.previewScroll = 930
	referenceFrame(t, d, 1300, 702)
	s.pinCurrentToReferencePane()
	referenceFrame(t, d, 1300, 704)
	rp := &s.panels.refPane
	if rp.scroll < 550 || rp.scroll > 1300 {
		t.Fatalf("opened at %.1f, expected same paragraphs as main", rp.scroll)
	}
	rp.scroll = 1744
	s.closeReferencePane()
	s.pinCurrentToReferencePane()
	referenceFrame(t, d, 1300, 706)
	if absDiff := rp.scroll - 1744; absDiff < -2 || absDiff > 2 {
		t.Fatalf("reopened at %.1f", rp.scroll)
	}
	old := rp.scroll
	doc.Replace(strings.Repeat("新段落\n\n", 20) + doc.Text())
	referenceFrame(t, d, 1300, 708)
	if rp.scroll < old+300 {
		t.Fatalf("pinned paragraph did not follow change: %.1f -> %.1f", old, rp.scroll)
	}
}

func TestReferenceOtherFileDoesNotStealTabOrWrite(t *testing.T) {
	s, d := testDriver(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "解析.md")
	original := "\xef\xbb\xbf# 参考答案\r\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	a := s.session.Current()
	a.Replace("我的答案")
	if !s.openPathInReferencePane(path) {
		t.Fatal("open reference")
	}
	referenceFrame(t, d, 1280, 760)
	rp := &s.panels.refPane
	if rp.Source != "# 参考答案\r\n" || s.session.Current() != a || !a.Dirty() {
		t.Fatalf("wrong source %q or tab changed", rp.Source)
	}
	if s.openPathInReferencePane(filepath.Join(dir, "missing.md")) || rp.Source != "# 参考答案\r\n" {
		t.Fatal("failed open replaced the reference")
	}
	disk, err := os.ReadFile(path)
	if err != nil || string(disk) != original {
		t.Fatal("reference changed disk")
	}
}

func TestReferenceReopenRevalidatesFile(t *testing.T) {
	s, d := testDriver(t)
	path := filepath.Join(t.TempDir(), "参考资料.md")
	if err := os.WriteFile(path, []byte("旧解答"), 0600); err != nil {
		t.Fatal(err)
	}
	if !s.openPathInReferencePane(path) {
		t.Fatal(s.message)
	}
	referenceFrame(t, d, 1280, 760)
	s.closeReferencePane()
	if err := os.WriteFile(path, []byte("新的解答"), 0600); err != nil {
		t.Fatal(err)
	}
	s.toggleReferencePane()
	referenceFrame(t, d, 1280, 762)
	if rp := &s.panels.refPane; !rp.open || rp.Source != "新的解答" {
		t.Fatalf("stale passive preview: %q", rp.Source)
	}
}

func TestReferenceCloseDocumentDropsHiddenDraft(t *testing.T) {
	s, d := testDriver(t)
	a := s.session.Current()
	s.pinCurrentToReferencePane()
	referenceFrame(t, d, 1280, 740)
	s.closeReferencePane()
	s.session.NewDocument()
	if !s.session.RequestClose(0) {
		t.Fatal("fixture close")
	}
	s.resetDocumentView()
	if s.panels.refPane.Document == a {
		t.Fatal("kept a closed document")
	}
}

func TestReferenceImageUsesItsOwnDirectory(t *testing.T) {
	s, d := testDriver(t)
	dir := t.TempDir()
	writeTinyBadgePNG(t, filepath.Join(dir, "assets", "preview.png"))
	path := filepath.Join(dir, "notes.md")
	if err := os.WriteFile(path, []byte("# 例题\n\n![函数图像](assets/preview.png)\n\n图中 ![函数](assets/preview.png) 有两个交点。"), 0600); err != nil {
		t.Fatal(err)
	}
	cur := s.session.Current()
	cur.Replace("# 主文档\n\n保持在此处。")
	if !s.openPathInReferencePane(path) {
		t.Fatal(s.message)
	}
	rp := &s.panels.refPane
	for i := 0; i < 80; i++ {
		referenceFrame(t, d, 1250, 740)
		if len(rp.preview.blocks) >= 3 && rp.preview.blocks[1].image.Width > 0 && len(rp.preview.blocks[2].inline) > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if len(rp.preview.blocks) < 3 || rp.preview.blocks[1].image.Width <= 0 || len(rp.preview.blocks[2].inline) == 0 {
		t.Fatal("reference image or mixed paragraph missing")
	}
	if len(rp.preview.imageActions) != 0 {
		t.Fatalf("reference registered %d primary image handlers", len(rp.preview.imageActions))
	}
	if s.session.Current() != cur || len(s.media.markdownBlocks) > 0 {
		t.Fatal("reference changed primary image state")
	}
}

func TestReferenceClosedWhileEditingKeepsLastDraftProtection(t *testing.T) {
	s, d := testDriver(t)
	doc := s.session.Current()
	doc.Replace("保留我的未保存答案")
	s.pinCurrentToReferencePane()
	referenceFrame(t, d, 1200, 710)
	s.closeReferencePane()
	if s.session.Pending() != nil || !doc.Dirty() || s.session.Current() != doc {
		t.Fatal("closing reference affected draft")
	}
	if s.session.RequestClose(s.session.Active) || s.session.Pending() == nil || s.session.Pending().Document != doc {
		t.Fatal("last editor lost save protection")
	}
}

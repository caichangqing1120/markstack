package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/vivaui/viva/gfx"
	"markstack/internal/exporthtml"
	"markstack/internal/imagehost"
	"markstack/internal/publication"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func TestPublicationNavigatesPastListsAndMetadata(t *testing.T) {
	state, _ := testDriver(t)
	defer state.shutdownBackground()
	for _, prefix := range []string{"---\ntitle: Report\n---\n\n", "- One\n- Two\n- Three\n\n", "Prelude[^1]\n\n[^1]: Footnote\n\n"} {
		source := prefix + "Unique paragraph after list.\n"
		state.session.Current().Replace(source)
		r, err := newPublicationRequest(state, defaultPublicationSettings(state.preferences), false)
		if err != nil {
			t.Fatal(err)
		}
		out, err := r.render(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, pg := range out.proof.Pages {
			for _, item := range pg {
				if !strings.Contains(item.Text, "Unique paragraph") {
					continue
				}
				found = true
				if item.Block <= 0 || item.Block > len(out.starts) || out.starts[item.Block-1] != strings.Index(source, "Unique paragraph") {
					t.Errorf("source %q block=%d offsets=%v", source, item.Block, out.starts)
				}
			}
		}
		if !found {
			t.Fatalf("paragraph missing for %q", prefix)
		}
	}
}

func TestPublicationPDFSourceAfterCachedImage(t *testing.T) {
	s, driver := testDriver(t)
	defer s.shutdownBackground()
	s.mode = editMode
	const source = "---\r\ntitle: Draft\r\n---\r\n\r\n![图](https://example.org/preview.png)\r\n\r\n正文定位。\r\n"
	doc := s.session.Current()
	doc.Replace(source)
	p := &s.panels.publication
	p.options = defaultPublicationSettings(s.preferences)
	req, err := newPublicationRequest(s, p.options, false)
	if err != nil {
		t.Fatal(err)
	}
	data := imagePNG(t, 12, 6)
	req.cached = func(string) ([]byte, error) { return data, nil }
	p.open = true
	p.start(s, req)
	pumpAIUntil(t, driver, func() bool { return p.scan.ready == nil })
	if p.err != nil {
		t.Fatal(p.err)
	}
	for i, page := range p.result.proof.Pages {
		for j, item := range page {
			if !strings.Contains(item.Text, "正文") {
				continue
			}
			if item.Block <= 0 || item.Block > len(p.result.starts) {
				t.Fatalf("lost cached image anchors %v", p.result.starts)
			}
			clickID(t, driver, publicationBlocks.At(i*300001+j))
			if p.open || doc.Editor.ByteOffset(doc.Editor.Caret()) != strings.Index(source, "正文") || doc.Text() != source {
				t.Fatalf("wrong paragraph offset %d", doc.Editor.ByteOffset(doc.Editor.Caret()))
			}
			return
		}
	}
	t.Fatal("missing body in proof")
}

func TestPublicationUploadSurvivesRefresh(t *testing.T) {
	s, driver := testDriver(t)
	defer s.shutdownBackground()
	dir := canonicalTestDir(t)
	image := filepath.Join(dir, "proof.png")
	original := imagePNG(t, 3, 1)
	if err := os.WriteFile(image, original, 0600); err != nil {
		t.Fatal(err)
	}
	doc := filepath.Join(dir, "post.md")
	if err := os.WriteFile(doc, []byte("![figure](proof.png)"), 0600); err != nil {
		t.Fatal(err)
	}
	if !s.openFile(doc) {
		t.Fatal(s.message)
	}
	var calls atomic.Int32
	s.imageHost.cfg.Mode = imagehost.ModeHTTP
	s.imageHost.upload = func(_ context.Context, _ imagehost.Config, _ string, data []byte, _ string) (string, error) {
		if !bytes.Equal(original, data) {
			t.Error("replacement image was not previewed")
		}
		calls.Add(1)
		return "https://cdn.example/posted.png", nil
	}
	openPublication(s)
	p := &s.panels.publication
	ready := func() {
		t.Helper()
		pumpAIUntil(t, driver, func() bool { return p.open && p.scan.ready == nil && p.uploading.ready == nil })
		if p.err != nil {
			t.Fatal(p.err)
		}
	}
	ready()
	clickID(t, driver, publicationTargets.At(3))
	ready()
	if len(p.result.clip.LocalImagesPending) != 1 {
		t.Fatal("missing upload preview")
	}
	if err := os.WriteFile(image, imagePNG(t, 5, 1), 0600); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, publicationTools.At(11))
	ready()
	if err := os.WriteFile(image, original, 0600); err != nil {
		t.Fatal(err)
	}
	for _, key := range []int{8, 10} {
		clickID(t, driver, publicationTools.At(key))
		ready()
		if !strings.Contains(p.result.clip.HTML, "https://cdn.example/posted.png") || len(p.result.clip.LocalImagesPending) > 0 || len(p.result.issues) > 0 || calls.Load() != 1 {
			t.Errorf("style/refresh %d reset upload (calls=%d, pending=%v issues=%v)", key, calls.Load(), p.result.clip.LocalImagesPending, p.result.issues)
		}
	}
	clickID(t, driver, publicationTargets.At(4))
	ready()
	for _, issue := range p.result.issues {
		if issue.Kind == "pending" {
			t.Error("Zhihu already embeds the image")
		}
	}
	if p.options.Target != publication.Zhihu || !strings.Contains(p.result.clip.HTML, "data:image/") {
		t.Fatal("missing embedded Zhihu image")
	}
	s.imageHost.cfg.HTTP.Endpoint = "https://new.example"
	clickID(t, driver, publicationTargets.At(3))
	ready()
	if calls.Load() != 1 || len(p.result.clip.LocalImagesPending) != 1 || strings.Contains(p.result.clip.HTML, "https://cdn.example") {
		t.Fatal("receipts must be bound to the old image host")
	}
}

func TestPublicationPagedKeys(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.session.Current().Replace(strings.Repeat("Long text paragraph.\n\n", 180))
	openPublication(s)
	p := &s.panels.publication
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	if err := d.Key(gfx.KeyPageDown, 0); err != nil || p.page != 1 {
		t.Fatalf("PageDown page %d, err %v", p.page, err)
	}
	if err := d.Key(gfx.KeyPageUp, 0); err != nil || p.page != 0 {
		t.Fatalf("PageUp page %d, err %v", p.page, err)
	}
	clickID(t, d, publicationTools.At(5))
	if err := d.Key(gfx.KeyPageDown, 0); err != nil || p.page != 2 {
		t.Fatalf("spread page %d, err %v", p.page, err)
	}
	p.scrollBy(gfx.ScrollEvent{X: p.viewport.X + 20, Y: p.viewport.Y + 20, DeltaY: -1})
	if p.page != 0 {
		t.Fatalf("mouse wheel failed to move back one spread: %d", p.page)
	}
}

func TestPublicationProfileFollowsRename(t *testing.T) {
	if !workspace.RenameAvailable() {
		t.Skip("safe rename unavailable")
	}
	s, _ := testDriver(t)
	defer s.shutdownBackground()
	dir := canonicalTestDir(t)
	s.settingsStore = &session.PreferencesStore{Path: filepath.Join(dir, "private", "settings.json")}
	path := filepath.Join(dir, "草稿.md")
	if err := os.WriteFile(path, []byte("正文"), 0600); err != nil {
		t.Fatal(err)
	}
	if !s.openFile(path) {
		t.Fatal(s.message)
	}
	opts := defaultPublicationSettings(s.preferences)
	opts.Target, opts.Paper, opts.Margin = publication.HTML, "A5", 30
	if err := savePublicationSettings(s, s.session.Current(), opts); err != nil {
		t.Fatal(err)
	}
	openTabRenameModal(s, s.session.Active)
	s.tree.tabRename.editor.Insert("稿件定稿")
	applyTabRename(s)
	current := s.session.Current()
	if current.Path == path || current.Dirty() || loadPublicationSettings(s, current) != opts {
		t.Fatalf("rename %q %q settings %+v", current.Path, s.message, loadPublicationSettings(s, current))
	}
}

func TestPublicationPreflightGlyphLocation(t *testing.T) {
	s, _ := testDriver(t)
	defer s.shutdownBackground()
	const source = "---\ntitle: 隐藏字符\n---\n\n# 报告\n\n正文\u0378缺字。\n"
	s.session.Current().Replace(source)
	request, err := newPublicationRequest(s, defaultPublicationSettings(s.preferences), false)
	if err != nil {
		t.Fatal(err)
	}
	result, err := request.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, issue := range result.issues {
		if issue.Kind == "glyph" && issue.Line == 7 && source[issue.Start:issue.End] == "\u0378" {
			return
		}
	}
	t.Fatalf("missing precise glyph location %+v", result.issues)
}

func TestPublicationArticleReflectsOutput(t *testing.T) {
	s, driver := testDriver(t)
	defer s.shutdownBackground()
	const front = "---\r\ntitle: Private metadata\r\n---\r\n\r\n"
	const article = "# 第一章\r\n\r\n[引用](https://example.org)\r\n\r\n~~~go\r\nvar i = 1\r\n~~~\r\n"
	d := s.session.Current()
	d.Replace(front + article)
	s.mode = editMode
	openPublication(s)
	p := &s.panels.publication
	ready := func() {
		t.Helper()
		pumpAIUntil(t, driver, func() bool { return p.open && p.scan.ready == nil })
		if p.err != nil {
			t.Fatal(p.err)
		}
	}
	ready()
	for _, i := range []int{1, 2, 4, 3} {
		clickID(t, driver, publicationTargets.At(i))
		ready()
		if strings.Contains(p.result.source, "Private metadata") || !strings.Contains(p.result.source, "第一章") {
			t.Errorf("target %s shows private properties or dropped body", p.options.Target)
		}
	}
	if !strings.Contains(p.result.source, "参考链接") {
		t.Error("missing WeChat endnotes")
	}
	for _, item := range []struct {
		theme        exporthtml.ClipboardTheme
		accent, fill uint32
	}{
		{exporthtml.ClipboardThemeWechatBlue, 0x1d4ed8, 0xf6f8fa},
		{exporthtml.ClipboardThemeEditorial, 0xb91c1c, 0xf6f8fa},
		{exporthtml.ClipboardThemeClassic, 0x0969da, 0xf6f8fa},
		{exporthtml.ClipboardThemeDarkCode, 0x2563eb, 0x0d1117},
	} {
		p.options.Theme = item.theme
		p.refresh(s)
		ready()
		a := p.proofView.appearance
		if a.link != hexRGB(item.accent) || a.codeFill != hexRGB(item.fill) {
			t.Errorf("theme %s link %x fill %x", item.theme, colorToHex24(a.link), colorToHex24(a.codeFill))
		}
	}
	clickID(t, driver, publicationBlocks.At(0))
	if p.open || d.Editor.ByteOffset(d.Editor.Caret()) != len(front) || d.Text() != front+article {
		t.Errorf("first source block after metadata: offset %d", d.Editor.ByteOffset(d.Editor.Caret()))
	}
}

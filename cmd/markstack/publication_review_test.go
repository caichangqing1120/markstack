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

	"markstack/internal/chromestate"
	"markstack/internal/exporthtml"
	"markstack/internal/imagehost"
	"markstack/internal/markdownview"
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
		r, err := newPublicationRequest(state, publication.DefaultSettings(state.preferences), false)
		if err != nil {
			t.Fatal(err)
		}
		out, err := r.Render(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, pg := range out.Proof.Pages {
			for _, item := range pg {
				if !strings.Contains(item.Text, "Unique paragraph") {
					continue
				}
				found = true
				if item.Block <= 0 || item.Block > len(out.Starts) || out.Starts[item.Block-1] != strings.Index(source, "Unique paragraph") {
					t.Errorf("source %q block=%d offsets=%v", source, item.Block, out.Starts)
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
	p.options = publication.DefaultSettings(s.preferences)
	req, err := newPublicationRequest(s, p.options, false)
	if err != nil {
		t.Fatal(err)
	}
	data := imagePNG(t, 12, 6)
	req.Cached = func(string) ([]byte, error) { return data, nil }
	p.open = true
	p.start(s, req)
	pumpAIUntil(t, driver, func() bool { return p.scan.ready == nil })
	if p.err != nil {
		t.Fatal(p.err)
	}
	for i, page := range p.result.Proof.Pages {
		for j, item := range page {
			if !strings.Contains(item.Text, "正文") {
				continue
			}
			if item.Block <= 0 || item.Block > len(p.result.Starts) {
				t.Fatalf("lost cached image anchors %v", p.result.Starts)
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
	if len(p.result.Clip.LocalImagesPending) != 1 {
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
		if !strings.Contains(p.result.Clip.HTML, "https://cdn.example/posted.png") || len(p.result.Clip.LocalImagesPending) > 0 || len(p.result.Issues) > 0 || calls.Load() != 1 {
			t.Errorf("style/refresh %d reset upload (calls=%d, pending=%v issues=%v)", key, calls.Load(), p.result.Clip.LocalImagesPending, p.result.Issues)
		}
	}
	clickID(t, driver, publicationTargets.At(4))
	ready()
	for _, issue := range p.result.Issues {
		if issue.Kind == "pending" {
			t.Error("Zhihu already embeds the image")
		}
	}
	if p.options.Target != publication.Zhihu || !strings.Contains(p.result.Clip.HTML, "data:image/") {
		t.Fatal("missing embedded Zhihu image")
	}
	s.imageHost.cfg.HTTP.Endpoint = "https://new.example"
	clickID(t, driver, publicationTargets.At(3))
	ready()
	if calls.Load() != 1 || len(p.result.Clip.LocalImagesPending) != 1 || strings.Contains(p.result.Clip.HTML, "https://cdn.example") {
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
	opts := publication.DefaultSettings(s.preferences)
	opts.Target, opts.Paper, opts.Margin = publication.HTML, "A5", 30
	if err := publication.SaveProfile(s.settingsStore, s.session.Current(), opts); err != nil {
		t.Fatal(err)
	}
	openTabRenameModal(s, s.session.Active)
	s.tree.tabRename.editor.Insert("稿件定稿")
	applyTabRename(s)
	current := s.session.Current()
	if current.Path == path || current.Dirty() || publication.LoadProfile(s.settingsStore, s.preferences, current) != opts {
		t.Fatalf("rename %q %q settings %+v", current.Path, s.message, publication.LoadProfile(s.settingsStore, s.preferences, current))
	}
}

func TestPublicationPreflightGlyphLocation(t *testing.T) {
	s, _ := testDriver(t)
	defer s.shutdownBackground()
	const source = "---\ntitle: 隐藏字符\n---\n\n# 报告\n\n正文\u0378缺字。\n"
	s.session.Current().Replace(source)
	request, err := newPublicationRequest(s, publication.DefaultSettings(s.preferences), false)
	if err != nil {
		t.Fatal(err)
	}
	result, err := request.Render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, issue := range result.Issues {
		if issue.Kind == "glyph" && issue.Line == 7 && source[issue.Start:issue.End] == "\u0378" {
			return
		}
	}
	t.Fatalf("missing precise glyph location %+v", result.Issues)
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
		if strings.Contains(p.result.Source, "Private metadata") || !strings.Contains(p.result.Source, "第一章") {
			t.Errorf("target %s shows private properties or dropped body", p.options.Target)
		}
	}
	if !strings.Contains(p.result.Source, "参考链接") {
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

func TestPublicationAndImagesSurviveAutoSave(t *testing.T) {
	s, now := autoSaveTestModel(t)
	defer s.shutdownBackground()
	dir := canonicalTestDir(t)
	path := filepath.Join(dir, "draft.md")
	if err := os.WriteFile(path, []byte("初稿\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := s.session.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.EditRange(0, 0, "正文"); err != nil {
		t.Fatal(err)
	}
	s.scheduleAutoSave()
	req, err := newPublicationRequest(s, publication.DefaultSettings(s.preferences), false)
	if err != nil {
		t.Fatal(err)
	}
	openDocumentAssets(s)
	a := s.media.manager.documentAssets
	p := &s.panels.publication
	p.open, p.request = true, req
	advanceAutoSave(s, now)
	if doc.Dirty() || doc.SavedRevision().Same(req.revision) {
		t.Fatal("expected auto-save to replace disk revision")
	}
	p.drain(s)
	if p.err != nil || p.verify(s) != nil || a.check(s) != nil {
		t.Errorf("auto-save invalidated active views: %v %v %v", p.err, p.verify(s), a.check(s))
	}
	if err := os.WriteFile(path, []byte("外部修改"), 0600); err != nil {
		t.Fatal(err)
	}
	if p.verify(s) == nil || a.check(s) == nil {
		t.Fatal("external write went undetected")
	}
}

func TestPublicationEmbeddedPreflightAndOutsideWorkspace(t *testing.T) {
	s, _ := testDriver(t)
	defer s.shutdownBackground()
	root, dir := canonicalTestDir(t), canonicalTestDir(t)
	src := "# 引言\r\n\r\n[说明](other.md)\r\n\r\n![[note]]\r\n\r\n## 结语\r\n\r\n本稿，，尾段。\r\n"
	for path, body := range map[string]string{
		filepath.Join(root, "note.md"): "WRONG WORKSPACE",
		filepath.Join(dir, "note.md"):  "外部文章\n\nTODO，，\n\n![缺图](absent.png)\n",
		filepath.Join(dir, "other.md"): "注解",
		filepath.Join(dir, "稿件.md"):    src,
	} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s.session.Root = root
	if !s.openFile(filepath.Join(dir, "稿件.md")) {
		t.Fatal(s.message)
	}
	doc := s.session.Current()
	if got := string(s.session.ExpandDocumentBytesForExport(doc, []byte(src))); !strings.Contains(got, "外部文章") || strings.Contains(got, "WRONG WORKSPACE") {
		t.Errorf("wrong include in quick export %q", got)
	}
	opts := publication.DefaultSettings(s.preferences)
	opts.Target = publication.HTML
	r, err := newPublicationRequest(s, opts, false)
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.Render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.Source, "外部文章") || strings.Contains(out.Source, "WRONG WORKSPACE") {
		t.Errorf("wrong include %q", out.Source)
	}
	found := map[string]bool{}
	for _, i := range out.Issues {
		if i.Kind == "link" {
			t.Errorf("link to adjacent file marked broken: %+v", i)
		}
		if i.Start == strings.Index(src, "![[note]]") {
			found[i.Kind] = true
			if i.Replacement != "" || i.Line != 5 {
				t.Errorf("embedded content editable or mislocated: %+v", i)
			}
		}
		if i.Kind == "punctuation" && i.Start == strings.Index(src, "，，") && i.Replacement == "，" {
			found["direct"] = true
		}
	}
	for _, kind := range []string{"placeholder", "missing", "punctuation", "direct"} {
		if !found[kind] {
			t.Errorf("missing %s: %+v", kind, out.Issues)
		}
	}
}

func TestEmbeddedCardFollowsNoteReadLimit(t *testing.T) {
	s, _ := testDriver(t)
	defer s.shutdownBackground()
	dir := canonicalTestDir(t)
	s.session.Root = dir
	article := filepath.Join(dir, "article.md")
	for _, sample := range []struct {
		body string
		want bool
	}{
		{"\ufeff正常正文", true},
		{strings.Repeat("x", (512<<10)+1), false},
	} {
		if err := os.WriteFile(filepath.Join(dir, "note.md"), []byte(sample.body), 0600); err != nil {
			t.Fatal(err)
		}
		_, body, ok := s.resolveTransclusionCard(nil, article, "note", "")
		if ok != sample.want || ok && body != "正常正文" {
			t.Errorf("unexpected note preview size=%d ok=%v", len(body), ok)
		}
	}
}

func TestPublicationAdjacentNoteNavigation(t *testing.T) {
	s, _ := testDriver(t)
	defer s.shutdownBackground()
	root, dir := canonicalTestDir(t), canonicalTestDir(t)
	for path, body := range map[string]string{
		filepath.Join(root, "note.md"):   "other workspace",
		filepath.Join(dir, "note.md"):    "sibling note",
		filepath.Join(dir, "article.md"): "[[note]] [note](note.md)",
	} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s.session.Root = root
	var opened *session.Document
	for _, link := range []string{"note.md", workspace.WikiLinkDestination("note", "")} {
		if !s.openFile(filepath.Join(dir, "article.md")) {
			t.Fatal(s.message)
		}
		s.followMarkdownLink(link)
		got := s.session.Current()
		if got.Text() != "sibling note" || s.session.Root != root || opened != nil && got != opened {
			t.Errorf("link %s opened %s: %s", link, got.Path, s.message)
		}
		opened = got
		s.followMarkdownLink("../escape.md")
		if s.session.Current() != got || s.message == "" {
			t.Fatal("traversal allowed")
		}
	}
}

func TestPublicationEmbeddedPendingAfterPartialUpload(t *testing.T) {
	s, _ := testDriver(t)
	defer s.shutdownBackground()
	dir := canonicalTestDir(t)
	s.session.Root = dir
	for name, body := range map[string][]byte{
		"article.md": []byte("![[note]]\r\n\r\n![two](two.png)"),
		"note.md":    []byte("![one](one.png)"),
		"one.png":    imagePNG(t, 2, 1),
		"two.png":    imagePNG(t, 3, 1),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if !s.openFile(filepath.Join(dir, "article.md")) {
		t.Fatal(s.message)
	}
	opts := publication.DefaultSettings(s.preferences)
	opts.Target = publication.WeChat
	r, err := newPublicationRequest(s, opts, false)
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.Render(context.Background())
	if err != nil || len(out.Clip.LocalImagesPending) != 2 {
		t.Fatalf("expected two pending images, got %v %v", out.Clip.LocalImagesPending, err)
	}
	out.Clip.LocalImagesPending = []string{"two.png"}
	out.UpdatePending()
	if len(out.Issues) != 1 || out.Issues[0].Generated || out.Issues[0].Line != 3 {
		t.Errorf("stale included image after successful upload: %+v", out.Issues)
	}
}

func TestPublicationFindingsSortedAfterExpansion(t *testing.T) {
	root := canonicalTestDir(t)
	if err := os.WriteFile(filepath.Join(root, "note.md"), []byte("嵌入内容"), 0600); err != nil {
		t.Fatal(err)
	}
	source := "![[note]]\r\n\r\n，，TODO\r\n\r\n未定义脚注[^1]\r\n"
	expanded, positions := workspace.ExpandTransclusionsMapped(root, "main.md", []byte(source), 3)
	issues, err := publication.Check(context.Background(), expanded, publication.Options{Target: publication.HTML})
	if err != nil {
		t.Fatal(err)
	}
	out := publication.Result{}
	out.ProofFindings = publication.ProofFindings{Embeds: positions, Issues: issues}
	out.MapFindings(source, string(expanded))
	if len(issues) != 3 || issues[0].Kind != "punctuation" || issues[1].Kind != "placeholder" || issues[2].Kind != "footnote" || issues[0].Line != 3 || issues[1].Line != 3 || issues[2].Line != 5 {
		t.Fatalf("findings out of source order: %+v", issues)
	}
}

func TestPublicationCitationBoundaryRepairs(t *testing.T) {
	src := "开头，，[@ref]\r\n下一行[@ref]，正文。。"
	raw, positions := workspace.ExpandCitationsMapped([]byte(src), []workspace.BibEntry{{Key: "ref", Title: "TODO"}}, "References", "default")
	issues, err := publication.Check(context.Background(), raw, publication.Options{Target: publication.HTML})
	if err != nil {
		t.Fatal(err)
	}
	out := publication.Result{}
	out.ProofFindings = publication.ProofFindings{Issues: issues, Citations: positions}
	out.MapFindings(src, string(raw))
	var found int
	for _, issue := range out.Issues {
		if issue.Kind == "punctuation" {
			found++
			if issue.Replacement == "" || issue.Generated || src[issue.Start:issue.End] != strings.Repeat(issue.Replacement, 2) {
				t.Errorf("direct text beside a citation lost its editable range: %+v", issue)
			}
		}
		if issue.Kind == "placeholder" && (!issue.Generated || issue.Start != -1) {
			t.Errorf("generated bibliography editable: %+v", issue)
		}
	}
	if found != 2 {
		t.Fatalf("expected two editable issues, got %+v", out.Issues)
	}
}

func TestExperienceReadSelectionCoversEmbeddedNote(t *testing.T) {
	s, driver := testDriver(t)
	defer s.shutdownBackground()
	root := canonicalTestDir(t)
	s.session.Root = root
	const source = "# 标题\r\n\r\n![[note]]\r\n\r\n尾段"
	for name, body := range map[string]string{"article.md": source, "note.md": "第一段\n\n第二段"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if !s.openFile(filepath.Join(root, "article.md")) {
		t.Fatal(s.message)
	}
	s.mode = readMode
	if err := driver.Resize(900, 600); err != nil {
		t.Fatal(err)
	}
	s.reading.Source, s.reading.DocumentID = source, s.session.Current().ID
	s.reading.Selection.Select(chromestate.TextPoint{Surface: 1, Offset: 0}, chromestate.TextPoint{Surface: 1, Offset: 3})
	start, end := selectedLongRange(s)
	if start < 0 || end > len(source) || end <= start || strings.TrimSpace(source[start:end]) != "![[note]]" {
		t.Fatalf("selection does not cover the original reference: %d..%d", start, end)
	}
}

func TestExperienceOutlineFoldAfterEmbed(t *testing.T) {
	s, driver := testDriver(t)
	defer s.shutdownBackground()
	root := canonicalTestDir(t)
	src := "# 第一节\r\n\r\n![[note]]\r\n\r\n# 折叠节\r\n\r\n隐藏段落\r\n\r\n# 尾节\r\n\r\n末尾可见"
	for name, body := range map[string]string{"article.md": src, "note.md": strings.Repeat("长引用内容。", 10)} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s.session.Root = root
	if !s.openFile(filepath.Join(root, "article.md")) {
		t.Fatal(s.message)
	}
	d := s.session.Current()
	d.Editor.MoveTo(0, false)
	for _, mode := range []viewMode{splitMode, readMode} {
		s.mode = mode
		if err := driver.Resize(1150, 740); err != nil {
			t.Fatal(err)
		}
		if !toggleSectionFold(s, 1) {
			t.Fatal("cannot fold second section")
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		found := false
		for i, b := range s.parsed.Blocks {
			text := markdownview.Plain(&s.parsed, i)
			if text == "隐藏段落" {
				found = true
			}
			if s.preview.blocks[i].folded != (text == "隐藏段落") {
				t.Errorf("mode=%v block %q start=%d folded=%v", mode, text, b.Start, s.preview.blocks[i].folded)
			}
		}
		if !found || d.Text() != src {
			t.Fatal("wrong projected blocks")
		}
		if !toggleSectionFold(s, 1) {
			t.Fatal("cannot unfold second section")
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
}

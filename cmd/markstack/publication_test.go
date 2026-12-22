package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"markstack/internal/exporthtml"
	"markstack/internal/imagehost"
	"markstack/internal/publication"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func TestExperiencePublicationSnapshot(t *testing.T) {
	state, _ := testDriver(t)
	defer state.shutdownBackground()
	d := state.session.Current()
	const source = "# Article\r\n\r\nHello world.\r\n\r\n稿件，，检查\r\n"
	d.Replace(source)
	state.mode = editMode
	for _, target := range []publication.Target{publication.PDF, publication.DOCX, publication.HTML, publication.WeChat, publication.Zhihu} {
		opts := publication.DefaultSettings(state.preferences)
		opts.Target = target
		request, err := newPublicationRequest(state, opts, false)
		if err != nil {
			t.Fatal(err)
		}
		got, err := request.Render(context.Background())
		if err != nil || len(got.Issues) != 1 || got.Issues[0].Kind != "punctuation" {
			t.Fatalf("%v: %v %+v", target, err, got.Issues)
		}
		switch target {
		case publication.PDF:
			if !bytes.HasPrefix(got.Data, []byte("%PDF")) || len(got.Proof.Pages) == 0 {
				t.Fatal("missing pages")
			}
		case publication.DOCX:
			if !bytes.HasPrefix(got.Data, []byte("PK")) {
				t.Fatal("invalid docx")
			}
		case publication.HTML:
			if !bytes.Contains(got.Data, []byte("Hello world.")) {
				t.Fatal("invalid html")
			}
		default:
			if !strings.Contains(got.Clip.HTML, "Hello world.") {
				t.Fatal("missing clipboard HTML")
			}
		}
		if d.Text() != source || !request.matches(state) {
			t.Fatal("preview changed source")
		}
		d.Replace(source + "other edit")
		if request.matches(state) {
			t.Fatal("stale output accepted")
		}
		d.Replace(source)
	}
}

func TestExperiencePublicationPaletteContext(t *testing.T) {
	s, _ := testDriver(t)
	defer s.shutdownBackground()
	const title = "Publication Preview and Checks…"
	s.preferences.Language = "en"
	for _, mode := range []paletteMode{paletteModeDefault, paletteModeCommands, paletteModeFiles, paletteModeHeadings} {
		count := 0
		for _, item := range s.paletteCtrl().entriesForMode(mode) {
			if item.en == title {
				count++
			}
		}
		want := 0
		if mode == paletteModeDefault || mode == paletteModeCommands {
			want = 1
		}
		if count != want {
			t.Fatalf("mode %d: %d preview actions, want %d", mode, count, want)
		}
	}
	if item, ok := findRegistryNativeItem((menuBarController{state: s}).buildNativeMenus(), title); !ok || item.Disabled {
		t.Fatal("missing publication menu for an article")
	}
	s.session.Current().Kind = workspace.PlainKind
	for _, item := range s.paletteCtrl().entriesForMode(paletteModeCommands) {
		if item.en == title {
			t.Fatal("plain document offers publication")
		}
	}
}

func TestExperiencePublicationChoices(t *testing.T) {
	dir := canonicalTestDir(t)
	path := filepath.Join(dir, "中文.md")
	if err := os.WriteFile(path, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	state, _ := testDriver(t)
	defer state.shutdownBackground()
	state.settingsStore = &session.PreferencesStore{Path: filepath.Join(dir, "private", "settings.json")}
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	d := state.session.Current()
	opts := publication.DefaultSettings(state.preferences)
	opts.Target = publication.WeChat
	opts.Paper = "A5"
	opts.PDFTemplate = "report"
	if err := publication.SaveProfile(state.settingsStore, d, opts); err != nil {
		t.Fatal(err)
	}
	got := publication.LoadProfile(state.settingsStore, state.preferences, d)
	if got.Target != publication.WeChat || got.Paper != "A5" || got.PDFTemplate != "" {
		t.Fatalf("restore/broken preset %+v", got)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 || d.Dirty() {
		t.Fatalf("extra files or dirty source %v", entries)
	}
}

func TestExperiencePublicationUploads(t *testing.T) {
	state, driver := testDriver(t)
	defer state.shutdownBackground()
	dir := canonicalTestDir(t)
	for _, name := range []string{"one.png", "copy.png", "bad.png"} {
		width := 2
		if name == "bad.png" {
			width = 4
		}
		if err := os.WriteFile(filepath.Join(dir, name), imagePNG(t, width, 1), 0600); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "post.md")
	source := "![one](one.png) ![two](copy.png) ![bad](bad.png)"
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	state.imageHost.cfg.Mode = imagehost.ModeHTTP
	calls := 0
	state.imageHost.upload = func(ctx context.Context, _ imagehost.Config, name string, data []byte, _ string) (string, error) {
		calls++
		if name == "bad.png" && calls == 2 {
			return "", imagehost.StatusError(401)
		}
		return "https://cdn.example/" + name, nil
	}
	opts := publication.DefaultSettings(state.preferences)
	opts.Target = publication.WeChat
	request, err := newPublicationRequest(state, opts, false)
	if err != nil {
		t.Fatal(err)
	}
	baseline, err := request.Render(context.Background())
	if err != nil || calls != 0 || len(baseline.Clip.LocalImagesPending) != 3 {
		t.Fatalf("unexpected preview %v %d %v", err, calls, baseline.Clip.LocalImagesPending)
	}
	driver.SetClipboard("private")
	receipt := publication.NewUploadReceipt(state.imageHost.cfg, state.imageHost.upload)
	first, err := request.UploadImages(context.Background(), receipt, baseline.Upload)
	if !errors.Is(err, imagehost.ErrStatus) || calls != 2 || len(first.LocalImagesPending) != 1 {
		t.Fatalf("first result %v calls %d pending %q", err, calls, first.LocalImagesPending)
	}
	if !strings.Contains(imagehost.ErrorText(state.local, err), "401") {
		t.Fatal("missing host status", err)
	}
	baseline.Clip = first
	baseline.UpdatePending()
	if len(baseline.Issues) != 1 || baseline.Issues[0].Start != strings.Index(source, "![bad]") {
		t.Fatalf("partial success kept stale issues %+v", baseline.Issues)
	}
	second, err := request.UploadImages(context.Background(), receipt, baseline.Upload)
	if err != nil || calls != 3 || len(second.LocalImagesPending) != 0 || strings.Count(second.HTML, "https://cdn.example/") != 3 {
		t.Fatalf("retry err=%v calls=%d pending=%v", err, calls, second.LocalImagesPending)
	}
	if driver.Clipboard() != "private" || state.session.Current().Text() != source {
		t.Fatal("upload overwrote document or clipboard")
	}
}

func TestExperiencePublicationPanel(t *testing.T) {
	state, driver := testDriver(t)
	defer state.shutdownBackground()
	d := state.session.Current()
	d.Replace("正文，，第一行\n\n第二行\n")
	state.mode = editMode
	clickID(t, driver, topExportMenuID)
	clickID(t, driver, publicationOpenID)
	p := &state.panels.publication
	pumpAIUntil(t, driver, func() bool { return p.open && p.scan.ready == nil })
	if p.err != nil || len(p.result.Issues) == 0 {
		t.Fatalf("preview %v %+v", p.err, p.result.Issues)
	}
	clickID(t, driver, publicationTargets.At(2))
	pumpAIUntil(t, driver, func() bool { return p.scan.ready == nil })
	if p.options.Target != publication.HTML {
		t.Fatalf("target=%s", p.options.Target)
	}
	out := filepath.Join(canonicalTestDir(t), "out.html")
	pick := func(app.SaveFileOptions) (string, error) { return out, nil }
	if err := p.save(state, pick); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(out)
	if err != nil || !bytes.Equal(got, p.result.Data) {
		t.Fatal("output differs from preview")
	}
	if err := p.save(state, func(app.SaveFileOptions) (string, error) { d.Replace("new revision"); return out, nil }); !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("expected conflict got %v", err)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil || p.open {
		t.Fatalf("close %v", err)
	}
}

func TestExperiencePublicationChannels(t *testing.T) {
	state, driver := testDriver(t)
	defer state.shutdownBackground()
	state.mode = editMode
	state.session.Current().Replace("only this and more")
	if err := driver.SelectText(0, 9); err != nil {
		t.Fatal(err)
	}
	opts := publication.DefaultSettings(state.preferences)
	opts.Target = publication.Zhihu
	req, err := newPublicationRequest(state, opts, true)
	if err != nil {
		t.Fatal(err)
	}
	r, err := req.Render(context.Background())
	if err != nil || !strings.Contains(r.Clip.PlainText, "only this") || strings.Contains(r.Clip.PlainText, "more") {
		t.Fatalf("selection %v %s", err, r.Clip.PlainText)
	}
	if !finishPublishCopy(state, exporthtml.PublishZhihu, r.Clip, nil) {
		t.Fatal(state.message)
	}
}

func TestExperiencePublicationWindowAndReturn(t *testing.T) {
	state, d := testDriver(t)
	defer state.shutdownBackground()
	doc := state.session.Current()
	const lead = "# 标题\r\n\r\n第一句，，第二句\n\n"
	doc.Replace(lead + strings.Repeat("This is an example.\n\n", 120))
	state.mode = editMode
	if err := d.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	clickID(t, d, topExportMenuID)
	clickID(t, d, publicationOpenID)
	p := &state.panels.publication
	ready := func() {
		t.Helper()
		pumpAIUntil(t, d, func() bool { return p.open && p.scan.ready == nil })
		if p.err != nil {
			t.Fatal(p.err)
		}
	}
	ready()
	if len(p.result.Proof.Pages) < 3 || p.issueBounds.Height < 36 {
		t.Fatalf("page count=%d checks=%v", len(p.result.Proof.Pages), p.issueBounds)
	}
	clickID(t, d, publicationTools.At(5))
	clickID(t, d, publicationTools.At(21))
	if p.options.Mode != 1 || p.page != 2 {
		t.Fatalf("spread %d page %d", p.options.Mode, p.page)
	}
	clickID(t, d, publicationTools.At(5))
	if p.options.Mode != 2 || p.extent <= 0 || p.page != 2 {
		t.Fatalf("continuous %d extent %v at %d", p.options.Mode, p.extent, p.page)
	}
	clickID(t, d, publicationFix.At(0))
	ready()
	if !strings.Contains(doc.Text(), "第一句，第二句") || !strings.HasPrefix(doc.Text(), "# 标题\r\n\r\n") {
		t.Fatal("bad edit")
	}
	clickID(t, d, publicationTargets.At(3))
	ready()
	for _, width := range []int{768, 1100, 375} {
		clickID(t, d, publicationTools.At(7))
		if p.options.Width != width {
			t.Fatalf("bad width %d", p.options.Width)
		}
	}
	clickID(t, d, publicationTargets.At(2))
	ready()
	clickID(t, d, publicationBlocks.At(1))
	if p.open || !p.returning || doc.Editor.Caret() != doc.Editor.RuneIndex(strings.Index(doc.Text(), "第一句")) {
		t.Fatalf("return from preview: %v %v %d", p.open, p.returning, doc.Editor.Caret())
	}
	clickID(t, d, publicationStatusID)
	ready()
	if p.options.Target != publication.HTML {
		t.Fatal("lost preview choice")
	}
}

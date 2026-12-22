package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/aiclient"
	"markstack/internal/editorcore"
	"markstack/internal/editproposal"
	"markstack/internal/exporthtml"
	"markstack/internal/imagehost"
	"markstack/internal/markdownedit"
	mdcommand "markstack/internal/markdownedit/command"
	"markstack/internal/markdownmedia"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func TestTrack4SlashPreservesInlineMarkdownAndFootnoteNumbering(t *testing.T) {
	// 1. nextFootnoteNumber scans existing [^N] references.
	if got := mdcommand.NextFootnoteNumber("no footnotes here"); got != 1 {
		t.Fatalf("nextFootnoteNumber empty = %d, want 1", got)
	}
	if got := mdcommand.NextFootnoteNumber("a[^1] and b[^3]\n\n[^1]: one\n[^3]: three\n"); got != 4 {
		t.Fatalf("nextFootnoteNumber max 3 = %d, want 4", got)
	}

	// 2. Preserves inline Markdown in ListItem, Quote, and formatted Paragraph.
	for _, tc := range []struct {
		name       string
		initial    string
		wantPrefix string
	}{
		{"list", "- hello **world**\n", "- hello **world**\n\n```"},
		{"quote", "> hello *italic* `code`\n", "> hello *italic* `code`\n\n```"},
		{"paragraph", "hello **world** [x](https://example.com)\n", "hello **world** [x](https://example.com)\n\n```"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace(tc.initial)
			if err := driver.Resize(1200, 780); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			if err := driver.Key(gfx.KeyEnd, 0); err != nil {
				t.Fatal(err)
			}
			if err := driver.Type(" /"); err != nil {
				t.Fatal(err)
			}
			if state.slash.documentID == 0 {
				t.Fatalf("%s: slash menu did not open", tc.name)
			}
			if err := driver.Type("code"); err != nil {
				t.Fatal(err)
			}
			if err := driver.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			got := state.session.Current().Text()
			if !strings.HasPrefix(got, tc.wantPrefix) {
				t.Fatalf("%s: got %q, want prefix %q", tc.name, got, tc.wantPrefix)
			}
		})
	}

	// 3. Does not trigger " /" when caret is not at end of " /".
	state, driver := testDriver(t)
	state.session.Current().Replace("hello /\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(0, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	if state.slash.documentID != 0 {
		t.Fatalf("slash menu falsely opened with caret at start: %+v", state.slash)
	}
}

func TestTrack4InlineTriggersAndSmartPunctAndNewlineNormalization(t *testing.T) {
	// 1. Half-bold "**bold*" must NOT match *italic*.
	if _, _, _, ok := markdownedit.MatchTypedInline("pre **bold*", len("pre **bold*")); ok {
		t.Fatal("half-bold falsely matched inline trigger")
	}
	for _, sample := range []string{"*italic*", "~~strike~~", "==mark==", "$x+1$"} {
		s, e, isMath, ok := markdownedit.MatchTypedInline("pre "+sample, len("pre "+sample))
		if !ok || s != 4 || e != len("pre "+sample) {
			t.Fatalf("findM2InlineMatch(%q) = (%d,%d,%v,%v)", sample, s, e, isMath, ok)
		}
		if (sample == "$x+1$") != isMath {
			t.Fatalf("isMath for %q = %v", sample, isMath)
		}
	}

	// 2. SmartPunct source guards: frontmatter, fenced code, inline code, HTML tags.
	fm := "---\ntitle: "
	if !editorcore.SmartPunctBlockedInSource(fm, 4, len(fm)) {
		t.Fatal("expected frontmatter to block SmartPunct")
	}
	fenced := "```go\nvar s = "
	if !editorcore.SmartPunctBlockedInSource(fenced, 6, len(fenced)) {
		t.Fatal("expected fenced code to block SmartPunct")
	}
	inline := "see `code "
	if !editorcore.SmartPunctBlockedInSource(inline, 0, len(inline)) {
		t.Fatal("expected inline code to block SmartPunct")
	}
	htmlTag := `text <span class=`
	if !editorcore.SmartPunctBlockedInSource(htmlTag, 0, len(htmlTag)) {
		t.Fatal("expected HTML tag to block SmartPunct")
	}
	prose := "normal prose "
	if editorcore.SmartPunctBlockedInSource(prose, 0, len(prose)) {
		t.Fatal("normal prose should allow SmartPunct")
	}

	// 3. Newline normalization in source mode preserves CRLF and LF.
	dir := t.TempDir()
	crlfPath := filepath.Join(dir, "win.md")
	if err := os.WriteFile(crlfPath, []byte("line1\r\nline2\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	state, _ := testDriver(t)
	if !state.openFile(crlfPath) {
		t.Fatal(state.message)
	}
	doc := state.session.Current()
	doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
	_, _ = state.onMarkdownSourceTextEvent(app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextInsertNewline})
	_, _ = state.onMarkdownSourceTextEvent(app.TextEvent{Kind: app.TextPaste, Text: "a\nb\rc"})
	if got := doc.Text(); got != "line1\r\nline2\r\n\r\na\r\nb\r\nc" {
		t.Fatalf("CRLF doc corrupted: %q", got)
	}

	lfPath := filepath.Join(dir, "unix.md")
	if err := os.WriteFile(lfPath, []byte("line1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !state.openFile(lfPath) {
		t.Fatal(state.message)
	}
	doc = state.session.Current()
	doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
	_, _ = state.onMarkdownSourceTextEvent(app.TextEvent{Kind: app.TextPaste, Text: "x\r\ny\rz"})
	if got := doc.Text(); got != "line1\nx\ny\nz" {
		t.Fatalf("LF doc corrupted by CRLF paste: %q", got)
	}
}

func TestTrack4ImageAssetFormatsPreserveRawBytes(t *testing.T) {
	dir := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 16, 12))
	img.SetRGBA(0, 0, color.RGBA{R: 200, G: 50, B: 30, A: 255})

	jpgPath := filepath.Join(dir, "photo.jpg")
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jpgPath, jpgBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	gotJPG, _, extJPG, err := markdownmedia.ReadImageAsset(jpgPath)
	if err != nil || extJPG != ".jpg" || !bytes.Equal(gotJPG, jpgBuf.Bytes()) {
		t.Fatalf("JPEG not preserved raw: ext=%q err=%v same=%v", extJPG, err, bytes.Equal(gotJPG, jpgBuf.Bytes()))
	}

	gifPath := filepath.Join(dir, "anim.gif")
	pal := color.Palette{color.Black, color.White}
	pImg := image.NewPaletted(image.Rect(0, 0, 8, 8), pal)
	var gifBuf bytes.Buffer
	if err := gif.EncodeAll(&gifBuf, &gif.GIF{Image: []*image.Paletted{pImg, pImg}, Delay: []int{10, 10}}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gifPath, gifBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	gotGIF, _, extGIF, err := markdownmedia.ReadImageAsset(gifPath)
	if err != nil || extGIF != ".gif" || !bytes.Equal(gotGIF, gifBuf.Bytes()) {
		t.Fatalf("GIF not preserved raw: ext=%q err=%v", extGIF, err)
	}

	// Static SVG now uses the verified native codec. Truncated WebP remains
	// rejected by content validation; 5K Retina PNGs remain supported.
	svgPath := filepath.Join(dir, "icon.svg")
	svgRaw := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><rect width="10" height="10"/></svg>`)
	if err := os.WriteFile(svgPath, svgRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	if data, _, ext, err := markdownmedia.ReadImageAsset(svgPath); err != nil || ext != ".svg" || !bytes.Equal(data, svgRaw) {
		t.Fatalf("safe static SVG changed or rejected: %v", err)
	}
	webpPath := filepath.Join(dir, "photo.webp")
	if err := os.WriteFile(webpPath, []byte("RIFF\x16\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x00\x00\x00\x00\xbf\x0f\x00\xcf\x0b\x00"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := markdownmedia.ReadImageAsset(webpPath); err == nil {
		t.Fatal("expected .webp asset to be rejected")
	}
	if !markdownmedia.IsSupportedDropImage("a.webp") || !markdownmedia.IsSupportedDropImage("a.svg") {
		t.Fatal("verified .webp and .svg must be available to drop/picker")
	}
	if !markdownmedia.IsSupportedDropImage("a.png") || !markdownmedia.IsSupportedDropImage("a.jpg") || !markdownmedia.IsSupportedDropImage("a.jpeg") || !markdownmedia.IsSupportedDropImage("a.gif") {
		t.Fatal("expected .png/.jpg/.jpeg/.gif to remain supported drop images")
	}

	png5kPath := filepath.Join(dir, "retina-5k.png")
	png5kRaw := makeTestPNGBytes(t, 5120, 10, color.RGBA{R: 20, G: 140, B: 220, A: 255})
	if err := os.WriteFile(png5kPath, png5kRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	got5K, _, ext5K, err := markdownmedia.ReadImageAsset(png5kPath)
	if err != nil || ext5K != ".png" || !bytes.Equal(got5K, png5kRaw) {
		t.Fatalf("5120x10 5K PNG rejected: ext=%q err=%v", ext5K, err)
	}
}

func TestTrack4FloatingToolbarOnListQuoteHeading(t *testing.T) {
	for _, src := range []string{"- list item\n\n\n", "> quote item\n\n\n", "## heading item\n\n\n"} {
		state, driver := testDriver(t)
		state.session.Current().Replace("\n\n" + src)
		if err := driver.Resize(1200, 780); err != nil {
			t.Fatal(err)
		}
		clickID(t, driver, renderedModeID)
		clickID(t, driver, renderedRows.At(0))
		if err := driver.SelectText(0, 4); err != nil {
			t.Fatal(err)
		}
		if !upgradeHasHit(driver, selectionFormatButtons.At(0)) {
			t.Fatalf("floating toolbar missing for %q (kind=%v)", src, state.rich.block.Kind)
		}
	}
}

func TestTrack4WikiLinkRewriteDisambiguationSpaceEscapeAndBOM(t *testing.T) {
	dir := canonicalTestDir(t)
	aDir := filepath.Join(dir, "a")
	bDir := filepath.Join(dir, "b")
	cDir := filepath.Join(dir, "c")
	for _, d := range []string{aDir, bDir, cDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	aIndex := filepath.Join(aDir, "index.md")
	bIndex := filepath.Join(bDir, "index.md")
	aDoc := filepath.Join(aDir, "doc.md")
	bDoc := filepath.Join(bDir, "doc.md")
	cDoc := filepath.Join(cDir, "doc.md")

	_ = os.WriteFile(aIndex, []byte("# A\n"), 0o600)
	_ = os.WriteFile(bIndex, []byte("# B\n"), 0o600)
	// a/doc.md has UTF-8 BOM + local [[index]] + relative Markdown link.
	_ = os.WriteFile(aDoc, []byte("\xef\xbb\xbfSee [[index]] and [link](index.md#top).\r\n"), 0o600)
	// b/doc.md points to b/index.md via [[index]] — MUST NOT be rewritten!
	_ = os.WriteFile(bDoc, []byte("See [[index]] in folder B.\n"), 0o600)
	// c/doc.md has ambiguous [[index]] (untouched) and explicit [[a/index]] (rewritten).
	_ = os.WriteFile(cDoc, []byte("Ambig [[index]] vs explicit [[a/index]].\n"), 0o600)

	state, driver := testDriver(t)
	m5OpenWorkspace(t, driver, dir)

	aNew := filepath.Join(aDir, "my overview.md")
	if err := os.Rename(aIndex, aNew); err != nil {
		t.Fatal(err)
	}
	state.rewriteWorkspaceMarkdownLinks(aIndex, aNew)

	gotA, _ := os.ReadFile(aDoc)
	wantA := "\xef\xbb\xbfSee [[my overview]] and [link](my%20overview.md#top).\r\n"
	if string(gotA) != wantA {
		t.Fatalf("a/doc.md = %q, want %q", string(gotA), wantA)
	}
	gotB, _ := os.ReadFile(bDoc)
	if string(gotB) != "See [[index]] in folder B.\n" {
		t.Fatalf("b/doc.md was corrupted: %q", string(gotB))
	}
	gotC, _ := os.ReadFile(cDoc)
	if string(gotC) != "Ambig [[index]] vs explicit [[a/my overview]].\n" {
		t.Fatalf("c/doc.md = %q", string(gotC))
	}
}

func TestTrack4ChangesetBOMAndDirtyGuards(t *testing.T) {
	dir := canonicalTestDir(t)
	openPath := filepath.Join(dir, "open.md")
	closedPath := filepath.Join(dir, "closed.md")
	_ = os.WriteFile(openPath, []byte("\xef\xbb\xbfhello #old\r\n"), 0o600)
	_ = os.WriteFile(closedPath, []byte("\xef\xbb\xbfworld #old\r\n"), 0o600)

	state, driver := testDriver(t)
	m5OpenWorkspace(t, driver, dir)
	if !state.openFile(openPath) {
		t.Fatal(state.message)
	}

	// Open tab with BOM receives BOM-prefixed ProposedText: must emit SINGLE BOM.
	err := state.applySingleChangesetFile(changesetFileItem{
		RelSlash:     "open.md",
		AbsPath:      openPath,
		OriginalText: "\xef\xbb\xbfhello #old\r\n",
		ProposedText: "\xef\xbb\xbfhello #new\r\n",
	})
	if err != nil {
		t.Fatalf("apply open.md failed: %v", err)
	}
	rawOpen, _ := os.ReadFile(openPath)
	if string(rawOpen) != "\xef\xbb\xbfhello #new\r\n" {
		t.Fatalf("open.md BOM mismatch (double BOM?): % x", rawOpen)
	}

	// Dirty open tab rejected for disk-based changeset.
	state.session.Current().Replace("unsaved edit\r\n")
	if err := state.applySingleChangesetFile(changesetFileItem{
		RelSlash:     "open.md",
		AbsPath:      openPath,
		OriginalText: "hello #new\r\n",
		ProposedText: "hello #newer\r\n",
	}); err == nil {
		t.Fatal("expected dirty open tab to be rejected")
	}

	// Unopened BOM file receives stripped ProposedText: must PRESERVE BOM.
	if err := state.applySingleChangesetFile(changesetFileItem{
		RelSlash:     "closed.md",
		AbsPath:      closedPath,
		OriginalText: "world #old\r\n",
		ProposedText: "world #new\r\n",
	}); err != nil {
		t.Fatalf("apply closed.md failed: %v", err)
	}
	rawClosed, _ := os.ReadFile(closedPath)
	if string(rawClosed) != "\xef\xbb\xbfworld #new\r\n" {
		t.Fatalf("closed.md lost BOM: % x", rawClosed)
	}

	// Stale OriginalText rejected as conflict.
	if err := state.applySingleChangesetFile(changesetFileItem{
		RelSlash:     "closed.md",
		AbsPath:      closedPath,
		OriginalText: "stale text\r\n",
		ProposedText: "overwrite\r\n",
	}); !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("expected ErrConflict, got %v", err)
	}
}

func TestTrack4TypographyHeightEstimateAndPublishBridge(t *testing.T) {
	// CJK block height estimation should reflect rune width (~1.0em), not 3-byte UTF-8 length.
	cjk := strings.Repeat("中", 40)
	var doc markdown.Document
	doc.Parse(cjk)
	style := components.MarkdownStyle{Size: 16, LineHeight: 26}
	h := estimatePreviewBlockHeight(&doc, &doc.Blocks[0], style, 700, false)
	if h != 26 {
		t.Fatalf("40 CJK chars at 16px inside 700px estimated height=%v, want 26 (1 line)", h)
	}

	// Single-block and source selection copy + UploadImage callback wiring.
	dir := canonicalTestDir(t)
	assetsDir := filepath.Join(dir, "assets")
	_ = os.MkdirAll(assetsDir, 0o755)
	_ = os.WriteFile(filepath.Join(assetsDir, "pic.png"), makeTestPNGBytes(t, 12, 12, color.RGBA{R: 255, A: 255}), 0o600)
	mdPath := filepath.Join(dir, "post.md")
	_ = os.WriteFile(mdPath, []byte("First **bold** tail\n\n![pic](assets/pic.png)\n"), 0o600)

	state, driver := testDriver(t)
	m5OpenWorkspace(t, driver, dir)
	if !state.openFile(mdPath) {
		t.Fatal(state.message)
	}
	clickID(t, driver, editModeID)
	cur := state.session.Current()
	cur.Editor.SetSelection(text.Range{Start: 6, End: 14}) // **bold**
	if got := selectedMarkdownForCopy(state, cur); got != "**bold**" {
		t.Fatalf("source selectedMarkdownForCopy = %q, want **bold**", got)
	}
	cur.Editor.SetSelection(text.Range{})

	uploaded := 0
	state.imageHost.cfg = imagehost.Config{Mode: imagehost.ModeHTTP}
	state.imageHost.upload = func(ctx context.Context, cfg imagehost.Config, filename string, data []byte, contentType string) (string, error) {
		uploaded++
		return "https://cdn.example.com/" + filename, nil
	}
	if !copyActiveForPublish(state, exporthtml.PublishWeChat) {
		t.Fatalf("copyActiveForPublish failed: %q", state.message)
	}
	pumpAIUntil(t, driver, func() bool { return strings.Contains(driver.ClipboardHTML(), "https://cdn.example.com/pic.png") })
	if uploaded != 1 || !strings.Contains(driver.ClipboardHTML(), "https://cdn.example.com/pic.png") {
		t.Fatalf("expected UploadImage invoked once, uploaded=%d html=%s", uploaded, driver.ClipboardHTML())
	}
}

func TestTrack4AIGraphLinksOffsetAndRetryAndGhostText(t *testing.T) {
	// 1. runAIGraphLinksAction appends at len(committed), never byte 0.
	state, _ := testDriver(t)
	state.preferences.Labs.Graph = true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"\\n## 关联与标签\\n#go\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	state.ai.config = aiclient.Config{Provider: "ollama", BaseURL: srv.URL, Model: "gpt-test"}
	body := "---\ntitle: Demo\n---\n\nBody text.\n"
	state.session.Current().Replace(body)
	state.aiCtrl().runAIGraphLinksAction()
	active, ok := state.proposals.queue.Active(state.session.Current().ID)
	if !ok {
		t.Fatalf("expected queued AI proposal, msg=%q", state.message)
	}
	if active.Start != len(body) || active.End != len(body) {
		t.Fatalf("graph links range = [%d,%d], want [%d,%d]", active.Start, active.End, len(body), len(body))
	}
	state.aiCtrl().finishEditProposal(active, editproposal.StatusCancelled)

	// 2. Partial-error stream sets validationWarning on review card.
	target2, _, err := state.aiCtrl().prepareAITarget()
	if err != nil {
		t.Fatal(err)
	}
	p, _, err := state.aiCtrl().newAIProposal(target2, editproposal.SourceAI)
	if err != nil {
		t.Fatal(err)
	}
	p.Status = editproposal.StatusStreaming
	if err := state.aiCtrl().enqueueEditProposal(p, func() {}); err != nil {
		t.Fatal(err)
	}
	rev := state.proposals.reviews[p.ID]
	state.aiCtrl().appendProposalDelta(p.ID, "partial text")
	state.aiCtrl().completeAIProposalAttempt(p, aiRunParams{}, state.ai.config, nil, rev, aiclient.ChatRequest{}, errors.New("network reset"), false, 0)
	if rev.validationWarning == "" {
		t.Fatal("expected validationWarning on partial-error stream")
	}
	state.aiCtrl().finishEditProposal(p, editproposal.StatusCancelled)

	// 2b. Mermaid retry chains previous cancel/endStream so 250ms ticker never leaks.
	target3, _, err := state.aiCtrl().prepareAITarget()
	if err != nil {
		t.Fatal(err)
	}
	pm, _, err := state.aiCtrl().newAIProposal(target3, editproposal.SourceAI)
	if err != nil {
		t.Fatal(err)
	}
	pm.Status = editproposal.StatusStreaming
	endStreamCalled := false
	if err := state.aiCtrl().enqueueEditProposal(pm, func() { endStreamCalled = true }); err != nil {
		t.Fatal(err)
	}
	revm := state.proposals.reviews[pm.ID]
	state.aiCtrl().appendProposalDelta(pm.ID, "```mermaid\nnot_a_valid_diagram @@@\n```")
	state.aiCtrl().completeAIProposalAttempt(pm, aiRunParams{Target: target3, Instruction: "mermaid"}, state.ai.config, nil, revm, aiclient.ChatRequest{Prompt: "draw"}, nil, true, 0)
	state.aiCtrl().finishEditProposal(pm, editproposal.StatusCancelled)
	if !endStreamCalled {
		t.Fatal("Mermaid retry overwrote review.cancel without chaining previous endStream")
	}

	// 3. Ghost text supports virtual paragraph end offset (block.End == 0).
	state.preferences.Labs.GhostText = true
	state.mode = renderedMode
	state.rich = renderedEditor{
		active:       true,
		virtual:      true,
		documentID:   state.session.Current().ID,
		source:       body,
		input:        text.NewEditor(""),
		block:        markdownedit.Block{Kind: markdownedit.Paragraph, Start: 0, End: 0},
		virtualBlock: renderedVirtualBlock{start: len(body), end: len(body)},
	}
	off, ok := state.aiCtrl().currentGhostCaretByte()
	if !ok || off != len(body) {
		t.Fatalf("virtual paragraph ghost offset = (%d,%v), want (%d,true)", off, ok, len(body))
	}
}

func TestTrack4PanelsPerfHistoryRestoreStatsAndExtract(t *testing.T) {
	// 1. ContainsImageSyntax matches case-insensitively without allocation.
	if !markdownmedia.ContainsImageSyntax("hello <IMG src='a.png'>") || markdownmedia.ContainsImageSyntax("hello world") {
		t.Fatal("ContainsImageSyntax mismatch")
	}

	// 2. graph_view localAttempted prevents repeated empty-graph scans.
	state, _ := testDriver(t)
	state.preferences.Labs.Graph = true
	state.syncLocalGraph()
	if !state.panels.vaultGraph.localAttempted {
		t.Fatal("expected localAttempted=true after syncLocalGraph")
	}

	// 3. mediaThumb LRU evicts oldest single entry instead of clearing whole map.
	thumbs := make(map[string]mediaThumbEntry, maxMediaThumbCache)
	for i := range maxMediaThumbCache {
		thumbs[fmt.Sprintf("img-%d.png", i)] = mediaThumbEntry{loaded: true, lastUsed: uint64(i + 1), byteCost: 16}
	}
	evictMediaThumbLRU(thumbs, 16)
	if len(thumbs) != maxMediaThumbCache-1 {
		t.Fatalf("LRU evicted too many entries: len=%d, want %d", len(thumbs), maxMediaThumbCache-1)
	}
	if _, exists := thumbs["img-0.png"]; exists {
		t.Fatal("LRU did not evict oldest entry img-0.png")
	}
	big := gfx.Bitmap{Pix: make([]byte, 800*400*4), Width: 800, Height: 400, Stride: 800 * 4, ID: 7}
	small := downsampleMediaThumb(big, maxMediaThumbDim)
	if small.Width != maxMediaThumbDim || small.Height != 192 || small.ID == 0 || small.ID == big.ID {
		t.Fatalf("downsampleMediaThumb = %dx%d id=%d, want %dx192 distinct non-zero id", small.Width, small.Height, small.ID, maxMediaThumbDim)
	}

	// 4. Local history restore normalizes LF snapshot into CRLF document without ErrNewlineMismatch.
	t.Setenv("MARKSTACK_SNAPSHOTS_DIR", t.TempDir())
	dir := canonicalTestDir(t)
	docPath := filepath.Join(dir, "crlf.md")
	_ = os.WriteFile(docPath, []byte("current\r\nline\r\n"), 0o600)
	state2, _ := testDriver(t)
	state2.persistence.snapshots = session.SnapshotStore{Dir: session.DefaultSnapshotDir()}
	_, _ = state2.persistence.snapshots.RecordWithReason(docPath, []byte("old\nunix\n"), session.SnapshotReasonManual)
	if !state2.openFile(docPath) {
		t.Fatal(state2.message)
	}
	state2.openLocalHistory()
	if !state2.restoreLocalSnapshot(0) {
		t.Fatalf("restoreLocalSnapshot failed across newline mismatch: %q", state2.message)
	}
	if got := state2.session.Current().Text(); got != "old\r\nunix\r\n" {
		t.Fatalf("restored text = %q, want CRLF normalized", got)
	}

	// 5. English & non-Markdown selection word count shown in statusDocumentStats.
	txtPath := filepath.Join(dir, "plain.txt")
	_ = os.WriteFile(txtPath, []byte("one two three four\n"), 0o600)
	if !state2.openFile(txtPath) {
		t.Fatal(state2.message)
	}
	state2.mode = editMode
	state2.preferences.Language = "en"
	state2.session.Current().Editor.SetSelection(text.Range{Start: 0, End: 7}) // "one two"
	label := state2.statusDocumentStats(true)
	if !strings.Contains(label, "Sel 2 / 4 words") {
		t.Fatalf("English plain text selection stats = %q", label)
	}

	// 6. refactor_extract never overwrites stem-99.md and preserves UTF-8 BOM.
	extractDir := canonicalTestDir(t)
	_ = os.WriteFile(filepath.Join(extractDir, "topic.md"), []byte("orig"), 0o600)
	for i := 2; i <= 100; i++ {
		_ = os.WriteFile(filepath.Join(extractDir, fmt.Sprintf("topic-%d.md", i)), []byte(fmt.Sprintf("keep-%d", i)), 0o600)
	}
	srcPath := filepath.Join(extractDir, "main.md")
	_ = os.WriteFile(srcPath, []byte("\xef\xbb\xbf# Intro\r\n\r\n## topic\r\n\r\nExtracted body.\r\n"), 0o600)
	state3, driver3 := testDriver(t)
	m5OpenWorkspace(t, driver3, extractDir)
	if !state3.openFile(srcPath) {
		t.Fatal(state3.message)
	}
	state3.mode = editMode
	idx := strings.Index(state3.session.Current().Text(), "## topic")
	state3.session.Current().Editor.MoveTo(len([]rune(state3.session.Current().Text()[:idx])), false)
	state3.extractCurrentSectionToNote()

	keep99, _ := os.ReadFile(filepath.Join(extractDir, "topic-99.md"))
	if string(keep99) != "keep-99" {
		t.Fatalf("topic-99.md was overwritten: %q", string(keep99))
	}
	got101, err := os.ReadFile(filepath.Join(extractDir, "topic-101.md"))
	if err != nil || !bytes.HasPrefix(got101, []byte("\xef\xbb\xbf")) || !strings.Contains(string(got101), "Extracted body.\r\n") {
		t.Fatalf("topic-101.md missing or BOM/CRLF lost: err=%v raw=%q", err, string(got101))
	}

	// 6b. Subdirectory extraction uses OS-native relative path (workspace.CreateMarkdown Windows contract).
	subDir := filepath.Join(extractDir, "nested", "chapter")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	subStem, err := workspace.CreateUniqueExtractedNote(extractDir, subDir, "part", []byte("# Part\n"))
	if err != nil || subStem != "part" {
		t.Fatalf("subdirectory createUniqueExtractedNote = (%q, %v), want (part, nil)", subStem, err)
	}
	if subRaw, err := os.ReadFile(filepath.Join(subDir, "part.md")); err != nil || string(subRaw) != "# Part\n" {
		t.Fatalf("nested/chapter/part.md = (%q, %v)", string(subRaw), err)
	}

	// 7. Hover preview negative cache avoids repeated failed resolution within TTL.
	state3.panels.hoverPreview.lastFailedDest = ""
	if state3.showHoverPreviewForLink("markstack-wikilink://missing-note-xyz", ui.Rect{Width: 20, Height: 16}) {
		t.Fatal("missing wikilink should not show hover preview")
	}
	if state3.panels.hoverPreview.lastFailedDest != "markstack-wikilink://missing-note-xyz" || time.Since(state3.panels.hoverPreview.lastFailedAt) > time.Second {
		t.Fatalf("hover preview did not record negative cache: %+v", state3.panels.hoverPreview.lastFailedDest)
	}
}

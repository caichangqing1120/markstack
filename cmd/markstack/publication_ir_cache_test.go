package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"markstack/internal/exporthtml"
	"markstack/internal/i18n"
	"markstack/internal/publication"
	"markstack/internal/remotemedia"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func h100PNG(t *testing.T, c color.RGBA, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func h100Write(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func h100Request(root, docPath string, roots []string, source string, target publication.Target, cssPath string) publicationRequest {
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	if resolved, err := workspace.CanonicalLocation(docPath); err == nil {
		docPath = resolved
	}
	canonicalRoots := make([]string, len(roots))
	for i, entry := range roots {
		if resolved, err := filepath.EvalSymlinks(entry); err == nil {
			canonicalRoots[i] = resolved
		} else {
			canonicalRoots[i] = entry
		}
	}
	return publicationRequest{
		access:   assetAccess{root: root, path: docPath, saved: docPath, roots: canonicalRoots},
		title:    "note",
		original: source,
		source:   source,
		options:  publicationSettings{Target: target, Paper: "A4", Preset: "standard"},
		prefs:    session.DefaultPreferences(),
		html:     exporthtml.Options{},
		profile:  session.ExportTemplate{CSSFile: cssPath},
		locale:   i18n.ZhCN,
	}
}

func h100InstallCounters(t *testing.T) (contentCalls, contentBytes, probeOpens *int) {
	t.Helper()
	calls, total, probes := 0, 0, 0
	workspace.AssetIOHook = func(probeOpen, contentRead bool, bytesRead int) {
		if probeOpen {
			probes++
		}
		if contentRead {
			calls++
			total += bytesRead
		}
	}
	remotemedia.CacheReadHook = func(bytesRead int) {
		calls++
		total += bytesRead
	}
	t.Cleanup(func() {
		workspace.AssetIOHook = nil
		remotemedia.CacheReadHook = nil
		testAfterCheckImageHook = nil
		testAfterImageLoadHook = nil
	})
	return &calls, &total, &probes
}

func h100AssertImage(t *testing.T, label string, out publicationResult, pngData []byte) {
	t.Helper()
	want, err := decodeRichImage(pngData)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.images) != 1 {
		t.Fatalf("%s: preview images = %d, want 1", label, len(out.images))
	}
	for _, bitmap := range out.images {
		if bitmap.Width != want.Width || bitmap.Height != want.Height || !bytes.Equal(bitmap.Pix, want.Pix) {
			t.Fatalf("%s: thumbnail %dx%d does not match expected %dx%d image", label, bitmap.Width, bitmap.Height, want.Width, want.Height)
		}
	}
}

func h100AssertProofMatches(t *testing.T, label string, got, want publicationResult) {
	t.Helper()
	if !reflect.DeepEqual(got.proof, want.proof) {
		t.Fatalf("%s: proof differs from expected control render", label)
	}
}

func TestH100PublicationIRCacheCompoundAndRealtimeInputs(t *testing.T) {
	root := t.TempDir()
	ext := filepath.Join(filepath.Dir(root), "ext")
	docPath := filepath.Join(root, "note.md")
	doc := "# 标题\n\n![a](assets/a.png)\n\n![b](../ext/b.png)\n\n![[embedded_note]]\n\n[@ref]\n"
	h100Write(t, docPath, []byte(doc))
	h100Write(t, filepath.Join(root, "assets", "a.png"), h100PNG(t, color.RGBA{200, 20, 20, 255}, 24, 16))
	h100Write(t, filepath.Join(ext, "b.png"), h100PNG(t, color.RGBA{20, 200, 20, 255}, 24, 16))
	h100Write(t, filepath.Join(root, "embedded_note.md"), []byte("嵌入笔记 A\n"))
	h100Write(t, filepath.Join(root, "refs.bib"), []byte("@book{ref,\n  title = {Book A},\n  author = {Author},\n  year = {2024}\n}\n"))
	cssPath := filepath.Join(root, "custom.css")
	h100Write(t, cssPath, []byte("body { font-size: 12pt; }\n"))
	calls, totalBytes, probes := h100InstallCounters(t)

	r := h100Request(root, docPath, []string{ext}, doc, publication.PDF, cssPath)
	out, err := r.render(context.Background())
	if err != nil {
		t.Fatalf("first render: %v", err)
	}
	if out.irCache == nil || !out.irCache.cacheable || *calls == 0 {
		t.Fatalf("first render did not build cache: cache=%v calls=%d", out.irCache, *calls)
	}
	r.irCache = out.irCache
	if out.proof.Images != nil || len(out.images) == 0 {
		t.Fatalf("preview images not frozen: proof=%d images=%d", len(out.proof.Images), len(out.images))
	}
	presentLocal := 0
	for _, dep := range r.irCache.localDeps {
		if dep.present {
			presentLocal++
		}
	}
	if presentLocal < 2 {
		t.Fatalf("expected relative and external image deps, got %+v", r.irCache.localDeps)
	}

	// Four consecutive cache-hit re-layouts (renders 2-5 of the H100 scenario)
	// must reuse the frozen master IR with zero image content reads and exactly
	// one zero-byte probe per present local image.
	relayouts := []struct {
		label  string
		mutate func(*publicationSettings)
	}{
		{"paper Letter", func(s *publicationSettings) { s.Paper = "Letter" }},
		{"paper A5 margin 18 body 11pt", func(s *publicationSettings) { s.Paper = "A5"; s.Margin = 18; s.BodyPt = 11 }},
		{"paper A4 margin 24 body 12pt", func(s *publicationSettings) { s.Paper = "A4"; s.Margin = 24; s.BodyPt = 12 }},
		{"paper Letter margin 30 body 10pt", func(s *publicationSettings) { s.Paper = "Letter"; s.Margin = 30; s.BodyPt = 10 }},
	}
	previousOutput := out.data
	for index, step := range relayouts {
		*calls, *totalBytes, *probes = 0, 0, 0
		step.mutate(&r.options)
		master := r.irCache.masterDoc
		hit, err := r.render(context.Background())
		if err != nil {
			t.Fatalf("re-layout %d (%s): %v", index+2, step.label, err)
		}
		if *calls != 0 || *totalBytes != 0 {
			t.Fatalf("re-layout %d (%s) read image content: calls=%d bytes=%d", index+2, step.label, *calls, *totalBytes)
		}
		if *probes != presentLocal {
			t.Fatalf("re-layout %d (%s) probe opens = %d, want %d", index+2, step.label, *probes, presentLocal)
		}
		if hit.irCache != r.irCache || hit.irCache == nil || hit.irCache.masterDoc != master {
			t.Fatalf("re-layout %d (%s) did not reuse the frozen master IR", index+2, step.label)
		}
		if hit.proof.Images != nil || len(hit.images) == 0 || len(hit.data) == 0 || bytes.Equal(hit.data, previousOutput) {
			t.Fatalf("re-layout %d (%s) did not re-layout fresh preview output", index+2, step.label)
		}
		previousOutput = hit.data
		r.irCache = hit.irCache
	}

	// Embedded note changes invalidate through expandedSHA on the next render.
	h100Write(t, filepath.Join(root, "embedded_note.md"), []byte("嵌入笔记 B 更新\n"))
	*calls, *totalBytes, *probes = 0, 0, 0
	out, err = r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls == 0 || !strings.Contains(out.source, "嵌入笔记 B 更新") {
		t.Fatalf("embedded note change not re-read: calls=%d source=%q", *calls, out.source)
	}
	r.irCache = out.irCache

	// BibTeX changes also invalidate and re-render live.
	h100Write(t, filepath.Join(root, "refs.bib"), []byte("@book{ref,\n  title = {Book B},\n  author = {Author},\n  year = {2025}\n}\n"))
	*calls, *totalBytes, *probes = 0, 0, 0
	out, err = r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls == 0 {
		t.Fatal("bib change did not trigger a cache miss")
	}
	r.irCache = out.irCache

	// Template CSS is re-read on every render even when the IR cache hits.
	beforeCSS := append([]byte(nil), out.data...)
	h100Write(t, cssPath, []byte("body { font-size: 16pt; }\n"))
	*calls, *totalBytes, *probes = 0, 0, 0
	out, err = r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 0 || *probes != presentLocal {
		t.Fatalf("template change should keep image cache hit: calls=%d probes=%d", *calls, *probes)
	}
	if bytes.Equal(out.data, beforeCSS) {
		t.Fatal("template CSS change did not affect layout output")
	}
}

func TestH100PublicationIRCacheLocalInvalidation(t *testing.T) {
	root := t.TempDir()
	docPath := filepath.Join(root, "note.md")
	doc := "![a](assets/a.png)\n\n![missing](assets/missing.png)\n"
	h100Write(t, docPath, []byte(doc))
	imagePath := filepath.Join(root, "assets", "a.png")
	missingPath := filepath.Join(root, "assets", "missing.png")
	imgA := h100PNG(t, color.RGBA{10, 30, 200, 255}, 24, 16)
	imgB := h100PNG(t, color.RGBA{220, 180, 10, 255}, 32, 24)
	h100Write(t, imagePath, imgA)
	calls, totalBytes, probes := h100InstallCounters(t)
	r := h100Request(root, docPath, nil, doc, publication.PDF, "")
	out, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if out.irCache == nil {
		t.Fatal("initial missing+present doc did not cache")
	}
	r.irCache = out.irCache
	present := 0
	for _, dep := range r.irCache.localDeps {
		if dep.present {
			present++
		}
	}
	if present != 1 {
		t.Fatalf("present local deps = %d, want 1", present)
	}
	*calls, *totalBytes, *probes = 0, 0, 0
	if _, err := r.render(context.Background()); err != nil {
		t.Fatal(err)
	}
	if *calls != 0 || *totalBytes != 0 || *probes != present {
		t.Fatalf("hit reads: calls=%d bytes=%d probes=%d want %d", *calls, *totalBytes, *probes, present)
	}
	// Replace image content -> invalidation.
	h100Write(t, imagePath, imgB)
	*calls, *totalBytes, *probes = 0, 0, 0
	out, err = r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls == 0 || out.irCache == nil {
		t.Fatalf("content replacement did not invalidate: calls=%d cache=%v", *calls, out.irCache)
	}
	r.irCache = out.irCache
	// Delete image -> invalidation; missing becomes present.
	if err := os.Remove(imagePath); err != nil {
		t.Fatal(err)
	}
	*calls, *totalBytes, *probes = 0, 0, 0
	out, err = r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if out.irCache == nil || out.irCache.localDeps[0].present {
		t.Fatalf("deletion did not invalidate cache: cache=%v", out.irCache)
	}
	r.irCache = out.irCache
	*calls, *totalBytes, *probes = 0, 0, 0
	if _, err := r.render(context.Background()); err != nil {
		t.Fatal(err)
	}
	if *calls != 0 || *totalBytes != 0 || *probes != 0 {
		t.Fatalf("missing-image hit reads: calls=%d bytes=%d probes=%d", *calls, *totalBytes, *probes)
	}
	// Restore missing image -> present false -> true invalidates.
	h100Write(t, missingPath, imgB)
	*calls, *totalBytes, *probes = 0, 0, 0
	out, err = r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls == 0 || out.irCache == nil {
		t.Fatalf("restored missing image did not invalidate: calls=%d cache=%v", *calls, out.irCache)
	}
	r.irCache = out.irCache
	*calls, *totalBytes, *probes = 0, 0, 0
	if _, err := r.render(context.Background()); err != nil {
		t.Fatal(err)
	}
	if *calls != 0 || *totalBytes != 0 {
		t.Fatalf("final hit reads: calls=%d bytes=%d", *calls, *totalBytes)
	}
}

type h100RemoteState struct {
	ok     bool
	digest string
	size   int64
	data   []byte
	calls  int
	meta   int
}

func (s *h100RemoteState) cached(string) ([]byte, error) {
	s.calls++
	if !s.ok {
		return nil, errors.New("remote image not cached")
	}
	return s.data, nil
}

func (s *h100RemoteState) remoteMeta(string) (string, int64, bool) {
	s.meta++
	if !s.ok {
		return "", 0, false
	}
	return s.digest, s.size, true
}

func (s *h100RemoteState) set(data []byte) {
	s.ok, s.data = true, data
	sum := sha256.Sum256(data)
	s.digest, s.size = hex.EncodeToString(sum[:]), int64(len(data))
}

func TestH100PublicationIRCacheRemoteInvalidation(t *testing.T) {
	root := t.TempDir()
	docPath := filepath.Join(root, "note.md")
	doc := "![r](https://example.com/a.png)\n"
	h100Write(t, docPath, []byte(doc))
	state := &h100RemoteState{}
	h100InstallCounters(t)
	r := h100Request(root, docPath, nil, doc, publication.PDF, "")
	r.cached = state.cached
	r.remoteMeta = state.remoteMeta
	// Uncached remote image fails export, never caches.
	if _, err := r.render(context.Background()); err == nil {
		t.Fatal("uncached remote image unexpectedly succeeded")
	}
	imgA := h100PNG(t, color.RGBA{30, 30, 200, 255}, 24, 16)
	state.set(imgA)
	out, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if out.irCache == nil || len(out.irCache.remoteDeps) != 1 || !out.irCache.remoteDeps[0].ok {
		t.Fatalf("remote cache not built: %+v", out.irCache)
	}
	r.irCache = out.irCache
	state.calls, state.meta = 0, 0
	if _, err := r.render(context.Background()); err != nil {
		t.Fatal(err)
	}
	if state.calls != 0 || state.meta == 0 {
		t.Fatalf("remote hit called cached=%d meta=%d", state.calls, state.meta)
	}
	// Remote metadata changes A -> B invalidates and re-reads.
	imgB := h100PNG(t, color.RGBA{200, 30, 30, 255}, 28, 20)
	state.set(imgB)
	state.calls = 0
	out, err = r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if state.calls == 0 || out.irCache == nil {
		t.Fatalf("remote update did not invalidate: calls=%d cache=%v", state.calls, out.irCache)
	}
	// Fail-closed: opaque cached closure without remoteMeta disables caching.
	r2 := r
	r2.irCache = nil
	r2.remoteMeta = nil
	r2.cached = state.cached
	if out, err := r2.render(context.Background()); err != nil {
		t.Fatal(err)
	} else if out.irCache != nil {
		t.Fatal("opaque cached closure without remoteMeta was cached")
	}
}

func TestH100PublicationIRCacheConcurrencyBarriers(t *testing.T) {
	root := t.TempDir()
	docPath := filepath.Join(root, "note.md")
	doc := "![a](assets/a.png)\n"
	h100Write(t, docPath, []byte(doc))
	imagePath := filepath.Join(root, "assets", "a.png")
	imgA := h100PNG(t, color.RGBA{10, 200, 10, 255}, 24, 16)
	imgB := h100PNG(t, color.RGBA{200, 10, 10, 255}, 30, 22)
	h100Write(t, imagePath, imgA)
	calls, totalBytes, probes := h100InstallCounters(t)
	_ = probes

	controlA, err := h100Request(root, docPath, nil, doc, publication.PDF, "").render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if controlA.irCache == nil {
		t.Fatal("control A render did not build cache")
	}
	h100Write(t, imagePath, imgB)
	controlB, err := h100Request(root, docPath, nil, doc, publication.PDF, "").render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if controlB.irCache == nil {
		t.Fatal("control B render did not build cache")
	}
	h100Write(t, imagePath, imgA)

	// (a) Swap to B after check read A, before prepare/compile.
	r := h100Request(root, docPath, nil, doc, publication.PDF, "")
	testAfterCheckImageHook = func() {
		h100Write(t, imagePath, imgB)
	}
	*calls, *totalBytes = 0, 0
	out, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 1 || *totalBytes != len(imgA) {
		t.Fatalf("barrier(a) current round reads = %d calls / %d bytes, want single read of A (%d bytes)", *calls, *totalBytes, len(imgA))
	}
	h100AssertImage(t, "barrier(a) current round", out, imgA)
	h100AssertProofMatches(t, "barrier(a) current round", out, controlA)
	if out.irCache != nil {
		t.Fatal("TOCTOU change after check still froze cache")
	}
	testAfterCheckImageHook = nil
	r.irCache = out.irCache
	*calls, *totalBytes = 0, 0
	out, err = r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 1 || *totalBytes != len(imgB) || out.irCache == nil || out.irCache.localDeps[0].size != int64(len(imgB)) {
		t.Fatalf("barrier(a) next render did not read B: calls=%d bytes=%d cache=%+v", *calls, *totalBytes, out.irCache)
	}
	h100AssertImage(t, "barrier(a) next round", out, imgB)
	h100AssertProofMatches(t, "barrier(a) next round", out, controlB)

	// (b) Swap to B after image load, before freeze.
	h100Write(t, imagePath, imgA)
	r = h100Request(root, docPath, nil, doc, publication.PDF, "")
	testAfterImageLoadHook = func() {
		h100Write(t, imagePath, imgB)
	}
	*calls, *totalBytes = 0, 0
	out, err = r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 1 || *totalBytes != len(imgA) {
		t.Fatalf("barrier(b) current round reads = %d calls / %d bytes, want single read of A (%d bytes)", *calls, *totalBytes, len(imgA))
	}
	h100AssertImage(t, "barrier(b) current round", out, imgA)
	h100AssertProofMatches(t, "barrier(b) current round", out, controlA)
	if out.irCache != nil {
		t.Fatal("TOCTOU change before freeze still published cache")
	}
	testAfterImageLoadHook = nil
	r.irCache = out.irCache
	*calls, *totalBytes = 0, 0
	out, err = r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 1 || *totalBytes != len(imgB) {
		t.Fatalf("barrier(b) next render reads = %d calls / %d bytes, want B (%d bytes)", *calls, *totalBytes, len(imgB))
	}
	h100AssertImage(t, "barrier(b) next round", out, imgB)
	h100AssertProofMatches(t, "barrier(b) next round", out, controlB)
	if out.irCache == nil || out.irCache.localDeps[0].size != int64(len(imgB)) {
		t.Fatalf("render after tail barrier did not cache B: %+v", out.irCache)
	}
}

func TestH100PublicationIRCacheRemoteConcurrencyBarriers(t *testing.T) {
	root := t.TempDir()
	docPath := filepath.Join(root, "note.md")
	doc := "![r](https://example.com/a.png)\n"
	h100Write(t, docPath, []byte(doc))
	state := &h100RemoteState{}
	h100InstallCounters(t)
	imgA := h100PNG(t, color.RGBA{30, 30, 200, 255}, 24, 16)
	imgB := h100PNG(t, color.RGBA{200, 30, 30, 255}, 30, 22)
	newRemoteRequest := func() publicationRequest {
		r := h100Request(root, docPath, nil, doc, publication.PDF, "")
		r.cached = state.cached
		r.remoteMeta = state.remoteMeta
		return r
	}
	state.set(imgA)
	controlA, err := newRemoteRequest().render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if controlA.irCache == nil {
		t.Fatal("remote control A did not cache")
	}
	state.set(imgB)
	controlB, err := newRemoteRequest().render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if controlB.irCache == nil {
		t.Fatal("remote control B did not cache")
	}

	// Remote build-tail barrier: swap to B after remote load, before freeze.
	state.set(imgA)
	r := newRemoteRequest()
	testAfterImageLoadHook = func() {
		state.set(imgB)
	}
	state.calls = 0
	out, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if state.calls != 1 {
		t.Fatalf("remote barrier(b) current round cached reads = %d, want 1 (A)", state.calls)
	}
	h100AssertProofMatches(t, "remote barrier(b) current round", out, controlA)
	if out.irCache != nil {
		t.Fatal("remote TOCTOU change before freeze still published cache")
	}
	testAfterImageLoadHook = nil
	state.calls = 0
	out, err = r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if state.calls != 1 {
		t.Fatalf("remote barrier(b) next render cached reads = %d, want 1 (B)", state.calls)
	}
	h100AssertProofMatches(t, "remote barrier(b) next round", out, controlB)
	if out.irCache == nil || out.irCache.remoteDeps[0].size != int64(len(imgB)) {
		t.Fatalf("remote render after tail barrier did not cache B: %+v", out.irCache)
	}
}

func TestH100PublicationIRCacheDOCXReusesFrozenBytes(t *testing.T) {
	root := t.TempDir()
	docPath := filepath.Join(root, "note.md")
	doc := "![a](assets/a.png)\n\n正文 **加粗**。\n"
	h100Write(t, docPath, []byte(doc))
	imagePath := filepath.Join(root, "assets", "a.png")
	h100Write(t, imagePath, h100PNG(t, color.RGBA{90, 90, 200, 255}, 24, 16))
	calls, totalBytes, probes := h100InstallCounters(t)
	r := h100Request(root, docPath, nil, doc, publication.DOCX, "")
	out, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if out.irCache == nil || *calls == 0 {
		t.Fatalf("docx cache build failed: calls=%d cache=%v", *calls, out.irCache)
	}
	r.irCache = out.irCache
	*calls, *totalBytes, *probes = 0, 0, 0
	r.options.Margin = 18
	hit, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 0 || *totalBytes != 0 || *probes != 1 || hit.irCache != r.irCache || len(hit.data) == 0 {
		t.Fatalf("docx hit: calls=%d bytes=%d probes=%d cache=%v", *calls, *totalBytes, *probes, hit.irCache == r.irCache)
	}
}

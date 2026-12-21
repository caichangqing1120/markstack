package main

import (
	"bytes"
	"context"
	"image/color"
	"path/filepath"
	"testing"

	"markstack/internal/publication"
)

// TestH100PublicationIRCacheRichHTMLDOCX guards the RichHTML (.mh) DOCX IR
// cache: consecutive relayouts must reuse the frozen master IR with zero image
// content reads, and replacing the image must invalidate the cache.
func TestH100PublicationIRCacheRichHTMLDOCX(t *testing.T) {
	root := t.TempDir()
	docPath := filepath.Join(root, "note.mh")
	doc := "<p>正文 <strong>加粗</strong></p><p><img src=\"assets/a.png\" alt=\"a\"></p>\n"
	h100Write(t, docPath, []byte(doc))
	imagePath := filepath.Join(root, "assets", "a.png")
	imgA := h100PNG(t, color.RGBA{40, 140, 220, 255}, 24, 16)
	imgB := h100PNG(t, color.RGBA{220, 60, 40, 255}, 32, 20)
	h100Write(t, imagePath, imgA)
	calls, totalBytes, probes := h100InstallCounters(t)

	r := h100Request(root, docPath, nil, doc, publication.DOCX, "")
	r.rich = true
	out, err := r.render(context.Background())
	if err != nil {
		t.Fatalf("first render: %v", err)
	}
	if out.irCache == nil || !out.irCache.cacheable || *calls == 0 {
		t.Fatalf("rich docx cache build failed: calls=%d cache=%+v", *calls, out.irCache)
	}
	if len(out.irCache.localDeps) != 1 || !out.irCache.localDeps[0].present || out.irCache.localDeps[0].size != int64(len(imgA)) {
		t.Fatalf("rich docx local deps = %+v", out.irCache.localDeps)
	}
	r.irCache = out.irCache
	present := h100PresentLocal(r.irCache)
	if present != 1 {
		t.Fatalf("present local deps = %d, want 1", present)
	}

	// Consecutive relayouts must hit the cache with zero image reads/bytes.
	r.options.Margin = 18
	h100AssertCacheHit(t, "rich docx relayout 1", r, false, calls, totalBytes, probes, present)
	r.options.Margin = 22
	h100AssertCacheHit(t, "rich docx relayout 2", r, false, calls, totalBytes, probes, present)

	// Replacing the image content must invalidate and read the new bytes once.
	h100Write(t, imagePath, imgB)
	*calls, *totalBytes, *probes = 0, 0, 0
	r.options.Margin = 26
	updated, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls == 0 || *totalBytes != len(imgB) {
		t.Fatalf("rich docx image replacement not re-read: calls=%d bytes=%d want %d", *calls, *totalBytes, len(imgB))
	}
	if updated.irCache == nil || !updated.irCache.cacheable || len(updated.irCache.localDeps) != 1 || updated.irCache.localDeps[0].size != int64(len(imgB)) {
		t.Fatalf("rich docx updated cache = %+v", updated.irCache)
	}
	controlReq := h100Request(root, docPath, nil, doc, publication.DOCX, "")
	controlReq.rich = true
	control, err := controlReq.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(updated.data, control.data) {
		t.Fatal("rich docx output after image replacement differs from a fresh render")
	}
	r.irCache = updated.irCache
	present = h100PresentLocal(r.irCache)
	r.options.Margin = 30
	h100AssertCacheHit(t, "rich docx hit after replacement", r, false, calls, totalBytes, probes, present)
}

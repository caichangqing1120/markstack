package publication

import (
	"bytes"
	"context"
	"image/color"
	"path/filepath"
	"testing"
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

	r := h100Request(root, docPath, nil, doc, DOCX, "")
	r.Rich = true
	out, err := r.Render(context.Background())
	if err != nil {
		t.Fatalf("first render: %v", err)
	}
	if out.IRCache == nil || !out.IRCache.cacheable || *calls == 0 {
		t.Fatalf("rich docx cache build failed: calls=%d cache=%+v", *calls, out.IRCache)
	}
	if len(out.IRCache.localDeps) != 1 || !out.IRCache.localDeps[0].present || out.IRCache.localDeps[0].size != int64(len(imgA)) {
		t.Fatalf("rich docx local deps = %+v", out.IRCache.localDeps)
	}
	r.IRCache = out.IRCache
	present := h100PresentLocal(r.IRCache)
	if present != 1 {
		t.Fatalf("present local deps = %d, want 1", present)
	}

	// Consecutive relayouts must hit the cache with zero image reads/bytes.
	r.Options.Margin = 18
	h100AssertCacheHit(t, "rich docx relayout 1", r, false, calls, totalBytes, probes, present)
	r.Options.Margin = 22
	h100AssertCacheHit(t, "rich docx relayout 2", r, false, calls, totalBytes, probes, present)

	// Replacing the image content must invalidate and read the new bytes once.
	h100Write(t, imagePath, imgB)
	*calls, *totalBytes, *probes = 0, 0, 0
	r.Options.Margin = 26
	updated, err := r.Render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls == 0 || *totalBytes != len(imgB) {
		t.Fatalf("rich docx image replacement not re-read: calls=%d bytes=%d want %d", *calls, *totalBytes, len(imgB))
	}
	if updated.IRCache == nil || !updated.IRCache.cacheable || len(updated.IRCache.localDeps) != 1 || updated.IRCache.localDeps[0].size != int64(len(imgB)) {
		t.Fatalf("rich docx updated cache = %+v", updated.IRCache)
	}
	controlReq := h100Request(root, docPath, nil, doc, DOCX, "")
	controlReq.Rich = true
	control, err := controlReq.Render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(updated.Data, control.Data) {
		t.Fatal("rich docx output after image replacement differs from a fresh render")
	}
	r.IRCache = updated.IRCache
	present = h100PresentLocal(r.IRCache)
	r.Options.Margin = 30
	h100AssertCacheHit(t, "rich docx hit after replacement", r, false, calls, totalBytes, probes, present)
}

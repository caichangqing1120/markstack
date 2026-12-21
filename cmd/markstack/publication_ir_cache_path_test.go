package main

import (
	"context"
	"image/color"
	"path/filepath"
	"testing"

	"markstack/internal/publication"
)

// TestH100PublicationIRCacheMixedRelativeImageSpellings guards the single-read
// contract when one document spells the same local image as both "./assets/a.png"
// and "assets/a.png". Check, prepare, compile and thumbnails must share one
// canonical key: an A->B swap between check and prepare is consumed as A for the
// whole round, the mismatched cache is refused, and the next round reads B once.
func TestH100PublicationIRCacheMixedRelativeImageSpellings(t *testing.T) {
	root := t.TempDir()
	docPath := filepath.Join(root, "note.md")
	doc := "![dot](./assets/a.png)\n\n![plain](assets/a.png)\n"
	h100Write(t, docPath, []byte(doc))
	imagePath := filepath.Join(root, "assets", "a.png")
	imgA := h100PNG(t, color.RGBA{15, 200, 15, 255}, 24, 16)
	imgB := h100PNG(t, color.RGBA{200, 15, 15, 255}, 30, 22)
	h100Write(t, imagePath, imgA)
	calls, totalBytes, probes := h100InstallCounters(t)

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

	// Swap to B after check read A, before prepare and compile run.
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
		t.Fatalf("mixed spellings current round reads = %d calls / %d bytes, want single read of A (%d bytes)", *calls, *totalBytes, len(imgA))
	}
	h100AssertImage(t, "mixed spellings current round", out, imgA)
	h100AssertProofMatches(t, "mixed spellings current round", out, controlA)
	if out.irCache != nil {
		t.Fatal("TOCTOU change after check still froze cache for mixed spellings")
	}
	testAfterCheckImageHook = nil

	// Next round must read B once and freeze a single canonical dependency.
	r.irCache = out.irCache
	*calls, *totalBytes = 0, 0
	out, err = r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 1 || *totalBytes != len(imgB) {
		t.Fatalf("mixed spellings next round reads = %d calls / %d bytes, want single read of B (%d bytes)", *calls, *totalBytes, len(imgB))
	}
	h100AssertImage(t, "mixed spellings next round", out, imgB)
	h100AssertProofMatches(t, "mixed spellings next round", out, controlB)
	if out.irCache == nil || len(out.irCache.localDeps) != 1 || out.irCache.localDeps[0].size != int64(len(imgB)) {
		t.Fatalf("mixed spellings did not freeze one canonical dependency: %+v", out.irCache)
	}

	// Cache hit reuses the frozen bytes with zero image content reads and one probe.
	r.irCache = out.irCache
	*calls, *totalBytes, *probes = 0, 0, 0
	hit, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 0 || *totalBytes != 0 || *probes != 1 || hit.irCache != r.irCache {
		t.Fatalf("mixed spellings cache hit: calls=%d bytes=%d probes=%d reused=%v", *calls, *totalBytes, *probes, hit.irCache == r.irCache)
	}
}

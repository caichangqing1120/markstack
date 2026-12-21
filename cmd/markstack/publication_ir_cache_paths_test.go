package main

import (
	"bytes"
	"context"
	"image/color"
	"path/filepath"
	"testing"

	"markstack/internal/publication"
	"markstack/internal/workspace"
)

func TestH100PublicationIRCacheWorkspaceFallbackPathOverride(t *testing.T) {
	root := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	subDir := filepath.Join(root, "sub")
	docPath := filepath.Join(subDir, "note.md")
	doc := "![x](pic.png)\n"
	h100Write(t, docPath, []byte(doc))
	rootImage := filepath.Join(root, "pic.png")
	subImage := filepath.Join(subDir, "pic.png")
	imgA := h100PNG(t, color.RGBA{20, 120, 220, 255}, 24, 16)
	imgB := h100PNG(t, color.RGBA{220, 120, 20, 255}, 32, 20)
	h100Write(t, rootImage, imgA)
	calls, totalBytes, probes := h100InstallCounters(t)

	r := h100Request(root, docPath, nil, doc, publication.PDF, "")
	controlA, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if controlA.irCache == nil || len(controlA.irCache.localDeps) != 1 {
		t.Fatalf("fallback render did not cache: %+v", controlA.irCache)
	}
	dep := controlA.irCache.localDeps[0]
	if !dep.present || dep.resolvedAbs != filepath.Clean(rootImage) {
		t.Fatalf("fallback resolved path = %+v, want %s", dep, filepath.Clean(rootImage))
	}
	r.irCache = controlA.irCache
	*calls, *totalBytes, *probes = 0, 0, 0
	hit, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 0 || *totalBytes != 0 || *probes != 1 {
		t.Fatalf("fallback hit I/O: calls=%d bytes=%d probes=%d", *calls, *totalBytes, *probes)
	}
	if hit.irCache != controlA.irCache {
		t.Fatal("fallback hit did not reuse cache")
	}
	h100AssertImage(t, "fallback hit", hit, imgA)

	// A same-named image in the document directory takes precedence over the
	// workspace fallback; the old root image is unchanged but the cache must miss.
	h100Write(t, subImage, imgB)
	*calls, *totalBytes, *probes = 0, 0, 0
	updated, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls == 0 || *totalBytes != len(imgB) {
		t.Fatalf("new document-dir image was not read: calls=%d bytes=%d", *calls, *totalBytes)
	}
	if updated.irCache == nil || len(updated.irCache.localDeps) != 1 {
		t.Fatalf("updated render did not cache: %+v", updated.irCache)
	}
	if got := updated.irCache.localDeps[0].resolvedAbs; got != filepath.Clean(subImage) {
		t.Fatalf("updated resolved path = %s, want %s", got, filepath.Clean(subImage))
	}
	h100AssertImage(t, "updated render", updated, imgB)
	controlBReq := h100Request(root, docPath, nil, doc, publication.PDF, "")
	controlB, err := controlBReq.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	h100AssertProofMatches(t, "updated render", updated, controlB)

	r.irCache = updated.irCache
	*calls, *totalBytes, *probes = 0, 0, 0
	finalHit, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 0 || *totalBytes != 0 || *probes != 1 || finalHit.irCache != updated.irCache {
		t.Fatalf("updated hit I/O: calls=%d bytes=%d probes=%d reused=%v", *calls, *totalBytes, *probes, finalHit.irCache == updated.irCache)
	}
	h100AssertImage(t, "updated hit", finalHit, imgB)
}

func TestH100PublicationIRCacheURLCodedPath(t *testing.T) {
	root := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	docPath := filepath.Join(root, "note.md")
	doc := "![x](assets/%E5%9B%BE%20a.png)\n"
	h100Write(t, docPath, []byte(doc))
	imagePath := filepath.Join(root, "assets", "图 a.png")
	imgA := h100PNG(t, color.RGBA{10, 180, 180, 255}, 24, 16)
	imgB := h100PNG(t, color.RGBA{180, 10, 180, 255}, 30, 22)
	h100Write(t, imagePath, imgA)
	calls, totalBytes, probes := h100InstallCounters(t)

	r := h100Request(root, docPath, nil, doc, publication.PDF, "")
	first, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if first.irCache == nil || len(first.irCache.localDeps) != 1 || !first.irCache.localDeps[0].present {
		t.Fatalf("encoded path render did not cache: %+v", first.irCache)
	}
	if got := first.irCache.localDeps[0].resolvedAbs; got != filepath.Clean(imagePath) {
		t.Fatalf("encoded resolved path = %s, want %s", got, filepath.Clean(imagePath))
	}
	h100AssertImage(t, "encoded first render", first, imgA)
	r.irCache = first.irCache
	*calls, *totalBytes, *probes = 0, 0, 0
	hit, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 0 || *totalBytes != 0 || *probes != 1 || hit.irCache != first.irCache {
		t.Fatalf("encoded hit I/O: calls=%d bytes=%d probes=%d reused=%v", *calls, *totalBytes, *probes, hit.irCache == first.irCache)
	}
	h100AssertImage(t, "encoded hit", hit, imgA)

	h100Write(t, imagePath, imgB)
	*calls, *totalBytes, *probes = 0, 0, 0
	updated, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls == 0 || *totalBytes != len(imgB) || updated.irCache == nil {
		t.Fatalf("encoded path change did not invalidate: calls=%d bytes=%d cache=%v", *calls, *totalBytes, updated.irCache)
	}
	h100AssertImage(t, "encoded updated render", updated, imgB)
	r.irCache = updated.irCache
	*calls, *totalBytes, *probes = 0, 0, 0
	if _, err := r.render(context.Background()); err != nil {
		t.Fatal(err)
	}
	if *calls != 0 || *totalBytes != 0 || *probes != 1 {
		t.Fatalf("encoded updated hit I/O: calls=%d bytes=%d probes=%d", *calls, *totalBytes, *probes)
	}
}

func TestH100CountersObserveDirectReadsAndProbes(t *testing.T) {
	root := t.TempDir()
	docPath := filepath.Join(root, "note.md")
	h100Write(t, docPath, []byte("note\n"))
	imagePath := filepath.Join(root, "assets", "a.png")
	img := h100PNG(t, color.RGBA{40, 80, 160, 255}, 24, 16)
	h100Write(t, imagePath, img)
	calls, totalBytes, probes := h100InstallCounters(t)
	r := h100Request(root, docPath, nil, "", publication.PDF, "")
	access := r.access

	// Direct workspace reads bypass the publication loader and must still be
	// counted at the real I/O boundary.
	data, resolved, err := workspace.ReadAssetWithPath(access.root, access.path, access.saved, "assets/a.png")
	if err != nil || !bytes.Equal(data, img) || resolved == "" {
		t.Fatalf("direct read failed: resolved=%q err=%v", resolved, err)
	}
	if *calls != 1 || *totalBytes != len(img) || *probes != 0 {
		t.Fatalf("direct read counters: calls=%d bytes=%d probes=%d", *calls, *totalBytes, *probes)
	}
	probed, err := workspace.ProbeAssetWithPath(access.root, access.path, access.saved, "assets/a.png")
	if err != nil || probed == "" {
		t.Fatalf("direct probe failed: resolved=%q err=%v", probed, err)
	}
	if *calls != 1 || *totalBytes != len(img) || *probes != 1 {
		t.Fatalf("direct probe counters: calls=%d bytes=%d probes=%d", *calls, *totalBytes, *probes)
	}
	if _, _, err := readDocumentImageAt(access.root, access.path, access.saved, "assets/a.png", access.roots); err != nil {
		t.Fatal(err)
	}
	if *calls != 2 || *totalBytes != 2*len(img) || *probes != 1 {
		t.Fatalf("readDocumentImageAt counters: calls=%d bytes=%d probes=%d", *calls, *totalBytes, *probes)
	}
}

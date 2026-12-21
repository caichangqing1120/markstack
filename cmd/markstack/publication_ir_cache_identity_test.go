package main

import (
	"context"
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"

	"markstack/internal/publication"
)

// h100EqualSizePNGs pads two different PNGs with trailing bytes after IEND so
// they have the same on-disk size. Go's PNG decoder stops at IEND, so both
// remain valid distinct images while defeating size-based cache checks.
func h100EqualSizePNGs(t *testing.T, a, b []byte) ([]byte, []byte) {
	t.Helper()
	size := max(len(a), len(b))
	pad := func(data []byte) []byte {
		if len(data) == size {
			return data
		}
		out := make([]byte, size)
		copy(out, data)
		return out
	}
	a, b = pad(a), pad(b)
	for label, data := range map[string][]byte{"a": a, "b": b} {
		if _, err := decodeRichImage(data); err != nil {
			t.Fatalf("padded image %s failed to decode: %v", label, err)
		}
	}
	return a, b
}

func h100ReplaceAtomic(t *testing.T, path string, data []byte, modTime time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	tmp := path + ".replace"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(tmp, modTime, modTime); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
}

// TestH100PublicationIRCacheIdentitySameSizeSameMtimeReplacement verifies that
// an atomic replacement with identical size and modification time invalidates
// the cache on the next hit, and that a fresh hit still performs zero image
// content reads.
func TestH100PublicationIRCacheIdentitySameSizeSameMtimeReplacement(t *testing.T) {
	root := t.TempDir()
	docPath := filepath.Join(root, "note.md")
	doc := "![a](assets/a.png)\n"
	h100Write(t, docPath, []byte(doc))
	imagePath := filepath.Join(root, "assets", "a.png")
	imgA, imgB := h100EqualSizePNGs(t,
		h100PNG(t, color.RGBA{10, 40, 210, 255}, 24, 16),
		h100PNG(t, color.RGBA{230, 190, 20, 255}, 24, 16),
	)
	fixed := time.Unix(1_700_000_000, 0)
	h100Write(t, imagePath, imgA)
	if err := os.Chtimes(imagePath, fixed, fixed); err != nil {
		t.Fatal(err)
	}
	calls, totalBytes, probes := h100InstallCounters(t)

	controlA, err := h100Request(root, docPath, nil, doc, publication.PDF, "").render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if controlA.irCache == nil {
		t.Fatal("control A render did not build cache")
	}
	h100ReplaceAtomic(t, imagePath, imgB, fixed)
	controlB, err := h100Request(root, docPath, nil, doc, publication.PDF, "").render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if controlB.irCache == nil {
		t.Fatal("control B render did not build cache")
	}
	h100ReplaceAtomic(t, imagePath, imgA, fixed)

	r := h100Request(root, docPath, nil, doc, publication.PDF, "")
	first, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if first.irCache == nil || len(first.irCache.localDeps) != 1 || !first.irCache.localDeps[0].present {
		t.Fatalf("first render did not cache present dependency: %+v", first.irCache)
	}
	dep := first.irCache.localDeps[0]
	statA, err := os.Stat(imagePath)
	if err != nil {
		t.Fatal(err)
	}
	if dep.info == nil || !os.SameFile(dep.info, statA) {
		t.Fatalf("dep identity does not match current file: %+v", dep)
	}

	// Cache hit: zero content reads and exactly one zero-byte probe.
	r.irCache = first.irCache
	*calls, *totalBytes, *probes = 0, 0, 0
	hit, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 0 || *totalBytes != 0 || *probes != 1 || hit.irCache != first.irCache {
		t.Fatalf("hit I/O: calls=%d bytes=%d probes=%d reused=%v", *calls, *totalBytes, *probes, hit.irCache == first.irCache)
	}
	h100AssertImage(t, "identity hit", hit, imgA)

	// Atomic replacement with identical size and mtime but a new file identity.
	h100ReplaceAtomic(t, imagePath, imgB, fixed)
	statB, err := os.Stat(imagePath)
	if err != nil {
		t.Fatal(err)
	}
	if statB.Size() != dep.size || statB.ModTime().UnixNano() != dep.modTimeNano {
		t.Fatalf("replacement metadata changed: size=%d/%d mtime=%d/%d", statB.Size(), dep.size, statB.ModTime().UnixNano(), dep.modTimeNano)
	}
	if os.SameFile(dep.info, statB) {
		t.Fatal("atomic replacement reused the original file identity; test cannot detect identity regression")
	}
	*calls, *totalBytes, *probes = 0, 0, 0
	updated, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 1 || *totalBytes != len(imgB) {
		t.Fatalf("same-size same-mtime replacement was not re-read: calls=%d bytes=%d want %d", *calls, *totalBytes, len(imgB))
	}
	if updated.irCache == nil || updated.irCache == first.irCache {
		t.Fatalf("replacement did not rebuild cache: %v", updated.irCache)
	}
	if updated.irCache.localDeps[0].info == nil || !os.SameFile(updated.irCache.localDeps[0].info, statB) {
		t.Fatalf("rebuilt cache did not bind new identity: %+v", updated.irCache.localDeps[0])
	}
	h100AssertImage(t, "replacement render", updated, imgB)
	h100AssertProofMatches(t, "replacement render", updated, controlB)

	r.irCache = updated.irCache
	*calls, *totalBytes, *probes = 0, 0, 0
	finalHit, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 0 || *totalBytes != 0 || *probes != 1 || finalHit.irCache != updated.irCache {
		t.Fatalf("post-replacement hit I/O: calls=%d bytes=%d probes=%d reused=%v", *calls, *totalBytes, *probes, finalHit.irCache == updated.irCache)
	}
	h100AssertImage(t, "post-replacement hit", finalHit, imgB)
}

// h100OverwriteInPlace replaces the contents of path while keeping its inode
// identity, then restores the requested modification time.
func h100OverwriteInPlace(t *testing.T, path string, data []byte, modTime time.Time) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, modTime, modTime); err != nil {
		t.Fatal(err)
	}
}

// TestH100PublicationIRCacheIdentityInPlaceOverwriteABA verifies that an
// in-place overwrite to a different-sized image followed by an in-place restore
// of the original image (same inode, same size and mtime as pre-sampled) refuses
// to publish a cache bound to the bytes read during the overwrite. The next
// round re-reads A and a cache hit still performs zero image content reads.
func TestH100PublicationIRCacheIdentityInPlaceOverwriteABA(t *testing.T) {
	root := t.TempDir()
	docPath := filepath.Join(root, "note.md")
	doc := "![a](assets/a.png)\n"
	h100Write(t, docPath, []byte(doc))
	imagePath := filepath.Join(root, "assets", "a.png")
	imgA := h100PNG(t, color.RGBA{20, 80, 220, 255}, 24, 16)
	imgB := h100PNG(t, color.RGBA{220, 80, 20, 255}, 48, 32)
	if len(imgA) == len(imgB) {
		t.Fatalf("test images must differ in size: both %d bytes", len(imgA))
	}
	fixedA := time.Unix(1_700_000_200, 0)
	fixedB := time.Unix(1_700_000_500, 0)
	h100Write(t, imagePath, imgA)
	if err := os.Chtimes(imagePath, fixedA, fixedA); err != nil {
		t.Fatal(err)
	}
	statA, err := os.Stat(imagePath)
	if err != nil {
		t.Fatal(err)
	}
	calls, totalBytes, probes := h100InstallCounters(t)

	controlA, err := h100Request(root, docPath, nil, doc, publication.PDF, "").render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	h100OverwriteInPlace(t, imagePath, imgB, fixedB)
	statB, err := os.Stat(imagePath)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(statA, statB) {
		t.Fatal("in-place overwrite changed file identity; test cannot detect in-place regression")
	}
	controlB, err := h100Request(root, docPath, nil, doc, publication.PDF, "").render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	h100OverwriteInPlace(t, imagePath, imgA, fixedA)
	if controlA.irCache == nil || controlB.irCache == nil {
		t.Fatal("control renders did not build caches")
	}

	// Pre-sample sees A. The read hook overwrites the same inode with B before
	// the read. The freeze hook restores A in place with the original mtime, so
	// pre/post metadata and file identity match while the bytes read are B's.
	testReadLocalImageHook = func(string) error {
		h100OverwriteInPlace(t, imagePath, imgB, fixedB)
		return nil
	}
	testAfterImageLoadHook = func() {
		h100OverwriteInPlace(t, imagePath, imgA, fixedA)
	}
	r := h100Request(root, docPath, nil, doc, publication.PDF, "")
	*calls, *totalBytes = 0, 0
	out, err := r.render(context.Background())
	testReadLocalImageHook = nil
	testAfterImageLoadHook = nil
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 1 || *totalBytes != len(imgB) {
		t.Fatalf("in-place round reads = %d calls / %d bytes, want one read of B (%d bytes)", *calls, *totalBytes, len(imgB))
	}
	h100AssertImage(t, "in-place current round", out, imgB)
	h100AssertProofMatches(t, "in-place current round", out, controlB)
	if out.irCache != nil {
		t.Fatal("in-place overwrite and restore published a cache bound to the overwritten bytes")
	}

	// Next round re-reads A and freezes a cache bound to A's metadata.
	r.irCache = out.irCache
	*calls, *totalBytes = 0, 0
	out, err = r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 1 || *totalBytes != len(imgA) || out.irCache == nil {
		t.Fatalf("in-place next round reads = %d calls / %d bytes / cache=%v", *calls, *totalBytes, out.irCache)
	}
	statA, err = os.Stat(imagePath)
	if err != nil {
		t.Fatal(err)
	}
	dep := out.irCache.localDeps[0]
	if dep.info == nil || !os.SameFile(dep.info, statA) || dep.size != int64(len(imgA)) || dep.modTimeNano != fixedA.UnixNano() {
		t.Fatalf("in-place rebuilt cache metadata mismatch: %+v", dep)
	}
	h100AssertImage(t, "in-place next round", out, imgA)
	h100AssertProofMatches(t, "in-place next round", out, controlA)

	r.irCache = out.irCache
	*calls, *totalBytes, *probes = 0, 0, 0
	hit, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 0 || *totalBytes != 0 || *probes != 1 || hit.irCache != out.irCache {
		t.Fatalf("in-place hit I/O: calls=%d bytes=%d probes=%d reused=%v", *calls, *totalBytes, *probes, hit.irCache == out.irCache)
	}
	h100AssertImage(t, "in-place hit", hit, imgA)
}

// TestH100PublicationIRCacheIdentityBuildSwitchABA verifies that an A->B->A
// file switch during one build (pre-sample A, actual read B, post-sample A)
// refuses to publish a cache bound to the wrong bytes.
func TestH100PublicationIRCacheIdentityBuildSwitchABA(t *testing.T) {
	root := t.TempDir()
	docPath := filepath.Join(root, "note.md")
	doc := "![a](assets/a.png)\n"
	h100Write(t, docPath, []byte(doc))
	imagePath := filepath.Join(root, "assets", "a.png")
	keepPath := filepath.Join(root, "assets", "keep-a.png")
	swapPath := filepath.Join(root, "assets", "swap-b.png")
	imgA, imgB := h100EqualSizePNGs(t,
		h100PNG(t, color.RGBA{15, 200, 90, 255}, 24, 16),
		h100PNG(t, color.RGBA{200, 15, 90, 255}, 24, 16),
	)
	fixed := time.Unix(1_700_000_100, 0)
	h100Write(t, imagePath, imgA)
	if err := os.Chtimes(imagePath, fixed, fixed); err != nil {
		t.Fatal(err)
	}
	calls, totalBytes, probes := h100InstallCounters(t)

	controlA, err := h100Request(root, docPath, nil, doc, publication.PDF, "").render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	h100ReplaceAtomic(t, imagePath, imgB, fixed)
	controlB, err := h100Request(root, docPath, nil, doc, publication.PDF, "").render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	h100ReplaceAtomic(t, imagePath, imgA, fixed)
	if controlA.irCache == nil || controlB.irCache == nil {
		t.Fatal("control renders did not build caches")
	}

	// Pre-sample sees A. The read hook moves A aside and puts B at the path
	// (same size and mtime, different identity). The freeze hook restores the
	// original A file before post-sampling, so pre and post metadata match.
	testReadLocalImageHook = func(string) error {
		if err := os.Rename(imagePath, keepPath); err != nil {
			return err
		}
		return os.Rename(swapPath, imagePath)
	}
	testAfterImageLoadHook = func() {
		if err := os.Rename(imagePath, swapPath); err != nil {
			t.Fatalf("restore hook failed: %v", err)
		}
		if err := os.Rename(keepPath, imagePath); err != nil {
			t.Fatalf("restore hook failed: %v", err)
		}
	}
	h100Write(t, swapPath, imgB)
	if err := os.Chtimes(swapPath, fixed, fixed); err != nil {
		t.Fatal(err)
	}
	r := h100Request(root, docPath, nil, doc, publication.PDF, "")
	*calls, *totalBytes = 0, 0
	out, err := r.render(context.Background())
	testReadLocalImageHook = nil
	testAfterImageLoadHook = nil
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 1 || *totalBytes != len(imgB) {
		t.Fatalf("ABA round reads = %d calls / %d bytes, want one read of B (%d bytes)", *calls, *totalBytes, len(imgB))
	}
	h100AssertImage(t, "ABA current round", out, imgB)
	h100AssertProofMatches(t, "ABA current round", out, controlB)
	if out.irCache != nil {
		t.Fatal("A->B->A build switch published a cache bound to the wrong file identity")
	}

	// Next round reads A again and freezes a cache bound to A's identity.
	r.irCache = out.irCache
	*calls, *totalBytes = 0, 0
	out, err = r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 1 || *totalBytes != len(imgA) || out.irCache == nil {
		t.Fatalf("ABA next round reads = %d calls / %d bytes / cache=%v", *calls, *totalBytes, out.irCache)
	}
	statA, err := os.Stat(imagePath)
	if err != nil {
		t.Fatal(err)
	}
	if dep := out.irCache.localDeps[0]; dep.info == nil || !os.SameFile(dep.info, statA) {
		t.Fatalf("ABA rebuilt cache identity mismatch: %+v", dep)
	}
	h100AssertImage(t, "ABA next round", out, imgA)
	h100AssertProofMatches(t, "ABA next round", out, controlA)
	_ = probes
}

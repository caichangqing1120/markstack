package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/gfx"

	"markstack/internal/publication"
)

func h100ExpectedBitmap(t *testing.T, pngData []byte) gfx.Bitmap {
	t.Helper()
	bitmap, err := decodeRichImage(pngData)
	if err != nil {
		t.Fatal(err)
	}
	return bitmap
}

func h100BitmapMatches(got, want gfx.Bitmap) bool {
	return got.Width == want.Width && got.Height == want.Height && bytes.Equal(got.Pix, want.Pix)
}

func h100AssertImageMultiset(t *testing.T, label string, images map[string]gfx.Bitmap, expected ...[]byte) {
	t.Helper()
	if len(images) != len(expected) {
		t.Fatalf("%s: preview images = %d, want %d", label, len(images), len(expected))
	}
	wants := make([]gfx.Bitmap, len(expected))
	for i, data := range expected {
		wants[i] = h100ExpectedBitmap(t, data)
	}
	used := make([]bool, len(wants))
	for key, got := range images {
		matched := false
		for i := range wants {
			if !used[i] && h100BitmapMatches(got, wants[i]) {
				used[i], matched = true, true
				break
			}
		}
		if !matched {
			t.Fatalf("%s: image %q (%dx%d) matches no expected image", label, key, got.Width, got.Height)
		}
	}
}

func h100AssertDestinationImage(t *testing.T, label string, images map[string]gfx.Bitmap, dest string, want []byte) {
	t.Helper()
	got, ok := images[dest]
	if !ok {
		t.Fatalf("%s: missing preview image for %q", label, dest)
	}
	if !h100BitmapMatches(got, h100ExpectedBitmap(t, want)) {
		t.Fatalf("%s: preview image for %q is %dx%d and does not match expected %d bytes", label, dest, got.Width, got.Height, len(want))
	}
}

// TestH100PublicationIRCacheDecodeAliasDistinctFiles guards the literal
// filename precedence contract when assets/%61.png and assets/a.png coexist:
// sharing bytes across spellings must never overwrite a file bound to a
// different physical file, in either reference order, for PDF and DOCX, on
// first build and on relayout.
func TestH100PublicationIRCacheDecodeAliasDistinctFiles(t *testing.T) {
	imgLiteral := h100PNG(t, color.RGBA{210, 30, 30, 255}, 24, 16)
	imgDecoded := h100PNG(t, color.RGBA{30, 190, 60, 255}, 32, 20)
	orders := []struct {
		name string
		doc  string
	}{
		{"literal-first", "![p](assets/%61.png)\n\n![a](assets/a.png)\n"},
		{"decoded-first", "![a](assets/a.png)\n\n![p](assets/%61.png)\n"},
	}
	targets := []publication.Target{publication.PDF, publication.DOCX}
	for _, target := range targets {
		for _, order := range orders {
			t.Run(fmt.Sprintf("%s/%s", publication.TargetIRKind(target), order.name), func(t *testing.T) {
				root := t.TempDir()
				docPath := filepath.Join(root, "note.md")
				h100Write(t, docPath, []byte(order.doc))
				h100Write(t, filepath.Join(root, "assets", "%61.png"), imgLiteral)
				h100Write(t, filepath.Join(root, "assets", "a.png"), imgDecoded)
				calls, totalBytes, probes := h100InstallCounters(t)

				r := h100Request(root, docPath, nil, order.doc, target, "")
				out, err := r.render(context.Background())
				if err != nil {
					t.Fatalf("first render: %v", err)
				}
				if out.irCache == nil || !out.irCache.cacheable {
					t.Fatalf("%s: first render did not cache", order.name)
				}
				if *calls < 2 {
					t.Fatalf("%s: first render content reads = %d, want both files read", order.name, *calls)
				}
				h100AssertImageMultiset(t, order.name+" first build", out.images, imgLiteral, imgDecoded)
				if target == publication.DOCX {
					h100AssertDestinationImage(t, order.name+" first build", out.images, "assets/%61.png", imgLiteral)
					h100AssertDestinationImage(t, order.name+" first build", out.images, "assets/a.png", imgDecoded)
				}

				// Relayout reuses the frozen bytes and never re-reads either file.
				r.irCache = out.irCache
				*calls, *totalBytes, *probes = 0, 0, 0
				r.options.Margin = 22
				hit, err := r.render(context.Background())
				if err != nil {
					t.Fatalf("relayout: %v", err)
				}
				if *calls != 0 || *totalBytes != 0 || hit.irCache != r.irCache {
					t.Fatalf("%s: relayout I/O calls=%d bytes=%d reused=%v", order.name, *calls, *totalBytes, hit.irCache == r.irCache)
				}
				h100AssertImageMultiset(t, order.name+" relayout", hit.images, imgLiteral, imgDecoded)
				if target == publication.DOCX {
					h100AssertDestinationImage(t, order.name+" relayout", hit.images, "assets/%61.png", imgLiteral)
					h100AssertDestinationImage(t, order.name+" relayout", hit.images, "assets/a.png", imgDecoded)
				}
			})
		}
	}
}

// TestH100PublicationIRCacheDecodeAliasFallbackSharesSameFile verifies that a
// missing literal file still resolves through the URL-decoded alias and shares
// the single physical file's bytes within one build.
func TestH100PublicationIRCacheDecodeAliasFallbackSharesSameFile(t *testing.T) {
	root := t.TempDir()
	docPath := filepath.Join(root, "note.md")
	doc := "![p](assets/%61.png)\n\n![a](assets/a.png)\n"
	h100Write(t, docPath, []byte(doc))
	img := h100PNG(t, color.RGBA{40, 90, 200, 255}, 24, 16)
	h100Write(t, filepath.Join(root, "assets", "a.png"), img)
	calls, _, _ := h100InstallCounters(t)

	r := h100Request(root, docPath, nil, doc, publication.DOCX, "")
	out, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if out.irCache == nil || !out.irCache.cacheable {
		t.Fatalf("fallback render did not cache: %+v", out.irCache)
	}
	if *calls != 1 {
		t.Fatalf("fallback alias sharing content reads = %d, want 1", *calls)
	}
	h100AssertDestinationImage(t, "fallback alias sharing", out.images, "assets/%61.png", img)
	h100AssertDestinationImage(t, "fallback alias sharing", out.images, "assets/a.png", img)
}

// TestH100PublicationIRCacheTemporaryReadFailureNotFrozen verifies that a
// present image whose read fails transiently cannot freeze a missing-image
// cache entry: the next render, with unchanged file metadata, recovers
// automatically and subsequent relayouts hit the rebuilt cache with zero reads.
func TestH100PublicationIRCacheTemporaryReadFailureNotFrozen(t *testing.T) {
	root := t.TempDir()
	docPath := filepath.Join(root, "note.md")
	doc := "![a](assets/a.png)\n"
	h100Write(t, docPath, []byte(doc))
	imagePath := filepath.Join(root, "assets", "a.png")
	imgA := h100PNG(t, color.RGBA{50, 160, 90, 255}, 24, 16)
	h100Write(t, imagePath, imgA)
	infoBefore, err := os.Stat(imagePath)
	if err != nil {
		t.Fatal(err)
	}
	calls, totalBytes, probes := h100InstallCounters(t)
	t.Cleanup(func() { testReadLocalImageHook = nil })
	fail := true
	testReadLocalImageHook = func(dest string) error {
		if fail && dest == "assets/a.png" {
			return errors.New("temporary read failure")
		}
		return nil
	}

	r := h100Request(root, docPath, nil, doc, publication.PDF, "")
	out, err := r.render(context.Background())
	if err != nil {
		t.Fatalf("render with temporary read failure: %v", err)
	}
	if out.irCache != nil {
		t.Fatal("temporary read failure froze an invalid cache")
	}
	infoAfter, err := os.Stat(imagePath)
	if err != nil {
		t.Fatal(err)
	}
	if infoAfter.Size() != infoBefore.Size() || infoAfter.ModTime().UnixNano() != infoBefore.ModTime().UnixNano() {
		t.Fatal("test mutated image metadata")
	}

	fail = false
	*calls, *totalBytes, *probes = 0, 0, 0
	out, err = r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if out.irCache == nil || !out.irCache.cacheable || *calls == 0 {
		t.Fatalf("recovered render did not rebuild cache: calls=%d cache=%v", *calls, out.irCache)
	}
	h100AssertImage(t, "recovered render", out, imgA)

	r.irCache = out.irCache
	*calls, *totalBytes, *probes = 0, 0, 0
	hit, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 0 || *totalBytes != 0 || *probes != 1 || hit.irCache != r.irCache {
		t.Fatalf("recovered cache hit I/O: calls=%d bytes=%d probes=%d reused=%v", *calls, *totalBytes, *probes, hit.irCache == r.irCache)
	}
	h100AssertImage(t, "recovered cache hit", hit, imgA)
}

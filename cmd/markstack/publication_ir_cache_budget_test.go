package main

import (
	"context"
	"fmt"
	"image/color"
	"path/filepath"
	"strings"
	"testing"

	"markstack/internal/docir"
	"markstack/internal/publication"
)

func h100SetImageBudget(t *testing.T, limit int) {
	t.Helper()
	previous := testPublicationImageBudgetLimit
	testPublicationImageBudgetLimit = limit
	t.Cleanup(func() { testPublicationImageBudgetLimit = previous })
}

// h100SizedPNG pads a valid PNG with trailing bytes after IEND to an exact
// byte size so budget boundaries are deterministic.
func h100SizedPNG(t *testing.T, c color.RGBA, w, h, size int) []byte {
	t.Helper()
	data := h100PNG(t, c, w, h)
	if len(data) > size {
		t.Fatalf("png size %d exceeds requested size %d", len(data), size)
	}
	out := make([]byte, size)
	copy(out, data)
	if _, err := decodeRichImage(out); err != nil {
		t.Fatalf("padded png failed to decode: %v", err)
	}
	return out
}

func TestPublicationImageBudgetDeduplicatesSharedSlices(t *testing.T) {
	budget := &publicationImageBudget{limit: 10, charged: make(map[*byte]int)}
	shared := make([]byte, 6)
	if !budget.charge(shared) || budget.used != 6 {
		t.Fatalf("first charge used = %d, want 6", budget.used)
	}
	if !budget.charge(shared) || budget.used != 6 {
		t.Fatalf("repeated charge used = %d, want 6", budget.used)
	}
	if !budget.charge(shared[:4]) || budget.used != 6 {
		t.Fatalf("shared subslice charge used = %d, want 6", budget.used)
	}
	other := make([]byte, 4)
	if !budget.charge(other) || budget.used != 10 {
		t.Fatalf("distinct charge used = %d, want 10", budget.used)
	}
	if budget.charge([]byte{1}) {
		t.Fatal("over-budget slice was accepted")
	}
	if !budget.exceeded || budget.used != 10 {
		t.Fatalf("over-budget state exceeded=%v used=%d", budget.exceeded, budget.used)
	}
	if !budget.charge(nil) || budget.used != 10 {
		t.Fatalf("empty slice changed budget: used=%d", budget.used)
	}
	load := map[string][]byte{"a": shared, "b": shared}
	assets := map[string]docir.ImageAsset{"1": {Data: shared}, "2": {Data: other}}
	if got := publicationRetainedBytes(load, assets); got != 10 {
		t.Fatalf("retained bytes = %d, want 10", got)
	}
	marked := newPublicationImageBudget()
	marked.limit = 1
	marked.charged = make(map[*byte]int)
	if marked.charge([]byte{1, 2}) || !marked.exceeded {
		t.Fatal("over-limit charge did not record degradation")
	}
}

func TestH100PublicationIRCacheImageBudgetDuplicateReferences(t *testing.T) {
	root := t.TempDir()
	docPath := filepath.Join(root, "note.md")
	img := h100SizedPNG(t, color.RGBA{20, 80, 160, 255}, 24, 16, 1024)
	doc := "![a](assets/a.png)\n\n![a2](assets/a.png)\n\n![a3](assets/a.png)\n"
	h100Write(t, docPath, []byte(doc))
	h100Write(t, filepath.Join(root, "assets", "a.png"), img)
	calls, totalBytes, probes := h100InstallCounters(t)
	h100SetImageBudget(t, len(img))
	r := h100Request(root, docPath, nil, doc, publication.PDF, "")
	out, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 1 || *totalBytes != len(img) {
		t.Fatalf("duplicate references reads = %d calls / %d bytes, want 1 / %d", *calls, *totalBytes, len(img))
	}
	if out.irCache == nil || !out.irCache.cacheable || out.irCache.retainedBytes != len(img) {
		t.Fatalf("duplicate references cache = %+v, want retained %d", out.irCache, len(img))
	}
	if len(out.irCache.masterDoc.Images) != 1 {
		t.Fatalf("duplicate references assets = %d, want 1", len(out.irCache.masterDoc.Images))
	}
	h100AssertImage(t, "duplicate references", out, img)
	r.irCache = out.irCache
	*calls, *totalBytes, *probes = 0, 0, 0
	hit, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 0 || *totalBytes != 0 || *probes != 1 || hit.irCache != r.irCache {
		t.Fatalf("duplicate references hit: calls=%d bytes=%d probes=%d reused=%v", *calls, *totalBytes, *probes, hit.irCache == r.irCache)
	}
}

func TestH100PublicationIRCacheImageBudgetAliasSharedBytes(t *testing.T) {
	root := t.TempDir()
	docPath := filepath.Join(root, "note.md")
	doc := "![p](assets/%61.png)\n\n![a](assets/a.png)\n"
	h100Write(t, docPath, []byte(doc))
	img := h100SizedPNG(t, color.RGBA{40, 90, 200, 255}, 24, 16, 1024)
	h100Write(t, filepath.Join(root, "assets", "a.png"), img)
	calls, totalBytes, _ := h100InstallCounters(t)
	h100SetImageBudget(t, len(img))
	r := h100Request(root, docPath, nil, doc, publication.PDF, "")
	out, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 1 || *totalBytes != len(img) {
		t.Fatalf("alias shared reads = %d calls / %d bytes, want 1 / %d", *calls, *totalBytes, len(img))
	}
	if out.irCache == nil || out.irCache.retainedBytes != len(img) {
		t.Fatalf("alias shared cache = %+v, want retained %d", out.irCache, len(img))
	}
	if len(out.irCache.masterDoc.Images) != 2 {
		t.Fatalf("alias shared assets = %d, want 2 spellings sharing one payload", len(out.irCache.masterDoc.Images))
	}
	h100AssertImage(t, "alias shared bytes", out, img)
}

// TestH100PublicationIRCacheImageBudgetCapsCacheWithoutChangingSelection
// verifies that exceeding the retention budget only releases the frozen cache:
// every image the legacy export quota accepts still renders and appears in the
// preview, and bounded bytes are re-read transiently instead of degrading.
func TestH100PublicationIRCacheImageBudgetCapsCacheWithoutChangingSelection(t *testing.T) {
	root := t.TempDir()
	docPath := filepath.Join(root, "note.md")
	sizes := []int{1024, 1152, 1280, 1408, 1536}
	colors := []color.RGBA{{200, 20, 20, 255}, {20, 200, 20, 255}, {20, 20, 200, 255}, {200, 200, 20, 255}, {200, 20, 200, 255}}
	images := make([][]byte, len(sizes))
	var doc strings.Builder
	total := 0
	for i, size := range sizes {
		name := fmt.Sprintf("img%d.png", i+1)
		images[i] = h100SizedPNG(t, colors[i], 24, 16, size)
		total += len(images[i])
		h100Write(t, filepath.Join(root, "assets", name), images[i])
		fmt.Fprintf(&doc, "![img%d](assets/%s)\n\n", i+1, name)
	}
	budget := sizes[0] + sizes[1]
	h100Write(t, docPath, []byte(doc.String()))
	for _, target := range []publication.Target{publication.PDF, publication.DOCX} {
		t.Run(publication.TargetIRKind(target), func(t *testing.T) {
			calls, totalBytes, _ := h100InstallCounters(t)
			h100SetImageBudget(t, budget)
			r := h100Request(root, docPath, nil, doc.String(), target, "")
			out, err := r.render(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if *calls < len(images) || *totalBytes < total {
				t.Fatalf("%s reads = %d calls / %d bytes, want at least %d / %d", publication.TargetIRKind(target), *calls, *totalBytes, len(images), total)
			}
			if *calls > 3*len(images) {
				t.Fatalf("%s reads = %d calls, want bounded re-reads for over-budget images", publication.TargetIRKind(target), *calls)
			}
			if out.irCache != nil {
				t.Fatalf("%s over-budget render froze a cache: %+v", publication.TargetIRKind(target), out.irCache)
			}
			for _, issue := range out.issues {
				if issue.Kind == "image" || issue.Kind == "missing" {
					t.Fatalf("%s reported spurious image issue for over-budget image: %+v", publication.TargetIRKind(target), issue)
				}
			}
			h100AssertImageMultiset(t, publication.TargetIRKind(target)+" over-budget", out.images, images...)
		})
	}
}

func TestH100PublicationIRCacheImageBudgetManyDistinctImages(t *testing.T) {
	root := t.TempDir()
	docPath := filepath.Join(root, "note.md")
	const (
		count     = 48
		imageSize = 512
		budget    = 2048
	)
	images := make([][]byte, count)
	var doc strings.Builder
	for i := 0; i < count; i++ {
		name := fmt.Sprintf("img%02d.png", i)
		images[i] = h100SizedPNG(t, color.RGBA{uint8(10 + i), uint8(200 - i), uint8(30 + i*3), 255}, 16, 12, imageSize)
		h100Write(t, filepath.Join(root, "assets", name), images[i])
		fmt.Fprintf(&doc, "![img%02d](assets/%s)\n\n", i, name)
	}
	h100Write(t, docPath, []byte(doc.String()))
	calls, totalBytes, _ := h100InstallCounters(t)
	h100SetImageBudget(t, budget)
	r := h100Request(root, docPath, nil, doc.String(), publication.PDF, "")
	out, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls < count || *totalBytes < count*imageSize {
		t.Fatalf("many distinct images reads = %d calls / %d bytes, want at least %d / %d", *calls, *totalBytes, count, count*imageSize)
	}
	if *calls > 3*count {
		t.Fatalf("many distinct images reads = %d calls, want bounded re-reads", *calls)
	}
	if out.irCache != nil {
		t.Fatalf("many distinct images over-budget render froze cache: %+v", out.irCache)
	}
	h100AssertImageMultiset(t, "many distinct images", out.images, images...)
}

func TestH100PublicationIRCacheImageBudgetRemoteImages(t *testing.T) {
	root := t.TempDir()
	docPath := filepath.Join(root, "note.md")
	doc := "![r1](https://example.com/a.png)\n\n![r2](https://example.com/b.png)\n\n![r3](https://example.com/c.png)\n"
	h100Write(t, docPath, []byte(doc))
	h100InstallCounters(t)
	state := &h100RemoteState{}
	img := h100SizedPNG(t, color.RGBA{30, 30, 200, 255}, 24, 16, 1024)
	state.set(img)
	h100SetImageBudget(t, len(img))
	r := h100Request(root, docPath, nil, doc, publication.PDF, "")
	r.cached = state.cached
	r.remoteMeta = state.remoteMeta
	out, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if state.calls != 3 {
		t.Fatalf("shared remote cache reads = %d, want 3 (one per URL)", state.calls)
	}
	if out.irCache == nil || out.irCache.retainedBytes != len(img) {
		t.Fatalf("shared remote cache = %+v, want retained %d", out.irCache, len(img))
	}
	h100AssertImage(t, "remote shared", out, img)

	// A larger budget keeps the same selection and frozen cache.
	state.calls = 0
	h100SetImageBudget(t, 4<<20)
	out, err = r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if state.calls != 3 {
		t.Fatalf("within-budget remote cache reads = %d, want 3", state.calls)
	}
	if out.irCache == nil || out.irCache.retainedBytes != len(img) {
		t.Fatalf("remote shared cache = %+v, want retained %d", out.irCache, len(img))
	}
	h100AssertImage(t, "remote shared", out, img)
}

func TestH100PublicationIRCacheImageBudgetReleasesCache(t *testing.T) {
	root := t.TempDir()
	docPath := filepath.Join(root, "note.md")
	imgA := h100SizedPNG(t, color.RGBA{10, 200, 10, 255}, 24, 16, 1024)
	imgB := h100SizedPNG(t, color.RGBA{200, 10, 10, 255}, 24, 16, 1024)
	h100Write(t, filepath.Join(root, "assets", "a.png"), imgA)
	h100Write(t, filepath.Join(root, "assets", "b.png"), imgB)
	h100InstallCounters(t)
	h100SetImageBudget(t, len(imgA))
	smallDoc := "![a](assets/a.png)\n"
	h100Write(t, docPath, []byte(smallDoc))
	firstReq := h100Request(root, docPath, nil, smallDoc, publication.PDF, "")
	first, err := firstReq.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if first.irCache == nil || !first.irCache.cacheable || first.irCache.retainedBytes != len(imgA) {
		t.Fatalf("within-budget render did not cache: %+v", first.irCache)
	}
	if first.irCache.loadBytes != nil {
		t.Fatal("PDF cache retained a redundant loadBytes table")
	}

	// An over-budget rebuild must release the previous cache rather than retain
	// a degraded master document or its dropped image bytes, while still
	// rendering every image the export quota accepts.
	bigDoc := "![a](assets/a.png)\n\n![b](assets/b.png)\n"
	h100Write(t, docPath, []byte(bigDoc))
	bigReq := h100Request(root, docPath, nil, bigDoc, publication.PDF, "")
	bigReq.irCache = first.irCache
	out, err := bigReq.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if out.irCache != nil {
		t.Fatalf("over-budget rebuild froze a cache: %+v", out.irCache)
	}
	bigReq.irCache = out.irCache
	if bigReq.irCache != nil {
		t.Fatal("released cache was not nil")
	}
	h100AssertImageMultiset(t, "over-budget rebuild", out.images, imgA, imgB)
	again, err := bigReq.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if again.irCache != nil {
		t.Fatalf("second over-budget render froze a cache: %+v", again.irCache)
	}
	h100AssertImageMultiset(t, "second over-budget rebuild", again.images, imgA, imgB)

	// Within-budget DOCX caches keep only the frozen byte table needed by cache
	// hits, bounded by the same retention budget.
	docxReq := h100Request(root, docPath, nil, smallDoc, publication.DOCX, "")
	docxOut, err := docxReq.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if docxOut.irCache == nil || docxOut.irCache.retainedBytes != len(imgA) {
		t.Fatalf("docx within-budget cache = %+v, want retained %d", docxOut.irCache, len(imgA))
	}
	if got := publicationRetainedBytes(docxOut.irCache.loadBytes, nil); got > len(imgA) {
		t.Fatalf("docx frozen bytes = %d, want <= %d", got, len(imgA))
	}
}

func TestH100PublicationIRCacheImageBudgetSkipsCorruptPayload(t *testing.T) {
	root := t.TempDir()
	docPath := filepath.Join(root, "note.md")
	doc := "![bad](assets/bad.png)\n\n![good](assets/good.png)\n"
	h100Write(t, docPath, []byte(doc))
	h100Write(t, filepath.Join(root, "assets", "bad.png"), []byte(strings.Repeat("x", 2048)))
	good := h100SizedPNG(t, color.RGBA{80, 160, 240, 255}, 24, 16, 1024)
	h100Write(t, filepath.Join(root, "assets", "good.png"), good)
	h100InstallCounters(t)
	h100SetImageBudget(t, len(good))
	r := h100Request(root, docPath, nil, doc, publication.PDF, "")
	out, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if out.irCache == nil || out.irCache.retainedBytes != len(good) {
		t.Fatalf("corrupt payload consumed budget: cache=%+v", out.irCache)
	}
	h100AssertImage(t, "valid image after corrupt payload", out, good)
	hasIssue := false
	for _, issue := range out.issues {
		if issue.Kind == "image" {
			hasIssue = true
		}
	}
	if !hasIssue {
		t.Fatal("corrupt image no longer reported as an image issue")
	}
}

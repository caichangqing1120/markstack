package main

import (
	"context"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"markstack/internal/publication"
)

func h100HasIssueKind(issues []publication.Issue, kind string) bool {
	for _, issue := range issues {
		if issue.Kind == kind {
			return true
		}
	}
	return false
}

func h100AssertCacheHit(t *testing.T, label string, r publicationRequest, wantIssues bool, calls, totalBytes, probes *int, present int) publicationResult {
	t.Helper()
	*calls, *totalBytes, *probes = 0, 0, 0
	cache := r.irCache
	hit, err := r.render(context.Background())
	if err != nil {
		t.Fatalf("%s: %v", label, err)
	}
	if *calls != 0 || *totalBytes != 0 || *probes != present {
		t.Fatalf("%s: cache hit I/O calls=%d bytes=%d probes=%d want %d", label, *calls, *totalBytes, *probes, present)
	}
	if hit.irCache != cache || cache == nil {
		t.Fatalf("%s: did not reuse the IR cache", label)
	}
	if got := h100HasIssueKind(hit.issues, "link"); got != wantIssues {
		t.Fatalf("%s: link issue present=%v, want %v (%+v)", label, got, wantIssues, hit.issues)
	}
	return hit
}

// TestH100PublicationIRCacheLocalLinkInvalidation verifies that local link
// target existence participates in cache verification: deleting or restoring
// a linked file invalidates the cached check result so stale or missing link
// warnings cannot survive a relayout, while ordinary cache hits still perform
// zero image content reads.
func TestH100PublicationIRCacheLocalLinkInvalidation(t *testing.T) {
	root := t.TempDir()
	docPath := filepath.Join(root, "note.md")
	otherPath := filepath.Join(root, "other.md")
	doc := "[参考资料](other.md)\n\n![a](assets/a.png)\n"
	h100Write(t, docPath, []byte(doc))
	h100Write(t, otherPath, []byte("参考资料\n"))
	h100Write(t, filepath.Join(root, "assets", "a.png"), h100PNG(t, color.RGBA{40, 140, 220, 255}, 24, 16))
	calls, totalBytes, probes := h100InstallCounters(t)

	r := h100Request(root, docPath, nil, doc, publication.PDF, "")
	out, err := r.render(context.Background())
	if err != nil {
		t.Fatalf("first render: %v", err)
	}
	if out.irCache == nil || !out.irCache.cacheable {
		t.Fatalf("first render did not build cache: %+v", out.irCache)
	}
	if len(out.irCache.linkDeps) != 1 || out.irCache.linkDeps[0].Dest != "other.md" || !out.irCache.linkDeps[0].Exists {
		t.Fatalf("link deps = %+v, want other.md present", out.irCache.linkDeps)
	}
	if h100HasIssueKind(out.issues, "link") {
		t.Fatalf("existing link target reported unavailable: %+v", out.issues)
	}
	r.irCache = out.irCache
	present := h100PresentLocal(r.irCache)
	if present != 1 {
		t.Fatalf("present local image deps = %d, want 1", present)
	}

	// Cache hit relayout: zero image content reads, link warning still absent.
	r.options.Margin = 22
	h100AssertCacheHit(t, "initial hit", r, false, calls, totalBytes, probes, present)

	// Deleting the linked file must invalidate and surface the link warning.
	if err := os.Remove(otherPath); err != nil {
		t.Fatal(err)
	}
	*calls, *totalBytes, *probes = 0, 0, 0
	r.options.Margin = 24
	out, err = r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !h100HasIssueKind(out.issues, "link") {
		t.Fatalf("deleted link target did not report a link warning: %+v", out.issues)
	}
	if out.irCache == nil || len(out.irCache.linkDeps) != 1 || out.irCache.linkDeps[0].Exists {
		t.Fatalf("deleted link target cache = %+v", out.irCache)
	}
	r.irCache = out.irCache
	present = h100PresentLocal(r.irCache)

	// Subsequent relayouts hit the rebuilt cache and keep the warning with zero
	// image content reads.
	r.options.Margin = 26
	h100AssertCacheHit(t, "hit after delete", r, true, calls, totalBytes, probes, present)

	// Restoring the linked file must invalidate and clear the stale warning.
	h100Write(t, otherPath, []byte("参考资料恢复\n"))
	*calls, *totalBytes, *probes = 0, 0, 0
	r.options.Margin = 28
	out, err = r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if h100HasIssueKind(out.issues, "link") {
		t.Fatalf("restored link target kept stale warning: %+v", out.issues)
	}
	if out.irCache == nil || len(out.irCache.linkDeps) != 1 || !out.irCache.linkDeps[0].Exists {
		t.Fatalf("restored link target cache = %+v", out.irCache)
	}
	r.irCache = out.irCache
	present = h100PresentLocal(r.irCache)

	r.options.Margin = 30
	h100AssertCacheHit(t, "hit after restore", r, false, calls, totalBytes, probes, present)
}

// TestH100PublicationIRCacheSelectionAnchorInvalidation verifies that selection
// exports bind intra-document anchor results to the complete original document.
// Deleting or restoring a target heading outside the selection must invalidate
// the cache even when the selection bytes and offset stay identical.
func TestH100PublicationIRCacheSelectionAnchorInvalidation(t *testing.T) {
	root := t.TempDir()
	docPath := filepath.Join(root, "note.md")
	selection := "[跳转](#target)\n\n![a](assets/a.png)\n"
	heading := "\n# target\n"
	h100Write(t, docPath, []byte(selection+heading))
	h100Write(t, filepath.Join(root, "assets", "a.png"), h100PNG(t, color.RGBA{40, 140, 220, 255}, 24, 16))
	calls, totalBytes, probes := h100InstallCounters(t)

	newRequest := func(full string) publicationRequest {
		r := h100Request(root, docPath, nil, selection, publication.PDF, "")
		r.original = full
		r.offset = 0
		return r
	}
	r := newRequest(selection + heading)
	out, err := r.render(context.Background())
	if err != nil {
		t.Fatalf("first selection render: %v", err)
	}
	if out.irCache == nil || !out.irCache.cacheable {
		t.Fatalf("selection render did not cache: %+v", out.irCache)
	}
	if h100HasIssueKind(out.issues, "link") {
		t.Fatalf("existing anchor reported unavailable: %+v", out.issues)
	}
	r.irCache = out.irCache
	present := h100PresentLocal(r.irCache)
	r.options.Margin = 22
	h100AssertCacheHit(t, "selection anchor hit", r, false, calls, totalBytes, probes, present)

	// Delete the target heading outside the selection; selection content and
	// offset are unchanged, so only the full original digest can invalidate.
	r.original = selection
	*calls, *totalBytes, *probes = 0, 0, 0
	r.options.Margin = 24
	out, err = r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !h100HasIssueKind(out.issues, "link") {
		t.Fatalf("deleted anchor did not report a link warning: %+v", out.issues)
	}
	if out.irCache == nil || !out.irCache.cacheable {
		t.Fatalf("deleted anchor render did not cache: %+v", out.irCache)
	}
	r.irCache = out.irCache
	present = h100PresentLocal(r.irCache)
	r.options.Margin = 26
	h100AssertCacheHit(t, "selection deleted-anchor hit", r, true, calls, totalBytes, probes, present)

	// Restore the heading; the selection is still identical and the stale
	// warning must clear.
	r.original = selection + heading
	*calls, *totalBytes, *probes = 0, 0, 0
	r.options.Margin = 28
	out, err = r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if h100HasIssueKind(out.issues, "link") {
		t.Fatalf("restored anchor kept stale warning: %+v", out.issues)
	}
	if out.irCache == nil || !out.irCache.cacheable {
		t.Fatalf("restored anchor render did not cache: %+v", out.irCache)
	}
	r.irCache = out.irCache
	present = h100PresentLocal(r.irCache)
	r.options.Margin = 30
	h100AssertCacheHit(t, "selection restored-anchor hit", r, false, calls, totalBytes, probes, present)
}

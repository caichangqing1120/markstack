package publication

import (
	"context"
	"image/color"
	"os"
	"path/filepath"
	"testing"
)

func h100HasIssueKind(issues []Issue, kind string) bool {
	for _, issue := range issues {
		if issue.Kind == kind {
			return true
		}
	}
	return false
}

func h100AssertCacheHit(t *testing.T, label string, r Build, wantIssues bool, calls, totalBytes, probes *int, present int) Result {
	t.Helper()
	*calls, *totalBytes, *probes = 0, 0, 0
	cache := r.IRCache
	hit, err := r.Render(context.Background())
	if err != nil {
		t.Fatalf("%s: %v", label, err)
	}
	if *calls != 0 || *totalBytes != 0 || *probes != present {
		t.Fatalf("%s: cache hit I/O calls=%d bytes=%d probes=%d want %d", label, *calls, *totalBytes, *probes, present)
	}
	if hit.IRCache != cache || cache == nil {
		t.Fatalf("%s: did not reuse the IR cache", label)
	}
	if got := h100HasIssueKind(hit.Issues, "link"); got != wantIssues {
		t.Fatalf("%s: link issue present=%v, want %v (%+v)", label, got, wantIssues, hit.Issues)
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

	r := h100Request(root, docPath, nil, doc, PDF, "")
	out, err := r.Render(context.Background())
	if err != nil {
		t.Fatalf("first render: %v", err)
	}
	if out.IRCache == nil || !out.IRCache.cacheable {
		t.Fatalf("first render did not build cache: %+v", out.IRCache)
	}
	if len(out.IRCache.linkDeps) != 1 || out.IRCache.linkDeps[0].Dest != "other.md" || !out.IRCache.linkDeps[0].Exists {
		t.Fatalf("link deps = %+v, want other.md present", out.IRCache.linkDeps)
	}
	if h100HasIssueKind(out.Issues, "link") {
		t.Fatalf("existing link target reported unavailable: %+v", out.Issues)
	}
	r.IRCache = out.IRCache
	present := h100PresentLocal(r.IRCache)
	if present != 1 {
		t.Fatalf("present local image deps = %d, want 1", present)
	}

	// Cache hit relayout: zero image content reads, link warning still absent.
	r.Options.Margin = 22
	h100AssertCacheHit(t, "initial hit", r, false, calls, totalBytes, probes, present)

	// Deleting the linked file must invalidate and surface the link warning.
	if err := os.Remove(otherPath); err != nil {
		t.Fatal(err)
	}
	*calls, *totalBytes, *probes = 0, 0, 0
	r.Options.Margin = 24
	out, err = r.Render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !h100HasIssueKind(out.Issues, "link") {
		t.Fatalf("deleted link target did not report a link warning: %+v", out.Issues)
	}
	if out.IRCache == nil || len(out.IRCache.linkDeps) != 1 || out.IRCache.linkDeps[0].Exists {
		t.Fatalf("deleted link target cache = %+v", out.IRCache)
	}
	r.IRCache = out.IRCache
	present = h100PresentLocal(r.IRCache)

	// Subsequent relayouts hit the rebuilt cache and keep the warning with zero
	// image content reads.
	r.Options.Margin = 26
	h100AssertCacheHit(t, "hit after delete", r, true, calls, totalBytes, probes, present)

	// Restoring the linked file must invalidate and clear the stale warning.
	h100Write(t, otherPath, []byte("参考资料恢复\n"))
	*calls, *totalBytes, *probes = 0, 0, 0
	r.Options.Margin = 28
	out, err = r.Render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if h100HasIssueKind(out.Issues, "link") {
		t.Fatalf("restored link target kept stale warning: %+v", out.Issues)
	}
	if out.IRCache == nil || len(out.IRCache.linkDeps) != 1 || !out.IRCache.linkDeps[0].Exists {
		t.Fatalf("restored link target cache = %+v", out.IRCache)
	}
	r.IRCache = out.IRCache
	present = h100PresentLocal(r.IRCache)

	r.Options.Margin = 30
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

	newRequest := func(full string) Build {
		r := h100Request(root, docPath, nil, selection, PDF, "")
		r.Original = full
		r.Offset = 0
		return r
	}
	r := newRequest(selection + heading)
	out, err := r.Render(context.Background())
	if err != nil {
		t.Fatalf("first selection render: %v", err)
	}
	if out.IRCache == nil || !out.IRCache.cacheable {
		t.Fatalf("selection render did not cache: %+v", out.IRCache)
	}
	if h100HasIssueKind(out.Issues, "link") {
		t.Fatalf("existing anchor reported unavailable: %+v", out.Issues)
	}
	r.IRCache = out.IRCache
	present := h100PresentLocal(r.IRCache)
	r.Options.Margin = 22
	h100AssertCacheHit(t, "selection anchor hit", r, false, calls, totalBytes, probes, present)

	// Delete the target heading outside the selection; selection content and
	// offset are unchanged, so only the full original digest can invalidate.
	r.Original = selection
	*calls, *totalBytes, *probes = 0, 0, 0
	r.Options.Margin = 24
	out, err = r.Render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !h100HasIssueKind(out.Issues, "link") {
		t.Fatalf("deleted anchor did not report a link warning: %+v", out.Issues)
	}
	if out.IRCache == nil || !out.IRCache.cacheable {
		t.Fatalf("deleted anchor render did not cache: %+v", out.IRCache)
	}
	r.IRCache = out.IRCache
	present = h100PresentLocal(r.IRCache)
	r.Options.Margin = 26
	h100AssertCacheHit(t, "selection deleted-anchor hit", r, true, calls, totalBytes, probes, present)

	// Restore the heading; the selection is still identical and the stale
	// warning must clear.
	r.Original = selection + heading
	*calls, *totalBytes, *probes = 0, 0, 0
	r.Options.Margin = 28
	out, err = r.Render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if h100HasIssueKind(out.Issues, "link") {
		t.Fatalf("restored anchor kept stale warning: %+v", out.Issues)
	}
	if out.IRCache == nil || !out.IRCache.cacheable {
		t.Fatalf("restored anchor render did not cache: %+v", out.IRCache)
	}
	r.IRCache = out.IRCache
	present = h100PresentLocal(r.IRCache)
	r.Options.Margin = 30
	h100AssertCacheHit(t, "selection restored-anchor hit", r, false, calls, totalBytes, probes, present)
}

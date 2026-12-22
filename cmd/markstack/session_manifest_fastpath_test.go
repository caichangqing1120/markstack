package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"markstack/internal/session"
	"markstack/internal/workspace"
)

func TestH68SessionManifestSteadyFrameSkipHeadingCacheAndInactiveTabMutations(t *testing.T) {
	root := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	chapterA := "# Alpha Chapter\n\n" + strings.Repeat("alpha paragraph line.\n", 12) + "\n# Beta Chapter\n\n" + strings.Repeat("beta paragraph line.\n", 12)
	pathA := filepath.Join(root, "a.md")
	pathB := filepath.Join(root, "b.md")
	pathC := filepath.Join(root, "c.md")
	if err := os.WriteFile(pathA, []byte(chapterA), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pathB, []byte("# Note B\n\nBody B.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pathC, []byte("# Note C\n\nBody C.\n"), 0600); err != nil {
		t.Fatal(err)
	}

	state := newModel()
	defer state.shutdownBackground()
	if _, err := state.session.RequestWorkspace(root); err != nil {
		t.Fatal(err)
	}
	docA, err := state.session.Open(pathA)
	if err != nil {
		t.Fatal(err)
	}
	docB, err := state.session.Open(pathB)
	if err != nil {
		t.Fatal(err)
	}
	docC, err := state.session.Open(pathC)
	if err != nil {
		t.Fatal(err)
	}
	// Make docA (index 0) active while b.md (index 1) and c.md (index 2) stay inactive.
	state.session.Tabs = []*session.Document{docA, docB, docC}
	state.session.Active = 0

	manifestStore := session.SessionStore{Path: filepath.Join(t.TempDir(), "private", "session.json")}
	if err := state.enableSessionManifest(manifestStore, false); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = state.stopSessionManifest() }()

	// Settle initial snapshot and fast key.
	state.scheduleSessionManifest()
	if err := state.persistence.sessionWriter.Flush(); err != nil {
		t.Fatal(err)
	}

	// 1. Steady 100 frames: currentSessionManifest, HMAC-SHA256, and reflect.DeepEqual must all stay 0.
	buildsBefore := sessionManifestBuildCalls.Load()
	deepEqBefore := sessionManifestDeepEqualCalls.Load()
	hmacBefore := titleDigestCalls.Load()
	for i := 0; i < 100; i++ {
		state.scheduleSessionManifest()
	}
	if got := sessionManifestBuildCalls.Load() - buildsBefore; got != 0 {
		t.Fatalf("H68 violated: steady 100 frames invoked currentSessionManifest %d times, want 0", got)
	}
	if got := sessionManifestDeepEqualCalls.Load() - deepEqBefore; got != 0 {
		t.Fatalf("H68 violated: steady 100 frames invoked reflect.DeepEqual %d times, want 0", got)
	}
	if got := titleDigestCalls.Load() - hmacBefore; got != 0 {
		t.Fatalf("H68 violated: steady 100 frames invoked HMAC-SHA256 titleDigest %d times, want 0", got)
	}
	if allocs := testing.AllocsPerRun(20, func() { state.scheduleSessionManifest() }); allocs != 0 {
		t.Fatalf("H68 violated: steady scheduleSessionManifest allocated %.2f allocs/op, want 0", allocs)
	}

	// 2. Same-chapter scrolling hits outlinePanel headingFingerprint cache (0 extra HMAC-SHA256 calls).
	state.outlinePanel.index(docA.ID, docA.Editor.CommittedString())
	docA.Editor.MoveTo(docA.Editor.RuneIndex(20), false)
	captureLongDocument(state, docA)
	firstView := state.navHistory.views[docA]
	if firstView == nil || firstView.position.Heading == "" {
		t.Fatal("expected non-empty heading fingerprint for # Alpha Chapter")
	}
	alphaHeading := firstView.position.Heading
	hmacAfterAlpha := titleDigestCalls.Load()
	for _, off := range []int{30, 50, 80, 120} {
		state.previewScroll += 15
		docA.Editor.MoveTo(docA.Editor.RuneIndex(off), false)
		captureLongDocument(state, docA)
		if firstView.position.Heading != alphaHeading {
			t.Fatalf("same-chapter scroll changed heading fingerprint: got %q want %q", firstView.position.Heading, alphaHeading)
		}
	}
	if got := titleDigestCalls.Load() - hmacAfterAlpha; got != 0 {
		t.Fatalf("H68 violated: same-chapter scroll recomputed HMAC-SHA256 %d times, want 0", got)
	}
	// Crossing into # Beta Chapter must compute a new heading digest once.
	betaIdx := strings.Index(chapterA, "# Beta Chapter")
	docA.Editor.MoveTo(docA.Editor.RuneIndex(betaIdx+5), false)
	captureLongDocument(state, docA)
	if firstView.position.Heading == "" || firstView.position.Heading == alphaHeading {
		t.Fatalf("expected distinct heading fingerprint for # Beta Chapter, got %q", firstView.position.Heading)
	}
	if got := titleDigestCalls.Load() - hmacAfterAlpha; got != 1 {
		t.Fatalf("expected exactly 1 HMAC-SHA256 call when entering # Beta Chapter, got %d", got)
	}

	// Re-settle manifest before testing inactive tab mutations.
	state.scheduleSessionManifest()
	if err := state.persistence.sessionWriter.Flush(); err != nil {
		t.Fatal(err)
	}

	// Capture all active-doc / global scalar invariants that stay unchanged across all 3 inactive-tab tests.
	activeIDBefore := state.session.Current().ID
	activeEditRevBefore := state.session.Current().Editor.TrackEdits()
	activeCaretBefore := state.session.Current().Editor.Caret()
	modeBefore := state.mode
	scrollBefore := state.previewScroll
	tabCountBefore := len(state.session.Tabs)

	assertActiveScalarsUnchanged := func(label string) {
		t.Helper()
		if state.session.Current().ID != activeIDBefore ||
			state.session.Current().Editor.TrackEdits() != activeEditRevBefore ||
			state.session.Current().Editor.Caret() != activeCaretBefore ||
			state.mode != modeBefore ||
			state.previewScroll != scrollBefore ||
			len(state.session.Tabs) != tabCountBefore {
			t.Fatalf("%s unexpectedly changed active/global scalars", label)
		}
	}

	// 3a. Inactive tab reorder while active scalars stay unchanged -> scheduled immediately during normal runtime.
	state.session.Tabs[1], state.session.Tabs[2] = state.session.Tabs[2], state.session.Tabs[1]
	state.persistence.sessionWriter.markDirty()
	assertActiveScalarsUnchanged("inactive tab reorder")
	state.scheduleSessionManifest()
	if err := state.persistence.sessionWriter.Flush(); err != nil {
		t.Fatal(err)
	}
	loaded, err := manifestStore.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Tabs) != 3 || loaded.Tabs[1].Path != pathC || loaded.Tabs[2].Path != pathB {
		t.Fatalf("H68 inactive tab reorder not persisted: got tabs %+v", loaded.Tabs)
	}

	// 3b. Inactive tab rename while active scalars stay unchanged -> scheduled immediately during normal runtime.
	if err := state.session.RenameNode(pathB, "b-renamed.md"); err != nil {
		t.Fatal(err)
	}
	renamedB := filepath.Join(root, "b-renamed.md")
	state.persistence.sessionWriter.markDirty()
	assertActiveScalarsUnchanged("inactive tab rename")
	state.scheduleSessionManifest()
	if err := state.persistence.sessionWriter.Flush(); err != nil {
		t.Fatal(err)
	}
	loaded, err = manifestStore.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Tabs) != 3 || loaded.Tabs[2].Path != renamedB {
		t.Fatalf("H68 inactive tab rename not persisted: got %q want %q", loaded.Tabs[2].Path, renamedB)
	}

	// 3c. Inactive tab encoding change while active scalars stay unchanged -> scheduled immediately during normal runtime.
	if err := state.session.ReopenEncoding(1, workspace.EncodingGBK); err != nil {
		t.Fatal(err)
	}
	state.persistence.sessionWriter.markDirty()
	assertActiveScalarsUnchanged("inactive tab encoding change")
	state.scheduleSessionManifest()
	if err := state.persistence.sessionWriter.Flush(); err != nil {
		t.Fatal(err)
	}
	loaded, err = manifestStore.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Tabs) != 3 || loaded.Tabs[1].Encoding != workspace.EncodingGBK || !loaded.Tabs[1].EncodingExplicit {
		t.Fatalf("H68 inactive tab encoding change not persisted: got tab=%+v", loaded.Tabs[1])
	}

	// 4. nil-safe markDirty must not panic, and flushSessionManifest/stopSessionManifest force full verification.
	var nilWriter *sessionWriter
	nilWriter.markDirty()

	state.session.Tabs[1], state.session.Tabs[2] = state.session.Tabs[2], state.session.Tabs[1]
	if err := state.flushSessionManifest(); err != nil {
		t.Fatal(err)
	}
	loaded, err = manifestStore.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Tabs) != 3 || loaded.Tabs[1].Path != renamedB || loaded.Tabs[2].Path != pathC {
		t.Fatalf("flushSessionManifest missed tab update: %+v", loaded.Tabs)
	}
}

func (state *model) flushSessionManifest() error {
	if state.persistence.sessionWriter == nil {
		return nil
	}
	state.persistence.sessionWriter.lastKey.valid = false
	state.scheduleSessionManifest()
	return state.persistence.sessionWriter.Flush()
}

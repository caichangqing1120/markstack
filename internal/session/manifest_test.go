package session

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vivaui/viva/text"
)

func TestSessionStoreRoundTripKeepsOnlyPrivateTabMetadata(t *testing.T) {
	base := t.TempDir()
	notesRoot := filepath.Join(base, "work", "notes")
	path := filepath.Join(base, "MarkStack", "session.json")
	store := SessionStore{Path: path}
	want := SessionManifest{
		Version: 1, Root: notesRoot, ActiveID: 3,
		Tabs: []SessionTab{
			{ID: 1, Path: filepath.Join(notesRoot, "first.md"), Caret: 12},
			{ID: 2, Dirty: true, Caret: 3},
			{ID: 3, Path: filepath.Join(notesRoot, "draft.mh"), Dirty: true, Caret: 8},
		},
	}
	if err := store.Save(want); err != nil {
		t.Fatal(err)
	}
	directory, err := os.Stat(filepath.Dir(path))
	if err != nil || runtime.GOOS != "windows" && directory.Mode().Perm() != 0700 {
		t.Fatalf("private directory = %v, %v", directory, err)
	}
	file, err := os.Stat(path)
	if err != nil || runtime.GOOS != "windows" && file.Mode().Perm() != 0600 {
		t.Fatalf("private manifest = %v, %v", file, err)
	}
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte("document body")) || bytes.Contains(data, []byte("saved")) {
		t.Fatalf("manifest leaked content or could not be read: %q, %v", data, err)
	}
	got, err := store.Load()
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("manifest = %+v, %v; want %+v", got, err, want)
	}
	if err := store.Save(SessionManifest{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("empty manifest remained: %v", err)
	}
}

func TestSessionStoreRejectsMalformedAndOversizedManifest(t *testing.T) {
	base := t.TempDir()
	oneMD := filepath.Join(base, "notes", "one.md")
	oneDOCX := filepath.Join(base, "notes", "one.docx")
	store := SessionStore{Path: filepath.Join(base, "private", "session.json")}
	valid := SessionManifest{Version: 1, ActiveID: 1, Tabs: []SessionTab{{ID: 1, Path: oneMD, Caret: 2}}}
	for _, bad := range []SessionManifest{
		{Version: 99},
		{Version: 1, Root: "relative"},
		{Version: 1, Tabs: []SessionTab{{ID: 0, Path: oneMD}}},
		{Version: 1, Tabs: []SessionTab{{ID: 1, Path: "relative.md"}}},
		{Version: 1, Tabs: []SessionTab{{ID: 1, Path: filepath.Join(base, "notes") + string(filepath.Separator) + "a" + string(filepath.Separator) + ".." + string(filepath.Separator) + "b.md"}}},
		{Version: 1, Tabs: []SessionTab{{ID: 1, Path: oneDOCX}}},
		{Version: 1, Tabs: []SessionTab{{ID: 1, Path: oneMD, Caret: -1}}},
		{Version: 1, ActiveID: 2, Tabs: []SessionTab{{ID: 1, Path: oneMD}}},
		{Version: 1, Tabs: []SessionTab{{ID: 1, Path: oneMD}, {ID: 1, Dirty: true}}},
		{Version: 1, Tabs: []SessionTab{{ID: 1, Path: oneMD}, {ID: 2, Path: oneMD}}},
		{Version: 1, Tabs: []SessionTab{{ID: 1, Dirty: false}}},
		{Version: 1, Tabs: []SessionTab{{ID: 1, Path: filepath.Join(base, "notes", "\xff.md")}}},
	} {
		if err := store.Save(bad); !errors.Is(err, ErrCorruptManifest) {
			t.Errorf("invalid manifest %+v accepted: %v", bad, err)
		}
	}
	if _, err := os.Lstat(store.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid manifests created a file: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(store.Path), 0700); err != nil {
		t.Fatal(err)
	}
	for _, raw := range [][]byte{[]byte("{broken"), []byte(`{"version":1,"tabs":[],"unknown":true}`), []byte(`{"version":1,"tabs":[]} trailing`), {0xff}} {
		if err := os.WriteFile(store.Path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Load(); !errors.Is(err, ErrCorruptManifest) {
			t.Fatalf("corrupt load = %v", err)
		}
		if err := store.Save(valid); !errors.Is(err, ErrCorruptManifest) {
			t.Fatalf("corrupt overwrite = %v", err)
		}
		if got, err := os.ReadFile(store.Path); err != nil || !bytes.Equal(got, raw) {
			t.Fatalf("corrupt manifest changed: %q, %v", got, err)
		}
	}
	if err := os.Truncate(store.Path, maxManifestBytes+1); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); !errors.Is(err, ErrCorruptManifest) {
		t.Fatalf("oversized manifest = %v", err)
	}
}

func TestSessionStoreRefusesUnsafePathsWithoutTouchingTargets(t *testing.T) {
	root := t.TempDir()
	private := filepath.Join(root, "private")
	if err := os.Mkdir(private, 0700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(root, "outside.json")
	if err := os.WriteFile(outside, []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	store := SessionStore{Path: filepath.Join(private, "session.json")}
	if err := os.Symlink(outside, store.Path); err != nil {
		t.Fatal(err)
	}
	valid := SessionManifest{Version: 1, Tabs: []SessionTab{{ID: 1, Path: filepath.Join(root, "notes", "one.md")}}}
	if _, err := store.Load(); !errors.Is(err, ErrUnsafeManifestPath) {
		t.Fatalf("symlink load = %v", err)
	}
	if err := store.Save(valid); !errors.Is(err, ErrUnsafeManifestPath) {
		t.Fatalf("symlink overwrite = %v", err)
	}
	if got, err := os.ReadFile(outside); err != nil || string(got) != "untouched" {
		t.Fatalf("outside target changed: %q, %v", got, err)
	}
	if runtime.GOOS != "windows" {
		permissive := SessionStore{Path: filepath.Join(root, "public", "session.json")}
		if err := os.Mkdir(filepath.Dir(permissive.Path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := permissive.Save(valid); !errors.Is(err, ErrUnsafeManifestPath) {
			t.Fatalf("public directory accepted: %v", err)
		}
		if _, err := os.Lstat(permissive.Path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("public directory contains manifest: %v", err)
		}
	}
	if err := os.Symlink(private, filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	linked := SessionStore{Path: filepath.Join(root, "linked", "another.json")}
	if err := linked.Save(valid); !errors.Is(err, ErrUnsafeManifestPath) {
		t.Fatalf("symlink directory accepted: %v", err)
	}
}

func TestSessionStoreBoundsTabCountAndPathLength(t *testing.T) {
	store := SessionStore{Path: filepath.Join(t.TempDir(), "private", "session.json")}
	if maxManifestTabs <= 32 {
		t.Fatalf("expected maxManifestTabs > 32, got %d", maxManifestTabs)
	}
	atLimit := SessionManifest{Version: 1, ActiveID: 40}
	for index := 1; index <= maxManifestTabs; index++ {
		atLimit.Tabs = append(atLimit.Tabs, SessionTab{ID: index, Dirty: true})
	}
	if err := store.Save(atLimit); err != nil {
		t.Fatalf("valid %d-tab manifest rejected: %v", maxManifestTabs, err)
	}
	if got, err := store.Load(); err != nil || len(got.Tabs) != maxManifestTabs {
		t.Fatalf("loaded %d tabs, err=%v", len(got.Tabs), err)
	}
	tooMany := atLimit
	tooMany.Tabs = append(append([]SessionTab(nil), atLimit.Tabs...), SessionTab{ID: maxManifestTabs + 1, Dirty: true})
	if err := store.Save(tooMany); !errors.Is(err, ErrCorruptManifest) {
		t.Fatalf("too many tabs accepted: %v", err)
	}
	longPath := SessionManifest{Version: 1, Tabs: []SessionTab{{ID: 1, Path: filepath.Join(t.TempDir(), strings.Repeat("a", 4097)+".md")}}}
	if err := store.Save(longPath); !errors.Is(err, ErrCorruptManifest) {
		t.Fatalf("long path accepted: %v", err)
	}
}

func TestSessionStoreRefusesWidePermissionManifest(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits are not enforced via chmod on Windows NTFS")
	}
	base := t.TempDir()
	store := SessionStore{Path: filepath.Join(base, "private", "session.json")}
	valid := SessionManifest{Version: 1, Tabs: []SessionTab{{ID: 1, Path: filepath.Join(base, "notes", "one.md"), Caret: 2}}}
	if err := store.Save(valid); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(store.Path, 0644); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); !errors.Is(err, ErrUnsafeManifestPath) {
		t.Fatalf("permissive manifest load error=%v", err)
	}
	if err := store.Save(valid); !errors.Is(err, ErrUnsafeManifestPath) {
		t.Fatalf("permissive manifest overwrite error=%v", err)
	}
	if after, err := os.ReadFile(store.Path); err != nil || !bytes.Equal(after, before) {
		t.Fatalf("permissive manifest changed: %q, %v", after, err)
	}
}

func TestH30ManifestCaretClampMatchesReference(t *testing.T) {
	refCaret := func(doc *Document) int {
		return max(0, min(doc.Editor.Caret(), utf8.RuneCountInString(doc.Editor.CommittedString())))
	}
	assertManifestMatches := func(t *testing.T, label string, s *Session) {
		t.Helper()
		m := s.Manifest()
		gotByID := make(map[int]SessionTab, len(m.Tabs))
		for _, tab := range m.Tabs {
			gotByID[tab.ID] = tab
		}
		for _, doc := range s.Tabs {
			if doc.Path == "" && !doc.Dirty() {
				continue
			}
			tab, ok := gotByID[doc.ID]
			if !ok {
				t.Fatalf("%s: missing tab %d (%q) in manifest", label, doc.ID, doc.Path)
			}
			want := refCaret(doc)
			if tab.Caret != want {
				t.Fatalf("%s: tab %d composing=%v caret=%d, want %d (editorCaret=%d runeCount=%d committedRunes=%d)",
					label, doc.ID, doc.Composing(), tab.Caret, want,
					doc.Editor.Caret(), doc.Editor.RuneCount(), utf8.RuneCountInString(doc.Editor.CommittedString()))
			}
		}
	}

	dir := t.TempDir()
	emptyPath := filepath.Join(dir, "empty.md")
	lfPath := filepath.Join(dir, "lf.md")
	bomCRLFPath := filepath.Join(dir, "bom_crlf.md")

	if err := os.WriteFile(emptyPath, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lfPath, []byte("# 标题\n\n中文与😀混合段落\n"), 0600); err != nil {
		t.Fatal(err)
	}
	bomCRLF := append([]byte{0xef, 0xbb, 0xbf}, []byte("第一行\r\n第二行\r\n")...)
	if err := os.WriteFile(bomCRLFPath, bomCRLF, 0600); err != nil {
		t.Fatal(err)
	}

	s := New()
	emptyDoc, err := s.Open(emptyPath)
	if err != nil {
		t.Fatal(err)
	}
	lfDoc, err := s.Open(lfPath)
	if err != nil {
		t.Fatal(err)
	}
	crlfDoc, err := s.Open(bomCRLFPath)
	if err != nil {
		t.Fatal(err)
	}
	if !crlfDoc.HasBOM() || crlfDoc.Newline() != "\r\n" {
		t.Fatalf("expected BOM+CRLF doc, got bom=%v newline=%q", crlfDoc.HasBOM(), crlfDoc.Newline())
	}

	// Normal non-composing carets: empty, start, middle, end.
	emptyDoc.Editor.MoveTo(0, false)
	lfDoc.Editor.MoveTo(5, false)
	crlfDoc.Editor.MoveTo(crlfDoc.Editor.RuneCount(), false)
	assertManifestMatches(t, "initial", s)

	// Edit + Undo + Redo on BOM+CRLF and LF docs.
	lfDoc.Editor.Insert("新增内容")
	lfDoc.Editor.BreakUndoGroup()
	lfDoc.Editor.Insert("第二段")
	assertManifestMatches(t, "after-insert", s)
	if !lfDoc.Editor.Undo() {
		t.Fatal("expected Undo to succeed")
	}
	assertManifestMatches(t, "after-undo", s)
	if !lfDoc.Editor.Redo() {
		t.Fatal("expected Redo to succeed")
	}
	assertManifestMatches(t, "after-redo", s)

	// Active IME composition at end of document pushes Editor.Caret() past committed runes.
	committedBefore := utf8.RuneCountInString(crlfDoc.Editor.CommittedString())
	crlfDoc.Editor.MoveTo(committedBefore, false)
	crlfDoc.Editor.SetMarkedText("nihao拼音", text.Range{Start: 7, End: 7})
	if !crlfDoc.Composing() {
		t.Fatal("expected crlfDoc to be composing")
	}
	if crlfDoc.Editor.Caret() <= committedBefore {
		t.Fatalf("expected composing caret (%d) > committed runes (%d)", crlfDoc.Editor.Caret(), committedBefore)
	}
	assertManifestMatches(t, "during-composition", s)

	// Immediately after CancelComposition, non-composing O(1) RuneCount path must match reference.
	if !crlfDoc.Editor.CancelComposition() {
		t.Fatal("expected CancelComposition to return true")
	}
	if crlfDoc.Composing() {
		t.Fatal("expected !Composing() after CancelComposition")
	}
	assertManifestMatches(t, "after-cancel-composition", s)

	// Active composition followed by commit (Unmark) must also match reference.
	crlfDoc.Editor.SetMarkedText("你好", text.Range{Start: 2, End: 2})
	assertManifestMatches(t, "second-composition", s)
	crlfDoc.Editor.Unmark()
	if crlfDoc.Composing() {
		t.Fatal("expected !Composing() after Unmark")
	}
	assertManifestMatches(t, "after-unmark-commit", s)
}

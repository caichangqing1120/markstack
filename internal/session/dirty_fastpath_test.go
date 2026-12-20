package session

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/vivaui/viva/text"

	"markstack/internal/workspace"
)

func TestDirtyFastPathFourLevelsAndCounterExamples(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "note.md")
	original := append([]byte{0xef, 0xbb, 0xbf}, []byte("# 标题\r\nhello world\r\n")...)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}

	s := New()
	doc, err := s.Open(path)
	if err != nil {
		t.Fatal(err)
	}

	// Level 1: fresh disk document hits AtSavePoint() clean fast path with 0 allocs.
	if doc.Dirty() {
		t.Fatal("freshly opened document reported Dirty() == true")
	}
	if !doc.Editor.AtSavePoint() {
		t.Fatal("UTF-8 disk document did not set save point")
	}
	if allocs := testing.AllocsPerRun(100, func() {
		if doc.Dirty() {
			t.Fatal("clean document reported dirty")
		}
	}); allocs != 0 {
		t.Fatalf("clean AtSavePoint Dirty() allocs = %.1f, want 0", allocs)
	}

	// Level 3: forward insert "x" hits O(1) RuneCount() != savedRuneCount fast path.
	doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
	doc.Editor.Insert("x")
	if !doc.Dirty() {
		t.Fatal("inserted text must mark document dirty")
	}
	if allocs := testing.AllocsPerRun(100, func() {
		if !doc.Dirty() {
			t.Fatal("dirty document reported clean")
		}
	}); allocs != 0 {
		t.Fatalf("steady dirty Dirty() allocs = %.1f, want 0", allocs)
	}

	// Counter-example: forward Backspace (NOT Undo) restores exact original text
	// while AtSavePoint() is false; Dirty() must return false and cache it.
	doc.Editor.Backspace()
	if doc.Editor.AtSavePoint() {
		t.Fatal("expected AtSavePoint() == false after forward insert + Backspace")
	}
	if doc.Dirty() {
		t.Fatal("forward insert + Backspace back to saved text must report Dirty() == false")
	}
	if allocs := testing.AllocsPerRun(100, func() {
		if doc.Dirty() {
			t.Fatal("cached clean after Backspace reported dirty")
		}
	}); allocs != 0 {
		t.Fatalf("cached clean Dirty() allocs = %.1f, want 0", allocs)
	}

	// Same rune count edit ("hello" -> "hallo") must NOT falsely short-circuit clean.
	start := strings.Index(doc.Text(), "hello")
	if err := doc.EditRange(start+1, start+2, "a"); err != nil {
		t.Fatal(err)
	}
	if doc.Editor.RuneCount() != doc.savedRuneCount {
		t.Fatalf("expected equal rune count %d == %d", doc.Editor.RuneCount(), doc.savedRuneCount)
	}
	if !doc.Dirty() {
		t.Fatal("same-length content modification must report Dirty() == true")
	}

	// Save re-establishes clean save point with BOM + CRLF preserved.
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	if doc.Dirty() || !doc.Editor.AtSavePoint() {
		t.Fatalf("after Save: dirty=%v atSavePoint=%v", doc.Dirty(), doc.Editor.AtSavePoint())
	}
	if !doc.HasBOM() || doc.Newline() != "\r\n" {
		t.Fatalf("BOM/CRLF lost after save: bom=%v nl=%q", doc.HasBOM(), doc.Newline())
	}

	// Edit + Undo returns to save point -> clean with 0 allocs.
	doc.Editor.Insert("!")
	if !doc.Dirty() {
		t.Fatal("edit after save must be dirty")
	}
	if !doc.Editor.Undo() || !doc.Editor.AtSavePoint() || doc.Dirty() {
		t.Fatalf("undo to save point: atSavePoint=%v dirty=%v", doc.Editor.AtSavePoint(), doc.Dirty())
	}
	if allocs := testing.AllocsPerRun(100, func() {
		if doc.Dirty() {
			t.Fatal("undone clean doc reported dirty")
		}
	}); allocs != 0 {
		t.Fatalf("post-undo AtSavePoint Dirty() allocs = %.1f, want 0", allocs)
	}

	// ClearHistory on a dirty UTF-8 document must NOT trick Level 1 into returning clean.
	doc.Editor.Insert("dirty-before-clear")
	if !doc.Dirty() {
		t.Fatal("expected dirty before ClearHistory")
	}
	doc.Editor.ClearHistory()
	if !doc.Dirty() {
		t.Fatal("ClearHistory on dirty UTF-8 doc must still report Dirty() == true")
	}

	// ResetCleanContent re-establishes clean baseline.
	doc.ResetCleanContent("Welcome.md", "# Welcome\n")
	if doc.Dirty() || !doc.Editor.AtSavePoint() {
		t.Fatalf("ResetCleanContent: dirty=%v atSavePoint=%v", doc.Dirty(), doc.Editor.AtSavePoint())
	}
}

func TestDirtyFastPathGB18030RawChangedAndRecoveryDraft(t *testing.T) {
	// GB18030: 0x80 and 0xa2 0xe3 both decode to '€', with different raw byte spellings.
	raw := []byte{0x80, '|', 0xa2, 0xe3}
	s, doc, _ := legacyDocument(t, raw)
	if doc.Dirty() {
		t.Fatal("fresh GB18030 document reported dirty")
	}
	if doc.Editor.AtSavePoint() {
		t.Fatal("non-UTF-8 document must not call SetSavePoint")
	}

	// Replace the first '€' (originally 0x80) with a freshly typed '€' (canonical GB18030 0xa2 0xe3):
	// text is unchanged, but rawChanged becomes true -> Dirty() must be true.
	if err := doc.EditRange(0, len("€"), "€"); err != nil {
		t.Fatal(err)
	}
	if doc.Editor.CommittedString() != doc.SavedText() {
		t.Fatalf("expected identical decoded text: got %q want %q", doc.Editor.CommittedString(), doc.SavedText())
	}
	if !doc.Dirty() {
		t.Fatal("GB18030 raw byte spelling change must report Dirty() == true")
	}
	if !doc.Editor.Undo() {
		t.Fatal("undo failed")
	}
	if doc.Dirty() {
		t.Fatal("undoing GB18030 raw spelling change must restore Dirty() == false")
	}

	// Recovery draft where Body != Saved must NEVER set save point.
	doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
	doc.Editor.Insert("改")
	snap := s.RecoverySnapshot()
	restored := New()
	if err := restored.RestoreRecovery(snap); err != nil {
		t.Fatal(err)
	}
	if !restored.Current().Dirty() || restored.Current().Editor.AtSavePoint() {
		t.Fatalf("restored recovery draft: dirty=%v atSavePoint=%v", restored.Current().Dirty(), restored.Current().Editor.AtSavePoint())
	}
}

func TestDirtyTentativeCompositionOneMiBUTF8Boundaries(t *testing.T) {
	unit := "中文长文排版测试段落 Markdown content 0123456789\n"
	body := strings.Repeat(unit, (1<<20)/len(unit)+1)
	if len(body) < 1<<20 {
		t.Fatalf("test document size %d < 1 MiB", len(body))
	}

	path := filepath.Join(t.TempDir(), "large.md")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	s := New()
	doc, err := s.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if !doc.Editor.TentativeCompositionEnabled() {
		t.Fatal("UTF-8 document must enable tentative composition")
	}
	if doc.Dirty() || !doc.Editor.AtSavePoint() {
		t.Fatalf("initial 1 MiB doc: dirty=%v atSavePoint=%v", doc.Dirty(), doc.Editor.AtSavePoint())
	}

	// Move to end with empty selection and run multi-step IME preedit updates.
	doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
	preedits := []string{"n", "ni", "nih", "niha", "nihao"}

	runtime.GC()
	var beforeMem, afterMem runtime.MemStats
	runtime.ReadMemStats(&beforeMem)
	for _, preedit := range preedits {
		ok := doc.Editor.ApplyComposition(text.CompositionEvent{
			Phase:    text.CompositionUpdate,
			Text:     preedit,
			Selected: text.Range{Start: len(preedit), End: len(preedit)},
		})
		if !ok {
			t.Fatalf("ApplyComposition(%q) rejected", preedit)
		}
		if !doc.Composing() || !doc.Editor.TentativeCompositionActive() {
			t.Fatalf("expected active tentative composition for %q", preedit)
		}
		if doc.Dirty() {
			t.Fatalf("uncommitted preedit %q dirtied clean 1 MiB document", preedit)
		}
	}
	runtime.ReadMemStats(&afterMem)
	// A full 1 MiB []rune copy per keystroke would allocate > 20 MiB across 5 updates.
	// With tentative fast path, Dirty() + ApplyComposition must stay well under 512 KiB.
	if delta := afterMem.TotalAlloc - beforeMem.TotalAlloc; delta > 512<<10 {
		t.Fatalf("1 MiB tentative composition allocated %d bytes (expected no full-doc []rune copy spike)", delta)
	}

	// Repeated Dirty() while composing with same editRev must be 0 allocs.
	if allocs := testing.AllocsPerRun(50, func() {
		if doc.Dirty() {
			t.Fatal("uncommitted preedit reported dirty")
		}
	}); allocs != 0 {
		t.Fatalf("steady composing Dirty() allocs = %.1f, want 0", allocs)
	}

	// Cancel restores original save point and clean state.
	if !doc.Editor.ApplyComposition(text.CompositionEvent{Phase: text.CompositionCancel}) {
		t.Fatal("CompositionCancel rejected")
	}
	if doc.Composing() || !doc.Editor.AtSavePoint() || doc.Dirty() {
		t.Fatalf("after Cancel: composing=%v atSavePoint=%v dirty=%v", doc.Composing(), doc.Editor.AtSavePoint(), doc.Dirty())
	}

	// Commit transitions document to dirty.
	if !doc.Editor.ApplyComposition(text.CompositionEvent{Phase: text.CompositionUpdate, Text: "ni"}) {
		t.Fatal("second CompositionUpdate rejected")
	}
	if doc.Dirty() {
		t.Fatal("second uncommitted preedit must stay clean")
	}
	if !doc.Editor.ApplyComposition(text.CompositionEvent{Phase: text.CompositionResult, Text: "你"}) {
		t.Fatal("CompositionResult rejected")
	}
	if !doc.Editor.ApplyComposition(text.CompositionEvent{Phase: text.CompositionCommit}) {
		t.Fatal("CompositionCommit rejected")
	}
	if doc.Composing() || !doc.Dirty() {
		t.Fatalf("after Commit: composing=%v dirty=%v", doc.Composing(), doc.Dirty())
	}
	if !doc.Editor.Undo() || !doc.Editor.AtSavePoint() || doc.Dirty() {
		t.Fatalf("undo after commit: atSavePoint=%v dirty=%v", doc.Editor.AtSavePoint(), doc.Dirty())
	}

	// Tentative composition replacing a non-empty selection deletes the selection as
	// an ordinary committed edit first, so Dirty() MUST report true.
	doc.Editor.SetSelection(text.Range{Start: 0, End: 1})
	if !doc.Editor.ApplyComposition(text.CompositionEvent{Phase: text.CompositionUpdate, Text: "pin"}) {
		t.Fatal("selected CompositionUpdate rejected")
	}
	if !doc.Dirty() {
		t.Fatal("tentative composition replacing a non-empty selection must report Dirty() == true")
	}
	doc.Editor.CancelComposition()
}

func TestRestoreManifestSingleDiskReadAndDeferredWorkspaceScan(t *testing.T) {
	root := t.TempDir()
	utf8Path := filepath.Join(root, "utf8.md")
	gbkPath := filepath.Join(root, "gbk.md")
	if err := os.WriteFile(utf8Path, []byte("# UTF8\n"), 0600); err != nil {
		t.Fatal(err)
	}
	gbkRaw, err := workspace.EncodeText("# 中文GBK\n", workspace.EncodingGBK, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gbkPath, gbkRaw, 0600); err != nil {
		t.Fatal(err)
	}

	origLoadView := manifestLoadView
	origLoadViewAs := manifestLoadViewAs
	t.Cleanup(func() {
		manifestLoadView = origLoadView
		manifestLoadViewAs = origLoadViewAs
	})

	loadViewCalls := 0
	loadViewAsCalls := 0
	manifestLoadView = func(path string) (workspace.Snapshot, error) {
		loadViewCalls++
		return origLoadView(path)
	}
	manifestLoadViewAs = func(path string, kind workspace.TextEncoding) (workspace.Snapshot, error) {
		loadViewAsCalls++
		return origLoadViewAs(path, kind)
	}

	manifest := SessionManifest{
		Version:  manifestVersion,
		Root:     root,
		ActiveID: 2,
		Tabs: []SessionTab{
			{ID: 1, Path: utf8Path, Encoding: workspace.EncodingUTF8, EncodingExplicit: false},
			{ID: 2, Path: gbkPath, Encoding: workspace.EncodingGBK, EncodingExplicit: true},
		},
	}

	// Deferred scan: skips workspace.Scan while still canonicalizing and validating root.
	deferred := New()
	warnings, err := deferred.RestoreManifestWithOptions(manifest, RestoreManifestOptions{DeferWorkspaceScan: true})
	if err != nil || len(warnings) != 0 {
		t.Fatalf("RestoreManifestWithOptions(DeferWorkspaceScan) warnings=%v err=%v", warnings, err)
	}
	if loadViewCalls != 1 || loadViewAsCalls != 1 {
		t.Fatalf("disk reads: LoadView=%d LoadViewAs=%d, want 1 and 1 (no double read for EncodingExplicit)", loadViewCalls, loadViewAsCalls)
	}
	canonicalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if deferred.Root != canonicalRoot {
		t.Fatalf("deferred.Root = %q, want %q", deferred.Root, canonicalRoot)
	}
	if len(deferred.Nodes) != 0 {
		t.Fatalf("DeferWorkspaceScan populated %d nodes, want 0", len(deferred.Nodes))
	}
	if len(deferred.Tabs) != 2 || deferred.Tabs[1].Text() != "# 中文GBK\n" || deferred.Tabs[1].Encoding() != workspace.EncodingGBK {
		t.Fatalf("explicit GBK tab restored improperly: %+v", deferred.Tabs)
	}

	// Deferred scan must still reject a file path used as workspace root.
	badRootSession := New()
	badWarnings, err := badRootSession.RestoreManifestWithOptions(SessionManifest{
		Version: manifestVersion,
		Root:    utf8Path,
		Tabs:    []SessionTab{{ID: 1, Path: utf8Path}},
	}, RestoreManifestOptions{DeferWorkspaceScan: true})
	if err != nil || len(badWarnings) != 1 || badRootSession.Root != "" {
		t.Fatalf("non-directory root under DeferWorkspaceScan: root=%q warnings=%v err=%v", badRootSession.Root, badWarnings, err)
	}

	// Synchronous default RestoreManifest still populates Nodes.
	syncSession := New()
	if warnings, err := syncSession.RestoreManifest(manifest); err != nil || len(warnings) != 0 || len(syncSession.Nodes) != 2 {
		t.Fatalf("default RestoreManifest: nodes=%d warnings=%v err=%v", len(syncSession.Nodes), warnings, err)
	}
}

func BenchmarkDocumentDirtySteadyState1MiB(b *testing.B) {
	body := strings.Repeat("中文长文排版测试段落 Markdown content 0123456789\n", 20000)
	path := filepath.Join(b.TempDir(), "bench.md")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		b.Fatal(err)
	}
	s := New()
	doc, err := s.Open(path)
	if err != nil {
		b.Fatal(err)
	}

	b.Run("clean-savepoint", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if doc.Dirty() {
				b.Fatal("expected clean")
			}
		}
	})

	doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
	doc.Editor.Insert("x")
	_ = doc.Dirty()

	b.Run("dirty-cached", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if !doc.Dirty() {
				b.Fatal("expected dirty")
			}
		}
	})
}

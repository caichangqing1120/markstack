package session

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"markstack/internal/workspace"
)

func TestRenameDirtyOpenFileRetargetsSaveAndRecoveryBaseline(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "notes"), 0755); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(root, "notes", "old.md")
	original := append([]byte{0xef, 0xbb, 0xbf}, []byte("# 原文\r\n")...)
	if err := os.WriteFile(old, original, 0600); err != nil {
		t.Fatal(err)
	}
	session := New()
	if changed, err := session.RequestWorkspace(root); err != nil || !changed {
		t.Fatalf("workspace changed=%v err=%v", changed, err)
	}
	document, err := session.Open(old)
	if err != nil {
		t.Fatal(err)
	}
	document.Replace("# 本地修改\r\n")
	if err := session.RenameNode(old, "new.md"); err != nil {
		t.Fatal(err)
	}
	newPath := filepath.Join(session.Root, "notes", "new.md")
	if document.Path != newPath || document.Title != "new.md" || !document.Dirty() {
		t.Fatalf("renamed dirty tab=%+v", document)
	}
	if _, err := os.Lstat(old); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("old path still exists: %v", err)
	}
	if data, err := os.ReadFile(newPath); err != nil || !bytes.Equal(data, original) {
		t.Fatalf("rename wrote unsaved buffer=%q err=%v", data, err)
	}
	snapshot := session.RecoverySnapshot()
	if len(snapshot.Drafts) != 1 || snapshot.Drafts[0].Path != newPath || snapshot.Drafts[0].DiskLocation != newPath {
		t.Fatalf("renamed recovery baseline=%+v", snapshot)
	}
	restarted := New()
	if err := restarted.RestoreRecovery(snapshot); err != nil || restarted.Current().Path != newPath || !restarted.Current().Dirty() || restarted.Current().Text() != "# 本地修改\r\n" {
		t.Fatalf("renamed recovery failed: document=%+v err=%v", restarted.Current(), err)
	}
	if err := session.Save(session.Active, ""); err != nil {
		t.Fatal(err)
	}
	want := append([]byte{0xef, 0xbb, 0xbf}, []byte("# 本地修改\r\n")...)
	if data, err := os.ReadFile(newPath); err != nil || !bytes.Equal(data, want) || document.Dirty() {
		t.Fatalf("renamed Save=%q dirty=%v err=%v", data, document.Dirty(), err)
	}
}

func TestRenameFolderRebasesEveryOpenTabAndRetainsDirtyText(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "notes", "nested"), 0755); err != nil {
		t.Fatal(err)
	}
	first := filepath.Join(root, "notes", "a.md")
	second := filepath.Join(root, "notes", "nested", "b.md")
	for _, path := range []string{first, second} {
		if err := os.WriteFile(path, []byte("base"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	session := New()
	if _, err := session.RequestWorkspace(root); err != nil {
		t.Fatal(err)
	}
	clean, err := session.Open(first)
	if err != nil {
		t.Fatal(err)
	}
	dirty, err := session.Open(second)
	if err != nil {
		t.Fatal(err)
	}
	dirty.Replace("local")
	if err := session.RenameNode(filepath.Join(root, "notes"), "archive"); err != nil {
		t.Fatal(err)
	}
	if clean.Path != filepath.Join(session.Root, "archive", "a.md") || clean.Dirty() || dirty.Path != filepath.Join(session.Root, "archive", "nested", "b.md") || !dirty.Dirty() || dirty.Text() != "local" {
		t.Fatalf("folder rename tabs clean=%+v dirty=%+v", clean, dirty)
	}
	for _, node := range session.Nodes {
		if strings.Contains(node.Path, string(filepath.Separator)+"notes"+string(filepath.Separator)) {
			t.Fatalf("file tree retained old path: %+v", node)
		}
	}
	if err := session.Save(session.Active, ""); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(dirty.Path); err != nil || string(data) != "local" {
		t.Fatalf("dirty child saved at wrong path=%q err=%v", data, err)
	}
}

func TestRenameRejectsExternalChangesAndDestinationCollisionWithoutMovingTabs(t *testing.T) {
	root := t.TempDir()
	old := filepath.Join(root, "old.md")
	if err := os.WriteFile(old, []byte("base"), 0644); err != nil {
		t.Fatal(err)
	}
	session := New()
	if _, err := session.RequestWorkspace(root); err != nil {
		t.Fatal(err)
	}
	document, err := session.Open(old)
	if err != nil {
		t.Fatal(err)
	}
	document.Replace("dirty")
	if err := os.WriteFile(old, []byte("external"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := session.RenameNode(old, "new.md"); !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("external conflict=%v", err)
	}
	if document.Path != old || document.Text() != "dirty" || !document.Dirty() {
		t.Fatalf("conflict changed tab=%+v", document)
	}
	if _, err := os.Lstat(filepath.Join(root, "new.md")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("conflict created destination: %v", err)
	}
	if err := os.WriteFile(old, []byte("base"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "new.md"), []byte("other"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := session.RenameNode(old, "new.md"); !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("destination conflict=%v", err)
	}
	if data, err := os.ReadFile(filepath.Join(root, "new.md")); err != nil || string(data) != "other" || document.Path != old {
		t.Fatalf("collision changed disk/tab=%q path=%q err=%v", data, document.Path, err)
	}
}

func TestRenameFolderChecksAllOpenTabsBeforeMovingAnyPath(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "notes")
	if err := os.Mkdir(directory, 0755); err != nil {
		t.Fatal(err)
	}
	first, second := filepath.Join(directory, "first.md"), filepath.Join(directory, "second.md")
	for _, path := range []string{first, second} {
		if err := os.WriteFile(path, []byte("base"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	session := New()
	if _, err := session.RequestWorkspace(root); err != nil {
		t.Fatal(err)
	}
	firstDoc, err := session.Open(first)
	if err != nil {
		t.Fatal(err)
	}
	secondDoc, err := session.Open(second)
	if err != nil {
		t.Fatal(err)
	}
	firstDoc.Replace("local")
	if err := os.WriteFile(second, []byte("external"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := session.RenameNode(directory, "archive"); !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("folder conflict=%v", err)
	}
	if firstDoc.Path != first || secondDoc.Path != second || firstDoc.Text() != "local" || !firstDoc.Dirty() {
		t.Fatalf("folder conflict changed tabs: first=%+v second=%+v", firstDoc, secondDoc)
	}
	if _, err := os.Stat(directory); err != nil {
		t.Fatalf("source directory moved despite conflict: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "archive")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("destination created despite conflict: %v", err)
	}
}

func TestRenameRejectsInvalidNameWithoutChangingDisk(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "note.md")
	if err := os.WriteFile(path, []byte("keep"), 0644); err != nil {
		t.Fatal(err)
	}
	session := New()
	if _, err := session.RequestWorkspace(root); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"../escape.md", "folder/other.md", ".hidden.md", "node_modules"} {
		if err := session.RenameNode(path, name); !errors.Is(err, workspace.ErrOutsideWorkspace) {
			t.Errorf("rename to %q = %v", name, err)
		}
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "keep" {
		t.Fatalf("invalid rename changed disk=%q err=%v", data, err)
	}
}

func TestTrashNodeRefusesDirtyTabAndExternallyChangedCleanTab(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "note.md")
	if err := os.WriteFile(path, []byte("base"), 0600); err != nil {
		t.Fatal(err)
	}
	session := New()
	if _, err := session.RequestWorkspace(root); err != nil {
		t.Fatal(err)
	}
	document, err := session.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	document.Replace("dirty")
	if _, err := session.TrashNode(path); !errors.Is(err, ErrDirtyDocument) {
		t.Fatalf("dirty Trash error=%v", err)
	}
	if document.Path != path || !document.Dirty() {
		t.Fatalf("dirty Trash changed tab=%+v", document)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "base" {
		t.Fatalf("dirty Trash changed disk=%q err=%v", data, err)
	}
	document.Editor.Undo()
	if err := os.WriteFile(path, []byte("external"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := session.TrashNode(path); !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("external change Trash error=%v", err)
	}
	if document.Path != path || len(session.Tabs) != 2 {
		t.Fatalf("external conflict changed tabs=%+v", session.Tabs)
	}
}

func TestTrashFolderRefusesAnyDirtyDescendant(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "notes")
	if err := os.Mkdir(directory, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "draft.md")
	if err := os.WriteFile(path, []byte("base"), 0600); err != nil {
		t.Fatal(err)
	}
	session := New()
	if _, err := session.RequestWorkspace(root); err != nil {
		t.Fatal(err)
	}
	document, err := session.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	document.Replace("dirty")
	if _, err := session.TrashNode(directory); !errors.Is(err, ErrDirtyDocument) {
		t.Fatalf("dirty folder Trash error=%v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "base" || document.Path != path {
		t.Fatalf("dirty folder moved=%q tab=%q err=%v", data, document.Path, err)
	}
}

func TestRenameUntitledDocumentHandlesDotsAndRejectsFormatMismatch(t *testing.T) {
	s := New()
	mdDoc := s.Current()
	mdDoc.Replace("draft content")

	for _, tc := range []struct {
		input string
		want  string
	}{
		{"报告 v1.2", "报告 v1.2.md"},
		{"2026.12", "2026.12.md"},
		{"plain title", "plain title.md"},
		{"explicit.markdown", "explicit.markdown"},
		{"explicit.mdown", "explicit.mdown"},
		{"version.3", "version.3.mdown"},
	} {
		oldP, newP, err := s.RenameDocument(0, tc.input)
		if err != nil || oldP != "" || newP != "" || mdDoc.Title != tc.want {
			t.Fatalf("RenameDocument(%q) = (%q, %q, %v) title=%q, want %q", tc.input, oldP, newP, err, mdDoc.Title, tc.want)
		}
	}

	// Verify dot-titled untitled draft round-trips through recovery without ErrCorruptRecovery.
	if _, _, err := s.RenameDocument(0, "报告 v1.2"); err != nil {
		t.Fatal(err)
	}
	store := RecoveryStore{Path: filepath.Join(t.TempDir(), "state", "recovery.json")}
	if err := store.Save(s.RecoverySnapshot()); err != nil {
		t.Fatalf("Save recovery: %v", err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("Load recovery: %v", err)
	}
	restored := New()
	if err := restored.RestoreRecovery(loaded); err != nil {
		t.Fatalf("RestoreRecovery dot title failed: %v", err)
	}
	if restored.Current().Kind != workspace.MarkdownKind || restored.Current().Text() != "draft content" {
		t.Fatalf("restored doc = %+v", restored.Current())
	}

	// Other recognized formats are rejected and leave title unchanged.
	prevTitle := mdDoc.Title
	for _, mismatch := range []string{"note.txt", "note.mh", "main.go"} {
		if _, _, err := s.RenameDocument(0, mismatch); err == nil {
			t.Errorf("accepted format mismatch %q for Markdown untitled doc", mismatch)
		}
		if mdDoc.Title != prevTitle {
			t.Fatalf("title mutated on mismatch: %q != %q", mdDoc.Title, prevTitle)
		}
	}
	// Traversal with recognized extension still reports ErrOutsideWorkspace.
	if _, _, err := s.RenameDocument(0, "../evil.txt"); !errors.Is(err, workspace.ErrOutsideWorkspace) {
		t.Fatalf("traversal err = %v, want ErrOutsideWorkspace", err)
	}

	// RichHTML and Plain untitled documents auto-append .mh and .txt respectively.
	mhDoc := &Document{ID: 998, Title: "未命名-2.mh", Kind: workspace.RichHTMLKind, Editor: mdDoc.Editor}
	s.Tabs = append(s.Tabs, mhDoc)
	mhIdx := len(s.Tabs) - 1
	if _, _, err := s.RenameDocument(mhIdx, "2026.12"); err != nil || mhDoc.Title != "2026.12.mh" {
		t.Fatalf("rich html dot rename: title=%q err=%v", mhDoc.Title, err)
	}
	if _, _, err := s.RenameDocument(mhIdx, "wrong.md"); err == nil {
		t.Fatal("accepted .md for RichHTML untitled doc")
	}

	plainDoc := &Document{ID: 999, Title: "notes", Kind: workspace.PlainKind, Editor: mdDoc.Editor}
	s.Tabs = append(s.Tabs, plainDoc)
	plainIdx := len(s.Tabs) - 1
	if _, _, err := s.RenameDocument(plainIdx, "log.2026"); err != nil || plainDoc.Title != "log.2026.txt" {
		t.Fatalf("plain dot rename: title=%q err=%v", plainDoc.Title, err)
	}

	// Legacy recovered untitled Markdown doc whose title lacks a valid extension still appends .md.
	legacyDoc := &Document{ID: 1000, Title: "报告 v1.2", Kind: workspace.MarkdownKind, Editor: mdDoc.Editor}
	s.Tabs = append(s.Tabs, legacyDoc)
	if _, _, err := s.RenameDocument(len(s.Tabs)-1, "新报告 v2.0"); err != nil || legacyDoc.Title != "新报告 v2.0.md" {
		t.Fatalf("legacy dot rename: title=%q err=%v", legacyDoc.Title, err)
	}
}

func TestFileOpsIgnoreUnrelatedTabWithMissingParentDir(t *testing.T) {
	root := t.TempDir()
	notePath := filepath.Join(root, "note.md")
	otherPath := filepath.Join(root, "other.md")
	for _, p := range []string{notePath, otherPath} {
		if err := os.WriteFile(p, []byte("body\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	externalDir := filepath.Join(t.TempDir(), "unmounted")
	if err := os.Mkdir(externalDir, 0755); err != nil {
		t.Fatal(err)
	}
	externalFile := filepath.Join(externalDir, "gone.md")
	if err := os.WriteFile(externalFile, []byte("external\n"), 0600); err != nil {
		t.Fatal(err)
	}

	s := New()
	if _, err := s.RequestWorkspace(root); err != nil {
		t.Fatal(err)
	}
	noteDoc, err := s.Open(notePath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Open(externalFile); err != nil {
		t.Fatal(err)
	}
	// Delete the unrelated tab's parent directory entirely.
	if err := os.RemoveAll(externalDir); err != nil {
		t.Fatal(err)
	}

	// RenameNode and RenameDocument (both workspace and standalone) must ignore the unrelated missing tab.
	if err := s.RenameNode(notePath, "renamed.md"); err != nil {
		t.Fatalf("RenameNode blocked by unrelated missing tab: %v", err)
	}
	renamedPath := filepath.Join(s.Root, "renamed.md")
	if noteDoc.Path != renamedPath {
		t.Fatalf("noteDoc.Path = %q, want %q", noteDoc.Path, renamedPath)
	}

	standaloneDir := t.TempDir()
	standaloneFile := filepath.Join(standaloneDir, "solo.md")
	if err := os.WriteFile(standaloneFile, []byte("solo\n"), 0600); err != nil {
		t.Fatal(err)
	}
	soloDoc, err := s.Open(standaloneFile)
	if err != nil {
		t.Fatal(err)
	}
	soloIdx := len(s.Tabs) - 1
	oldP, newP, err := s.RenameDocument(soloIdx, "solo2.md")
	if err != nil || oldP == "" || !strings.HasSuffix(newP, "solo2.md") || soloDoc.Path != newP {
		t.Fatalf("standalone RenameDocument blocked: (%q, %q, %v)", oldP, newP, err)
	}

	// Affected missing descendant inside a renamed folder must still fail with ErrConflict.
	folder := filepath.Join(root, "dir")
	sub := filepath.Join(folder, "sub")
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(sub, "child.md")
	if err := os.WriteFile(child, []byte("child\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Open(child); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(sub); err != nil {
		t.Fatal(err)
	}
	if err := s.RenameNode(folder, "dir2"); !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("RenameNode with missing child tab = %v, want ErrConflict", err)
	}
	if _, err := s.TrashNode(folder); !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("TrashNode with missing child tab = %v, want ErrConflict", err)
	}
}

func TestReconcileRenamedTabsPreservesModeAndSetsNewRecoveryLocationOnConflict(t *testing.T) {
	root := t.TempDir()
	oldPath := filepath.Join(root, "note.md")
	if err := os.WriteFile(oldPath, []byte("original\n"), 0600); err != nil {
		t.Fatal(err)
	}
	s := New()
	if _, err := s.RequestWorkspace(root); err != nil {
		t.Fatal(err)
	}
	doc, err := s.Open(oldPath)
	if err != nil {
		t.Fatal(err)
	}
	doc.Replace("local edit\n")
	tabIdx := s.Active
	wantMode := doc.snapshot.Mode

	oldLoc, newLoc, err := s.renameDocument(tabIdx, "moved.md", func(target string) {
		_ = os.WriteFile(target, []byte("concurrent external edit\n"), 0600)
	})
	if !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("expected ErrConflict after concurrent post-rename modification, got %v", err)
	}
	wantNew := filepath.Join(s.Root, "moved.md")
	if oldLoc == "" || newLoc != wantNew {
		t.Fatalf("workspace RenameDocument dropped renamed paths on post-rename conflict: old=%q new=%q wantNew=%q", oldLoc, newLoc, wantNew)
	}
	if doc.Path != wantNew || doc.Title != "moved.md" || !doc.RecoveryConflict() {
		t.Fatalf("tab state after conflict = path:%q title:%q conflict:%v", doc.Path, doc.Title, doc.RecoveryConflict())
	}
	if doc.snapshot.Mode != wantMode {
		t.Fatalf("snapshot Mode lost on conflict: got %v, want %v", doc.snapshot.Mode, wantMode)
	}
	if doc.recoveryLocation != wantNew {
		t.Fatalf("recoveryLocation = %q, want new path %q", doc.recoveryLocation, wantNew)
	}
	rec := s.RecoverySnapshot()
	if len(rec.Drafts) != 1 || rec.Drafts[0].Path != wantNew || rec.Drafts[0].DiskLocation != wantNew {
		t.Fatalf("recovery draft = %+v", rec.Drafts)
	}
	// Pre-rename conflict must still return empty old/new paths.
	other := filepath.Join(root, "other.md")
	if err := os.WriteFile(other, []byte("base\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Open(other); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte("changed before rename\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if preOld, preNew, preErr := s.RenameDocument(s.Active, "other2.md"); !errors.Is(preErr, workspace.ErrConflict) || preOld != "" || preNew != "" {
		t.Fatalf("pre-rename conflict returned (%q, %q, %v), want empty paths + ErrConflict", preOld, preNew, preErr)
	}

	if runtime.GOOS == "darwin" {
		caseFile := filepath.Join(root, "case.md")
		if err := os.WriteFile(caseFile, []byte("case\n"), 0600); err != nil {
			t.Fatal(err)
		}
		caseDoc, err := s.Open(caseFile)
		if err != nil {
			t.Fatal(err)
		}
		cOld, cNew, cErr := s.RenameDocument(s.Active, "Case.md")
		if cErr != nil || filepath.Base(cOld) != "case.md" || filepath.Base(cNew) != "Case.md" || caseDoc.Title != "Case.md" {
			t.Fatalf("case-only RenameDocument = (%q, %q, %v) title=%q", cOld, cNew, cErr, caseDoc.Title)
		}
	}
}

func TestCaseFoldedTabBlocksDirtyTrashAndReconcilesRename(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("case-insensitive file operations apply to darwin and windows")
	}
	wsDir := filepath.Join(t.TempDir(), "WorkspaceCase")
	if err := os.MkdirAll(wsDir, 0755); err != nil {
		t.Fatal(err)
	}
	draftLower := filepath.Join(wsDir, "draft.md")
	draftUpper := filepath.Join(wsDir, "Draft.md")
	if err := os.WriteFile(draftLower, []byte("saved baseline\n"), 0600); err != nil {
		t.Fatal(err)
	}
	infoL, errL := os.Stat(draftLower)
	infoU, errU := os.Stat(draftUpper)
	if errL != nil || errU != nil || !os.SameFile(infoL, infoU) {
		t.Skip("filesystem is case-sensitive")
	}
	if !SameDocumentLocation(draftLower, draftUpper) {
		t.Fatalf("SameDocumentLocation(%q, %q) = false, want true", draftLower, draftUpper)
	}
	if !SameDocumentLocation(filepath.Join(wsDir, "MissingCase.md"), filepath.Join(wsDir, "missingcase.md")) {
		t.Fatal("SameDocumentLocation failed to match case-folded nonexistent target in existing directory")
	}
	symParent := filepath.Join(t.TempDir(), "ws-link")
	if err := os.Symlink(wsDir, symParent); err == nil {
		if !SameDocumentLocation(filepath.Join(symParent, "Draft.md"), draftLower) {
			t.Fatal("SameDocumentLocation failed across symlinked parent directory")
		}
		if !SameDocumentLocation(filepath.Join(symParent, "MissingCase.md"), filepath.Join(wsDir, "missingcase.md")) {
			t.Fatal("SameDocumentLocation failed across symlinked parent directory for nonexistent target")
		}
	}
	if SameDocumentLocation(draftLower, filepath.Join(wsDir, "nonexistent.md")) {
		t.Fatal("SameDocumentLocation matched unrelated nonexistent file")
	}

	s := New()
	if _, err := s.RequestWorkspace(wsDir); err != nil {
		t.Fatal(err)
	}
	// Open via uppercase filename variant ("Draft.md"), mark dirty, then call TrashNode with lowercase ("draft.md").
	draftDoc, err := s.Open(filepath.Join(s.Root, "Draft.md"))
	if err != nil {
		t.Fatal(err)
	}
	draftDoc.Replace("UNSAVED DRAFT\n")
	res, err := s.TrashNode(filepath.Join(s.Root, "draft.md"))
	t.Cleanup(func() {
		if res.Trashed != "" {
			_ = os.Rename(res.Trashed, filepath.Join(s.Root, "draft.md"))
		}
	})
	if !errors.Is(err, ErrDirtyDocument) {
		t.Fatalf("TrashNode on case-folded dirty tab err = %v, want ErrDirtyDocument", err)
	}
	if got, readErr := os.ReadFile(filepath.Join(s.Root, "draft.md")); readErr != nil || string(got) != "saved baseline\n" {
		t.Fatalf("file on disk after blocked TrashNode = %q, err = %v", got, readErr)
	}

	// Open via uppercase ("Note.md"), then RenameNode via lowercase ("note.md" -> "moved.md").
	noteLower := filepath.Join(s.Root, "note.md")
	noteUpper := filepath.Join(s.Root, "Note.md")
	if err := os.WriteFile(noteLower, []byte("# Note\n"), 0600); err != nil {
		t.Fatal(err)
	}
	noteDoc, err := s.Open(noteUpper)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RenameNode(noteLower, "moved.md"); err != nil {
		t.Fatalf("RenameNode on case-folded open tab failed: %v", err)
	}
	wantMoved := filepath.Join(s.Root, "moved.md")
	if noteDoc.Path != wantMoved || noteDoc.Title != "moved.md" {
		t.Fatalf("tab not reconciled after RenameNode: path=%q title=%q, want %q", noteDoc.Path, noteDoc.Title, wantMoved)
	}

	// RenameDocument when doc.Path has ancestor directory case variant vs session.Root.
	wsAltCase := filepath.Join(filepath.Dir(s.Root), "workspacecase")
	subNote := filepath.Join(wsAltCase, "ancestor.md")
	if err := os.WriteFile(filepath.Join(s.Root, "ancestor.md"), []byte("ancestor\n"), 0600); err != nil {
		t.Fatal(err)
	}
	ancDoc, err := s.Open(subNote)
	if err != nil {
		t.Fatal(err)
	}
	_, newAncPath, err := s.RenameDocument(s.Active, "ancestor_renamed.md")
	if err != nil {
		t.Fatalf("RenameDocument with ancestor case difference failed: %v", err)
	}
	wantAnc := filepath.Join(s.Root, "ancestor_renamed.md")
	if newAncPath != wantAnc || ancDoc.Path != wantAnc {
		t.Fatalf("RenameDocument ancestor case: new=%q doc.Path=%q, want %q", newAncPath, ancDoc.Path, wantAnc)
	}

	// Standalone RenameDocument reconciles case-variant open tab path.
	soloDir := t.TempDir()
	soloLower := filepath.Join(soloDir, "solo.md")
	soloUpper := filepath.Join(soloDir, "Solo.md")
	if err := os.WriteFile(soloLower, []byte("solo\n"), 0600); err != nil {
		t.Fatal(err)
	}
	soloDoc, err := s.Open(soloUpper)
	if err != nil {
		t.Fatal(err)
	}
	// Force a second reference or case difference between candidate location and oldLocation.
	soloAlias := *soloDoc
	soloAlias.Path = soloLower
	s.Tabs = append(s.Tabs, &soloAlias)
	_, newSolo, err := s.RenameDocument(s.Active, "solo_renamed.md")
	if err != nil {
		t.Fatalf("standalone RenameDocument failed: %v", err)
	}
	if !SameDocumentLocation(soloAlias.Path, newSolo) || filepath.Base(soloAlias.Path) != "solo_renamed.md" {
		t.Fatalf("standalone case-variant tab not reconciled: alias.Path=%q want=%q", soloAlias.Path, newSolo)
	}
}

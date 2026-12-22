package main

import (
	"archive/zip"
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vivaui/viva/app"

	"markstack/internal/session"
	"markstack/internal/workspace"
)

// H46: Manuscript binder integrates with Publication Preview and Checks without
// polluting the active single-document tab, persists SUMMARY.md only on explicit
// save (with SnapshotReasonBeforeRestore backup), and exports PDF/DOCX via
// picker-first non-blocking background workers with three-state atomic writes.
func TestH46ManuscriptBinderPreviewAndNonBlockingExport(t *testing.T) {
	t.Run("explicit save order with local history backup and publication preview isolation", func(t *testing.T) {
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, "chapters"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "chapters/01-intro.md"), []byte("---\ntitle: 绪论\n---\n\n# 绪论\n\n合订正文包含重复标点，，并引用 [@knuth1984]。\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "chapters/02-arch.md"), []byte("# 架构设计\n\n第二章系统架构说明与实现细节。\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "refs.bib"), []byte("@book{knuth1984, title={The TeXbook}, author={Donald Knuth}, year={1984}}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		activePath := filepath.Join(t.TempDir(), "unrelated-active.md")
		const activeOriginal = "# 独立单篇草稿\n\n这是活动标签页原文，，绝不能被合订预览污染。\n"
		if err := os.WriteFile(activePath, []byte(activeOriginal), 0o644); err != nil {
			t.Fatal(err)
		}

		s, d := testDriver(t)
		defer s.shutdownBackground()
		s.persistence.snapshots = session.SnapshotStore{Dir: filepath.Join(t.TempDir(), "snapshots")}
		if err := d.Resize(1260, 820); err != nil {
			t.Fatal(err)
		}
		if !s.openFile(activePath) {
			t.Fatalf("openFile failed: %s", s.message)
		}
		activeDoc := s.session.Current()
		s.session.Root = root
		s.mode = editMode

		s.openManuscriptBinderModal()
		if err := d.Pump(); err != nil {
			t.Fatal(err)
		}
		mb := &s.panels.manuscriptBinder
		if !mb.open || len(mb.chapters) != 2 {
			t.Fatalf("manuscript binder not opened with 2 chapters: open=%v len=%d", mb.open, len(mb.chapters))
		}
		if mb.chapters[0].WordCount <= 0 || mb.chapters[1].WordCount <= 0 {
			t.Fatalf("expected non-zero chapter word counts: %+v", mb.chapters)
		}

		// Reorder chapters via UI button: must NOT silently write SUMMARY.md.
		firstBefore := mb.chapters[0].RelSlash
		clickID(t, d, manuscriptBinderDownIDs.At(0))
		if mb.chapters[0].RelSlash == firstBefore {
			t.Fatalf("moving chapter down did not reorder: %+v", mb.chapters)
		}
		summaryPath := filepath.Join(root, "SUMMARY.md")
		if _, err := os.Stat(summaryPath); !os.IsNotExist(err) {
			t.Fatalf("reordering silently created SUMMARY.md (err=%v)", err)
		}

		// Explicit "Save Order" writes SUMMARY.md atomically.
		clickID(t, d, manuscriptBinderSaveOrderID)
		firstSaved, err := os.ReadFile(summaryPath)
		if err != nil {
			t.Fatalf("SUMMARY.md not saved on explicit click: %v", err)
		}
		if !strings.Contains(string(firstSaved), "chapters/02-arch.md") {
			t.Fatalf("unexpected SUMMARY.md content:\n%s", firstSaved)
		}

		// Move back and save again -> must record SnapshotReasonBeforeRestore backup.
		clickID(t, d, manuscriptBinderDownIDs.At(0))
		clickID(t, d, manuscriptBinderSaveOrderID)
		snaps := s.persistence.snapshots.List(summaryPath)
		foundBackup := false
		for _, entry := range snaps {
			if entry.Reason == session.SnapshotReasonBeforeRestore {
				foundBackup = true
				break
			}
		}
		if !foundBackup {
			t.Fatalf("expected SnapshotReasonBeforeRestore local history backup for SUMMARY.md, got %+v", snaps)
		}

		// Open Publication Preview & Checks from Manuscript Binder.
		clickID(t, d, manuscriptBinderPreviewID)
		p := &s.panels.publication
		if !p.open || mb.open {
			t.Fatalf("expected publication panel open and binder closed: pub=%v binder=%v", p.open, mb.open)
		}
		pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
		if p.err != nil {
			t.Fatalf("manuscript publication preview render failed: %v", p.err)
		}
		if !p.request.Manuscript || p.request.ManuscriptRoot != root || p.request.Offset != -1 {
			t.Fatalf("unexpected manuscript publication request state: manuscript=%v root=%q offset=%d", p.request.Manuscript, p.request.ManuscriptRoot, p.request.Offset)
		}
		if !bytes.HasPrefix(p.result.Data, []byte("%PDF-")) || len(p.result.Proof.Pages) == 0 {
			t.Fatalf("expected rendered PDF pages in manuscript preview, got %d bytes / %d pages", len(p.result.Data), len(p.result.Proof.Pages))
		}
		hasPunctIssue := false
		for _, issue := range p.result.Issues {
			if issue.Kind == "punctuation" {
				hasPunctIssue = true
				// Single-document source fix/jump must be no-op in manuscript mode.
				p.fix(s, issue)
				p.jump(s, issue.Start)
			}
		}
		if !hasPunctIssue {
			t.Fatalf("expected punctuation preflight issue from compiled manuscript, got %+v", p.result.Issues)
		}
		for _, choice := range p.repairChoices(s) {
			if choice.mode == "dedupe" {
				t.Fatalf("manuscript preview must not offer single-doc source text repair: %+v", choice)
			}
		}

		// Switching preset to academic in preview re-compiles with GB/T 7714 bibliography.
		p.options.Preset = "academic"
		p.refresh(s)
		pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
		if p.err != nil || !strings.Contains(p.request.Source, "The TeXbook[M].") {
			t.Fatalf("expected academic GB/T 7714 citation in refreshed manuscript preview: err=%v source=%s", p.err, p.request.Source)
		}

		// Export directly from manuscript preview.
		outPDF := filepath.Join(t.TempDir(), "preview-book.pdf")
		if err := p.save(s, func(app.SaveFileOptions) (string, error) { return outPDF, nil }); err != nil {
			t.Fatalf("manuscript preview save failed: %v", err)
		}
		if pdfBytes, err := os.ReadFile(outPDF); err != nil || !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) {
			t.Fatalf("invalid exported PDF from preview: err=%v len=%d", err, len(pdfBytes))
		}

		// Close preview and verify active single-document tab is completely untouched.
		p.close(s, false)
		if p.open || p.returning {
			t.Fatalf("preview did not close cleanly: open=%v returning=%v", p.open, p.returning)
		}
		if s.session.Current() != activeDoc || activeDoc.Text() != activeOriginal || activeDoc.Dirty() {
			t.Fatalf("manuscript preview polluted active tab: cur=%v dirty=%v text=%q", s.session.Current() == activeDoc, activeDoc.Dirty(), activeDoc.Text())
		}
	})

	t.Run("direct PDF and DOCX export is picker-first and non-blocking", func(t *testing.T) {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "01-ch.md"), []byte("# 第一章\n\n合订正文[^1]。\n\n[^1]: 合订脚注。\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		s, d := testDriver(t)
		defer s.shutdownBackground()
		if err := d.Resize(1260, 820); err != nil {
			t.Fatal(err)
		}
		s.session.Root = root
		s.openManuscriptBinderModal()
		if err := d.Pump(); err != nil {
			t.Fatal(err)
		}
		mb := &s.panels.manuscriptBinder

		targetPDF := filepath.Join(t.TempDir(), "async-book.pdf")
		var pickerCalled atomic.Bool
		var pickerBeforeRender atomic.Bool
		enteredRender := make(chan struct{})
		releaseRender := make(chan struct{})

		mb.savePicker = func(opts app.SaveFileOptions) (string, error) {
			pickerCalled.Store(true)
			if opts.DefaultExtension != "pdf" {
				t.Errorf("unexpected pdf picker extension: %q", opts.DefaultExtension)
			}
			return targetPDF, nil
		}
		mb.renderHook = func(ctx context.Context, asDOCX bool, compiled []byte) ([]byte, error) {
			if pickerCalled.Load() {
				pickerBeforeRender.Store(true)
			}
			close(enteredRender)
			select {
			case <-releaseRender:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			return []byte("%PDF-1.4\n%mock\n%%EOF\n"), nil
		}

		clickID(t, d, manuscriptBinderExportPDFID)

		select {
		case <-enteredRender:
		case <-time.After(3 * time.Second):
			t.Fatal("background manuscript PDF export worker did not start")
		}
		if !pickerBeforeRender.Load() {
			t.Fatal("expected Save Picker to run before background render")
		}
		if !mb.exporting {
			t.Fatal("expected mb.exporting=true while background export is active")
		}

		// UI event loop must stay responsive while background export is blocked.
		for range 4 {
			if err := d.Pump(); err != nil {
				t.Fatalf("UI pump blocked during manuscript export: %v", err)
			}
		}

		// Concurrent second export must be rejected without opening another picker.
		secondPicker := false
		if err := mb.startExport(s, true, func(app.SaveFileOptions) (string, error) {
			secondPicker = true
			return filepath.Join(t.TempDir(), "second.docx"), nil
		}); err == nil || secondPicker {
			t.Fatalf("expected concurrent export blocked without picker: err=%v secondPicker=%v", err, secondPicker)
		}

		close(releaseRender)
		waitForDirectExport(t, s, d)

		if mb.exporting {
			t.Fatal("expected mb.exporting=false after settlement")
		}
		pdfData, err := os.ReadFile(targetPDF)
		if err != nil || !bytes.HasPrefix(pdfData, []byte("%PDF-")) {
			t.Fatalf("async exported PDF missing or invalid: err=%v data=%q", err, pdfData)
		}

		// Now test real async DOCX export end-to-end via UI button click.
		mb.renderHook = nil
		targetDOCX := filepath.Join(t.TempDir(), "async-book.docx")
		mb.savePicker = func(opts app.SaveFileOptions) (string, error) {
			if opts.DefaultExtension != "docx" {
				t.Errorf("unexpected docx picker extension: %q", opts.DefaultExtension)
			}
			return targetDOCX, nil
		}
		clickID(t, d, manuscriptBinderExportDocID)
		waitForDirectExport(t, s, d)

		archive, err := zip.OpenReader(targetDOCX)
		if err != nil {
			t.Fatalf("open async exported DOCX failed: %v (status=%q)", err, mb.status)
		}
		defer archive.Close()
		docXML, err := fs.ReadFile(archive, "word/document.xml")
		if err != nil || !bytes.Contains(docXML, []byte("合订正文")) {
			t.Fatalf("unexpected async DOCX document.xml: err=%v", err)
		}
		assertDOCXFooterPageNumbers(t, archive, true)

		// Verify no leftover temp files in export directory.
		if entries, err := os.ReadDir(filepath.Dir(targetDOCX)); err == nil {
			for _, e := range entries {
				if strings.HasPrefix(e.Name(), ".markstack-") {
					t.Fatalf("leftover temp file %s", e.Name())
				}
			}
		}
		// Ensure workspace package types stay intact.
		if _, err := workspace.DiscoverBinderChaptersWithInfo(root); err != nil {
			t.Fatalf("DiscoverBinderChaptersWithInfo failed: %v", err)
		}
	})
}

func TestManuscriptBinderSaveOrderAbortsWhenLocalHistoryFails(t *testing.T) {
	root := t.TempDir()
	chDir := filepath.Join(root, "chapters")
	if err := os.MkdirAll(chDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chDir, "01-intro.md"), []byte("# 引言\n\n第一章。\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chDir, "02-arch.md"), []byte("# 架构\n\n第二章。\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	originalSummary := "# Summary\n\n- [引言](chapters/01-intro.md)\n- [架构](chapters/02-arch.md)\n"
	summaryPath := filepath.Join(root, "SUMMARY.md")
	if err := os.WriteFile(summaryPath, []byte(originalSummary), 0o644); err != nil {
		t.Fatal(err)
	}

	s, d := testDriver(t)
	defer s.shutdownBackground()
	if err := d.Resize(1280, 860); err != nil {
		t.Fatal(err)
	}
	s.session.Root = root
	s.openManuscriptBinderModal()
	if err := d.Pump(); err != nil {
		t.Fatal(err)
	}

	// Point snapshot store to an existing regular file so MkdirAll deterministically fails cross-platform.
	corruptSnapshotDir := filepath.Join(t.TempDir(), "snapshots-blocked")
	if err := os.WriteFile(corruptSnapshotDir, []byte("not-a-directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.persistence.snapshots = session.SnapshotStore{Dir: corruptSnapshotDir}

	mb := &s.panels.manuscriptBinder
	if len(mb.chapters) != 2 {
		t.Fatalf("expected 2 chapters, got %d", len(mb.chapters))
	}
	clickID(t, d, manuscriptBinderDownIDs.At(0))
	if mb.chapters[0].RelSlash != "chapters/02-arch.md" {
		t.Fatalf("unexpected reordered first chapter: %+v", mb.chapters)
	}

	err := mb.saveOrder(s)
	if err == nil {
		t.Fatal("expected saveOrder to fail when local history recording fails")
	}
	if mb.status == "" || s.message == "" {
		t.Fatalf("expected UI error status/message when backup fails, status=%q message=%q", mb.status, s.message)
	}
	afterBytes, readErr := os.ReadFile(summaryPath)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(afterBytes) != originalSummary {
		t.Fatalf("SUMMARY.md was overwritten despite local history failure:\ngot:\n%s\nwant:\n%s", afterBytes, originalSummary)
	}

	// Clicking Save Order button in UI must also refuse to overwrite SUMMARY.md.
	clickID(t, d, manuscriptBinderSaveOrderID)
	afterClickBytes, readErr := os.ReadFile(summaryPath)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(afterClickBytes) != originalSummary {
		t.Fatalf("SUMMARY.md was overwritten after UI click despite local history failure:\ngot:\n%s", afterClickBytes)
	}

	// Restoring a healthy snapshot store allows atomic save and records BeforeRestore backup.
	s.persistence.snapshots = session.SnapshotStore{Dir: filepath.Join(t.TempDir(), "snapshots")}
	if err := mb.saveOrder(s); err != nil {
		t.Fatalf("expected saveOrder to succeed once snapshot dir is healthy: %v", err)
	}
	updatedBytes, readErr := os.ReadFile(summaryPath)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(updatedBytes) == originalSummary || !strings.Contains(string(updatedBytes), "chapters/02-arch.md") {
		t.Fatalf("expected updated SUMMARY.md after healthy save, got:\n%s", updatedBytes)
	}
	snaps := s.persistence.snapshots.List(summaryPath)
	found := false
	for _, entry := range snaps {
		if entry.Reason == session.SnapshotReasonBeforeRestore {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected BeforeRestore snapshot after healthy save, got %+v", snaps)
	}
}

func TestManuscriptBinderSaveOrderAbortsWhenSnapshotDirEmptyForBothManifests(t *testing.T) {
	for _, manifestName := range []string{"SUMMARY.md", "_binder.md"} {
		t.Run(manifestName, func(t *testing.T) {
			root := t.TempDir()
			chDir := filepath.Join(root, "chapters")
			if err := os.MkdirAll(chDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(chDir, "01-intro.md"), []byte("# 引言\n\n第一章。\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(chDir, "02-arch.md"), []byte("# 架构\n\n第二章。\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			original := "# Existing Binder\n\n- [引言](chapters/01-intro.md)\n- [架构](chapters/02-arch.md)\n"
			manifestPath := filepath.Join(root, manifestName)
			if err := os.WriteFile(manifestPath, []byte(original), 0o644); err != nil {
				t.Fatal(err)
			}

			s, d := testDriver(t)
			defer s.shutdownBackground()
			if err := d.Resize(1280, 860); err != nil {
				t.Fatal(err)
			}
			s.session.Root = root
			// Explicitly clear snapshots.Dir to simulate unavailable local history store.
			s.persistence.snapshots = session.SnapshotStore{Dir: ""}
			s.openManuscriptBinderModal()
			if err := d.Pump(); err != nil {
				t.Fatal(err)
			}

			mb := &s.panels.manuscriptBinder
			if mb.manifestFile != manifestName {
				t.Fatalf("manifestFile = %q, want %q", mb.manifestFile, manifestName)
			}
			clickID(t, d, manuscriptBinderDownIDs.At(0))
			if mb.chapters[0].RelSlash != "chapters/02-arch.md" {
				t.Fatalf("unexpected reordered first chapter: %+v", mb.chapters)
			}

			err := mb.saveOrder(s)
			if err == nil {
				t.Fatalf("expected saveOrder to fail for %s when snapshots.Dir is empty", manifestName)
			}
			if mb.status == "" || s.message == "" {
				t.Fatalf("expected UI failure status/message for %s, status=%q message=%q", manifestName, mb.status, s.message)
			}
			after, readErr := os.ReadFile(manifestPath)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if string(after) != original {
				t.Fatalf("%s was overwritten while snapshots.Dir was empty:\ngot:\n%s\nwant:\n%s", manifestName, after, original)
			}

			// Clicking Save Order button must also preserve existing manifest bytes verbatim.
			clickID(t, d, manuscriptBinderSaveOrderID)
			afterClick, readErr := os.ReadFile(manifestPath)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if string(afterClick) != original {
				t.Fatalf("%s was overwritten after UI click while snapshots.Dir was empty:\ngot:\n%s", manifestName, afterClick)
			}
		})
	}
}

func TestManuscriptBinderSaveOrderFailsClosedWhenOpenRootFails(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	if err := d.Resize(1280, 860); err != nil {
		t.Fatal(err)
	}
	// Point workspace root to a regular file so os.OpenRoot fails deterministically.
	notADir := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(notADir, []byte("blocker"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.session.Root = notADir
	s.persistence.snapshots = session.SnapshotStore{Dir: filepath.Join(t.TempDir(), "snapshots")}
	mb := &s.panels.manuscriptBinder
	mb.manifestFile = "SUMMARY.md"
	mb.chapters = []workspace.BinderChapter{{RelSlash: "ch1.md", Title: "Ch1", Included: true}}

	if err := mb.saveOrder(s); err == nil {
		t.Fatal("expected saveOrder to fail closed when os.OpenRoot fails")
	}
	if mb.status == "" || s.message == "" {
		t.Fatalf("expected UI status/message on OpenRoot failure, status=%q message=%q", mb.status, s.message)
	}
	data, err := os.ReadFile(notADir)
	if err != nil || string(data) != "blocker" {
		t.Fatalf("non-directory root file was unexpectedly altered: err=%v data=%q", err, data)
	}

	// Missing directory must also fail closed and surface error to UI.
	mb.status = ""
	s.message = ""
	s.session.Root = filepath.Join(t.TempDir(), "does-not-exist")
	if err := mb.saveOrder(s); err == nil {
		t.Fatal("expected saveOrder to fail closed for missing workspace root")
	}
	if mb.status == "" || s.message == "" {
		t.Fatalf("expected UI status/message on missing root failure, status=%q message=%q", mb.status, s.message)
	}
}

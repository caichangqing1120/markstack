package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/text"

	"markstack/internal/i18n"
	"markstack/internal/publication"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

// waitForDirectExport deterministically drains any in-flight direct export job
// and its UI completion callback in headless tests.
func waitForDirectExport(t *testing.T, state *model, driver *app.Driver) {
	t.Helper()
	job := directExports.active(state)
	if job == nil {
		if driver != nil {
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
		} else {
			state.drainUIQueue()
		}
		return
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		select {
		case <-job.settledUI:
			if driver != nil {
				if err := driver.Pump(); err != nil {
					t.Fatal(err)
				}
			}
			return
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for direct export job %d (message=%q)", job.id, state.message)
		}
		if driver != nil {
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
		} else {
			state.drainUIQueue()
		}
		select {
		case <-job.settledUI:
			if driver != nil {
				if err := driver.Pump(); err != nil {
					t.Fatal(err)
				}
			}
			return
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// H13: Controllable blocking export renderer verifies UI stays responsive during
// background rendering and the worker never accesses *model or *Document.
func TestH13AsyncExportKeepsUIResponsiveWhileRenderBlocks(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Snapshot Title\n\nInitial body.\n")
	if err := driver.Resize(1024, 700); err != nil {
		t.Fatal(err)
	}

	enteredRender := make(chan struct{})
	releaseRender := make(chan struct{})
	target := filepath.Join(t.TempDir(), "blocked.html")
	var successCount atomic.Int32

	runDocumentExport(state, func(app.SaveFileOptions) (string, error) {
		return target, nil
	}, documentExportSpec{
		allowRichHTML:  true,
		toastRenderErr: true,
		dialogTitle:    "Export HTML",
		defaultExt:     "html",
		nameSuffix:     ".html",
		successPrefix:  "Exported: ",
		toastZH:        "ok",
		toastEN:        "ok",
		snapshot: fixedExportRenderer(func(ctx context.Context, req publication.DirectExport, source []byte, _ func(string) ([]byte, error)) ([]byte, string, error) {
			close(enteredRender)
			select {
			case <-releaseRender:
			case <-ctx.Done():
				return nil, "", ctx.Err()
			}
			return []byte("<!doctype html><html><body>" + string(source) + "</body></html>"), "", nil
		}),
		write: workspace.WriteExportHTMLContext,
		onSuccess: func() {
			successCount.Add(1)
		},
	})

	select {
	case <-enteredRender:
	case <-time.After(3 * time.Second):
		t.Fatal("background export worker did not start")
	}

	// While render is blocked, UI must continue pumping frames and accepting edits.
	for range 4 {
		if err := driver.Pump(); err != nil {
			t.Fatalf("UI pump blocked during export: %v", err)
		}
	}
	state.session.Current().Replace("# Edited While Exporting\n")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// Concurrent second export in the same window must be refused without opening picker.
	secondPickerCalled := false
	runDocumentExport(state, func(app.SaveFileOptions) (string, error) {
		secondPickerCalled = true
		return filepath.Join(t.TempDir(), "second.html"), nil
	}, documentExportSpec{
		defaultExt: "html",
		snapshot: fixedExportRenderer(func(context.Context, publication.DirectExport, []byte, func(string) ([]byte, error)) ([]byte, string, error) {
			return nil, "", nil
		}),
		write: workspace.WriteExportHTMLContext,
	})
	if secondPickerCalled {
		t.Fatal("second concurrent export opened picker while first export was active")
	}

	close(releaseRender)
	waitForDirectExport(t, state, driver)

	if successCount.Load() != 1 {
		t.Fatalf("onSuccess called %d times, want 1", successCount.Load())
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(got, []byte("Snapshot Title")) || bytes.Contains(got, []byte("Edited While Exporting")) {
		t.Fatalf("export did not bind step-3 immutable snapshot: %q", got)
	}
}

// H14: Edits, tab switch, settings change, cancel before/after commit,
// dir-sync warning state, window close non-blocking exit, and Delivery.Post rejection.
func TestH14AsyncExportLifecycleCancelDirSyncCloseAndPostRejection(t *testing.T) {
	t.Run("snapshot isolation across tab switch and preference mutation", func(t *testing.T) {
		state, driver := testDriver(t)
		doc1 := state.session.Current()
		doc1.Replace("# Doc One Snapshot\n")
		state.preferences.ExportTheme = "reading"
		state.preferences.ReadingTheme = "amber"
		entered := make(chan struct{})
		release := make(chan struct{})
		target := filepath.Join(t.TempDir(), "doc1.html")

		runDocumentExport(state, func(app.SaveFileOptions) (string, error) { return target, nil }, documentExportSpec{
			defaultExt:    "html",
			successPrefix: "Exported: ",
			snapshot: func(s *model, _ *session.Document) publication.Renderer {
				theme := s.preferences.ReadingTheme
				return func(_ context.Context, _ publication.DirectExport, source []byte, _ func(string) ([]byte, error)) ([]byte, string, error) {
					close(entered)
					<-release
					return []byte("<!doctype html><!--" + theme + "-->" + string(source)), "", nil
				}
			},
			write: workspace.WriteExportHTMLContext,
		})
		<-entered
		// Mutate doc1, mutate preferences, and switch to a new tab while worker runs.
		doc1.Replace("# Doc One Mutated\n")
		state.preferences.ReadingTheme = "dark"
		state.newDocument()
		doc2 := state.session.Current()
		doc2.Replace("# Doc Two\n")
		close(release)
		waitForDirectExport(t, state, driver)

		got, err := os.ReadFile(target)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(got, []byte("<!--amber-->")) || !bytes.Contains(got, []byte("Doc One Snapshot")) {
			t.Fatalf("snapshot leaked live mutations: %q", got)
		}
		if state.session.Current() != doc2 || doc2.Text() != "# Doc Two\n" {
			t.Fatalf("export completion corrupted switched tab")
		}
	})

	t.Run("cancel before rename keeps original target and cleans temp", func(t *testing.T) {
		state, driver := testDriver(t)
		state.session.Current().Replace("# New\n")
		dir := t.TempDir()
		target := filepath.Join(dir, "keep.html")
		if err := os.WriteFile(target, []byte("KEEP"), 0o644); err != nil {
			t.Fatal(err)
		}
		entered := make(chan struct{})
		release := make(chan struct{})
		var successCount atomic.Int32

		runDocumentExport(state, func(app.SaveFileOptions) (string, error) { return target, nil }, documentExportSpec{
			defaultExt: "html",
			snapshot: fixedExportRenderer(func(_ context.Context, _ publication.DirectExport, _ []byte, _ func(string) ([]byte, error)) ([]byte, string, error) {
				close(entered)
				<-release
				return []byte("<!doctype html>NEW"), "", nil
			}),
			write:     workspace.WriteExportHTMLContext,
			onSuccess: func() { successCount.Add(1) },
		})
		<-entered
		job := directExports.active(state)
		job.cancel()
		close(release)
		waitForDirectExport(t, state, driver)

		if successCount.Load() != 0 {
			t.Fatalf("canceled export incremented success count: %d", successCount.Load())
		}
		if got, err := os.ReadFile(target); err != nil || string(got) != "KEEP" {
			t.Fatalf("canceled export altered target: %q err=%v", got, err)
		}
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".markstack-") {
				t.Fatalf("leftover temp file %s", e.Name())
			}
		}
	})

	t.Run("dir sync failure after rename reports committed warning", func(t *testing.T) {
		state, driver := testDriver(t)
		state.session.Current().Replace("# Committed\n")
		target := filepath.Join(t.TempDir(), "warn.html")
		var successCount atomic.Int32

		runDocumentExport(state, func(app.SaveFileOptions) (string, error) { return target, nil }, documentExportSpec{
			defaultExt: "html",
			snapshot: fixedExportRenderer(func(_ context.Context, _ publication.DirectExport, _ []byte, _ func(string) ([]byte, error)) ([]byte, string, error) {
				return []byte("<!doctype html><h1>Committed</h1>"), "", nil
			}),
			write: func(ctx context.Context, path string, data []byte) workspace.ExportWriteResult {
				return workspace.WriteExportRegularAtomicContext(ctx, path, data, func(string) error {
					return errors.New("dir fsync EIO")
				})
			},
			onSuccess: func() { successCount.Add(1) },
		})
		waitForDirectExport(t, state, driver)

		got, err := os.ReadFile(target)
		if err != nil || !bytes.Contains(got, []byte("Committed")) {
			t.Fatalf("expected committed output on disk, got %q err=%v", got, err)
		}
		if successCount.Load() != 1 {
			t.Fatalf("committed dir-sync warning should count once, got %d", successCount.Load())
		}
		if !strings.Contains(state.message, "同步失败") && !strings.Contains(state.message, "sync failed") {
			t.Fatalf("expected dir sync warning message, got %q", state.message)
		}
	})

	t.Run("window close during export exits worker without deadlock or stale UI write", func(t *testing.T) {
		state, _ := testDriver(t)
		state.session.Current().Replace("# Closing\n")
		entered := make(chan struct{})
		release := make(chan struct{})
		target := filepath.Join(t.TempDir(), "closing.html")
		var successCount atomic.Int32

		runDocumentExport(state, func(app.SaveFileOptions) (string, error) { return target, nil }, documentExportSpec{
			defaultExt: "html",
			snapshot: fixedExportRenderer(func(_ context.Context, _ publication.DirectExport, _ []byte, _ func(string) ([]byte, error)) ([]byte, string, error) {
				close(entered)
				<-release
				return []byte("<!doctype html>"), "", nil
			}),
			write:     workspace.WriteExportHTMLContext,
			onSuccess: func() { successCount.Add(1) },
		})
		<-entered
		job := directExports.active(state)
		state.shutdownBackground()
		close(release)
		select {
		case <-job.workerDone:
		case <-time.After(3 * time.Second):
			t.Fatal("worker deadlocked after window close")
		}
		if successCount.Load() != 0 {
			t.Fatalf("closed window invoked onSuccess %d times", successCount.Load())
		}
	})

	t.Run("Delivery.Post returning false exits cleanly without claiming delivery", func(t *testing.T) {
		state, _ := testDriver(t)
		state.session.Current().Replace("# PostRejected\n")
		target := filepath.Join(t.TempDir(), "post-reject.html")
		var postCalled atomic.Int32
		var successCount atomic.Int32
		directExports.setDeliveryPostHook(state, func(func()) bool {
			postCalled.Add(1)
			return false
		})
		t.Cleanup(func() { directExports.setDeliveryPostHook(state, nil) })

		runDocumentExport(state, func(app.SaveFileOptions) (string, error) { return target, nil }, documentExportSpec{
			defaultExt: "html",
			snapshot: fixedExportRenderer(func(_ context.Context, _ publication.DirectExport, _ []byte, _ func(string) ([]byte, error)) ([]byte, string, error) {
				return []byte("<!doctype html>ok"), "", nil
			}),
			write:     workspace.WriteExportHTMLContext,
			onSuccess: func() { successCount.Add(1) },
		})
		job := directExports.active(state)
		if job != nil {
			select {
			case <-job.workerDone:
			case <-time.After(3 * time.Second):
				t.Fatal("worker blocked when Delivery.Post returned false")
			}
			select {
			case <-job.settledUI:
			case <-time.After(3 * time.Second):
				t.Fatal("settledUI was not released after Delivery.Post rejection")
			}
		}
		if postCalled.Load() != 1 {
			t.Fatalf("Delivery.Post called %d times, want 1", postCalled.Load())
		}
		if successCount.Load() != 0 {
			t.Fatalf("rejected Delivery.Post must not invoke UI onSuccess, got %d", successCount.Load())
		}
		if directExports.active(state) != nil {
			t.Fatal("active job leaked after Delivery.Post returned false")
		}
	})
}

// H15: Preflight gates never open picker; empty path / render error / os.SameFile template protection.
func TestH15AsyncExportPreflightEmptyPathAndTemplateSameFileProtection(t *testing.T) {
	t.Run("preflight drawer draft blocks before picker", func(t *testing.T) {
		state, driver := testDriver(t)
		state.session.Current().Replace("<div class=\"box\">hello</div>\n")
		state.revealSourceLocation(0, 10, "raw html")
		state.sourceLocation.editor.Insert("<!-- draft -->")
		pickerCalled := false
		state.exportHTMLWithPicker(func(app.SaveFileOptions) (string, error) {
			pickerCalled = true
			return filepath.Join(t.TempDir(), "should-not-write.html"), nil
		})
		if pickerCalled {
			t.Fatal("export opened picker while ordinary source drawer had unapplied draft")
		}
		if state.focusRequest != blockDrawerInputID {
			t.Fatalf("expected focusRequest=blockDrawerInputID, got %v", state.focusRequest)
		}
		waitForDirectExport(t, state, driver)
	})

	t.Run("empty path rejected cleanly", func(t *testing.T) {
		state, driver := testDriver(t)
		state.session.Current().Replace("# Body\n")
		state.exportHTMLWithPicker(func(app.SaveFileOptions) (string, error) {
			return "   ", nil
		})
		waitForDirectExport(t, state, driver)
		if state.message == "" {
			t.Fatal("empty export path produced no error message")
		}
	})

	t.Run("render failure leaves existing target intact", func(t *testing.T) {
		state, driver := testDriver(t)
		state.session.Current().Replace("# Body\n")
		target := filepath.Join(t.TempDir(), "existing.html")
		if err := os.WriteFile(target, []byte("PRIOR"), 0o644); err != nil {
			t.Fatal(err)
		}
		runDocumentExport(state, func(app.SaveFileOptions) (string, error) { return target, nil }, documentExportSpec{
			defaultExt:     "html",
			toastRenderErr: true,
			snapshot: fixedExportRenderer(func(context.Context, publication.DirectExport, []byte, func(string) ([]byte, error)) ([]byte, string, error) {
				return nil, "", errors.New("boom render failed")
			}),
			write: workspace.WriteExportHTMLContext,
		})
		waitForDirectExport(t, state, driver)
		if got, err := os.ReadFile(target); err != nil || string(got) != "PRIOR" {
			t.Fatalf("failed render modified existing target: %q err=%v", got, err)
		}
		if !strings.Contains(state.message, "boom render failed") {
			t.Fatalf("render failure message=%q", state.message)
		}
	})

	t.Run("template os.SameFile protection via hardlink", func(t *testing.T) {
		state, driver := testDriver(t)
		dir := t.TempDir()
		tpl := filepath.Join(dir, "custom.html")
		tplBytes := []byte("<html>{{content}}</html>")
		if err := os.WriteFile(tpl, tplBytes, 0o600); err != nil {
			t.Fatal(err)
		}
		alias := filepath.Join(dir, "alias.html")
		if err := os.Link(tpl, alias); err != nil {
			t.Skipf("hardlink unsupported: %v", err)
		}
		state.preferences.ExportTemplates = &session.ExportLibrary{
			HTML: session.TemplateSet{Active: "custom", Items: []session.ExportTemplate{{Name: "custom", File: tpl}}},
		}
		state.session.Current().Replace("# Body\n")
		state.exportHTMLWithPicker(func(app.SaveFileOptions) (string, error) {
			return alias, nil
		})
		waitForDirectExport(t, state, driver)
		if got, err := os.ReadFile(tpl); err != nil || !bytes.Equal(got, tplBytes) {
			t.Fatalf("template file was overwritten through hardlink alias: %q err=%v", got, err)
		}
	})

	t.Run("IME composing blocks before picker", func(t *testing.T) {
		state, driver := testDriver(t)
		state.session.Current().Replace("# Body\n")
		state.session.Current().Editor.SetMarkedText("ni", text.Range{Start: 2, End: 2})
		pickerCalled := false
		state.exportPNGWithPicker(func(app.SaveFileOptions) (string, error) {
			pickerCalled = true
			return filepath.Join(t.TempDir(), "out.png"), nil
		})
		waitForDirectExport(t, state, driver)
		if pickerCalled {
			t.Fatal("export opened picker while IME composing")
		}
	})
}

// H16: All 5 direct export formats (HTML, PDF, DOCX, PNG, Share Card) run through
// the shared 6-step async lifecycle cleanly.
func TestH16AllDirectExportFormatsUseAsyncLifecycle(t *testing.T) {
	requirePDFFont(t)
	state, driver := testDriver(t)
	state.session.Current().Replace("# 全格式异步导出\n\n中英混排正文内容。\n")
	dir := t.TempDir()

	cases := []struct {
		name   string
		ext    string
		prefix []byte
		run    func(func(app.SaveFileOptions) (string, error))
	}{
		{"html", ".html", []byte("<!doctype html>"), state.exportHTMLWithPicker},
		{"pdf", ".pdf", []byte("%PDF-"), state.exportPDFWithPicker},
		{"docx", ".docx", []byte("PK\x03\x04"), state.exportDOCXWithPicker},
		{"png", ".png", []byte{0x89, 'P', 'N', 'G'}, state.exportPNGWithPicker},
		{"share-card", "-card.png", []byte{0x89, 'P', 'N', 'G'}, state.exportShareCardWithPicker},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			target := filepath.Join(dir, "out-"+tc.name+tc.ext)
			tc.run(func(app.SaveFileOptions) (string, error) {
				return target, nil
			})
			waitForDirectExport(t, state, driver)
			data, err := os.ReadFile(target)
			if err != nil || !bytes.HasPrefix(data, tc.prefix) {
				t.Fatalf("%s export invalid: len=%d err=%v msg=%q", tc.name, len(data), err, state.message)
			}
		})
	}

	// Verify five-locale snapshot preservation (zh-TW / ja / ko do not degrade to zh-CN/en).
	for _, loc := range []i18n.Locale{"zh-TW", "ja", "ko"} {
		req := publication.DirectExport{Locale: loc}
		got := req.Local("已取消导出", "Export canceled")
		want := i18n.Legacy(loc, "已取消导出", "Export canceled")
		if got != want || got == "已取消导出" || got == "Export canceled" {
			t.Fatalf("locale %s degraded: got %q, want %q", loc, got, want)
		}
	}
}

func fixedExportRenderer(render publication.Renderer) func(*model, *session.Document) publication.Renderer {
	return func(*model, *session.Document) publication.Renderer { return render }
}

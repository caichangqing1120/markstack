package editorhost

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLocalWorkspacePreservesBOMAndCRLFOnUntouchedSave(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "draft.md")
	original := append([]byte{0xef, 0xbb, 0xbf}, []byte("# 标题\r\n")...)
	if err := os.WriteFile(path, original, 0o644); err != nil {
		t.Fatal(err)
	}

	document, err := (LocalWorkspace{}).Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if document.Dirty() {
		t.Fatal("fresh document is dirty")
	}
	if err := document.Save(); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(original) {
		t.Fatalf("save changed untouched bytes: got %x want %x", got, original)
	}
}

func TestDocumentRejectsExternalChangeBeforeSave(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "draft.md")
	if err := os.WriteFile(path, []byte("原文\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	document, err := (LocalWorkspace{}).Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := document.SetText("新的内容\r\n"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("外部修改\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := document.Save(); !errors.Is(err, ErrConflict) {
		t.Fatalf("Save error = %v, want ErrConflict", err)
	}
	got, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(got) != "外部修改\r\n" {
		t.Fatalf("external file was overwritten: %q", got)
	}
}

func TestCloseRejectsDirtyAndIsIdempotentAfterCleanClose(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "draft.md")
	if err := os.WriteFile(path, []byte("初稿\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	document, err := (LocalWorkspace{}).Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := document.SetText("未保存\n"); err != nil {
		t.Fatal(err)
	}
	if err := document.Close(); !errors.Is(err, ErrDirty) {
		t.Fatalf("Close error = %v, want ErrDirty", err)
	}
	if err := document.Save(); err != nil {
		t.Fatal(err)
	}
	if err := document.Close(); err != nil {
		t.Fatal(err)
	}
	if err := document.Close(); err != nil {
		t.Fatalf("second Close error = %v", err)
	}
	if _, err := document.Text(); !errors.Is(err, ErrClosed) {
		t.Fatalf("Text error = %v, want ErrClosed", err)
	}
}

func TestLocalWorkspaceListsMarkdownFilesOnly(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{"a.md": "# A\n", "b.MD": "# B\n", "c.txt": "c\n", "folder": ""} {
		path := filepath.Join(dir, name)
		if name == "folder" {
			if err := os.Mkdir(path, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := (LocalWorkspace{}).List(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("entries = %+v, want two Markdown files", entries)
	}
}

func TestHostUsesWorkspaceAndFrameCallback(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "note.md")
	if err := os.WriteFile(path, []byte("# note\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	frames := 0
	host := NewLocalHost(func() { frames++ })
	if _, err := host.Open(path); err != nil {
		t.Fatal(err)
	}
	if _, err := host.List(dir); err != nil {
		t.Fatal(err)
	}
	host.Invalidate()
	if frames != 1 {
		t.Fatalf("frame callbacks = %d, want 1", frames)
	}
}

func TestSetTextRejectsInvalidUTF8AndNUL(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "draft.md")
	if err := os.WriteFile(path, []byte("ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	document, err := (LocalWorkspace{}).Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := document.SetText(string([]byte{0xff})); err == nil {
		t.Fatal("invalid UTF-8 was accepted")
	}
	if err := document.SetText("contains\x00nul"); err == nil {
		t.Fatal("NUL byte was accepted")
	}
}

func TestApplyEditRequiresRuneBoundaries(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "draft.md")
	if err := os.WriteFile(path, []byte("中文 draft\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	document, err := (LocalWorkspace{}).Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := document.ApplyEdit(0, len("中文"), "MarkStack"); err != nil {
		t.Fatal(err)
	}
	text, err := document.Text()
	if err != nil {
		t.Fatal(err)
	}
	if text != "MarkStack draft\n" {
		t.Fatalf("edited text = %q", text)
	}
	misaligned, err := (LocalWorkspace{}).Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := misaligned.ApplyEdit(1, 2, "x"); !errors.Is(err, ErrInvalidRange) {
		t.Fatalf("misaligned edit error = %v, want ErrInvalidRange", err)
	}
}

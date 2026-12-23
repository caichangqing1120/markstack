package editorhost

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestEditorLifecycleAndInvalidation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "draft.md")
	if err := os.WriteFile(path, []byte("初稿\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	frames := 0
	editor, err := OpenEditor(NewLocalHost(func() { frames++ }), path)
	if err != nil {
		t.Fatal(err)
	}
	if editor.Mode() != ModeRendered {
		t.Fatalf("initial mode = %v, want rendered", editor.Mode())
	}
	if err := editor.Resize(Size{Width: 800, Height: 600}); err != nil {
		t.Fatal(err)
	}
	if editor.Size() != (Size{Width: 800, Height: 600}) {
		t.Fatalf("size = %+v", editor.Size())
	}
	if err := editor.SetMode(ModeSource); err != nil {
		t.Fatal(err)
	}
	if err := editor.ApplyEdit(0, len("初稿"), "新稿"); err != nil {
		t.Fatal(err)
	}
	if err := editor.Save(); err != nil {
		t.Fatal(err)
	}
	if err := editor.Close(); err != nil {
		t.Fatal(err)
	}
	if frames != 5 {
		t.Fatalf("invalidations = %d, want resize, mode, edit, save, close", frames)
	}
	if err := editor.SetMode(ModeRendered); !errors.Is(err, ErrEditorClosed) {
		t.Fatalf("SetMode after close = %v, want ErrEditorClosed", err)
	}
}

func TestEditorCloseProtectsDirtyDocument(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "draft.md")
	if err := os.WriteFile(path, []byte("初稿\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	editor, err := OpenEditor(NewLocalHost(nil), path)
	if err != nil {
		t.Fatal(err)
	}
	if err := editor.ApplyEdit(0, len("初稿"), "未保存"); err != nil {
		t.Fatal(err)
	}
	if err := editor.Close(); !errors.Is(err, ErrDirty) {
		t.Fatalf("Close = %v, want ErrDirty", err)
	}
	if err := editor.Save(); err != nil {
		t.Fatal(err)
	}
	if err := editor.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestEditorRejectsInvalidResizeAndMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "draft.md")
	if err := os.WriteFile(path, []byte("draft\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	editor, err := OpenEditor(NewLocalHost(nil), path)
	if err != nil {
		t.Fatal(err)
	}
	if err := editor.Resize(Size{}); !errors.Is(err, ErrInvalidSize) {
		t.Fatalf("Resize = %v, want ErrInvalidSize", err)
	}
	if err := editor.SetMode(Mode(99)); err == nil {
		t.Fatal("unknown mode was accepted")
	}
}

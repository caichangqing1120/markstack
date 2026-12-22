package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"

	"markstack/internal/session"
)

func TestDocumentSavePickerRejectsObsoleteTargets(t *testing.T) {
	for _, action := range []string{"switch", "edit", "replace-editor", "pending-edit"} {
		t.Run(action, func(t *testing.T) {
			s, _ := testDriver(t)
			original := s.session.Current()
			original.Replace("first draft")
			output := filepath.Join(t.TempDir(), "first.md")
			pick := func(app.SaveFileOptions) (string, error) {
				switch action {
				case "switch":
					s.session.NewDocument().Replace("unrelated draft")
				case "replace-editor":
					original.ResetCleanContent("another.md", "reloaded")
					original.Replace("reloaded draft")
				default:
					original.Replace("changed during save")
				}
				return output, nil
			}
			if action == "pending-edit" {
				if s.session.RequestClose(s.session.Active) || s.session.Pending() == nil {
					t.Fatal("expected pending confirmation")
				}
				s.resolveWithSavePicker(session.Save, pick)
				if s.session.Pending() == nil {
					t.Error("a changed draft was silently closed")
				}
			} else {
				s.saveActiveWithPicker(true, pick)
			}
			if content, err := os.ReadFile(output); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("obsolete destination received %q, err=%v", content, err)
			}
			if !original.Dirty() || !s.session.Current().Dirty() {
				t.Fatal("draft incorrectly marked clean")
			}
			if s.message != s.local("待保存文档已变化，请重新确认", "The document changed. Confirm again before saving.") {
				t.Fatalf("missing retry guidance: %q", s.message)
			}
		})
	}
}

func TestDocumentSavePickerAcceptsCaretMovement(t *testing.T) {
	s, _ := testDriver(t)
	doc := s.session.Current()
	doc.Replace("中文 draft")
	output := filepath.Join(t.TempDir(), "draft.md")
	s.saveActiveWithPicker(true, func(app.SaveFileOptions) (string, error) { doc.Editor.MoveTo(1, false); return output, nil })
	if data, err := os.ReadFile(output); err != nil || string(data) != "中文 draft" || doc.Dirty() {
		t.Fatalf("valid save rejected %q %v", data, err)
	}
}

func TestSaveAsEmptyPickerResultNeverWritesOriginal(t *testing.T) {
	s, _ := testDriver(t)
	path := filepath.Join(t.TempDir(), "original.md")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if !s.openFile(path) {
		t.Fatal("open failed")
	}
	doc := s.session.Current()
	doc.Replace("unsaved revision")
	s.saveActiveWithPicker(true, func(app.SaveFileOptions) (string, error) { return "", nil })
	if data, err := os.ReadFile(path); err != nil || string(data) != "original" || !doc.Dirty() {
		t.Fatalf("empty destination changed original %q or draft, err=%v", data, err)
	}
}

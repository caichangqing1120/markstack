package session

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReferenceReadUsesOpenBufferOrBoundedWorkspace(t *testing.T) {
	s := New()
	root := t.TempDir()
	path := filepath.Join(root, "answer.md")
	if err := os.WriteFile(path, []byte("disk"), 0600); err != nil {
		t.Fatal(err)
	}
	cur := s.Current()
	r, err := s.ReadReference(path, root)
	if err != nil || r.Source != "disk" || s.Current() != cur || len(s.Tabs) != 1 || r.Document != nil {
		t.Fatalf("passive read: %v %#v", err, r)
	}
	if _, err = s.ReadReference(path, t.TempDir()); err == nil {
		t.Fatal("unconfined reference")
	}
	doc, err := s.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	doc.Replace("draft")
	s.Active = 0
	r, err = s.ReadReference(path, root)
	if err != nil || r.Document != doc || r.Source != "draft" || s.Current() != cur {
		t.Fatalf("open buffer: %v %#v", err, r)
	}
	if _, err = s.ReadReference(path, t.TempDir()); err == nil {
		t.Fatal("existing tab bypassed explicit root")
	}
	s.Tabs = s.Tabs[:1]
	if r.Refresh(s) {
		t.Fatal("discarded draft retained")
	}
}

func TestReferenceNeverFollowsUntrustedLink(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(t.TempDir(), "private.md")
	if err := os.WriteFile(other, []byte("no"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "alias.md")
	if err := os.Symlink(other, link); err != nil {
		t.Skip(err)
	}
	if _, err := New().ReadReference(link, dir); err == nil {
		t.Fatal("link read outside workspace")
	}
}

func TestReferenceActivationRejectsStaleAndReadOnly(t *testing.T) {
	s := New()
	a := s.Current()
	dir := t.TempDir()
	path := filepath.Join(dir, "answer.md")
	if err := os.WriteFile(path, []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	note, err := s.ReadReference(path, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("second"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = s.ActivateReference(note); err == nil || s.Current() != a || len(s.Tabs) != 1 {
		t.Fatal("stale reference stole focus")
	}
	note, err = s.ReadReference(path, dir)
	if err != nil || s.ActivateReference(note) != nil || s.Current().Text() != "second" || len(s.Tabs) != 2 {
		t.Fatal("activate fresh document")
	}
	s.Active = 0
	if err = s.ActivateReference(note); err != nil || len(s.Tabs) != 2 {
		t.Fatal("opened a duplicate editor")
	}
}

package session

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestTreeHistoryBoundedAndIndependentOfSession(t *testing.T) {
	base := t.TempDir()
	store := SessionStore{Path: filepath.Join(base, "private", "session.json")}
	h := store.OpenTreeHistory()
	t.Cleanup(func() { h.Close() })
	root := filepath.Join(base, "books")
	sub := filepath.Join(root, "一", "二")
	input := map[string]bool{sub: true, root: true, filepath.Join(base, "bookshelf"): true, filepath.Join(root, "off"): false}
	h.Remember(root, input)
	delete(input, sub)
	got := h.Expanded(root)
	if len(got) != 1 || !got[sub] {
		t.Fatalf("unexpected expansion snapshot: %v", got)
	}
	delete(got, sub)
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(store.Path); !os.IsNotExist(err) {
		t.Fatalf("tree preferences should leave the document manifest untouched: %v", err)
	}
	next := store.OpenTreeHistory()
	t.Cleanup(func() { next.Close() })
	if !next.Expanded(root)[sub] {
		t.Fatal("a mutable map escaped into the snapshot")
	}
	for i := range maxRecentPaths {
		r := filepath.Join(base, fmt.Sprint(i))
		next.Remember(r, map[string]bool{filepath.Join(r, "one"): true})
	}
	if len(next.Expanded(root)) != 0 {
		t.Fatal("oldest entry not evicted")
	}
	last := filepath.Join(base, fmt.Sprint(maxRecentPaths-1))
	many := make(map[string]bool)
	for i := range maxTreePaths + 1 {
		many[filepath.Join(last, fmt.Sprint(i))] = true
	}
	next.Remember(last, many)
	if n := len(next.Expanded(last)); n != maxTreePaths {
		t.Fatalf("remembered %d paths", n)
	}
	next.Remember(last, nil)
	if len(next.Expanded(last)) != 0 {
		t.Fatal("collapsing the last folder must remove the old record")
	}
}

func TestTreeHistoryRejectsUnsafeAndCorruptRecords(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "workspace")
	store := SessionStore{Path: filepath.Join(base, "private", "session.json")}
	manifest := SessionManifest{Version: 2, Root: root}
	if err := store.Save(manifest); err != nil {
		t.Fatal(err)
	}
	record, err := json.Marshal([]treeExpansion{{Root: root, Expanded: []string{
		"ok", "..", ".", "", "../bad", "bad/../path", filepath.Join(base, "outside"), "bad\x00",
	}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name string
		data []byte
		want []string
	}{
		{"invalid paths", record, []string{"ok"}},
		{"broken", []byte("{"), nil},
		{"oversized", []byte(strings.Repeat(" ", maxTreeHistoryBytes+1)), nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := os.WriteFile(store.Path+treeHistorySuffix, tt.data, 0600); err != nil {
				t.Fatal(err)
			}
			h := store.OpenTreeHistory()
			defer h.Close()
			var got []string
			for path := range h.Expanded(root) {
				got = append(got, filepath.Base(path))
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("restored %q, want %q", got, tt.want)
			}
			if m, err := store.Load(); err != nil || m.Root != root {
				t.Fatalf("lost the document session: %+v %v", m, err)
			}
		})
	}
}

func TestTreeHistoryTracksRenamedAndRemovedWorkspaces(t *testing.T) {
	root := t.TempDir()
	old, renamed := filepath.Join(root, "old"), filepath.Join(root, "new")
	nested := filepath.Join(old, "notes")
	h := &TreeHistory{}
	h.Remember(root, map[string]bool{old: true, nested: true})
	h.Remember(old, map[string]bool{nested: true})
	h.RewritePaths(old, renamed)
	want := filepath.Join(renamed, "notes")
	if !h.Expanded(root)[renamed] || !h.Expanded(root)[want] || !h.Expanded(renamed)[want] || len(h.Expanded(old)) != 0 {
		t.Fatal("rename lost expanded descendants or left an old workspace record")
	}
	h.RewritePaths(renamed, "")
	if len(h.Expanded(root)) != 0 || len(h.Expanded(renamed)) != 0 {
		t.Fatal("removal left stale records")
	}
}

func TestTreeHistoryPersistsRapidChangesAndClear(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "work")
	store := SessionStore{Path: filepath.Join(base, "private", "session.json")}
	h := store.OpenTreeHistory()
	defer h.Close()
	for i := range 80 {
		h.Remember(root, map[string]bool{filepath.Join(root, fmt.Sprint(i)): true})
	}
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	restored := store.OpenTreeHistory()
	defer restored.Close()
	if got := restored.Expanded(root); len(got) != 1 || !got[filepath.Join(root, "79")] {
		t.Fatalf("last rapid toggle not persisted: %v", got)
	}
	restored.Clear()
	if err := restored.Close(); err != nil {
		t.Fatal(err)
	}
	empty := store.OpenTreeHistory()
	defer empty.Close()
	if got := empty.Expanded(root); len(got) != 0 {
		t.Fatalf("cleared history recovered on restart: %v", got)
	}
}

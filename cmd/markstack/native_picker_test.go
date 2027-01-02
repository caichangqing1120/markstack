package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"
)

func TestPickerPrefersDocumentAndOpensBatch(t *testing.T) {
	s, d := testDriver(t)
	t.Cleanup(s.shutdownBackground)
	root := t.TempDir()
	sub := filepath.Join(root, "文稿")
	if err := os.Mkdir(sub, 0755); err != nil {
		t.Fatal(err)
	}
	s.session.Root = root
	files := []string{filepath.Join(sub, "第一篇.md"), filepath.Join(sub, "第二篇.md")}
	for _, name := range files {
		if err := os.WriteFile(name, []byte("# Title\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.QueueOpenFiles(files, nil); err != nil {
		t.Fatal(err)
	}
	s.openFiles()
	opts, ok := d.LastOpenFilesRequest()
	if !ok || !opts.AllowMultiple || opts.InitialDirectory != root {
		t.Fatalf("workspace options %+v", opts)
	}
	for _, p := range files {
		found := false
		for _, doc := range s.session.Tabs {
			if doc.Path == p {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing %q after batch open", p)
		}
	}
	doc := s.session.Current()
	if err := d.QueueOpenFiles(nil, app.ErrCanceled); err != nil {
		t.Fatal(err)
	}
	s.openFiles()
	if opts, ok := d.LastOpenFilesRequest(); !ok || opts.InitialDirectory != sub || s.session.Current() != doc {
		t.Fatalf("document options %+v", opts)
	}
}

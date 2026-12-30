package main

import (
	"markstack/internal/editorhost"
	"strings"
	"testing"
)

func TestMarkStackChecksTheActualPatch(t *testing.T) {
	b := editorhost.Buffer{Source: "\ufeff# 记录\r\n\r\n😀中文\r\n", LineEnding: "crlf"}
	e, err := b.Change(editorhost.Change{Index: 1, Text: "😀新文"})
	if err != nil {
		t.Fatal(err)
	}
	if err = checkPatch(b, e); err != nil {
		t.Fatal(err)
	}
	e.Next += "other"
	if err = checkPatch(b, e); err == nil {
		t.Fatal("allowed mismatch between source patch and preview")
	}
}
func TestTabTitleBoundedAndUnique(t *testing.T) {
	d := summary{Path: strings.Repeat("文", 90) + "/README.md", ID: "document:42"}
	title := caption(d)
	if len(title) > 256 || !strings.Contains(title, "README.md") {
		t.Fatal(title)
	}
	d.Path = "docs/README.md"
	if title == caption(d) {
		t.Fatal("reused other README tab")
	}
	for _, path := range []string{"../a.md", "/abs.md", "foo\\a.md", "example.txt", "a\n.md", "", "a.mh", "junk/../a.md"} {
		d.Path = path
		if validDocument(d) {
			t.Errorf("accepted %q", path)
		}
	}
}

func TestWritingPatchThroughDocument(t *testing.T) {
	for _, nl := range []string{"\n", "\r\n"} {
		for _, src := range []string{"hello", "- hello", "> hello", "# hello"} {
			b := editorhost.Buffer{Source: "\ufeff" + src + nl + nl + "world\n"}
			for _, text := range []string{"hel\nlo", "hello\n"} {
				e, err := b.Change(editorhost.Change{Text: text})
				if err != nil {
					t.Fatalf("%q + %q: %v", src, text, err)
				}
				if err = checkPatch(b, e); err != nil {
					t.Fatalf("%q + %q => %q: %v", src, text, e.Next, err)
				}
			}
		}
	}
}

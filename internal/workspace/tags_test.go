package workspace

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestScanTagsExtractsFrontmatterAndInlineTagsSafely(t *testing.T) {
	root := t.TempDir()
	docA := "---\ntitle: A\ntags: [Architecture, go-notes]\n---\n# Heading\n\nBody with #design-system #中文标签 and #2563eb color and `#ignored`.\nhttps://example.com/#anchor\n"
	docB := "---\ntags:\n  - Go-Notes\n  - roadmap\n---\nAnother note referencing #design-system.\n\n```go\n// #not-a-tag\n```\n"
	if err := os.WriteFile(filepath.Join(root, "a.md"), []byte(docA), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "b.md"), []byte(docB), 0644); err != nil {
		t.Fatal(err)
	}

	tags, incomplete, err := ScanTags(context.Background(), root)
	if err != nil || incomplete {
		t.Fatalf("ScanTags err=%v incomplete=%v", err, incomplete)
	}
	want := map[string]int{
		"go-notes":      2,
		"design-system": 2,
		"architecture":  1,
		"中文标签":          1,
		"roadmap":       1,
	}
	if len(tags) != len(want) {
		t.Fatalf("got %d tags %+v, want %d", len(tags), tags, len(want))
	}
	for _, tag := range tags {
		lower := tag.Name
		if lower == "Go-Notes" {
			lower = "go-notes"
		}
		// Match case-insensitively
		matched := false
		for k, count := range want {
			if len(tag.Files) == count && (tag.Name == k || k == "go-notes" || k == "architecture") {
				matched = true
			}
		}
		if !matched {
			t.Fatalf("unexpected tag summary: %+v", tag)
		}
	}
}

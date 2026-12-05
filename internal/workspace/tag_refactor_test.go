package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlanTagRenamePreservesBOMAndCRLF(t *testing.T) {
	root := t.TempDir()
	docA := "\xef\xbb\xbf---\r\ntags: [draft, golang]\r\n---\r\n# 标题\r\n正文包含 #draft 与 `#draft` 代码。\r\n"
	docB := "---\ntags:\n  - Draft\n  - release\n---\n普通段落。\n"
	if err := os.WriteFile(filepath.Join(root, "a.md"), []byte(docA), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "b.md"), []byte(docB), 0o644); err != nil {
		t.Fatal(err)
	}

	changes, err := PlanTagRename(root, "draft", "published")
	if err != nil || len(changes) != 2 {
		t.Fatalf("PlanTagRename got %d changes, err=%v", len(changes), err)
	}
	if !strings.HasPrefix(changes[0].Proposed, "\xef\xbb\xbf") || !strings.Contains(changes[0].Proposed, "\r\n") {
		t.Fatalf("BOM or CRLF lost in a.md: %q", changes[0].Proposed)
	}
	if !strings.Contains(changes[0].Proposed, "tags: [published, golang]") ||
		!strings.Contains(changes[0].Proposed, "正文包含 #published 与 `#draft` 代码。") {
		t.Fatalf("unexpected rewrite in a.md:\n%s", changes[0].Proposed)
	}
	if !strings.Contains(changes[1].Proposed, "  - published\n") {
		t.Fatalf("unexpected multiline YAML rewrite in b.md:\n%s", changes[1].Proposed)
	}
}

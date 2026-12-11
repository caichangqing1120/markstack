package workspace

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuditVaultHealthAndRichHTMLPortability(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "index.md"), []byte("# Home\n\nValid [[guide]] and broken [[missing-note]] plus [bad](nope.md).\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "guide.md"), []byte("---\ntitle: Unclosed frontmatter\n\n# Guide\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "legacy.mh"), []byte("<h1>Legacy Note</h1><p>Rich <strong>HTML</strong> content.</p>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "assets", "orphan.png"), []byte("not-referenced"), 0o600); err != nil {
		t.Fatal(err)
	}

	report, err := AuditVaultHealth(context.Background(), root)
	if err != nil {
		t.Fatalf("AuditVaultHealth: %v", err)
	}
	if report.MarkdownFiles != 2 || report.RichHTMLFiles != 1 || report.BrokenLinks != 2 || report.OrphanImages != 1 || report.FrontmatterIssues != 1 {
		t.Fatalf("unexpected health report counts: %+v", report)
	}

	exported, err := ConvertWorkspaceRichHTMLToMarkdown(root)
	if err != nil || len(exported) != 1 || exported[0] != "legacy.md" {
		t.Fatalf("ConvertWorkspaceRichHTMLToMarkdown = %v, err=%v", exported, err)
	}
	mdBytes, err := os.ReadFile(filepath.Join(root, "legacy.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(mdBytes), "# Legacy Note") || !strings.Contains(string(mdBytes), "**HTML**") {
		t.Fatalf("unexpected converted Markdown:\n%s", string(mdBytes))
	}
}

func TestAuditVaultHealthRecognizesUnquotedSpaceImagesInRichHTML(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "my banner.webp"), []byte("webp-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "page.mh"), []byte(`<div style="background:url(my banner.webp)"><p>Hero</p></div>`), 0o600); err != nil {
		t.Fatal(err)
	}
	report, err := AuditVaultHealth(context.Background(), root)
	if err != nil {
		t.Fatalf("AuditVaultHealth: %v", err)
	}
	if report.OrphanImages != 0 {
		t.Fatalf("expected unquoted url(my banner.webp) not to be orphan, got OrphanImages=%d issues=%+v", report.OrphanImages, report.Issues)
	}
}

func TestRichHTMLConversionNeverOverwritesExportedMarkdown(t *testing.T) {
	root := t.TempDir()
	for _, path := range []string{"note.mh", "note.md", "note.exported.md"} {
		if err := os.WriteFile(filepath.Join(root, path), []byte("existing"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	_, err := ConvertWorkspaceRichHTMLToMarkdown(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"note.md", "note.exported.md"} {
		got, err := os.ReadFile(filepath.Join(root, path))
		if err != nil || string(got) != "existing" {
			t.Fatalf("%s overwritten: %q %v", path, got, err)
		}
	}
}

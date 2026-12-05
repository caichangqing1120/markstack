package workspace

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestParseAndResolveWikiLinks(t *testing.T) {
	src := []byte("# Notes\n\nIgnore `[[inline-code]]` and:\n```md\n[[fenced-code]]\n```\nSee [[architecture#overview|系统架构]] and ![[assets/hero.png|封面]].\n")
	spans := ParseWikiLinks(src)
	if len(spans) != 2 {
		t.Fatalf("expected 2 wikilink spans, got %d: %+v", len(spans), spans)
	}
	if spans[0].Embed || spans[0].Target != "architecture" || spans[0].Fragment != "overview" || spans[0].Alias != "系统架构" {
		t.Fatalf("unexpected first span: %+v", spans[0])
	}
	if !spans[1].Embed || spans[1].Target != "assets/hero.png" || spans[1].Alias != "封面" {
		t.Fatalf("unexpected second embed span: %+v", spans[1])
	}

	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	targetFile := filepath.Join(root, "notes", "architecture.md")
	if err := os.WriteFile(targetFile, []byte("# Architecture\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	refFile := filepath.Join(root, "index.md")
	if err := os.WriteFile(refFile, []byte("Read [[architecture#overview|架构]] for details.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	gotRel, ok := ResolveWikiLinkTarget(root, "index.md", "architecture")
	if !ok || gotRel != "notes/architecture.md" {
		t.Fatalf("ResolveWikiLinkTarget got (%q, %v), want notes/architecture.md", gotRel, ok)
	}

	links, inc, err := Backlinks(context.Background(), root, targetFile)
	if err != nil || inc || len(links) != 1 || links[0].Relative != "index.md" {
		t.Fatalf("expected Backlinks to include [[architecture]] from index.md, got links=%+v inc=%v err=%v", links, inc, err)
	}
}

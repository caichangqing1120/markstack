package main

import (
	"testing"

	"markstack/internal/markdownsyntax"
)

func TestSplitMarkdownSlidesRespectsFrontmatterAndCodeFences(t *testing.T) {
	src := "---\ntitle: Deck\n---\n\n# Slide 1\n\nIntro\n\n```yaml\n---\nkey: val\n---\n```\n\n---\n\n## Slide 2\n\nBody 2\n\n---\n\n## Slide 3\n\nDone\n"
	slides := markdownsyntax.SplitSlides(src)
	if len(slides) != 3 {
		t.Fatalf("expected 3 slides, got %d: %#v", len(slides), slides)
	}
	if slides[0] == "" || slides[1] == "" || slides[2] == "" {
		t.Fatalf("unexpected empty slide: %#v", slides)
	}
}

func TestSplitMarkdownSlidesFallsBackToHeadings(t *testing.T) {
	src := "# Opening\n\nHello\n\n## Architecture\n\nDiagram\n\n## Roadmap\n\nNext\n"
	slides := markdownsyntax.SplitSlides(src)
	if len(slides) != 3 {
		t.Fatalf("expected 3 heading slides, got %d: %#v", len(slides), slides)
	}
}

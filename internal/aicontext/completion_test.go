package aicontext

import "testing"

func TestCompletionAndAttachmentBoundaries(t *testing.T) {
	if got := CleanGhostSuggestion("前进  \r\n第二行"); got != "前进" {
		t.Fatalf("suggestion=%q", got)
	}
	input := "中文。English text."
	a, b := NextGhostSentence(input)
	if a+b != input || a == "" || b == "" {
		t.Fatalf("sentence split: %q %q", a, b)
	}
	if v := ExtractMarkdownSectionByHeading("# One\n\nA\n\n# Two\n\nB", "One"); v == "" {
		t.Fatal("missing heading selection")
	}
}

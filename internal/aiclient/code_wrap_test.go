package aiclient

import (
	"strings"
	"testing"
)

func joinWrappedLine(tokens []StyledToken) string {
	var b strings.Builder
	for _, t := range tokens {
		b.WriteString(t.Text)
	}
	return b.String()
}

func TestWrapStyledLinePrefersTokenBoundaries(t *testing.T) {
	measure := func(s string) float32 { return float32(len([]rune(s)) * 7) }
	tokens := []StyledToken{
		{Text: "http", Hex: "000000"},
		{Text: ".", Hex: "000000"},
		{Text: "HandleFunc", Hex: "8250DF"},
		{Text: "(\"/healthz\", ", Hex: "0A3069"},
		{Text: "func", Hex: "CF222E"},
		{Text: "(w http.ResponseWriter, _ *http.Request) {", Hex: "000000"},
	}

	// Width fits 36 chars (36*7 = 252px)
	wrapped := WrapStyledLine(tokens, 36*7, measure)
	if len(wrapped) < 2 {
		t.Fatalf("expected wrapped lines, got %d", len(wrapped))
	}
	for i, line := range wrapped {
		s := joinWrappedLine(line)
		if strings.HasSuffix(s, "ht") || strings.HasPrefix(s, "tp.") {
			t.Fatalf("line %d split identifier http mid-word: %q", i, s)
		}
		if measure(s) > 36*7 {
			t.Fatalf("line %d exceeded maxWidth: %q (%v)", i, s, measure(s))
		}
	}
	joined := ""
	for _, line := range wrapped {
		joined += joinWrappedLine(line)
	}
	if !strings.Contains(joined, "http.ResponseWriter") || !strings.Contains(joined, "http.Request") {
		t.Fatalf("wrapped output lost identifier text: %q", joined)
	}
}

func TestWrapStyledLineSplitsOverlongSingleIdentifier(t *testing.T) {
	measure := func(s string) float32 { return float32(len([]rune(s)) * 8) }
	tokens := []StyledToken{{Text: "supercalifragilisticexpialidocious", Hex: "0550AE"}}
	wrapped := WrapStyledLine(tokens, 10*8, measure)
	if len(wrapped) != 4 {
		t.Fatalf("expected 4 chunks for 34-char word at width 10, got %d", len(wrapped))
	}
	var rebuilt strings.Builder
	for _, line := range wrapped {
		rebuilt.WriteString(joinWrappedLine(line))
	}
	if rebuilt.String() != tokens[0].Text {
		t.Fatalf("rebuilt = %q, want %q", rebuilt.String(), tokens[0].Text)
	}
}

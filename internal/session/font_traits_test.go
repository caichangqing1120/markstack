package session

import (
	"testing"

	"markstack/internal/i18n"
)

func TestFontPickerTraitsAndRanking(t *testing.T) {
	p := Preferences{CodeFontFamily: "Removed"}
	installed := []string{"A Symbols", "B Display", "C Mono", "D CJK", "E CJK Mono", BundledCodeFamily}
	traits := FontTraits{
		"A Symbols":  {IsSymbol: true},
		"C Mono":     {IsMonospace: true},
		"D CJK":      {SupportsCJK: true},
		"E CJK Mono": {SupportsCJK: true, IsMonospace: true},
	}
	choices := p.FontChoicesWithTraits(FontCode, installed, "", traits)
	for i, want := range []string{"Removed", "", BundledCodeFamily, "C Mono", "E CJK Mono", "B Display", "D CJK", "A Symbols"} {
		if i >= len(choices) || choices[i].Family != want {
			t.Fatalf("code order at %d = %+v", i, choices)
		}
	}
	body := p.FontChoicesWithTraits(FontBody, installed, "", traits)
	if body[1].Family != "D CJK" || body[2].Family != "E CJK Mono" {
		t.Fatalf("body order = %+v", body)
	}
	if got := body[2].Description(FontBody, i18n.ZhCN); got != "中日韩 · 等宽" {
		t.Fatalf("mixed font description = %q", got)
	}
	if got := body[len(body)-1].Description(FontBody, i18n.English); got != "Symbols" {
		t.Fatalf("symbol font = %q", got)
	}
	if got := choices[0].Description(FontCode, i18n.English); got != "Not installed · system fallback" {
		t.Fatalf("missing font = %q", got)
	}
	if got := p.FontChoicesWithTraits(FontBody, installed, "C M", traits); len(got) != 1 || got[0].Family != "C Mono" {
		t.Fatalf("search=%+v", got)
	}
}

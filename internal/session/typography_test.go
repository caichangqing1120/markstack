package session

import "testing"

func TestTypographyMetricsAreWindowLocal(t *testing.T) {
	p := Preferences{ReadingSize: 16, SourceSize: 17, UITextSize: "large", ReadingTheme: "academic"}
	if p.UISize(13) != float32(13)*1.12 || p.BodyLineHeight(16) != 29 || p.CodeFontSize() != 15 || p.TabWidth() != 4 {
		t.Fatal("legacy fallback metrics changed")
	}
	next := p
	next.UIZoom = 17
	next.CodeTabSize = 2
	next.LineSpacing = "compact"
	next.CodeSize = 19
	if next.UISize(13) != 17 || next.BodyLineHeight(16) != float32(16)*1.45 || next.CodeFontSize() != 19 || next.TabWidth() != 2 || p.CodeFontSize() != 15 {
		t.Fatal("explicit settings must override defaults without affecting another window")
	}
}

func TestFontChoiceOrderKeepsMissingAndBundledFamilies(t *testing.T) {
	p := Preferences{CodeFontFamily: "absent"}
	choices := p.FontChoices(FontCode, []string{"Other", "JetBrains Mono", " other ", "Menlo"}, "")
	if len(choices) != 5 || choices[0].Family != "absent" || choices[0].Available || choices[1].Family != "" || choices[2].Family != "JetBrains Mono" || choices[3].Family != "Menlo" {
		t.Fatalf("choices %+v", choices)
	}
	if got := p.FontChoices(FontCode, []string{"Other", "Menlo"}, "MEN"); len(got) != 1 || got[0].Family != "Menlo" {
		t.Fatalf("search %+v", got)
	}
}

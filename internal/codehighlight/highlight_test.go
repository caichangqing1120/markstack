package codehighlight

import (
	"strings"
	"testing"
)

func TestHighlightLanguagesAndFallbacks(t *testing.T) {
	cases := []struct {
		name, lang, src, wantHex string
	}{
		{"go", "go", "package main\nfunc main() { return \"ok\" // note\n}", "CF222E"},
		{"javascript", "js", "const n = 42;\nfunction greet() { return 'hi'; }", "0550AE"},
		{"sql", "sqlite", "SELECT id FROM users WHERE active = 1;", "CF222E"},
		{"json", "json", `{"ok": true, "count": 3}`, "0550AE"},
		{"python", "python", "# comment\ndef run():\n    return 1", "6E7781"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spans := Highlight(tc.src, tc.lang)
			var rebuilt strings.Builder
			sawColor := false
			for _, sp := range spans {
				rebuilt.WriteString(sp.Text)
				if sp.Hex == tc.wantHex {
					sawColor = true
				}
			}
			if rebuilt.String() != tc.src {
				t.Fatalf("rebuilt mismatch:\ngot:  %q\nwant: %q", rebuilt.String(), tc.src)
			}
			if !sawColor {
				t.Fatalf("expected token color %s in %+v", tc.wantHex, spans)
			}
		})
	}

	// Unknown language preserves exact text as single unstyled span.
	unknown := Highlight("plain text\n", "unknown-custom-lang")
	if len(unknown) != 1 || unknown[0].Text != "plain text\n" || unknown[0].Hex != "" {
		t.Fatalf("unexpected unknown fallback: %+v", unknown)
	}

	// Over-budget source degrades cleanly without crashing.
	oversized := strings.Repeat("func a() {}\n", (maxHighlightBytes/12)+10)
	over := Highlight(oversized, "go")
	if len(over) != 1 || len(over[0].Text) != len(oversized) || over[0].Hex != "" {
		t.Fatalf("oversized source was not cleanly degraded: len=%d", len(over))
	}
}

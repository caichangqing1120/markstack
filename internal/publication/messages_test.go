package publication

import (
	"strings"
	"testing"

	"markstack/internal/i18n"
)

func TestLocalizedFindingText(t *testing.T) {
	for _, code := range []string{"zh-CN", "zh-TW", "en", "ja", "ko"} {
		loc, err := i18n.ParseLocale(code)
		if err != nil {
			t.Fatal(err)
		}
		issue := Issue{Kind: "wide-table", Page: 2, Line: 8}
		if issue.Title(loc) != i18n.Legacy(loc, "表格过宽", "Wide table") || issue.Location(loc) != "L8" || issue.Advice(loc) == "" {
			t.Fatalf("missing table finding in %s", code)
		}
		issue.Kind = "orphan-heading"
		if !strings.Contains(issue.Location(loc), "2") {
			t.Fatalf("page must take precedence in %s", code)
		}
	}
}

package command

import (
	"strings"
	"testing"

	"markstack/internal/i18n"
)

func TestSlashCatalogKeepsStableSlotsAndPreviewTemplates(t *testing.T) {
	order := SlashMatches("")
	if len(order) != SlashCount || SlashAt(order[0]).ID != "h1" || SlashAt(0).ID != "table" || SlashAt(1).ID != "code" {
		t.Fatal(order)
	}
	seen := map[string]bool{}
	for _, slot := range order {
		s := SlashAt(slot)
		if s.ID == "" || seen[s.ID] || s.Label == "" || s.EN == "" || s.Section.Title(i18n.Locale("en")) == "" {
			t.Fatal(slot, s)
		}
		seen[s.ID] = true
		if strings.HasPrefix(s.ID, "mermaid-") {
			body, ok := MermaidTemplate(s.ID, "\r\n")
			if !ok || !strings.Contains(SlashPreview(slot, i18n.Locale("en")), strings.ReplaceAll(body, "\r\n", "\n")) {
				t.Fatal(slot, s.ID)
			}
		}
	}
	if len(SlashMatches("流程图")) == 0 || len(SlashMatches("table")) == 0 || len(SlashMatches("DOESNOTMATCH")) != 0 {
		t.Fatal("matching")
	}
	if SlashPreview(-3, i18n.Locale("zh-CN")) != "" || SlashAt(SlashCount).ID != "" {
		t.Fatal("accepted bad index")
	}
}

package markdownsyntax

import "testing"

func TestParseFootnotesSkipsCodeAndAssignsNumbers(t *testing.T) {
	source := "Hello[^b] and `[^ignored]` plus[^a].\r\n\r\n```md\r\n[^code]: nope\r\n```\r\n\r\n[^a]: First def\r\n[^b]: Second def\r\n"
	refs, defs := ParseFootnotes(source)
	if len(refs) != 2 {
		t.Fatalf("got %d refs, want 2: %+v", len(refs), refs)
	}
	if refs[0].ID != "b" || refs[0].Number != 1 || refs[1].ID != "a" || refs[1].Number != 2 {
		t.Fatalf("unexpected refs order/numbers: %+v", refs)
	}
	if len(defs) != 2 || defs[0].ID != "a" || defs[0].Number != 2 || defs[1].ID != "b" || defs[1].Number != 1 {
		t.Fatalf("unexpected defs: %+v", defs)
	}
	if defs[0].Text != "First def" || defs[1].Text != "Second def" {
		t.Fatalf("unexpected def texts: %+v", defs)
	}
}

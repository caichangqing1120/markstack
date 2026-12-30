package liststyle

import (
	"strings"
	"testing"
)

func TestListRewriteMarkersOnly(t *testing.T) {
	for _, tc := range []struct {
		before, after string
		ordered       bool
		start         int
	}{
		{"9. **a**\r\n   1. c\r\n10. b\r\n\r\nTAIL", "10. **a**\r\n    1. c\r\n11. b\r\n\r\nTAIL", true, 10},
		{"- 甲\n  - 乙\n- 丙\n", "1. 甲\n   1. 乙\n2. 丙\n", true, 1},
		{"4) 甲\n   1. 乙\n5) 丙\n", "- 甲\n  - 乙\n- 丙\n", false, 1},
		{"5) A\n6) B\n", "1) A\n2) B\n", true, 1},
	} {
		idx := outline(tc.before)
		edits, err := idx.Rewrite(tc.before, 0, tc.ordered, tc.start)
		if err != nil {
			t.Fatal(err)
		}
		after := tc.before
		for i := len(edits) - 1; i >= 0; i-- {
			p := edits[i]
			after = after[:p.Start] + p.Text + after[p.End:]
		}
		if after != tc.after {
			t.Errorf("got %q want %q", after, tc.after)
		}
	}
}
func TestListRewriteProtectTaskAndInvalidTargets(t *testing.T) {
	for _, s := range []string{"- [x] finished\n", "- one\n  - [ ] task\n", "~~~\n- not a list\n~~~"} {
		idx := outline(s)
		if _, err := idx.Rewrite(s, 0, true, 1); err == nil {
			t.Errorf("accepted %q", strings.TrimSpace(s))
		}
	}
}

func TestListConversionCannotMergeNeighborGroups(t *testing.T) {
	for _, tc := range []struct {
		body    string
		group   int
		ordered bool
	}{
		{"- A\n\n1. B", 0, true},
		{"1. A\n\n- B", 1, true},
		{"1. A\n\n- B", 0, false},
		{"- A\n\n1. B\n\n* C", 1, false},
	} {
		idx := outline(tc.body)
		patches, err := idx.Rewrite(tc.body, tc.group, tc.ordered, 1)
		if err != nil {
			t.Fatal(err)
		}
		text := tc.body
		for i := len(patches) - 1; i >= 0; i-- {
			p := patches[i]
			text = text[:p.Start] + p.Text + text[p.End:]
		}
		if got := outline(text); len(got.Groups) != len(idx.Groups) {
			t.Errorf("conversion merged groups: %q -> %q", tc.body, text)
		}
	}
}

func TestListRewriteProtectsNonEditableDescendants(t *testing.T) {
	for _, body := range []string{"- A\n\n  > 引用\n", "- A\n\n  ~~~go\n  x:=1\n  ~~~\n", "- A\n  - B\n\n    > child\n"} {
		v := outline(body)
		if _, err := v.Rewrite(body, 0, true, 1); err == nil {
			t.Errorf("converted unverified subtree %q", body)
		}
	}
}

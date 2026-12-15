package markdownedit

import "testing"

func TestIndentOrderedItemRestartsNumbering(t *testing.T) {
	for _, tc := range []struct{ source, item, want string }{
		{"1. a\n2. b\n3. c\n4. d\n", "d", "1. a\n2. b\n3. c\n   1. d\n"},
		{"1) a\n2) b\r\n", "b", "1) a\n   1) b\r\n"},
		{"\ufeff9. 甲\r\n10. 乙\r\n    - 子项\r\n11. 丙\r\n", "乙", "\ufeff9. 甲\r\n   1. 乙\r\n      - 子项\r\n11. 丙\r\n"},
		{"9. a\n10. b\n       - child\n", "b", "9. a\n   1. b\n         - child\n"},
		{"- a\n- b\n", "b", "- a\n  - b\n"},
	} {
		source := []byte(tc.source)
		var patched string
		for _, block := range Parse(source) {
			if block.Visible == tc.item {
				patch, _, err := PatchListIndent(source, block, false)
				if err != nil {
					t.Fatalf("%q: %v", tc.source, err)
				}
				patched = string(source[:patch.Start]) + patch.Text + string(source[patch.End:])
			}
		}
		if patched != tc.want {
			t.Fatalf("indent %q in %q = %q, want %q", tc.item, tc.source, patched, tc.want)
		}
	}
}

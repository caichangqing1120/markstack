package markdownedit

import "testing"

func TestStyledQuoteAndListRemainEditable(t *testing.T) {
	for _, test := range []struct {
		name, source, visible string
		kind                  Kind
	}{
		{"quote bold", "> Alpha **beta**\n", "Alpha beta", Quote},
		{"quote link", "> Alpha [beta](https://example.com)\n", "Alpha beta", Quote},
		{"list italic", "- Alpha *beta*\n", "Alpha beta", ListItem},
		{"nested list", "- Parent\n  - Alpha **beta**\n", "Alpha beta", ListItem},
	} {
		t.Run(test.name, func(t *testing.T) {
			blocks := Parse([]byte(test.source))
			block := blocks[len(blocks)-1]
			if block.Kind != test.kind || block.Visible != test.visible || !block.Editable {
				t.Fatalf("parsed %+v, want editable %s %q", block, test.kind, test.visible)
			}
			if block.List != nil && test.name == "nested list" && (block.List.Depth != 1 || block.List.Parent < 0) {
				t.Fatalf("nested list structure changed: %+v", block.List)
			}
		})
	}
}

func TestFullyStyledQuoteAndListRemainReadOnly(t *testing.T) {
	for _, test := range []struct {
		name, source string
		kind         Kind
	}{
		{"formatted list", "- **same**\n- same\n", ListItem},
		{"code quote", "> `same`\n\nTail\n", Quote},
	} {
		t.Run(test.name, func(t *testing.T) {
			block := Parse([]byte(test.source))[0]
			if block.Kind != test.kind || block.Editable {
				t.Fatalf("fully styled block became editable: %+v", block)
			}
		})
	}
}

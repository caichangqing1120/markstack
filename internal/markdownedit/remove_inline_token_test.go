package markdownedit

import (
	"errors"
	"strings"
	"testing"
)

func TestRemoveWholeSimpleInlineTokenPreservesUntouchedBytes(t *testing.T) {
	for _, test := range []struct {
		name, source, want string
	}{
		{
			name:   "sole style in paragraph",
			source: "Alpha **beta** tail\n",
			want:   "Alpha  tail\n",
		},
		{
			name:   "BOM CRLF and adjacent link",
			source: "\xef\xbb\xbfAlpha __beta__ and [linked](https://example.com) tail\r\n",
			want:   "\xef\xbb\xbfAlpha  and [linked](https://example.com) tail\r\n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			source := []byte(test.source)
			block := findBlock(t, Parse(source), Paragraph)
			start := strings.Index(block.Visible, "beta")
			end := start + len("beta")
			visible := block.Visible[:start] + block.Visible[end:]
			for name, edit := range map[string]func() ([]byte, error){
				"Replace":          func() ([]byte, error) { return Replace(source, block, visible) },
				"ReplaceSelection": func() ([]byte, error) { return ReplaceSelection(source, block, start, end, "") },
			} {
				if next, err := edit(); err != nil || string(next) != test.want {
					t.Errorf("%s = %q, err=%v, want %q", name, next, err, test.want)
				}
			}
		})
	}
}

func TestRemoveWholeInlineTokenRejectsLink(t *testing.T) {
	source := []byte("Alpha [beta](https://example.com) tail\n")
	block := findBlock(t, Parse(source), Paragraph)
	start := strings.Index(block.Visible, "beta")
	if next, err := RemoveInlineToken(source, block, start, start+len("beta")); !errors.Is(err, ErrReadOnlyBlock) || next != nil {
		t.Fatalf("linked label deletion = %q, err=%v", next, err)
	}
}

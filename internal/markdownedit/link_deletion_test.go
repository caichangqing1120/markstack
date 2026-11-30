package markdownedit

import (
	"errors"
	"testing"
)

func TestMixedLinkCannotLoseItsEntireVisibleLabel(t *testing.T) {
	const source = "Alpha [beta](https://example.com) tail\n"
	block := Parse([]byte(source))[0]
	for _, visible := range []string{"Alpha  tail", "Alpha   tail"} {
		next, err := Replace([]byte(source), block, visible)
		if !errors.Is(err, ErrReadOnlyBlock) || next != nil {
			t.Fatalf("removing link label via %q returned %q, %v", visible, next, err)
		}
	}
	if next, err := Replace([]byte(source), block, "Alpha b tail"); err != nil || string(next) != "Alpha [b](https://example.com) tail\n" {
		t.Fatalf("partial label edit = %q, %v", next, err)
	}
}

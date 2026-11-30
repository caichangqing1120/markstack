package markdownedit

import (
	"errors"
	"strings"
	"testing"
)

func TestReviewRemoveInlineTokenKeepsNeighborFormatting(t *testing.T) {
	checked := 0
	for _, test := range []struct {
		prefix string
		suffix string
	}{
		{"*left* ", " *right*"},
		{"_left_ ", " _right_"},
		{"~~left~~ ", " ~~right~~"},
		{"`left` ", " `right`"},
		{"[left](https://example.com) ", " [right](https://example.com)"},
		{"*left*", "*right*"},
		{"_left_", "_right_"},
		{"`left`", "`right`"},
	} {
		source := []byte(test.prefix + "**beta**" + test.suffix + "\n")
		blocks := Parse(source)
		if len(blocks) != 1 || blocks[0].Kind != Paragraph || !blocks[0].Editable {
			continue
		}
		block := blocks[0]
		start := strings.Index(block.Visible, "beta")
		if start < 0 {
			continue
		}
		next, err := RemoveInlineToken(source, block, start, start+len("beta"))
		if err != nil {
			continue
		}
		checked++
		updated := Parse(next)
		if len(updated) != 1 {
			t.Fatalf("%q -> %q changed block count", source, next)
		}
		for _, word := range []string{"left", "right"} {
			beforeStart := strings.Index(block.Visible, word)
			afterStart := strings.Index(updated[0].Visible, word)
			if beforeStart < 0 || afterStart < 0 {
				t.Fatalf("%q -> %q lost %q", source, next, word)
			}
			before, beforeErr := CopyMarkdownRange(source, block, beforeStart, beforeStart+len(word))
			after, afterErr := CopyMarkdownRange(next, updated[0], afterStart, afterStart+len(word))
			if (beforeErr == nil) != (afterErr == nil) {
				t.Errorf("%q -> %q changed %q copy safety: %v -> %v", source, next, word, beforeErr, afterErr)
			}
			if beforeErr == nil && afterErr == nil && before != after {
				t.Errorf("%q -> %q changed %q Markdown: %q -> %q", source, next, word, before, after)
			}
		}
	}
	if checked < 5 {
		t.Fatalf("only %d safe deletions exercised", checked)
	}
}

func TestReviewRemoveInlineTokenRefusesNestedFormatting(t *testing.T) {
	for _, sourceText := range []string{
		"Alpha **_beta_** tail\n",
		"Alpha [**beta**](https://example.com) tail\n",
		"Alpha ~~**beta**~~ tail\n",
	} {
		source := []byte(sourceText)
		blocks := Parse(source)
		if len(blocks) != 1 || blocks[0].Kind != Paragraph {
			t.Fatalf("unexpected parse of %q: %+v", source, blocks)
		}
		start := strings.Index(blocks[0].Visible, "beta")
		if start < 0 {
			t.Fatalf("%q lost visible beta", source)
		}
		if next, err := RemoveInlineToken(source, blocks[0], start, start+len("beta")); !errors.Is(err, ErrReadOnlyBlock) || next != nil {
			t.Errorf("nested removal %q -> %q, err=%v", source, next, err)
		}
	}
}

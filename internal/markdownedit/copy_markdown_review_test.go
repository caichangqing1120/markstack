package markdownedit

import (
	"errors"
	"strings"
	"testing"
)

func TestCopyMarkdownRangePreservesInlineFormattingAndStructure(t *testing.T) {
	for _, scenario := range []struct {
		name, source, selected, want string
	}{
		{"whole bold", "Alpha **beta** tail\n", "beta", "**beta**"},
		{"whole link", "Alpha [beta](https://example.com) tail\n", "beta", "[beta](https://example.com)"},
		{"nested link", "Alpha **[beta](https://example.com)** tail\n", "beta", "**[beta](https://example.com)**"},
		{"BOM CRLF bold", "\xef\xbb\xbfAlpha **beta** tail\r\n\r\nKeep\r\n", "beta", "**beta**"},
		{"partial bold", "Alpha **beta** tail\n", "et", "**et**"},
		{"partial italic", "Alpha _beta_ tail\n", "et", "_et_"},
		{"partial link", "Alpha [beta](https://example.com) tail\n", "et", "[et](https://example.com)"},
		{"nested partial link", "Alpha **[beta](https://example.com)** tail\n", "et", "**[et](https://example.com)**"},
		{"whole heading", "## Heading\n", "Heading", "## Heading"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			source := []byte(scenario.source)
			blocks := Parse(source)
			var block Block
			for _, candidate := range blocks {
				if strings.Contains(candidate.Visible, scenario.selected) {
					block = candidate
					break
				}
			}
			start := strings.Index(block.Visible, scenario.selected)
			if start < 0 {
				t.Fatalf("selected text %q not found in visible %q", scenario.selected, block.Visible)
			}
			got, err := CopyMarkdownRange(source, block, start, start+len(scenario.selected))
			if err != nil || got != scenario.want {
				t.Fatalf("CopyMarkdownRange(%q) = %q, %v; want %q", scenario.selected, got, err, scenario.want)
			}
			if string(source) != scenario.source {
				t.Fatal("CopyMarkdownRange mutated its input")
			}
		})
	}
}

func TestCopyMarkdownRangePartialSelectionUsesActualAdjacentToken(t *testing.T) {
	for _, scenario := range []struct {
		name, source, visible, want string
	}{
		{"same label different destination", "First [beta](https://first.test) [beta](https://second.test) tail\n", "beta", "[et](https://second.test)"},
		{"same label different style", "First **beta** _beta_ tail\n", "beta", "_et_"},
		{"BOM CRLF nested link", "\xef\xbb\xbfFirst **[beta](https://second.test)** tail\r\n", "beta", "**[et](https://second.test)**"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			source := []byte(scenario.source)
			block := Parse(source)[0]
			start := strings.LastIndex(block.Visible, scenario.visible) + 1
			if start <= 0 {
				t.Fatalf("fixture has no final %q in %q", scenario.visible, block.Visible)
			}
			got, err := CopyMarkdownRange(source, block, start, start+2)
			if err != nil || got != scenario.want {
				t.Fatalf("last token partial Markdown = %q, %v; want %q", got, err, scenario.want)
			}
		})
	}
}

func TestCopyMarkdownRangeRejectsUnmappedSpecialContent(t *testing.T) {
	for _, scenario := range []struct {
		name, source string
	}{
		{"table", "| A | B |\n| --- | --- |\n| one | two |\n"},
		{"fenced code", "```go\nfirst\n```\n"},
		{"unknown HTML", "<unknown>first</unknown>\n"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			source := []byte(scenario.source)
			block := Parse(source)[0]
			if got, err := CopyMarkdownRange(source, block, 0, 1); got != "" || !errors.Is(err, ErrReadOnlyBlock) {
				t.Fatalf("unmapped %s copied %q, %v", scenario.name, got, err)
			}
		})
	}
}

func TestCopyMarkdownRangeDoesNotFlattenWholeNestedListItem(t *testing.T) {
	source := []byte("- Parent\n    - Child\n\nAfter\n")
	for _, block := range Parse(source) {
		if block.Kind != ListItem || block.Visible != "Child" {
			continue
		}
		if !block.Editable {
			t.Fatal("fixture requires an editable nested list item")
		}
		fragment, err := CopyMarkdownRange(source, block, 0, len(block.Visible))
		if err != nil || fragment != "- Child" {
			t.Fatalf("whole nested list item = %q, %v; want standalone list", fragment, err)
		}
		copied := Parse([]byte(fragment + "\n"))
		if len(copied) != 1 || copied[0].Kind != ListItem || copied[0].Visible != block.Visible {
			t.Fatalf("nested list item changed semantics: %q -> %+v", fragment, copied)
		}
		return
	}
	t.Fatal("fixture has no nested list item")
}

func TestCopyMarkdownRangePreservesNestedTaskCRLFAndBOM(t *testing.T) {
	source := []byte("\xef\xbb\xbf+ Parent\r\n    - [x] Child\r\n\r\nAfter\r\n")
	for _, block := range Parse(source) {
		if block.Kind != ListItem || block.Visible != "Child" {
			continue
		}
		if !block.Editable || !block.Task || !block.Checked {
			t.Fatalf("fixture requires editable checked nested task: %+v", block)
		}
		fragment, err := CopyMarkdownRange(source, block, 0, len(block.Visible))
		if err != nil || fragment != "- [x] Child" {
			t.Fatalf("nested task = %q, %v; want standalone checked task", fragment, err)
		}
		copied := Parse([]byte(fragment + "\n"))
		if len(copied) != 1 || copied[0].Kind != ListItem || !copied[0].Task || !copied[0].Checked || copied[0].Visible != block.Visible {
			t.Fatalf("nested task changed semantics: %q -> %+v", fragment, copied)
		}
		return
	}
	t.Fatal("fixture has no nested task")
}

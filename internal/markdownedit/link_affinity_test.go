package markdownedit

import (
	"errors"
	"testing"
)

func TestReplaceTypingAfterLinkKeepsNewTextOutsideLink(t *testing.T) {
	for _, scenario := range []struct {
		name, source, visible, want string
	}{
		{"paragraph last", "Alpha [beta](https://example.com)\n", "Alpha beta!", "Alpha [beta](https://example.com)!\n"},
		{"paragraph only edits label", "[beta](https://example.com)\n", "beta!", "[beta!](https://example.com)\n"},
		{"quote last", "> Alpha [beta](https://example.com)\n", "Alpha beta!", "> Alpha [beta](https://example.com)!\n"},
		{"list last", "- Alpha [beta](https://example.com)\n", "Alpha beta!", "- Alpha [beta](https://example.com)!\n"},
		{"middle boundary", "Alpha [beta](https://example.com) tail\n", "Alpha beta! tail", "Alpha [beta](https://example.com)! tail\n"},
		{"inside link", "Alpha [beta](https://example.com) tail\n", "Alpha be!ta tail", "Alpha [be!ta](https://example.com) tail\n"},
		{"BOM CRLF and tail", "\xef\xbb\xbf> Alpha [beta](https://example.com)\r\n\r\nTail **keep**\r\n", "Alpha beta!", "\xef\xbb\xbf> Alpha [beta](https://example.com)!\r\n\r\nTail **keep**\r\n"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			source := []byte(scenario.source)
			block := Parse(source)[0]
			if !block.Editable {
				t.Fatal("fixture link text is not editable")
			}
			next, err := Replace(source, block, scenario.visible)
			if err != nil || string(next) != scenario.want {
				t.Fatalf("Replace = %q, %v; want %q", next, err, scenario.want)
			}
		})
	}
}

func TestReplaceAfterStandaloneLinkPreservesSourceAndRequiresSuffix(t *testing.T) {
	const source = "\xef\xbb\xbf[beta](https://example.com)\r\n\r\nTail **keep**\r\n"
	block := Parse([]byte(source))[0]
	if !block.StandaloneLink() {
		t.Fatal("fixture is not an editable standalone link")
	}
	next, err := ReplaceAfterStandaloneLink([]byte(source), block, "beta\u65b0")
	want := "\xef\xbb\xbf[beta](https://example.com)\u65b0\r\n\r\nTail **keep**\r\n"
	if err != nil || string(next) != want {
		t.Fatalf("append outside standalone link = %q, %v; want %q", next, err, want)
	}
	for _, visible := range []string{"be\u65b0ta", "beta", "\u65b0beta"} {
		if next, err := ReplaceAfterStandaloneLink([]byte(source), block, visible); !errors.Is(err, ErrReadOnlyBlock) || next != nil {
			t.Fatalf("non-suffix replacement %q = %q, %v", visible, next, err)
		}
	}
	if next, err := ReplaceAfterStandaloneLink([]byte(source+"x"), block, "beta\u65b0"); !errors.Is(err, ErrStaleBlock) || next != nil {
		t.Fatalf("stale standalone link = %q, %v", next, err)
	}
	plain := Parse([]byte("beta\n"))[0]
	if next, err := ReplaceAfterStandaloneLink([]byte("beta\n"), plain, "beta\u65b0"); !errors.Is(err, ErrReadOnlyBlock) || next != nil {
		t.Fatalf("plain paragraph accepted link-only affinity = %q, %v", next, err)
	}
}

func TestReplaceAfterNestedLinkAtPreservesBytesAndRejectsStaleAnchors(t *testing.T) {
	const source = "\xef\xbb\xbf# Notes\r\n\r\nAlpha **beta** tail\r\n\r\nKeep **untouched**\r\n"
	block := findBlock(t, Parse([]byte(source)), Paragraph)
	linked, patch, err := LinkSelectionWithPatch([]byte(source), block, 6, 10, "https://example.com")
	const wantLinked = "\xef\xbb\xbf# Notes\r\n\r\nAlpha **[beta](https://example.com)** tail\r\n\r\nKeep **untouched**\r\n"
	if err != nil || string(linked) != wantLinked {
		t.Fatalf("nested link = %q, patch=%+v, err=%v", linked, patch, err)
	}
	updated := findBlock(t, Parse(linked), Paragraph)
	anchor := patch.Start + len(patch.Text)
	continued, err := ReplaceAfterLinkAt(linked, updated, "Alpha beta! tail", 10, anchor)
	const want = "\xef\xbb\xbf# Notes\r\n\r\nAlpha **[beta](https://example.com)!** tail\r\n\r\nKeep **untouched**\r\n"
	if err != nil || string(continued) != want {
		t.Fatalf("nested continuation = %q, err=%v", continued, err)
	}
	if next, err := ReplaceAfterLinkAt(append(append([]byte(nil), linked...), 'x'), updated, "Alpha beta! tail", 10, anchor); next != nil || !errors.Is(err, ErrStaleBlock) {
		t.Fatalf("stale nested anchor = %q, err=%v", next, err)
	}
	for _, scenario := range []struct {
		name, visible string
		anchor        int
	}{
		{"before closing parenthesis", "Alpha beta! tail", anchor - 1},
		{"different visible edit", "Alpha be!ta tail", anchor},
		{"structural newline", "Alpha beta!\n tail", anchor},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			if next, err := ReplaceAfterLinkAt(linked, updated, scenario.visible, 10, scenario.anchor); next != nil || !errors.Is(err, ErrReadOnlyBlock) {
				t.Fatalf("unsafe nested continuation = %q, err=%v", next, err)
			}
		})
	}
}

func TestReplaceAfterLinkAtRejectsOutOfBoundsAnchor(t *testing.T) {
	source := []byte("Alpha [beta](https://example.com)\n")
	block := Parse(source)[0]
	invalidStart := block
	invalidStart.Start = -1
	invalidEnd := block
	invalidEnd.End = len(source) + 2
	for _, scenario := range []struct {
		name   string
		block  Block
		anchor int
	}{
		{"negative block start", invalidStart, 0},
		{"anchor past source", invalidEnd, len(source) + 1},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			if next, err := ReplaceAfterLinkAt(source, scenario.block, "Alpha beta!", len(block.Visible), scenario.anchor); next != nil || !errors.Is(err, ErrReadOnlyBlock) {
				t.Fatalf("invalid anchor = %q, %v", next, err)
			}
		})
	}
}

package markdownedit

import (
	"errors"
	"strings"
	"testing"
)

func TestMultilineStyledParagraphAndQuoteEditable(t *testing.T) {
	cases := []struct {
		name      string
		source    string
		wantKind  Kind
		wantVis   string
		needle    string
		insert    string
		wantAfter string
	}{
		{
			name:      "multiline paragraph bold on line 2 (LF)",
			source:    "# Heading\n\nfirst line\nsecond **bold** tail\n\nEnd\n",
			wantKind:  Paragraph,
			wantVis:   "first line\nsecond bold tail",
			needle:    "bold",
			insert:    "s",
			wantAfter: "# Heading\n\nfirst line\nsecond **bolds** tail\n\nEnd\n",
		},
		{
			name:      "multiline paragraph italic BOM+CRLF",
			source:    "\xef\xbb\xbf# Title\r\n\r\nalpha line\r\nbeta *em* omega\r\n\r\nEnd\r\n",
			wantKind:  Paragraph,
			wantVis:   "alpha line\nbeta em omega",
			needle:    "em",
			insert:    "s",
			wantAfter: "\xef\xbb\xbf# Title\r\n\r\nalpha line\r\nbeta *ems* omega\r\n\r\nEnd\r\n",
		},
		{
			name:      "single-line styled quote (LF)",
			source:    "# Heading\n\n> quote *italic* and `code`\n\nEnd\n",
			wantKind:  Quote,
			wantVis:   "quote italic and code",
			needle:    "italic",
			insert:    "s",
			wantAfter: "# Heading\n\n> quote *italics* and `code`\n\nEnd\n",
		},
		{
			name:      "multiline quote with code and emphasis (BOM+CRLF)",
			source:    "\xef\xbb\xbf> line one `pkg`\r\n> line two *focus* tail\r\n\r\nAfter\r\n",
			wantKind:  Quote,
			wantVis:   "line one pkg\nline two focus tail",
			needle:    "focus",
			insert:    "ed",
			wantAfter: "\xef\xbb\xbf> line one `pkg`\r\n> line two *focused* tail\r\n\r\nAfter\r\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			blocks := Parse([]byte(tc.source))
			var target *Block
			for i := range blocks {
				if blocks[i].Kind == tc.wantKind && blocks[i].Visible == tc.wantVis {
					target = &blocks[i]
					break
				}
			}
			if target == nil {
				t.Fatalf("missing block kind=%s visible=%q in %+v", tc.wantKind, tc.wantVis, blocks)
			}
			if !target.Editable {
				t.Fatalf("target block should be editable: %+v", *target)
			}
			idx := strings.Index(target.Visible, tc.needle)
			if idx < 0 {
				t.Fatalf("missing %q in %q", tc.needle, target.Visible)
			}
			pos := idx + len(tc.needle)
			edited := target.Visible[:pos] + tc.insert + target.Visible[pos:]
			next, err := Replace([]byte(tc.source), *target, edited)
			if err != nil {
				t.Fatalf("Replace failed: %v", err)
			}
			if string(next) != tc.wantAfter {
				t.Fatalf("Replace = %q, want %q", string(next), tc.wantAfter)
			}
		})
	}
}

func TestMultilineSpanCrossingLineRemainsReadOnly(t *testing.T) {
	source := []byte("first **one\n二** tail\n\n> a *cross\n> line* b\n")
	for i, block := range Parse(source) {
		if block.Editable {
			t.Fatalf("cross-line style block %d unexpectedly editable: %+v", i, block)
		}
	}
	if _, err := Replace([]byte("first\nsecond\n"), Parse([]byte("first\nsecond\n"))[0], "first\r\nsecond"); !errors.Is(err, ErrReadOnlyBlock) {
		t.Fatalf("expected ErrReadOnlyBlock on raw newline insertion")
	}
}

func TestLocatorShift(t *testing.T) {
	full := []byte("# Title\n\n> one `x`\n> two *y*\n")
	offset := len("# Title\n\n")
	locFull := NewLocator(full)
	locFrag := NewLocator(full[offset:])
	locFrag.Shift(offset)

	fullQuoteIdx := len(locFull.Blocks) - 1
	fragQuoteIdx := len(locFrag.Blocks) - 1
	if locFull.Blocks[fullQuoteIdx].Visible != locFrag.Blocks[fragQuoteIdx].Visible {
		t.Fatalf("visible mismatch %q vs %q", locFull.Blocks[fullQuoteIdx].Visible, locFrag.Blocks[fragQuoteIdx].Visible)
	}
	for v := 0; v <= len(locFull.Blocks[fullQuoteIdx].Visible); v++ {
		if got, want := locFrag.VisibleToSource(fragQuoteIdx, v), locFull.VisibleToSource(fullQuoteIdx, v); got != want {
			t.Fatalf("VisibleToSource(%d) = %d, want %d", v, got, want)
		}
	}
}

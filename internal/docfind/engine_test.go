package docfind

import (
	"errors"
	"regexp"
	"strings"
	"testing"
)

func TestH94DocFindEngine(t *testing.T) {
	t.Run("literal-regex-case-and-whole-word", func(t *testing.T) {
		ranges, err := FindRanges("Alpha alpha ALPHA", "alpha", false, false, false)
		if err != nil || len(ranges) != 3 {
			t.Fatalf("case-insensitive literal = %v, %v", ranges, err)
		}
		ranges, err = FindRanges("Alpha alpha ALPHA", "alpha", false, true, false)
		if err != nil || len(ranges) != 1 || ranges[0] != [2]int{6, 11} {
			t.Fatalf("case-sensitive literal = %v, %v", ranges, err)
		}
		ranges, err = FindRanges("item12 item34", `item\d+`, true, true, false)
		if err != nil || len(ranges) != 2 {
			t.Fatalf("regex = %v, %v", ranges, err)
		}
		// CJK word boundaries: 中文字符 are word characters.
		ranges, err = FindRanges("中文测试 中文 test中文", "中文", false, true, true)
		if err != nil || len(ranges) != 1 || ranges[0] != [2]int{13, 19} {
			t.Fatalf("CJK whole word = %v, %v", ranges, err)
		}
		// ASCII whole word.
		ranges, err = FindRanges("target targets _target target_ target", "target", false, true, true)
		if err != nil || len(ranges) != 2 || ranges[0] != [2]int{0, 6} || ranges[1] != [2]int{31, 37} {
			t.Fatalf("ASCII whole word = %v, %v", ranges, err)
		}
	})

	t.Run("whole-word-grapheme-cluster-boundaries", func(t *testing.T) {
		// Half of a CRLF pair is not a grapheme boundary.
		if ranges, err := FindRanges("a\r\nb", "\r", false, true, true); err != nil || len(ranges) != 0 {
			t.Fatalf("CRLF half = %v, %v", ranges, err)
		}
		if ranges, err := FindRanges("a\r\nb", "\r\n", false, true, true); err != nil || len(ranges) != 1 || ranges[0] != [2]int{1, 3} {
			t.Fatalf("CRLF pair = %v, %v", ranges, err)
		}
		// Emoji tag sequences stay one cluster: the base rune alone cannot match.
		const flag = "\U0001F3F4\U000E0067\U000E0062\U000E007F"
		if ranges, err := FindRanges("x "+flag+" y", "\U0001F3F4", false, true, true); err != nil || len(ranges) != 0 {
			t.Fatalf("emoji tag base = %v, %v", ranges, err)
		}
		if ranges, err := FindRanges("x "+flag+" y", flag, false, true, true); err != nil || len(ranges) != 1 {
			t.Fatalf("emoji tag cluster = %v, %v", ranges, err)
		}
		// Prepend characters join the following cluster.
		if ranges, err := FindRanges("\u0600A", "A", false, true, true); err != nil || len(ranges) != 0 {
			t.Fatalf("prepend follower = %v, %v", ranges, err)
		}
		if ranges, err := FindRanges("\u0600A", "\u0600A", false, true, true); err != nil || len(ranges) != 1 {
			t.Fatalf("prepend cluster = %v, %v", ranges, err)
		}
		// ZWJ sequences and combining marks cannot be split by whole-word matches.
		const family = "\U0001F469\u200D\U0001F4BB"
		if ranges, err := FindRanges("x "+family+" y", "\U0001F469", false, true, true); err != nil || len(ranges) != 0 {
			t.Fatalf("ZWJ base = %v, %v", ranges, err)
		}
		if ranges, err := FindRanges("x "+family+" y", family, false, true, true); err != nil || len(ranges) != 1 {
			t.Fatalf("ZWJ cluster = %v, %v", ranges, err)
		}
		if ranges, err := FindRanges("e\u0301x", "e", false, true, true); err != nil || len(ranges) != 0 {
			t.Fatalf("combining base = %v, %v", ranges, err)
		}
		// Regional indicator pairs remain intact.
		if ranges, err := FindRanges("\U0001F1E8\U0001F1F3\U0001F1EF\U0001F1F5", "\U0001F1E8", false, true, true); err != nil || len(ranges) != 0 {
			t.Fatalf("regional indicator half = %v, %v", ranges, err)
		}
		if ranges, err := FindRanges("\U0001F1E8\U0001F1F3\U0001F1EF\U0001F1F5", "\U0001F1E8\U0001F1F3", false, true, true); err != nil || len(ranges) != 1 || ranges[0] != [2]int{0, 8} {
			t.Fatalf("regional indicator pair = %v, %v", ranges, err)
		}
	})

	t.Run("ten-thousand-match-guard", func(t *testing.T) {
		source := strings.Repeat("a", MaxDocumentMatches+1)
		if _, err := FindRanges(source, "a", false, true, false); !errors.Is(err, ErrTooManyMatches) {
			t.Fatalf("literal guard err = %v", err)
		}
		if _, err := FindRanges(source, "a", true, true, false); !errors.Is(err, ErrTooManyMatches) {
			t.Fatalf("regex guard err = %v", err)
		}
		exact := strings.Repeat("a", MaxDocumentMatches)
		if ranges, err := FindRanges(exact, "a", false, true, false); err != nil || len(ranges) != MaxDocumentMatches {
			t.Fatalf("exact limit failed: %d, %v", len(ranges), err)
		}
	})

	t.Run("reconcile-scope-prefix-suffix-and-invalidation", func(t *testing.T) {
		const source = "pre abc post"
		cases := []struct {
			after string
			want  Span
			valid bool
		}{
			{"pre 中文abc post", Span{10, 13}, true},
			{"pre abc中文 post", Span{4, 7}, true},
			{"pre a中文bc post", Span{4, 13}, true},
			{"pre ac post", Span{4, 6}, true},
			{"pre  post", Span{4, 4}, false},
			{"preab post", Span{4, 7}, false},
		}
		for _, tc := range cases {
			got, ok := ReconcileScope(source, tc.after, Span{4, 7})
			if ok != tc.valid || ok && got != tc.want {
				t.Errorf("after=%q got=%+v/%v want=%+v/%v", tc.after, got, ok, tc.want, tc.valid)
			}
		}
		if got, ok := ReconcileScope("a\r\nb", "a\r\nb", Span{0, 1}); !ok || got != (Span{0, 1}) {
			t.Fatalf("unchanged scope = %+v %v", got, ok)
		}
	})

	t.Run("regex-expansion-and-crlf-conservation", func(t *testing.T) {
		re := regexp.MustCompile(`(?P<word>[a-z]+)(\d+)`)
		if got := ExpandRegexReplacement(re, "item34", "${word}-$2"); got != "item-34" {
			t.Fatalf("expansion = %q", got)
		}
		if got := ExpandRegexReplacement(nil, "item34", "$1"); got != "$1" {
			t.Fatalf("nil regex expansion = %q", got)
		}
		source := "a\r\nitem12 item34\r\nb"
		starts, ends := []int{3, 10}, []int{9, 16}
		got, err := ReplaceAll(source, starts, ends, "value$2", "\r\n", re)
		if err != nil || got != "a\r\nvalue12 value34\r\nb" {
			t.Fatalf("ReplaceAll = %q, %v", got, err)
		}
		if strings.Contains(strings.ReplaceAll(got, "\r\n", ""), "\n") {
			t.Fatal("CRLF was not conserved")
		}
		single, err := ReplaceRange("item12\nnext", 0, 6, "x\ny", "\r\n", re)
		if err != nil || single != "x\r\ny\nnext" {
			t.Fatalf("ReplaceRange = %q, %v", single, err)
		}
		if _, err := ReplaceRange("x", 2, 1, "y", "\n", nil); err == nil {
			t.Fatal("invalid range accepted")
		}
	})
}

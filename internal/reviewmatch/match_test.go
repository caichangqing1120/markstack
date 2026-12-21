package reviewmatch

import (
	"strings"
	"testing"
)

func TestH95ReviewMatchThreeTierAndAmbiguity(t *testing.T) {
	t.Run("verbatim-unique-and-ambiguous", func(t *testing.T) {
		doc := "First paragraph alpha.\r\n\r\nSecond paragraph beta alpha.\r\n"
		s, e, ok := ResolveQuoteRange(doc, "\r\n", Note{Paragraph: 2, Quote: "beta alpha"})
		if !ok || doc[s:e] != "beta alpha" {
			t.Fatalf("verbatim = %q %v", doc[s:e], ok)
		}
		// Same quote twice in the same paragraph is ambiguous and rejected.
		dup := "alpha and alpha again"
		if _, _, ok := ResolveQuoteRange(dup, "\n", Note{Paragraph: 1, Quote: "alpha"}); ok {
			t.Fatal("ambiguous quote accepted")
		}
	})

	t.Run("newline-normalized-tier", func(t *testing.T) {
		doc := "line one\r\nline two\r\n\r\nend"
		s, e, ok := ResolveQuoteRange(doc, "\r\n", Note{Paragraph: 1, Quote: "line one\nline two"})
		if !ok || doc[s:e] != "line one\r\nline two" {
			t.Fatalf("newline tier = %q %v", doc[s:e], ok)
		}
	})

	t.Run("folded-whitespace-and-curly-quotes", func(t *testing.T) {
		doc := "He said “hello   world” today.\n\nNext."
		s, e, ok := ResolveQuoteRange(doc, "\n", Note{Paragraph: 1, Quote: "He said \"hello world\" today."})
		if !ok || doc[s:e] != "He said “hello   world” today." {
			t.Fatalf("folded tier = %q %v", doc[s:e], ok)
		}
	})

	t.Run("dual-anchor-long-quote-and-ambiguity", func(t *testing.T) {
		long := "这是一段足够长的中文引用文本用于测试双锚点匹配逻辑并保持稳定"
		doc := "前言 " + long + " 后记\n\n其他内容"
		s, e, ok := ResolveQuoteRange(doc, "\n", Note{Paragraph: 1, Quote: long})
		if !ok || doc[s:e] != long {
			t.Fatalf("exact long = %q %v", doc[s:e], ok)
		}
		// Alter the middle so only the dual anchors can locate it.
		altered := "这是一段足够长的中文引用文本XX用于测试双锚点匹配逻辑并保持稳定"
		doc2 := "前言 " + altered + " 后记"
		quote := long[:len("这是一段足够长的中文引用文本")] + "!!" + long[len("这是一段足够长的中文引用文本")+2:]
		s, e, ok = ResolveQuoteRange(doc2, "\n", Note{Paragraph: 1, Quote: quote})
		if !ok || doc2[s:e] != altered {
			t.Fatalf("anchored = %q %v (quote=%q)", doc2[s:e], ok, quote)
		}
		// Two candidate spans => ambiguous rejection.
		dupDoc := strings.Repeat(altered+" ", 2)
		if _, _, ok := ResolveQuoteRange(dupDoc, "\n", Note{Paragraph: 1, Quote: quote}); ok {
			t.Fatal("ambiguous anchored match accepted")
		}
	})

	t.Run("paragraph-windows-and-split", func(t *testing.T) {
		paras := SplitParagraphs("a\r\n\r\nb\r\nc\r\n\r\nd")
		if len(paras) != 3 {
			t.Fatalf("paragraphs = %+v", paras)
		}
		exact, neighbor, ok := ParagraphWindowsForNote(paras, 2)
		if !ok || exact.Start != paras[1].Start || neighbor.Start != paras[0].Start || neighbor.End != paras[2].End {
			t.Fatalf("windows exact=%+v neighbor=%+v ok=%v", exact, neighbor, ok)
		}
		if _, _, ok := ParagraphWindowsForNote(paras, 0); ok {
			t.Fatal("paragraph 0 accepted")
		}
		if !ValidByteRange("a\r\nb", 0, 1) || ValidByteRange("a\r\nb", 2, 3) {
			t.Fatal("CRLF boundary validation mismatch")
		}
	})
}

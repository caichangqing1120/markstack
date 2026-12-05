package markdownsyntax

import "testing"

func TestDetectInlineStateMidParagraphAndCJK(t *testing.T) {
	src := "前面有中文和 **加粗词** 以及 *斜体* 和 `code **not-bold**` 还有 ==高亮== 与 <u>下划线</u> 和 ~~删除~~"
	boldPos := indexAfter(src, "加粗")
	if st := DetectInlineState(src, boldPos); !st.Bold || st.Italic {
		t.Fatalf("expected Bold only inside **加粗词**, got %+v", st)
	}

	italicPos := indexAfter(src, "斜")
	if st := DetectInlineState(src, italicPos); !st.Italic || st.Bold {
		t.Fatalf("expected Italic only inside *斜体*, got %+v", st)
	}

	codePos := indexAfter(src, "not-bold")
	if st := DetectInlineState(src, codePos); !st.Code || st.Bold {
		t.Fatalf("expected Code only (and not Bold) inside inline code, got %+v", st)
	}

	hlPos := indexAfter(src, "高")
	if st := DetectInlineState(src, hlPos); !st.Highlight {
		t.Fatalf("expected Highlight inside ==高亮==, got %+v", st)
	}

	ulPos := indexAfter(src, "下划")
	if st := DetectInlineState(src, ulPos); !st.Underline {
		t.Fatalf("expected Underline inside <u>下划线</u>, got %+v", st)
	}

	strikePos := indexAfter(src, "删")
	if st := DetectInlineState(src, strikePos); !st.Strike {
		t.Fatalf("expected Strike inside ~~删除~~, got %+v", st)
	}

	plainPos := indexAfter(src, "以及")
	if st := DetectInlineState(src, plainPos); st != (InlineState{}) {
		t.Fatalf("expected empty InlineState outside spans, got %+v", st)
	}
}

func TestDetectInlineStateBoldItalicCombined(t *testing.T) {
	src := "pre ***both*** post"
	pos := indexAfter(src, "bo")
	st := DetectInlineState(src, pos)
	if !st.Bold || !st.Italic {
		t.Fatalf("expected Bold+Italic inside ***both***, got %+v", st)
	}
}

func indexAfter(haystack, needle string) int {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return i + len(needle)
		}
	}
	return -1
}

package historydiff

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestH48InlineDiffChineseAndEnglish(t *testing.T) {
	oldDoc := "第一行保持不变\n今天在 MarkStack 中写作中文文档\nThe quick brown fox jumps over the lazy dog.\n"
	newDoc := "第一行保持不变\n今天在 Viva 原生编辑器中写作中文文档\nThe quick red fox leaps over the lazy dog.\n"

	res := DiffLines(oldDoc, newDoc)
	var removed, added []Line
	for _, line := range res.Lines {
		switch line.Kind {
		case Removed:
			removed = append(removed, line)
		case Added:
			added = append(added, line)
		}
	}
	if len(removed) != 2 || len(added) != 2 {
		t.Fatalf("expected 2 removed and 2 added lines, got %d / %d", len(removed), len(added))
	}

	assertSpansCover := func(text string, spans []InlineSpan) (changed []string) {
		t.Helper()
		if len(spans) == 0 {
			t.Fatalf("expected inline spans for %q", text)
		}
		pos := 0
		for _, sp := range spans {
			if sp.Start != pos || sp.End <= sp.Start || sp.End > len(text) {
				t.Fatalf("invalid span %+v for %q (pos=%d)", sp, text, pos)
			}
			if !utf8.ValidString(text[sp.Start:sp.End]) {
				t.Fatalf("span %+v split UTF-8 in %q", sp, text)
			}
			if sp.Changed {
				changed = append(changed, text[sp.Start:sp.End])
			}
			pos = sp.End
		}
		if pos != len(text) {
			t.Fatalf("spans ended at %d, want %d for %q", pos, len(text), text)
		}
		return changed
	}

	// Paired CJK + English line
	cjkOld := assertSpansCover(removed[0].Text, removed[0].Inline)
	cjkNew := assertSpansCover(added[0].Text, added[0].Inline)
	if strings.Join(cjkOld, "|") != "MarkStack" {
		t.Fatalf("unexpected CJK removed changed spans: %q", cjkOld)
	}
	if strings.Join(cjkNew, "|") != "Viva|原生编辑器" {
		t.Fatalf("unexpected CJK added changed spans: %q", cjkNew)
	}

	// Paired English line
	enOld := assertSpansCover(removed[1].Text, removed[1].Inline)
	enNew := assertSpansCover(added[1].Text, added[1].Inline)
	if strings.Join(enOld, "|") != "brown|jumps" {
		t.Fatalf("unexpected EN removed changed spans: %q", enOld)
	}
	if strings.Join(enNew, "|") != "red|leaps" {
		t.Fatalf("unexpected EN added changed spans: %q", enNew)
	}
}

func TestH48InlineDiffSkipsOver4KiBLine(t *testing.T) {
	longOld := strings.Repeat("a", 4097)
	longNew := "b" + strings.Repeat("a", 4096)
	oldSpans, newSpans := ComputeInlineSpans(longOld, longNew)
	if oldSpans != nil || newSpans != nil {
		t.Fatalf("expected >4KiB lines to skip inline diff, got %d / %d spans", len(oldSpans), len(newSpans))
	}

	// Boundary: exactly 4096 bytes still computes inline spans.
	exactOld := strings.Repeat("x", 4090) + " alpha"
	exactNew := strings.Repeat("x", 4090) + " beta!"
	oldSpans, newSpans = ComputeInlineSpans(exactOld, exactNew)
	if len(oldSpans) == 0 || len(newSpans) == 0 {
		t.Fatalf("expected <=4KiB line to compute inline spans")
	}
}

func TestH48InlineDiffTabsAndContextUnchanged(t *testing.T) {
	res := DiffLines("\tfoo bar\nkeep\n", "\tfoo baz\nkeep\n")
	if len(res.Lines) != 3 {
		t.Fatalf("expected 3 lines, got %+v", res.Lines)
	}
	if len(res.Lines[2].Inline) != 0 {
		t.Fatalf("context line should have no inline spans: %+v", res.Lines[2])
	}
	if res.Lines[0].Kind != Removed || res.Lines[1].Kind != Added {
		t.Fatalf("unexpected kinds: %+v", res.Lines)
	}
	gotChanged := ""
	for _, sp := range res.Lines[1].Inline {
		if sp.Changed {
			gotChanged += res.Lines[1].Text[sp.Start:sp.End]
		}
	}
	if gotChanged != "baz" {
		t.Fatalf("got changed=%q, want baz", gotChanged)
	}
}

package markdownedit

import (
	"strings"
	"testing"
)

func TestPublishingCJKRangesSurviveNestedCodeAndLinks(t *testing.T) {
	const src = "\ufeff这里**「示例 `go test`」**后面*（待定）*继续~~《原价》~~已调整[正文](a**b.md)\r\n"
	const visible = "这里「示例 go test」后面（待定）继续《原价》已调整正文"
	p := ParseProjection([]byte(src))
	if len(p.Blocks) != 1 || !p.Blocks[0].Editable || p.Blocks[0].Visible != visible {
		t.Fatalf("incorrect display: %+v", p.Blocks)
	}
	want := []struct{ kind, raw string }{
		{"strong", "**「示例 `go test`」**"}, {"code", "`go test`"}, {"emphasis", "*（待定）*"},
		{"strike", "~~《原价》~~"}, {"link", "[正文](a**b.md)"},
	}
	if len(p.Inlines) != len(want) {
		t.Fatalf("wrong delimiters: %+v", p.Inlines)
	}
	for i, s := range p.Inlines {
		if s.Kind != want[i].kind || src[s.Span.Start:s.Span.End] != want[i].raw {
			t.Errorf("wrong %d source: %+v", i, s)
		}
	}
	next, err := Replace([]byte(src), p.Blocks[0], strings.Replace(visible, "示例", "样例", 1))
	if err != nil || string(next) != strings.Replace(src, "示例", "样例", 1) {
		t.Fatalf("edit changed adjacent markers: %q, %v", next, err)
	}
}

func TestPublishingBreakUsesOneVisibleByteAndWholeSourceTag(t *testing.T) {
	for _, tag := range []string{"<br>", "<br/>", "<br />"} {
		for _, prefix := range []string{"\ufeff## ", "\ufeff"} {
			src := prefix + "甲" + tag + "乙\r\n\r\n后文\r\n"
			p := ParseProjection([]byte(src))
			b := p.Blocks[0]
			if !b.Editable || b.HasRawInlineHTML || b.Visible != "甲\n乙" {
				t.Errorf("source %q: block %+v", src, b)
				continue
			}
			at := len(prefix + "甲")
			loc, _ := LocateInlines(src)
			if loc.Blocks[0].Visible != b.Visible || b.CaretSourceOffset(3) != at ||
				b.CaretSourceOffset(4) != at+len(tag) || loc.VisibleToSource(0, 3) != at ||
				loc.VisibleToSource(0, 4) != at+len(tag) || loc.SourceToVisible(0, at+1) != 3 {
				t.Fatalf("%q split line break: %+v", src, loc.Blocks)
			}
			if _, _, err := VisibleRangeAtSource([]byte(src), b, at+1, at+2); err == nil {
				t.Fatalf("%q exposes an interior byte", src)
			}
			next, err := Replace([]byte(src), b, "甲\n丙")
			if err != nil || string(next) != prefix+"甲"+tag+"丙\r\n\r\n后文\r\n" {
				t.Fatalf("replaced untouched source %q: %q %v", src, next, err)
			}
			fragment, err := CopyMarkdownRange([]byte(src), b, 0, len(b.Visible))
			if err != nil || fragment != strings.TrimPrefix(prefix, "\ufeff")+"甲"+tag+"乙" {
				t.Fatalf("copy %q: %q %v", src, fragment, err)
			}
		}
	}
}

func TestPublishingBreakTableLocatorAndProtectedLiterals(t *testing.T) {
	src := "| 甲 | 乙 |\n|---|---|\n|这里**「示例」**后面<br />第二行|`<br>`\\<br>|\n"
	loc := NewLocator([]byte(src))
	b := loc.Blocks[0]
	if b.Visible != "甲\t乙\n这里「示例」后面\n第二行\t<br><br>" {
		t.Fatalf("table locator: %q", b.Visible)
	}
	c := b.Cells[2]
	if !c.Editable || c.Visible != "这里「示例」后面\n第二行" || CellSourceOffset(src, c, len("这里「示例」后面\n")) != strings.Index(src, "第二行") {
		t.Errorf("cell projection: %+v", c)
	}
	if c := b.Cells[3]; !c.Editable || c.Visible != "<br><br>" {
		t.Errorf("literal tag was decoded as a break: %+v", c)
	}
	const unknown = "甲<br onclick=\"x()\">乙<br>丙"
	if b := Parse([]byte(unknown))[0]; b.Editable || !b.HasRawInlineHTML {
		t.Errorf("unknown HTML became editable: %+v", b)
	}
}

func TestPublishingRevealBreakAndDeleteKeepSurroundingStyles(t *testing.T) {
	const src = "## 题**「重点」**<br />下一行`<br>`\\<br>\r\n"
	p := ParseProjection([]byte(src))
	b := p.Blocks[0]
	if !b.Editable || b.Visible != "题「重点」\n下一行<br><br>" {
		t.Fatalf("bad editable heading: %+v", b)
	}
	v := BuildInlineReveal(src, b, p.Inlines, strings.Index(src, "重点"), true)
	if v == nil || v.Value != "## 题**「重点」**\n下一行<br><br>" {
		t.Errorf("marker projection exposes raw break: %+v", v)
	} else {
		at := strings.Index(v.Value, "\n")
		if v.SourceAt(at, false) != strings.Index(src, "<br />") || v.SourceAt(at+1, true) != strings.Index(src, "下一行") {
			t.Errorf("bad break range %+v", v)
		}
	}
	s := strings.Replace(b.Visible, "\n", "", 1)
	patch, ok := PlanOrdinaryBlockPatch([]byte(src), b, s)
	if !ok || src[patch.Start:patch.End] != "<br />" || patch.Text != "" {
		t.Errorf("break deletion patch: %+v, ok %t", patch, ok)
	}
	next, err := Replace([]byte(src), b, s)
	if err != nil || string(next) != strings.Replace(src, "<br />", "", 1) {
		t.Errorf("break deletion: %q %v", next, err)
	}
}

func TestPublishingBreakDeletionCannotJoinRealSourceLines(t *testing.T) {
	const src = "甲<br />乙\r\n丙&amp;丁\r\n"
	b := Parse([]byte(src))[0]
	if !b.Editable || b.Visible != "甲\n乙\n丙&丁" {
		t.Fatalf("bad visible text: %+v", b)
	}
	if next, err := Replace([]byte(src), b, "甲乙\n丙&丁"); err != nil || string(next) != "甲乙\r\n丙&amp;丁\r\n" {
		t.Errorf("delete only the HTML line break: %q %v", next, err)
	}
	if _, ok := PlanOrdinaryBlockPatch([]byte(src), b, "甲\n乙丙&丁"); ok {
		t.Error("patch removed a physical line")
	}
	if _, err := Replace([]byte(src), b, "甲\n乙丙&丁"); err == nil {
		t.Error("replacement removed a physical line")
	}
}

func TestPublishingHeadingWithNestedCodeIsEditable(t *testing.T) {
	const src = "## 这里**「试 `go test`」**结束\r\n"
	b := Parse([]byte(src))[0]
	if !b.Editable || b.Visible != "这里「试 go test」结束" {
		t.Fatalf("heading: %+v", b)
	}
	edited, err := Replace([]byte(src), b, "这里「试 go build」结束")
	if err != nil || string(edited) != "## 这里**「试 `go build`」**结束\r\n" {
		t.Errorf("replacement %q: %v", edited, err)
	}
}

func TestPublishingStandaloneBreakAndTypedSuffix(t *testing.T) {
	for _, tag := range []string{"<br>", "<br/>", "<br />"} {
		src := tag + "\r\n\r\n下一段"
		b := Parse([]byte(src))[0]
		if !b.Editable || b.Kind != Paragraph || b.Visible != "\n" {
			t.Errorf("standalone %q: %+v", tag, b)
			continue
		}
		next, err := Replace([]byte(src), b, "\n输入")
		if err != nil || string(next) != tag+"输入\r\n\r\n下一段" {
			t.Errorf("typing %q %v", next, err)
		}
	}
}

func TestPublishingBreakAdjacentToBareLink(t *testing.T) {
	const src = "https://example.com/path<br>后文"
	projection := ParseProjection([]byte(src))
	if len(projection.Inlines) != 1 || projection.Inlines[0].Destination != "https://example.com/path" {
		t.Fatalf("link: %+v", projection.Inlines)
	}
	b := projection.Blocks[0]
	if !b.Editable || b.Visible != "https://example.com/path\n后文" {
		t.Fatalf("editable text %+v", b)
	}
	next, err := Replace([]byte(src), b, "https://example.com/path\n新文")
	if err != nil || string(next) != "https://example.com/path<br>新文" {
		t.Errorf("updated %q %v", next, err)
	}
}

func TestPublishingBreakProjectionDoesNotCopyEveryRemainingSuffix(t *testing.T) {
	src := []byte("## " + strings.Repeat("正文甲乙", 1000) + "<br>尾")
	var b Block
	n := testing.AllocsPerRun(3, func() { b = Parse(src)[0] })
	if !b.Editable || !strings.HasSuffix(b.Visible, "\n尾") || n > 1000 {
		t.Fatalf("long heading: editable=%v, %.0f allocations for 4000 runes", b.Editable, n)
	}
}

func TestPublishingBreakAllowsTrailingSpacesInEditedText(t *testing.T) {
	for _, prefix := range []string{"## ", ""} {
		src := prefix + "标题<br />子标题\r\n\r\n尾段"
		next, err := Replace([]byte(src), Parse([]byte(src))[0], "标题\n子标题 ")
		if err != nil || string(next) != prefix+"标题<br />子标题 \r\n\r\n尾段" {
			t.Errorf("typed suffix %q, %v", next, err)
			continue
		}
		b := Parse(next)[0]
		if b.Visible != "标题\n子标题 " || b.CaretSourceOffset(len(b.Visible)) != strings.Index(string(next), "\r") {
			t.Errorf("lost trailing space: %+v", b)
		}
	}
}

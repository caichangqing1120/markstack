package markdownedit

import (
	"bytes"
	"fmt"
	"html"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	"markstack/internal/markdownsyntax"
	"markstack/internal/mathrender"
)

// newReferencePerRuneLocator reproduces the original per-rune locatorPart
// projection for exhaustive differential verification against merged 1:1 spans.
func newReferencePerRuneLocator(source []byte) *Locator {
	source = bytes.Clone(source)
	var root ast.Node
	blocks := parseBlocks(source, func(node ast.Node) { root = node })
	if root == nil {
		root = ast.NewDocument()
	}
	l := &Locator{Blocks: blocks, source: source}
	l.Spans = make([]Span, len(l.Blocks))
	l.parts = make([][]locatorPart, len(l.Blocks))

	type leaf struct {
		from, to       int
		raw, linebreak bool
	}
	var leaves []leaf
	_ = ast.Walk(root, func(n ast.Node, enter bool) (ast.WalkStatus, error) {
		if !enter {
			return ast.WalkContinue, nil
		}
		if link, ok := n.(*ast.AutoLink); ok {
			if in := autoLinkSpan(source, link); in.Kind != "" {
				leaves = append(leaves, leaf{from: in.Span.Start, to: in.Span.End, raw: true})
			}
			return ast.WalkSkipChildren, nil
		}
		if m, ok := n.(*mathrender.Inline); ok {
			leaves = append(leaves, leaf{from: m.Range.Start, to: m.Range.Stop, raw: true})
			return ast.WalkSkipChildren, nil
		}
		if s, ok := n.(*markdownsyntax.EmojiShortcode); ok {
			leaves = append(leaves, leaf{from: s.Range.Start, to: s.Range.Stop, raw: true})
			return ast.WalkSkipChildren, nil
		}
		if t, ok := n.(*ast.Text); ok {
			raw := false
			for parent := n.Parent(); parent != nil; parent = parent.Parent() {
				if parent.Kind() == ast.KindCodeSpan {
					raw = true
					break
				}
			}
			leaves = append(leaves, leaf{t.Segment.Start, t.Segment.Stop, raw, t.SoftLineBreak() || t.HardLineBreak()})
		}
		return ast.WalkContinue, nil
	})
	allInlines := locatorInlines(source, root, 0)
	sort.SliceStable(allInlines, func(i, j int) bool { return allInlines[i].Span.Start < allInlines[j].Span.Start })

	for i := range l.Blocks {
		b := &l.Blocks[i]
		start := bytes.LastIndexByte(source[:b.Start], '\n') + 1
		if start == 0 && bytes.HasPrefix(source, []byte("\xef\xbb\xbf")) {
			start = 3
		}
		if b.List != nil {
			start = b.List.Start
		}
		end := b.End
		if b.Kind == FencedCode && b.Code.Editable {
			start = bytes.LastIndexByte(source[:b.Code.Start-1], '\n') + 1
			end = b.Code.End
			if !b.Code.Math && end < len(source) {
				end = nextLine(source, end)
			} else if b.Code.Math {
				start, end = b.Start, b.End
			}
		}
		l.Spans[i] = Span{start, end}
		var visible strings.Builder
		appendText := func(from, to int, raw bool) {
			if from < 0 || to < from || to > len(source) {
				return
			}
			for p := from; p < to; {
				q := p
				var value string
				if !raw && source[p] == '\\' && p+1 < to && strings.ContainsRune("!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~", rune(source[p+1])) {
					q = p + 2
					value = string(source[p+1 : q])
				} else if !raw && source[p] == '&' {
					if n := bytes.IndexByte(source[p:to], ';'); n >= 0 && n < 32 {
						candidate := string(source[p : p+n+1])
						value = html.UnescapeString(candidate)
						if value != candidate {
							q = p + n + 1
						}
					}
				}
				if q == p {
					_, size := utf8.DecodeRune(source[p:to])
					q = p + size
					value = string(source[p:q])
					if source[p] == '\r' && q < to && source[q] == '\n' {
						q++
						value = "\n"
					}
				}
				v := visible.Len()
				visible.WriteString(value)
				if utf8.RuneCountInString(value) > 1 {
					sourceAt := p
					for offset, r := range value {
						next := sourceAt + 1
						if offset+utf8.RuneLen(r) == len(value) {
							next = q
						}
						l.parts[i] = append(l.parts[i], locatorPart{Span{sourceAt, next}, Span{v + offset, v + offset + utf8.RuneLen(r)}})
						sourceAt = next
					}
				} else {
					l.parts[i] = append(l.parts[i], locatorPart{Span{p, q}, Span{v, visible.Len()}})
				}
				p = q
			}
		}
		if b.Kind == FencedCode && b.Code.Editable {
			appendText(b.Code.Start, b.Code.End, true)
		} else if b.Kind == Table {
			for c, cell := range b.Cells {
				if c > 0 {
					previousEnd := b.Start
					if parts := l.parts[i]; len(parts) > 0 {
						previousEnd = parts[len(parts)-1].source.End
					}
					if cell.Start <= previousEnd && previousEnd >= b.End {
						continue
					}
					if cell.Start <= previousEnd {
						cell.Start = min(previousEnd+1, b.End)
						cell.End = cell.Start
					}
					separator := byte('\t')
					if cell.Row != b.Cells[c-1].Row {
						separator = '\n'
					}
					v := visible.Len()
					visible.WriteByte(separator)
					l.parts[i] = append(l.parts[i], locatorPart{Span{previousEnd, cell.Start}, Span{v, v + 1}})
				}
				first := sort.Search(len(leaves), func(j int) bool { return leaves[j].from >= cell.Start })
				for _, item := range leaves[first:] {
					if item.from >= cell.End {
						break
					}
					if item.to <= cell.End {
						appendText(item.from, item.to, item.raw)
					}
				}
			}
		} else if b.IsCard() {
			for position := b.cardBodyStart; position <= b.cardBodyEnd; {
				end := b.cardBodyEnd
				if n := bytes.IndexByte(source[position:b.cardBodyEnd], '\n'); n >= 0 {
					end = position + n
				}
				from, to := position, end
				if b.Kind == Callout {
					from += quotePrefix(string(source[position:end]))
				}
				if to > from && source[to-1] == '\r' {
					to--
				}
				appendText(from, to, true)
				if end == b.cardBodyEnd {
					break
				}
				appendText(end, end+1, true)
				position = end + 1
			}
		} else {
			first := sort.Search(len(leaves), func(j int) bool { return leaves[j].from >= b.Start })
			for _, item := range leaves[first:] {
				if item.from > b.End {
					break
				}
				if item.to > b.End {
					continue
				}
				appendText(item.from, item.to, item.raw)
				if item.linebreak {
					p := item.to
					for p < len(source) && source[p] != '\n' {
						p++
					}
					if p < len(source) {
						v := visible.Len()
						visible.WriteByte('\n')
						l.parts[i] = append(l.parts[i], locatorPart{Span{item.to, p + 1}, Span{v, v + 1}})
					}
				}
			}
		}
		if b.Editable && visible.Len() < len(b.Visible) && strings.HasPrefix(b.Visible, visible.String()) {
			tail := b.Visible[visible.Len():]
			if strings.Trim(tail, " ") == "" && bytes.HasSuffix(source[b.Start:b.End], []byte(tail)) {
				appendText(b.End-len(tail), b.End, true)
			}
		}
		if len(l.parts[i]) == 0 && !(b.Kind == Heading && b.Editable && b.Visible == "") && !b.IsCard() && !(b.Kind == FencedCode && b.Code.Editable) {
			appendText(b.Start, b.End, true)
		}
		b.Visible = visible.String()
	}
	return l
}

func TestH27MergedLocatorMatchesPerRuneReferenceBidirectionally(t *testing.T) {
	samples := []struct {
		name   string
		source string
	}{
		{"escapes-and-entities", "Plain \\*star\\* \\_under\\_ and &amp; &#20013; &#x4E2D; &fjlig; &NotEqualTilde; plus A & B; tail.\n"},
		{"trailing-spaces-affinity", "**重点**  \r\n"},
		{"bom-crlf-cjk-emoji", "\xef\xbb\xbf# 中文标题😀\r\n\r\n段落含中文、English、🚀、👨‍👩‍👧‍👦 与 `code \\* &amp;` 和 [链接](https://example.com/a(b))。\r\n第二行\r\n"},
		{"table-short-rows-crlf", "| Name | **Status** | Note |\r\n| --- | --- | --- |\r\n| 项目A | &amp; \\* &fjlig; | 说明😀 |\r\n| 短行 |\r\n"},
		{"fenced-code-crlf-and-lf", "```go\r\npackage main\r\n\r\nfunc main() { println(\"中文 \\* &amp;\") }\r\n```\r\n\n```txt\nline1\nline2\n```\n"},
		{"callout-frontmatter-raw-math", "---\ntitle: demo\n---\n\n> [!NOTE]\n> 提醒内容 &amp; \\*\n> 第二行\n\n<!-- raw -->\n\nInline $x+y$ and https://example.com/x\n\n$$\na+b\n$$\n"},
		{"nested-markers", "***nested*** [**label** &fjlig;](https://x/a(b)) `` code ``  \n"},
	}

	for _, tc := range samples {
		t.Run(tc.name, func(t *testing.T) {
			src := []byte(tc.source)
			got := NewLocator(src)
			want := newReferencePerRuneLocator(src)

			if len(got.Blocks) != len(want.Blocks) {
				t.Fatalf("blocks=%d, want %d", len(got.Blocks), len(want.Blocks))
			}
			for b := range got.Blocks {
				if got.Blocks[b].Visible != want.Blocks[b].Visible {
					t.Fatalf("block %d visible=%q, want %q", b, got.Blocks[b].Visible, want.Blocks[b].Visible)
				}
				if got.Spans[b] != want.Spans[b] {
					t.Fatalf("block %d span=%+v, want %+v", b, got.Spans[b], want.Spans[b])
				}
				visLen := len(got.Blocks[b].Visible)
				for v := 0; v <= visLen; v++ {
					if gs, ws := got.VisibleToSource(b, v), want.VisibleToSource(b, v); gs != ws {
						t.Fatalf("block %d VisibleToSource(%d)=%d, want %d (parts=%+v)", b, v, gs, ws, got.parts[b])
					}
					if gu, wu := got.VisibleToSourceUpstream(b, v), want.VisibleToSourceUpstream(b, v); gu != wu {
						t.Fatalf("block %d VisibleToSourceUpstream(%d)=%d, want %d (parts=%+v)", b, v, gu, wu, got.parts[b])
					}
				}
				for s := got.Blocks[b].Start; s <= got.Blocks[b].End; s++ {
					if gv, wv := got.SourceToVisible(b, s), want.SourceToVisible(b, s); gv != wv {
						t.Fatalf("block %d SourceToVisible(%d)=%d, want %d (parts=%+v)", b, s, gv, wv, got.parts[b])
					}
				}
			}
		})
	}

	// Verify 1:1 plain runs are genuinely coalesced instead of 1 part per rune.
	plain := []byte("这是一段连续的中英混排普通正文 without escapes or entities.\n")
	merged := NewLocator(plain)
	ref := newReferencePerRuneLocator(plain)
	if len(merged.parts[0]) != 1 {
		t.Fatalf("plain paragraph parts=%d, want 1 (ref=%d)", len(merged.parts[0]), len(ref.parts[0]))
	}
	if len(ref.parts[0]) <= 10 {
		t.Fatalf("unexpected reference part count %d", len(ref.parts[0]))
	}
}

func synthetic200KiBMarkdown() []byte {
	var buf bytes.Buffer
	buf.Grow(212 * 1024)
	prose := "在长篇中英文技术写作与本地优先排版场景下，段落正文通常包含数百字的连续陈述，用于说明架构边界、原文无损回写契约以及跨平台渲染一致性要求。" +
		"Consistent prose runs without escapes or entities allow contiguous 1:1 byte intervals to collapse into a single locatorPart instead of allocating one entry per rune. " +
		"当光标在渲染画布与源码字节之间高频双向映射时，合并连续等长区间能够显著降低单次定位器构建的内存占用与 GC 压力，同时严格保留转义、实体与换行边界。"
	for i := 0; buf.Len() < 205*1024; i++ {
		fmt.Fprintf(&buf, "第 %03d 段正文包含 **加粗关键词%d**、行内代码 `ident_%d(x)` 以及 [参考链接%d](https://example.com/doc/%d)。%s%s\n\n", i, i, i, i, i, prose, prose)
	}
	return buf.Bytes()
}

func TestH27NewLocator200KiBAllocationBudget(t *testing.T) {
	source := synthetic200KiBMarkdown()
	if len(source) < 204800 || len(source) > 215040 {
		t.Fatalf("synthetic document size=%d, want [204800, 215040]", len(source))
	}

	// Warm up any package-level lazy state, then measure allocs/op and B/op.
	_ = NewLocator(source)
	allocs := testing.AllocsPerRun(20, func() {
		l := NewLocator(source)
		if len(l.Blocks) == 0 {
			t.Fatal("empty locator")
		}
	})

	bench := testing.Benchmark(func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			l := NewLocator(source)
			if len(l.Blocks) == 0 {
				b.Fatal("empty locator")
			}
		}
	})
	bytesPerOp := bench.AllocedBytesPerOp()
	t.Logf("NewLocator(200KiB=%dB): AllocsPerRun=%.1f, bench allocs/op=%d, B/op=%d (%.2f MiB)",
		len(source), allocs, bench.AllocsPerOp(), bytesPerOp, float64(bytesPerOp)/(1<<20))

	const maxAllocs = 8000
	const maxBytes = 2 << 20
	if allocs > maxAllocs {
		t.Fatalf("NewLocator(200KiB) allocs/op = %.1f > %d", allocs, maxAllocs)
	}
	if bytesPerOp > maxBytes {
		t.Fatalf("NewLocator(200KiB) B/op = %d > %d (2 MiB)", bytesPerOp, maxBytes)
	}
}

func BenchmarkNewLocator200KiB(b *testing.B) {
	source := synthetic200KiBMarkdown()
	b.ReportAllocs()
	for b.Loop() {
		_ = NewLocator(source)
	}
}

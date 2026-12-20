package markdownedit

import (
	"math/rand"
	"reflect"
	"strings"
	"testing"
)

func equalSnapshotFields(t *testing.T, inc, full *Snapshot) bool {
	t.Helper()
	if inc == nil || full == nil {
		t.Fatalf("nil snapshot: %v %v", inc, full)
	}
	if len(inc.Blocks) != len(full.Blocks) || len(inc.Skeleton) != len(full.Skeleton) || inc.HasLinkDefs != full.HasLinkDefs {
		t.Errorf("shape mismatch: blocks %d/%d skeleton %d/%d linkdefs %v/%v", len(inc.Blocks), len(full.Blocks), len(inc.Skeleton), len(full.Skeleton), inc.HasLinkDefs, full.HasLinkDefs)
		return false
	}
	for i := range full.Blocks {
		x, y := inc.Blocks[i], full.Blocks[i]
		if x.Kind != y.Kind || x.Start != y.Start || x.End != y.End || x.Visible != y.Visible ||
			x.Editable != y.Editable || x.IsCard() != y.IsCard() || x.Styled() != y.Styled() ||
			x.Task != y.Task || x.Checked != y.Checked || x.TaskStart != y.TaskStart ||
			x.HasRawInlineHTML != y.HasRawInlineHTML || x.Comment != y.Comment || x.Code != y.Code ||
			!reflect.DeepEqual(x.List, y.List) || !reflect.DeepEqual(x.Cells, y.Cells) {
			t.Errorf("block %d mismatch\ninc=%+v\nfull=%+v", i, x, y)
			return false
		}
		for _, at := range []int{0, len(y.Visible) / 2, len(y.Visible)} {
			if x.CaretSourceOffset(at) != y.CaretSourceOffset(at) || x.CaretSourceOffsetIn(string(full.Source), at) != y.CaretSourceOffsetIn(string(full.Source), at) {
				t.Errorf("block %d caret %d mismatch: %d/%d", i, at, x.CaretSourceOffset(at), y.CaretSourceOffset(at))
				return false
			}
		}
	}
	for i := range full.Skeleton {
		if !reflect.DeepEqual(inc.Skeleton[i], full.Skeleton[i]) {
			t.Errorf("skeleton %d mismatch: %+v / %+v", i, inc.Skeleton[i], full.Skeleton[i])
			return false
		}
	}
	if string(inc.Source) != string(full.Source) {
		t.Errorf("source mismatch")
		return false
	}
	li, lf := NewLocator(inc.Source), NewLocator(full.Source)
	if len(li.Blocks) != len(lf.Blocks) {
		t.Errorf("locator blocks mismatch %d/%d", len(li.Blocks), len(lf.Blocks))
		return false
	}
	for i := range lf.Blocks {
		limit := len(lf.Blocks[i].Visible)
		for _, at := range []int{0, limit / 2, limit} {
			if li.VisibleToSource(i, at) != lf.VisibleToSource(i, at) || li.VisibleToSourceUpstream(i, at) != lf.VisibleToSourceUpstream(i, at) {
				t.Errorf("locator block %d offset %d mismatch", i, at)
				return false
			}
		}
	}
	return true
}

func visibleEditPatch(t *testing.T, source []byte, block Block, visible string) SourcePatch {
	t.Helper()
	patch, ok := PlanOrdinaryBlockPatch(source, block, visible)
	if !ok {
		t.Fatalf("PlanOrdinaryBlockPatch rejected %q -> %q", block.Visible, visible)
	}
	return patch
}

func TestH76StyledLocalReparseMatchesFullParse(t *testing.T) {
	const (
		para    = "前言 **加粗文字** 与 *斜体*、`code()`、~~删除~~、==高亮==、[链接](https://example.com/a)、$a+b$ 尾声\n\n"
		heading = "## 标题 **粗体** 与 *斜* 和 [链接](https://example.com/b)\n\n"
		quote   = "> 引用 **粗** 与 *斜*、[链接](https://example.com/c)、$x+y$ 结束\n\n"
		suffix  = "后续段落 甲\n\n最后一段 乙\n"
	)
	source := []byte(para + heading + quote + suffix)
	initial := ParseSnapshot(source)
	if len(initial.Blocks) < 5 || !initial.Blocks[0].Styled() || !initial.Blocks[1].Styled() || !initial.Blocks[2].Styled() {
		t.Fatalf("fixture not styled: %+v", initial.Blocks)
	}
	runes := []rune{'中', 'a', 'Z', '😀', '文', 'e'}
	rng := rand.New(rand.NewSource(76))
	localHits := 0
	successes := 0
	for seed := 0; seed < 200; seed++ {
		blockIndex := seed % 3
		block := initial.Blocks[blockIndex]
		visible := []rune(block.Visible)
		if len(visible) == 0 {
			t.Fatalf("seed %d empty visible", seed)
		}
		var patch SourcePatch
		var nextVisible string
		for attempt := 0; attempt < 20; attempt++ {
			pos := rng.Intn(len(visible) + 1)
			if seed%2 == 0 {
				r := runes[rng.Intn(len(runes))]
				nextVisible = string(visible[:pos]) + string(r) + string(visible[pos:])
			} else if len(visible) > 2 {
				pos = 1 + rng.Intn(len(visible)-2)
				nextVisible = string(visible[:pos]) + string(visible[pos+1:])
			} else {
				continue
			}
			p, ok := PlanOrdinaryBlockPatch(source, block, nextVisible)
			if ok {
				patch = p
				break
			}
		}
		if patch.Start == 0 && patch.End == 0 && patch.Text == "" {
			continue
		}
		next, err := initial.Reparse(patch.Start, patch.End, patch.Text, true)
		if err != nil {
			t.Fatalf("seed %d reparse %v: %v", seed, patch, err)
		}
		full := ParseSnapshot(patch.apply(source))
		if !equalSnapshotFields(t, next, full) {
			t.Fatalf("seed %d mismatch block=%d patch=%+v", seed, blockIndex, patch)
		}
		if next.Local {
			localHits++
		}
		successes++
	}
	if successes < 180 || localHits < 120 {
		t.Fatalf("too few styled edits: successes=%d localHits=%d", successes, localHits)
	}

	// Consecutive edits through TypingBuffer exercise the spare double buffer.
	snapshot := initial
	var buffer TypingBuffer
	text := initial.Blocks[0].Visible
	for step := 0; step < 24; step++ {
		inserted := string(runes[step%len(runes)])
		nextText := text + inserted
		patch := visibleEditPatch(t, snapshot.Source, snapshot.Blocks[0], nextText)
		next, err := buffer.Reparse(snapshot, patch.Start, patch.End, patch.Text, Span{Start: patch.Start, End: patch.End})
		if err != nil {
			t.Fatalf("buffer step %d: %v", step, err)
		}
		full := ParseSnapshot(patch.apply(snapshot.Source))
		if !equalSnapshotFields(t, next, full) {
			t.Fatalf("buffer step %d mismatch", step)
		}
		snapshot = next
		text = nextText
	}
}

func TestH77UnstyledBlocksWithLinkDefsFallBackToFullParse(t *testing.T) {
	const def = "\n\n[foo]: https://example.com\n"
	cases := []struct {
		name, source, anchor, text string
	}{
		{"paragraph", "plain" + def, "plain", " [foo]"},
		{"heading", "## plain" + def, "plain", " [foo]"},
		{"quote", "> plain" + def, "plain", " [foo]"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			source := []byte(tc.source)
			start := strings.Index(tc.source, tc.anchor) + len(tc.anchor)
			initial := ParseSnapshot(source)
			if len(initial.Blocks) == 0 || initial.Blocks[0].Styled() {
				t.Fatalf("fixture must start as an unstyled block: %+v", initial.Blocks)
			}
			next, err := initial.Reparse(start, start, tc.text, true)
			if err != nil {
				t.Fatalf("reparse: %v", err)
			}
			full := ParseSnapshot(SourcePatch{Start: start, End: start, Text: tc.text}.apply(source))
			if !full.Blocks[0].Styled() {
				t.Fatalf("full parse did not resolve the shortcut reference: %+v", full.Blocks[0])
			}
			if next.Local {
				t.Fatalf("unstyled %s with link definitions used local reparse", tc.name)
			}
			if !equalSnapshotFields(t, next, full) {
				t.Fatalf("unstyled %s fallback mismatch", tc.name)
			}
			if !reflect.DeepEqual(next.Blocks[0].parts, full.Blocks[0].parts) {
				t.Fatalf("unstyled %s parts differ\nlocal=%#v\nfull=%#v", tc.name, next.Blocks[0].parts, full.Blocks[0].parts)
			}
		})
	}
}

func TestH77StyledEscapeGuardsFallBackWithoutLoss(t *testing.T) {
	type guardCase struct {
		name   string
		source string
		start  int
		end    int
		text   string
	}
	base := "前文 **粗体** 结尾\n\n后文 **粗**\n"
	insertAt := func(src, needle, text string) (int, int, string) {
		at := strings.Index(src, needle)
		if at < 0 {
			t.Fatalf("needle %q missing", needle)
		}
		return at, at, text
	}
	cases := []guardCase{}
	addAt := func(name, src, needle, text string) {
		start, end, text := insertAt(src, needle, text)
		cases = append(cases, guardCase{name, src, start, end, text})
	}
	addAt("double-enter", base, "前文", "\n\n")
	addAt("four-spaces", base, "前文", "    ")
	addAt("tab-indent", base, "前文", "\t")
	addAt("fence-backtick", base, "前文", "```go\n")
	addAt("fence-tilde", base, "前文", "~~~\n")
	addAt("quote-marker", base, "前文", "> ")
	addAt("bullet-dash", base, "前文", "- ")
	addAt("bullet-star", base, "前文", "* ")
	addAt("bullet-plus", base, "前文", "+ ")
	addAt("ordered-dot", base, "前文", "1. ")
	addAt("ordered-paren", base, "前文", "1) ")
	addAt("atx-marker", base, "前文", "# ")
	addAt("display-math", base, "前文", "$$")
	addAt("math-bracket", base, "前文", `\[`)
	addAt("math-begin", base, "前文", `\begin{`)
	addAt("directive", base, "前文", ":::")
	addAt("setext-equals", base, "前文", "===")
	addAt("rule-dash", base, "前文", "---")
	addAt("rule-star", base, "前文", "***")
	addAt("rule-underscore", base, "前文", "___")
	addAt("pipe-newline", "第一行 **粗**\n第二行\n\n后文\n", "第一行", "|")
	pipeAt := strings.Index(base, "结尾") + len("结尾")
	cases = append(cases, guardCase{"pipe-edge", base, pipeAt, pipeAt, "|"})
	addAt("html-mark", base, "前文", "<mark>x</mark>")
	addAt("image", base, "前文", "![img](a.png)")
	addAt("footnote", base, "前文", "[^1]")
	addAt("link-def", base, "前文", "[id]: https://example.com")
	addAt("callout", base, "前文", "[!NOTE]")
	cases = append(cases,
		guardCase{"setext-heading", "标题 **粗**\n===\n\n后文\n", 2, 2, "新"},
		guardCase{"quote-prefix", "> 引用 **粗**\n\n后文\n", 0, 0, "改"},
		guardCase{"quote-lazy", "> 第一行 **粗**\n第二行\n\n后文\n", 2, 2, "新"},
		guardCase{"heading-prefix", "## 标题 **粗**\n\n后文\n", 0, 0, "改"},
		guardCase{"delete-block", base, 0, len("前文 **粗体** 结尾"), ""},
		guardCase{"linkdef-brackets", "前文 **粗**\n\n[id]: https://example.com\n", 0, 0, "[foo]"},
	)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			source := []byte(tc.source)
			initial := ParseSnapshot(source)
			if tc.start < 0 || tc.end < tc.start || tc.end > len(source) {
				t.Fatalf("bad case range %d..%d len=%d", tc.start, tc.end, len(source))
			}
			next, err := initial.Reparse(tc.start, tc.end, tc.text, true)
			if err != nil {
				updated := SourcePatch{Start: tc.start, End: tc.end, Text: tc.text}.apply(source)
				full := ParseSnapshot(updated)
				if len(initial.Blocks) > 0 && len(full.Blocks) > 0 {
					// A structural escape may legitimately fail the outside-skeleton guard.
					return
				}
				t.Fatalf("reparse error: %v", err)
			}
			updated := SourcePatch{Start: tc.start, End: tc.end, Text: tc.text}.apply(source)
			full := ParseSnapshot(updated)
			if next.Local {
				t.Fatalf("guard %s unexpectedly used local reparse", tc.name)
			}
			if !equalSnapshotFields(t, next, full) {
				t.Fatalf("guard %s fallback mismatch", tc.name)
			}
		})
	}
}

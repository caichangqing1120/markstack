package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"

	"markstack/internal/markdownedit"
)

// The D19 performance baseline parses the same deterministic samples every run.
// Sizes are exact; the generator mixes the block kinds the rendered paint path
// meets (headings, inline styling, lists, quotes, tables, fenced code, CJK).
const (
	markdownParseSampleSmall = 10 << 10  // 10 KiB
	markdownParseSampleMid   = 100 << 10 // 100 KiB
	markdownParseSampleLarge = 1 << 20   // 1 MiB
)

// Pinned sample digests make the benchmark input reproducible: if the generator
// changes shape, this test fails before anyone compares two baselines.
const (
	markdownParseSmallDigest = "542fdc32455b9fc2b91341e3d8dc194eb9e7759271979f2828952c198944e48f"
	markdownParseMidDigest   = "8e0677766a2d7c5399f4b0af2fb7bd3c04ece2f2fed5676b45234fb7d7188783"
	markdownParseLargeDigest = "2997dc1633795bba19c65e6a08bf2b59ffbc3f787c814dd21789508e8e263943"
	markdownParseLongDigest  = "2b9b28764c080b292574a1d751e2faeed54370761a87818eb8e568eeb13880d9"
)

type markdownParseSample struct {
	name   string
	source []byte
}

// markdownParseSamples builds the D19 parse corpus: three sizes of mixed
// Markdown and one long single-line paragraph, each exactly its stated size.
func markdownParseSamples() []markdownParseSample {
	return []markdownParseSample{
		{name: "10KiB", source: mixedMarkdownSample(markdownParseSampleSmall)},
		{name: "100KiB", source: mixedMarkdownSample(markdownParseSampleMid)},
		{name: "1MiB", source: mixedMarkdownSample(markdownParseSampleLarge)},
		{name: "100KiB-long-line", source: longLineMarkdownSample(markdownParseSampleMid)},
	}
}

// mixedMarkdownSample writes mixed blocks until the buffer reaches size, cuts on
// a UTF-8 boundary and pads with newlines so the sample is exactly size bytes of
// valid UTF-8 Markdown. Every block variant appears in a fixed rotation, so the
// bytes are identical on every run and every machine.
func mixedMarkdownSample(size int) []byte {
	var builder strings.Builder
	builder.Grow(size + 512)
	for block := 0; builder.Len() < size; block++ {
		switch block % 7 {
		case 0:
			fmt.Fprintf(&builder, "## 章节 %d：中文标题与 English Heading\n\n", block)
		case 1:
			fmt.Fprintf(&builder, "正文段落 %d 包含中文、Latin words、**加粗强调**与*斜体*，以及 [链接](https://example.com/%d)。\n\n", block, block)
		case 2:
			fmt.Fprintf(&builder, "- 列表项 %d\n- second item with `inline code`\n\n", block)
		case 3:
			fmt.Fprintf(&builder, "> 引用段落 %d：引用内容包含中文与 Latin words。\n\n", block)
		case 4:
			fmt.Fprintf(&builder, "| 列 A | 列 B | 列 C |\n| --- | --- | --- |\n| %d | value %d | 中文 |\n\n", block, block)
		case 5:
			fmt.Fprintf(&builder, "```go\nfunc f%d() int { return %d }\n```\n\n", block, block)
		default:
			builder.WriteString("长段落中文内容 with Latin and 数字 1234567890 的重复内容。\n\n")
		}
	}
	return clampMarkdownSample(builder.String(), size, "\n")
}

// longLineMarkdownSample is one paragraph with no line break, the worst case for
// inline wrapping code that the renderer meets after parsing.
func longLineMarkdownSample(size int) []byte {
	unit := "长行中文 with Latin words 和 **强调** 与 *斜体*，用于压测单行排版。"
	var builder strings.Builder
	builder.Grow(size + 4*len(unit))
	for builder.Len() < size {
		builder.WriteString(unit)
	}
	return clampMarkdownSample(builder.String(), size, " ")
}

func clampMarkdownSample(value string, size int, pad string) []byte {
	value = strings.ToValidUTF8(value, "")
	if len(value) > size {
		cut := size
		for cut > 0 && !utf8.RuneStart(value[cut]) {
			cut--
		}
		value = value[:cut]
	}
	if len(value) < size {
		value += strings.Repeat(pad, size-len(value))
	}
	return []byte(value)
}

// TestMarkdownPerformanceSamplesAreDeterministic pins the benchmark corpus: the
// same bytes, size and SHA-256 on every run. The benchmark logs these values, so
// a recorded baseline can be reproduced from this test alone.
func TestMarkdownPerformanceSamplesAreDeterministic(t *testing.T) {
	want := map[string]struct {
		size   int
		digest string
	}{
		"10KiB":            {markdownParseSampleSmall, markdownParseSmallDigest},
		"100KiB":           {markdownParseSampleMid, markdownParseMidDigest},
		"1MiB":             {markdownParseSampleLarge, markdownParseLargeDigest},
		"100KiB-long-line": {markdownParseSampleMid, markdownParseLongDigest},
	}
	built := markdownParseSamples()
	if len(built) != len(want) {
		t.Fatalf("samples=%d, want %d", len(built), len(want))
	}
	for _, sample := range built {
		expected, ok := want[sample.name]
		if !ok {
			t.Fatalf("unexpected sample %q", sample.name)
		}
		if len(sample.source) != expected.size {
			t.Errorf("sample %s bytes=%d, want %d", sample.name, len(sample.source), expected.size)
		}
		if !utf8.Valid(sample.source) {
			t.Errorf("sample %s is not valid UTF-8", sample.name)
		}
		digest := fmt.Sprintf("%x", sha256.Sum256(sample.source))
		if digest != expected.digest {
			t.Errorf("sample %s sha256=%s, want %s", sample.name, digest, expected.digest)
		}
		var document markdown.Document
		document.Parse(string(sample.source))
		if len(document.Blocks) == 0 {
			t.Errorf("sample %s rendered blocks=0", sample.name)
		}
		if blocks := markdownedit.Parse(sample.source); len(blocks) == 0 {
			t.Errorf("sample %s source blocks=0", sample.name)
		}
	}
	again := markdownParseSamples()
	for index := range built {
		if string(built[index].source) != string(again[index].source) {
			t.Fatalf("sample %s is not deterministic", built[index].name)
		}
	}
}

// BenchmarkMarkdownParse measures the parse path the rendered view runs on every
// paint: the Viva Markdown document parse that produces the rendered blocks and
// the markdownedit source-range parse that maps them back to bytes
// (paintPreview calls both, and so does BenchmarkMarkdownParse's app-paint
// sub-benchmark). The render and blocks sub-benchmarks attribute the cost.
func BenchmarkMarkdownParse(b *testing.B) {
	b.Logf("environment: goos=%s goarch=%s go=%s", runtime.GOOS, runtime.GOARCH, runtime.Version())
	for _, sample := range markdownParseSamples() {
		sample := sample
		source := sample.source
		text := string(source)
		digest := sha256.Sum256(source)
		b.Run(sample.name, func(b *testing.B) {
			b.Logf("sample name=%s bytes=%d sha256=%x", sample.name, len(source), digest)
			b.Run("render", func(b *testing.B) {
				b.SetBytes(int64(len(source)))
				b.ReportAllocs()
				var document markdown.Document
				b.ResetTimer()
				for range b.N {
					document.Parse(text)
				}
			})
			b.Run("blocks", func(b *testing.B) {
				b.SetBytes(int64(len(source)))
				b.ReportAllocs()
				b.ResetTimer()
				for range b.N {
					markdownedit.Parse(source)
				}
			})
			b.Run("app-paint", func(b *testing.B) {
				b.SetBytes(int64(len(source)))
				b.ReportAllocs()
				var document markdown.Document
				b.ResetTimer()
				for range b.N {
					document.Parse(text)
					markdownedit.Parse(source)
				}
			})
		})
	}
}

func BenchmarkRenderedMarkdownEditRoundTrip(b *testing.B) {
	stateDir := b.TempDir()
	for _, name := range []string{"SETTINGS", "RECOVERY", "SESSION", "RECENT"} {
		b.Setenv("MARKSTACK_"+name+"_PATH", filepath.Join(stateDir, strings.ToLower(name)+".json"))
	}
	paragraph := strings.TrimSpace(strings.Repeat("Mixed 中文段落 alpha beta 字素 e\u0301 tail. ", 256))
	source := "# Title\r\n\r\n" + paragraph + "\r\n\r\n- [ ] Task\r\n"
	state := newModel()
	state.session.Current().Replace(source)
	state.mode = renderedMode
	var canvas gfx.Canvas
	driver, err := app.NewDriver(newConfig(state), &canvas)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(driver.Close)
	if err := driver.Resize(740, 520); err != nil {
		b.Fatal(err)
	}
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == renderedRows.At(1) {
			if err := driver.Click(hit.Bounds.X+10, hit.Bounds.Y+10); err != nil {
				b.Fatal(err)
			}
			break
		}
	}
	if !state.rich.active || !state.rich.wrapped || state.rich.input.String() != paragraph {
		b.Fatal("wrapped paragraph is not active")
	}
	if err := driver.SelectText(0, 0); err != nil {
		b.Fatal(err)
	}
	const inserted = "新"
	if err := driver.Type(inserted); err != nil {
		b.Fatal(err)
	}
	if state.session.Current().Text() != "# Title\r\n\r\n"+inserted+paragraph+"\r\n\r\n- [ ] Task\r\n" {
		b.Fatal("insertion did not update source bytes")
	}
	if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
		b.Fatal(err)
	}
	if state.session.Current().Text() != source {
		b.Fatal("Backspace did not restore source bytes")
	}
	b.SetBytes(int64(len(paragraph)))
	b.ReportAllocs()
	for b.Loop() {
		if err := driver.Type(inserted); err != nil {
			b.Fatal(err)
		}
		if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
			b.Fatal(err)
		}
	}
	if state.session.Current().Text() != source {
		b.Fatal("edit round trip changed source bytes")
	}
}

func TestLargePreviewAllocatesLayoutOnlyWhenMaterialized(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	doc := s.session.Current()
	source := strings.Repeat("正文段落\n\n", lazyPreviewThreshold+100) + "末段正文\n"
	doc.ResetCleanContent("长文.md", source)
	clickID(t, d, readModeID)
	blocks := s.preview.blocks
	last := len(blocks) - 1
	if last <= lazyPreviewThreshold || !blocks[last].lazyPending || !blocks[last-1].lazyPending {
		t.Fatal("expected offscreen rows to remain lazy")
	}
	if &blocks[last].view != &blocks[last-1].view || &blocks[0].view == &blocks[1].view {
		t.Fatal("only rows awaiting layout may share the empty view")
	}
	if err := d.Scroll(gfx.ScrollEvent{X: s.previewRect.X + 12, Y: s.previewRect.Y + 24, DeltaY: 100000, Precise: true}); err != nil {
		t.Fatal(err)
	}
	if blocks[last].lazyPending || &blocks[last].view == &blocks[last-1].view || blocks[last].view.PlainText() != "末段正文" {
		t.Fatal("scrolling did not create independent views for newly visible rows")
	}
	if blocks[last/2].view.TextLen() != 0 || blocks[0].view.PlainText() != "正文段落" {
		t.Fatal("materializing one row overwrote another")
	}
}

func TestLargeFileCacheHitInRenderedAndSourceMode(t *testing.T) {
	stateDir := t.TempDir()
	for _, name := range []string{"SETTINGS", "RECOVERY", "SESSION", "RECENT", "AI_CONFIG"} {
		t.Setenv("MARKSTACK_"+name+"_PATH", filepath.Join(stateDir, strings.ToLower(name)+".json"))
	}
	sample := string(mixedMarkdownSample(200 << 10))
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	state.session.Current().Replace(sample)
	state.mode = renderedMode
	state.panes.Sidebar = false
	state.panes.Outline = true
	var canvas gfx.Canvas
	driver, err := app.NewDriver(newConfig(state), &canvas)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	if err := driver.Resize(1080, 720); err != nil {
		t.Fatal(err)
	}
	layoutKey := state.preview.layoutKey
	formatBefore := state.formatCache
	outlineEntries := len(state.outlines)
	if outlineEntries == 0 || layoutKey == (previewLayoutKey{}) || len(state.preview.blocks) < 100 {
		t.Fatalf("large file did not render expected blocks: blocks=%d outlines=%d", len(state.preview.blocks), outlineEntries)
	}
	for range 5 {
		if err := driver.Scroll(gfx.ScrollEvent{X: state.previewRect.X + 40, Y: state.previewRect.Y + 80, DeltaY: 120, Precise: true}); err != nil {
			t.Fatal(err)
		}
		if state.preview.layoutKey != layoutKey {
			t.Fatal("rendered scroll invalidated preview layoutKey")
		}
		if state.formatCache.source != formatBefore.source {
			t.Fatal("rendered scroll invalidated toolbar format cache")
		}
	}
	if err := driver.Scroll(gfx.ScrollEvent{X: state.previewRect.X + 40, Y: state.previewRect.Y + 80, DeltaY: -10000, Precise: true}); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedRows.At(1))
	if !state.rich.active || state.rich.input == nil {
		t.Fatal("failed to activate paragraph in large file")
	}
	prevStyle := state.preview.reuse.prevStyleKey
	prevBlockCount := len(state.preview.blocks)
	reusedSamples := make(map[int]string)
	for i := 5; i < min(15, prevBlockCount); i++ {
		if !state.preview.blocks[i].lazyPending && state.preview.blocks[i].cacheValid {
			reusedSamples[i] = state.preview.blocks[i].cacheRaw
		}
	}
	if len(reusedSamples) == 0 {
		t.Fatal("expected materialized cached blocks in viewport")
	}
	if prevBlockCount > lazyPreviewThreshold && !state.preview.blocks[prevBlockCount-1].lazyPending {
		t.Fatal("expected far offscreen block to remain lazyPending")
	}
	if err := driver.Type("Z"); err != nil {
		t.Fatal(err)
	}
	if state.preview.reuse.prevStyleKey != prevStyle || len(state.preview.blocks) != prevBlockCount {
		t.Fatalf("unexpected style/block delta after 1-char edit: blocks %d->%d", prevBlockCount, len(state.preview.blocks))
	}
	for i, raw := range reusedSamples {
		if state.preview.blocks[i].lazyPending || !state.preview.blocks[i].cacheValid || state.preview.blocks[i].cacheRaw != raw {
			t.Fatalf("block %d did not preserve cache validity after editing block 1", i)
		}
	}
	if prevBlockCount > lazyPreviewThreshold && !state.preview.blocks[prevBlockCount-1].lazyPending {
		t.Fatal("1-char edit eagerly laid out far offscreen block")
	}
}

// Reusing a retired frame must not shift the projection still on screen.
func TestLargeFileTypingReusesOnlyRetiredProjection(t *testing.T) {
	for _, prefix := range []string{"", "> "} {
		t.Run("prefix="+prefix, func(t *testing.T) {
			s, driver := testDriver(t)
			defer s.shutdownBackground()
			s.mode = renderedMode
			doc := s.session.Current()
			source := "# 标题\r\n\r\n" + prefix + "正文 alpha\r\n\r\n" + string(mixedMarkdownSample(300<<10))
			doc.ResetCleanContent("长文.md", source)
			if err := driver.Resize(1080, 720); err != nil {
				t.Fatal(err)
			}
			initial := &s.preview.sourceBlocks[0]
			clickID(t, driver, renderedRows.At(1))
			if !s.rich.active {
				t.Fatal("the editor did not activate")
			}
			if &s.preview.sourceBlocks[0] != initial || s.rich.commandSnapshot == nil || &s.rich.commandSnapshot.Blocks[0] != initial {
				t.Error("focusing the paragraph did not reuse the parsed source for the first edit")
			}
			s.rich.input.MoveTo(1, false)
			at := strings.Index(source, "正文") + len("正")
			var frames [2]*markdownedit.Block
			var inserted string
			for i, value := range []string{"a", "中", "x", "语", "指", "7", "。"} {
				prev := s.preview.sourceBlocks
				last := prev[len(prev)-1].End
				if err := driver.Type(value); err != nil {
					t.Fatal(err)
				}
				inserted += value
				next := s.preview.sourceBlocks
				if len(next) != len(prev) || next[len(next)-1].End != last+len(value) || prev[len(prev)-1].End != last {
					t.Fatalf("edit %d shifted the wrong projection", i)
				}
				if s.preview.source != doc.Text() || doc.Text() != source[:at]+inserted+source[at:] {
					t.Fatalf("edit %d did not reach the source and preview", i)
				}
				if i >= 2 && frames[i%2] != &next[0] {
					t.Fatalf("edit %d replaced an entire document of %d blocks", i, len(next))
				}
				frames[i%2] = &next[0]
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || doc.Text() != source || s.preview.source != source {
				t.Fatalf("undo did not restore the source and preview: %v", err)
			}
			if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'z'); err != nil || doc.Text() != source[:at]+inserted+source[at:] || s.preview.source != doc.Text() {
				t.Fatalf("redo did not restore the source and preview: %v", err)
			}
		})
	}
}

func BenchmarkLargeFilePaintAndScroll(b *testing.B) {
	sample := string(mixedMarkdownSample(200 << 10))
	setup := func(b *testing.B, mode viewMode) (*model, *app.Driver) {
		stateDir := b.TempDir()
		for _, name := range []string{"SETTINGS", "RECOVERY", "SESSION", "RECENT", "AI_CONFIG"} {
			b.Setenv("MARKSTACK_"+name+"_PATH", filepath.Join(stateDir, strings.ToLower(name)+".json"))
		}
		state := newModel()
		b.Cleanup(state.shutdownBackground)
		state.session.Current().Replace(sample)
		state.mode = mode
		state.panes.Sidebar = false
		var canvas gfx.Canvas
		driver, err := app.NewDriver(newConfig(state), &canvas)
		if err != nil {
			b.Fatal(err)
		}
		b.Cleanup(driver.Close)
		if err := driver.Resize(1080, 720); err != nil {
			b.Fatal(err)
		}
		return state, driver
	}
	b.Run("rendered-scroll", func(b *testing.B) {
		state, driver := setup(b, renderedMode)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			delta := float32(60)
			if i%20 >= 10 {
				delta = -60
			}
			if err := driver.Scroll(gfx.ScrollEvent{X: state.previewRect.X + 40, Y: state.previewRect.Y + 80, DeltaY: delta, Precise: true}); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("source-paint", func(b *testing.B) {
		state, driver := setup(b, editMode)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			delta := float32(60)
			if i%20 >= 10 {
				delta = -60
			}
			if err := driver.Scroll(gfx.ScrollEvent{X: state.sourceRect.X + 40, Y: state.sourceRect.Y + 80, DeltaY: delta, Precise: true}); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("rendered-1char-edit", func(b *testing.B) {
		state, driver := setup(b, renderedMode)
		for _, hit := range driver.Snapshot().Hits {
			if hit.ID == renderedRows.At(1) {
				if err := driver.Click(hit.Bounds.X+10, hit.Bounds.Y+10); err != nil {
					b.Fatal(err)
				}
				break
			}
		}
		if !state.rich.active {
			b.Fatal("paragraph did not activate")
		}
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			if err := driver.Type("x"); err != nil {
				b.Fatal(err)
			}
			if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func TestLargeFileTypingLatencyBudget(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping large-file typing latency budget in -short mode")
	}
	const (
		warmupPairs   = 4
		measuredPairs = 30 // n=60 samples (Type + Backspace per pair)
	)
	for _, spec := range []struct {
		name      string
		size      int
		p50Budget time.Duration
		p95Budget time.Duration
	}{
		{"1MiB", 1 << 20, 10 * time.Millisecond, 16 * time.Millisecond},
		{"5MiB", 5 << 20, 22 * time.Millisecond, 33 * time.Millisecond},
	} {
		t.Run(spec.name, func(t *testing.T) {
			stateDir := t.TempDir()
			for _, name := range []string{"SETTINGS", "RECOVERY", "SESSION", "RECENT", "AI_CONFIG"} {
				t.Setenv("MARKSTACK_"+name+"_PATH", filepath.Join(stateDir, strings.ToLower(name)+".json"))
			}
			t.Setenv("VIVA_HEADLESS", "1")
			sample := string(mixedMarkdownSample(spec.size))
			state := newModel()
			t.Cleanup(state.shutdownBackground)
			state.session.Current().Replace(sample)
			state.mode = renderedMode
			var canvas gfx.Canvas
			driver, err := app.NewDriver(newConfig(state), &canvas)
			if err != nil {
				t.Fatal(err)
			}
			defer driver.Close()
			if err := driver.Resize(1080, 720); err != nil {
				t.Fatal(err)
			}
			targetRows := make([]struct {
				label string
				index int
			}, 0, 2)
			for index, b := range state.parsed.Blocks {
				if b.Kind == markdown.Paragraph && b.Quote == 0 && len(state.parsed.Spans(&state.parsed.Blocks[index])) == 1 && !strings.ContainsAny(b.Text, "\n") {
					targetRows = append(targetRows, struct {
						label string
						index int
					}{label: "paragraph", index: index})
					break
				}
			}
			for index, b := range state.parsed.Blocks {
				if b.Kind == markdown.Paragraph && b.Quote > 0 && len(state.parsed.Spans(&state.parsed.Blocks[index])) == 1 && !strings.ContainsAny(b.Text, "\n") {
					targetRows = append(targetRows, struct {
						label string
						index int
					}{label: "quote", index: index})
					break
				}
			}
			if len(targetRows) != 2 {
				t.Fatalf("missing plain paragraph or quote in sample: got %d targets", len(targetRows))
			}
			for _, target := range targetRows {
				clickID(t, driver, renderedRows.At(target.index))
				if !state.rich.active || state.mode != renderedMode {
					t.Fatalf("%s row %d did not activate: active=%v mode=%v", target.label, target.index, state.rich.active, state.mode)
				}
				// Warm incremental frames and flush setup garbage before timing so
				// shared-VM GC pauses from loading the sample do not skew tail latency.
				for range warmupPairs {
					if err := driver.Type("w"); err != nil {
						t.Fatal(err)
					}
					if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
						t.Fatal(err)
					}
				}
				runtime.GC()
				latencies := make([]time.Duration, 0, measuredPairs*2)
				for range measuredPairs {
					t0 := time.Now()
					if err := driver.Type("a"); err != nil {
						t.Fatal(err)
					}
					latencies = append(latencies, time.Since(t0))
					t1 := time.Now()
					if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
						t.Fatal(err)
					}
					latencies = append(latencies, time.Since(t1))
				}
				slices.Sort(latencies)
				p50 := latencies[len(latencies)/2]
				p95 := latencies[(len(latencies)*95-1)/100]
				p50Budget := spec.p50Budget
				p95Budget := spec.p95Budget
				if os.Getenv("CI") != "" {
					// Shared CI runners have slower single-core throughput and occasional
					// hypervisor scheduling spikes; keep p50 tighter to catch steady-state
					// regressions while 4x p95 absorbs isolated VM jitter.
					p50Budget *= 3
					p95Budget *= 4
				}
				t.Logf("%s (%s) typing latency (n=%d): p50=%v (budget<%v) p95=%v (budget<%v)", spec.name, target.label, len(latencies), p50, p50Budget, p95, p95Budget)
				if raceDetectorEnabled {
					t.Logf("%s (%s): skipping strict wall-clock p50/p95 budget under -race instrumentation", spec.name, target.label)
					continue
				}
				if p50 >= p50Budget {
					t.Fatalf("%s (%s) typing p50 %v >= budget %v (p95=%v, all=%v)", spec.name, target.label, p50, p50Budget, p95, latencies)
				}
				if p95 >= p95Budget {
					t.Fatalf("%s (%s) typing p95 %v >= budget %v (p50=%v, all=%v)", spec.name, target.label, p95, p95Budget, p50, latencies)
				}
			}
		})
	}
}

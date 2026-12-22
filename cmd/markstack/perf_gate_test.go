//go:build vivahead && perfgate

package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/markdown"

	"markstack/internal/corpus"
	"markstack/internal/lru"
	"markstack/internal/workspace"
)

func perfMultiplier() time.Duration {
	if os.Getenv("CI") != "" {
		return 4
	}
	return 1
}

func percentile99(durs []time.Duration) time.Duration {
	cp := slices.Clone(durs)
	slices.Sort(cp)
	idx := (len(cp)*99 - 1) / 100
	if idx < 0 {
		idx = 0
	}
	return cp[idx]
}

// TestPerfGateMatrix enforces all 6 plan §M26-H performance budgets.
func TestPerfGateMatrix(t *testing.T) {
	mult := perfMultiplier()

	// 1. Cold headless startup to interactive (< 400ms ref / < 1.6s CI)
	tStart := time.Now()
	state, hs, driver, _ := openV05HeadlessSession(t, 1280, 820)
	t.Cleanup(state.shutdownBackground)
	_ = hs.Frame()
	_ = driver.Snapshot()
	coldDur := time.Since(tStart)
	coldBudget := 400 * time.Millisecond * mult
	t.Logf("cold_startup=%v (budget<%v)", coldDur, coldBudget)
	if coldDur >= coldBudget {
		t.Fatalf("cold startup %v >= %v", coldDur, coldBudget)
	}

	// 2 & 3. Typing latency p99 on 100 KB (< 8ms ref / < 32ms CI) and 1 MiB (< 16ms ref / < 64ms CI)
	for _, spec := range []struct {
		name   string
		bytes  int
		budget time.Duration
	}{
		{"100KB", 100 << 10, 8 * time.Millisecond * mult},
		{"1MiB", 1 << 20, 16 * time.Millisecond * mult},
	} {
		chunk := "中文长文排版性能基准测试段落 MarkStack native editor.\n\n"
		body := strings.Repeat(chunk, spec.bytes/len(chunk)+1)
		doc := state.session.Current()
		doc.ResetCleanContent(spec.name+".md", body)
		state.mode = editMode
		state.resetDocumentView()
		doc.Editor.MoveTo(doc.Editor.RuneCount()/2, false)
		_ = hs.Frame()

		const samples = 40
		durs := make([]time.Duration, 0, samples)
		for range samples {
			t0 := time.Now()
			if _, err := state.onMarkdownSourceTextEvent(app.TextEvent{Kind: app.TextInsert, Text: "a"}); err != nil {
				t.Fatal(err)
			}
			durs = append(durs, time.Since(t0))
		}
		p99 := percentile99(durs)
		t.Logf("typing_%s p99=%v (budget<%v)", spec.name, p99, spec.budget)
		if p99 >= spec.budget {
			t.Fatalf("typing %s p99 %v >= %v", spec.name, p99, spec.budget)
		}
	}

	// 4. Open 5 MiB document (< 1s ref / < 4s CI)
	bigPath := filepath.Join(t.TempDir(), "big-5mb.md")
	if err := os.WriteFile(bigPath, corpus.BuildLargeDocument(), 0o644); err != nil {
		t.Fatal(err)
	}
	tOpen := time.Now()
	if _, err := state.session.Open(bigPath); err != nil {
		t.Fatal(err)
	}
	_ = hs.Frame()
	openDur := time.Since(tOpen)
	openBudget := 1 * time.Second * mult
	t.Logf("open_5MB=%v (budget<%v)", openDur, openBudget)
	if openDur >= openBudget {
		t.Fatalf("open 5MB %v >= %v", openDur, openBudget)
	}

	// 5. 5,000-note vault [[jgsj completion p99 (< 16ms ref / < 64ms CI) with 0 FS calls on keystrokes!
	vaultDir := t.TempDir()
	for i := range 5000 {
		sub := filepath.Join(vaultDir, fmt.Sprintf("f%02d", i/250))
		if i%250 == 0 {
			_ = os.MkdirAll(sub, 0o755)
		}
		name := fmt.Sprintf("note-%05d.md", i)
		content := "# Note\n\nBody.\n"
		if i == 4999 {
			name = "架构设计方案.md"
			content = "# 系统架构设计方案\n\n## 核心模块\n"
		}
		_ = os.WriteFile(filepath.Join(sub, name), []byte(content), 0o644)
	}
	idx := workspace.OpenVaultIndex(context.Background(), vaultDir, workspace.VaultIndexOptions{DisableWatcher: true})
	defer idx.Close()
	if err := idx.WaitReady(context.Background()); err != nil {
		t.Fatal(err)
	}
	w0, s0, r0 := idx.FSCallCounts()
	matchDurs := make([]time.Duration, 0, 50)
	for range 50 {
		t0 := time.Now()
		cands := idx.Snapshot().MatchWikilinks("jgsj", 12)
		matchDurs = append(matchDurs, time.Since(t0))
		if len(cands) == 0 {
			t.Fatal("expected jgsj match in 5,000-note vault")
		}
	}
	w1, s1, r1 := idx.FSCallCounts()
	if w1 != w0 || s1 != s0 || r1 != r0 {
		t.Fatalf("5k wikilink match issued FS calls: (%d,%d,%d) -> (%d,%d,%d)", w0, s0, r0, w1, s1, r1)
	}
	matchP99 := percentile99(matchDurs)
	matchBudget := 16 * time.Millisecond * mult
	t.Logf("wikilink_5k_p99=%v (budget<%v, fsCalls=0)", matchP99, matchBudget)
	if matchP99 >= matchBudget {
		t.Fatalf("5k wikilink p99 %v >= %v", matchP99, matchBudget)
	}

	// 6. 10-tab idle heap (< 200 MiB ref / < 400 MiB CI)
	tabDir := t.TempDir()
	for i := range 10 {
		p := filepath.Join(tabDir, fmt.Sprintf("tab-%02d.md", i))
		_ = os.WriteFile(p, []byte(strings.Repeat("# Heading\n\nParagraph text 中文测试。\n\n", 100)), 0o644)
		_, _ = state.session.Open(p)
	}
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	heapBudget := uint64(200 << 20)
	if os.Getenv("CI") != "" {
		heapBudget = 400 << 20
	}
	t.Logf("idle_10tab_heap=%.1f MiB (budget<%.0f MiB)", float64(ms.HeapAlloc)/(1<<20), float64(heapBudget)/(1<<20))
	if ms.HeapAlloc >= heapBudget {
		t.Fatalf("10-tab heap %d >= %d", ms.HeapAlloc, heapBudget)
	}
}

func percentileDur(durs []time.Duration, pct int) time.Duration {
	cp := slices.Clone(durs)
	slices.Sort(cp)
	idx := (len(cp)*pct - 1) / 100
	if idx < 0 {
		idx = 0
	}
	if idx >= len(cp) {
		idx = len(cp) - 1
	}
	return cp[idx]
}

func buildRenderedIMECorpus(targetBytes int) string {
	var sb strings.Builder
	sb.Grow(targetBytes + 4096)
	sec := 0
	for sb.Len() < targetBytes {
		sec++
		fmt.Fprintf(&sb, "第%d节普通中英混排段落 MarkStack native editor IME composition benchmark paragraph.\n\n", sec)
		fmt.Fprintf(&sb, "## 二级标题 Section %d\n\n", sec)
		fmt.Fprintf(&sb, "紧随标题之后的正文段落用于验证后续块 top 与 H1/H2 分隔线 rule 同步平移。\n\n")
		if sec%4 == 0 {
			fmt.Fprintf(&sb, "# 一级标题 Chapter %d\n\n", sec/4)
		}
	}
	return sb.String()
}

func buildRenderedIMEMixed1MiBCorpus(imgRel string) string {
	var sb strings.Builder
	sb.Grow((1 << 20) + 8192)
	sb.WriteString("混合长文文首普通中英混排段落用于本地预编辑投影验证 MarkStack IME.\n\n")
	sb.WriteString("## 混合长文二级标题 Heading\n\n")
	sb.WriteString("含**加粗**跨样式与[链接](https://example.com)回退段落。\n\n")
	sb.WriteString("含行内公式 $a^2 + b^2 = c^2$ 的回退段落。\n\n")
	for i := range 20 {
		fmt.Fprintf(&sb, "![示例图%d](%s)\n\n", i+1, imgRel)
		fmt.Fprintf(&sb, "$$\nE_%d = \\frac{a + b}{c + %d}\n$$\n\n", i+1, i+1)
		if i < 10 {
			fmt.Fprintf(&sb, "| 列A | 列B | 列C |\n| --- | --- | --- |\n| 数据%d | Beta | 100 |\n| 中文%d | Gamma | 200 |\n\n", i+1, i+1)
		}
	}
	sec := 0
	for sb.Len() < 1<<20 {
		sec++
		fmt.Fprintf(&sb, "混合长文补充段落第%d段 MarkStack native editor mixed document corpus.\n\n", sec)
		fmt.Fprintf(&sb, "## 混合二级标题 %d\n\n", sec)
	}
	return sb.String()
}

func settleFrame(t *testing.T, state *model, hs *headless.Session, driver *app.Driver) {
	t.Helper()
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := hs.Rest(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
}

func activatePlainParagraphForIME(t *testing.T, state *model, hs *headless.Session, driver *app.Driver, idx int) {
	t.Helper()
	if idx < 0 || idx >= len(state.preview.blocks) {
		t.Fatalf("paragraph index %d out of bounds (blocks=%d)", idx, len(state.preview.blocks))
	}
	state.previewScroll = max(0, state.preview.blocks[idx].top-200)
	settleFrame(t, state, hs, driver)
	res := state.activateRendered(idx)
	if !state.rich.active || state.rich.index != idx {
		t.Fatalf("failed to activate block %d (res=%+v)", idx, res)
	}
	state.focusRequest = richInputID
	settleFrame(t, state, hs, driver)
	if state.preview.blocks[idx].lazyPending {
		t.Fatalf("active block %d still lazyPending after frame", idx)
	}
}

func composeOneFrame(t *testing.T, state *model, hs *headless.Session, driver *app.Driver, text string) time.Duration {
	t.Helper()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	beforeSeq := state.preview.perf.frameSeq
	t0 := time.Now()
	if err := driver.Compose(text); err != nil {
		t.Fatal(err)
	}
	if state.preview.perf.frameSeq == beforeSeq {
		_ = hs.Frame()
	}
	dur := time.Since(t0)
	if delta := state.preview.perf.frameSeq - beforeSeq; delta != 1 {
		t.Fatalf("Compose(%q) produced %d paint frames, want exactly 1", text, delta)
	}
	return dur
}

func findPlainParagraphBeforeHeading(state *model, startIdx, endIdx int) (paraIdx, headingIdx int) {
	if startIdx < 0 {
		startIdx = 0
	}
	if endIdx >= len(state.parsed.Blocks) {
		endIdx = len(state.parsed.Blocks) - 1
	}
	for i := startIdx; i < endIdx; i++ {
		b := &state.parsed.Blocks[i]
		next := &state.parsed.Blocks[i+1]
		if b.Kind == markdown.Paragraph && b.Quote == 0 && len(state.parsed.Spans(b)) == 1 &&
			next.Kind == markdown.Heading && next.Level <= 2 {
			sp := state.parsed.Spans(b)[0]
			if sp.Style == 0 && sp.Link == "" && sp.Image == "" {
				return i, i + 1
			}
		}
	}
	return -1, -1
}

// TestRenderedIMEPerfGate enforces R3 §4.2 deterministic counter invariants (Phase 1)
// and single-frame wall-clock / allocation budgets (Phase 2) for renderedMode Chinese IME composition.
func TestRenderedIMEPerfGate(t *testing.T) {
	ci := os.Getenv("CI") != ""
	type corpusSpec struct {
		name      string
		body      string
		docPath   string
		p99Budget time.Duration
		p95Budget time.Duration
		checkP95  bool
	}
	tmpDir := t.TempDir()
	imgPath := filepath.Join(tmpDir, "perf-sample.png")
	if err := os.WriteFile(imgPath, makeTestPNGBytes(t, 24, 24, color.RGBA{R: 40, G: 120, B: 200, A: 255}), 0o644); err != nil {
		t.Fatal(err)
	}
	mixedDocPath := filepath.Join(tmpDir, "mixed-1mb.md")
	mixedBody := buildRenderedIMEMixed1MiBCorpus("perf-sample.png")
	if err := os.WriteFile(mixedDocPath, []byte(mixedBody), 0o644); err != nil {
		t.Fatal(err)
	}

	p100 := 8 * time.Millisecond
	p1m := 16 * time.Millisecond
	p5m := 33 * time.Millisecond
	if ci {
		p100 = 32 * time.Millisecond
		p1m = 64 * time.Millisecond
		p5m = 100 * time.Millisecond
	}

	specs := []corpusSpec{
		{name: "100KiB", body: buildRenderedIMECorpus(100 << 10), p99Budget: p100},
		{name: "1MiB", body: buildRenderedIMECorpus(1 << 20), p99Budget: p1m},
		{name: "1MiB-mixed", body: mixedBody, docPath: mixedDocPath, p99Budget: p1m},
		{name: "5MiB", body: buildRenderedIMECorpus(5 << 20), p95Budget: p5m, checkP95: true},
	}

	for _, spec := range specs {
		t.Run(spec.name, func(t *testing.T) {
			state, hs, driver, _ := openV05HeadlessSession(t, 1280, 800)
			state.dark = false
			state.preferences.DisableSpellCheck = true
			state.mode = renderedMode
			if spec.docPath != "" {
				if !state.openFile(spec.docPath) {
					t.Fatalf("openFile(%s): %s", spec.docPath, state.message)
				}
			} else {
				state.session.Current().ResetCleanContent(spec.name+".md", spec.body)
				state.resetDocumentView()
			}
			settleFrame(t, state, hs, driver)

			totalBlocks := len(state.parsed.Blocks)
			startPara, startHead := findPlainParagraphBeforeHeading(state, 0, min(totalBlocks-1, 20))
			midPara, midHead := findPlainParagraphBeforeHeading(state, totalBlocks/2-10, totalBlocks/2+20)
			endPara, endHead := findPlainParagraphBeforeHeading(state, max(0, totalBlocks-25), totalBlocks-1)
			if startPara < 0 || midPara < 0 || endPara < 0 {
				t.Fatalf("missing plain paragraphs before H1/H2: start=%d mid=%d end=%d (total=%d)", startPara, midPara, endPara, totalBlocks)
			}

			// Phase 1: Deterministic counter invariants across head, middle, and tail paragraphs.
			positions := []struct {
				label string
				para  int
				head  int
			}{
				{"head", startPara, startHead},
				{"mid", midPara, midHead},
				{"tail", endPara, endHead},
			}
			for _, pos := range positions {
				activatePlainParagraphForIME(t, state, hs, driver, pos.para)
				// Ensure following heading is materialized so its rule > 0 is observable.
				if state.preview.blocks[pos.head].lazyPending {
					state.preview.ensureBlockLaidOut(&gfx.Canvas{}, pos.head)
					settleFrame(t, state, hs, driver)
				}
				origSourceRanges := make([][2]int, len(state.preview.sourceBlocks))
				for i, sb := range state.preview.sourceBlocks {
					origSourceRanges[i] = [2]int{sb.Start, sb.End}
				}
				origHeadTop := state.preview.blocks[pos.head].top
				origHeadRule := state.preview.blocks[pos.head].rule
				if origHeadRule <= 0 {
					t.Fatalf("%s/%s: expected light-theme H1/H2 rule > 0, got %v", spec.name, pos.label, origHeadRule)
				}

				// Warmup 1 step then assert n -> ni -> nih -> niha -> nihao.
				steps := []string{"n", "ni", "nih", "niha", "nihao"}
				for _, step := range steps {
					before := state.preview.perf
					_ = composeOneFrame(t, state, hs, driver, step)
					after := state.preview.perf
					if state.mode != renderedMode || !state.rich.richComposing() {
						t.Fatalf("%s/%s step %q: expected renderedMode && richComposing()", spec.name, pos.label, step)
					}
					if after.fullParseCount != before.fullParseCount {
						t.Fatalf("%s/%s step %q: fullParseCount delta=%d, want 0", spec.name, pos.label, step, after.fullParseCount-before.fullParseCount)
					}
					if after.imageScanCount != before.imageScanCount {
						t.Fatalf("%s/%s step %q: imageScanCount delta=%d, want 0", spec.name, pos.label, step, after.imageScanCount-before.imageScanCount)
					}
					if after.activeBlockLayoutCount-before.activeBlockLayoutCount != 1 {
						t.Fatalf("%s/%s step %q: activeBlockLayoutCount delta=%d, want 1", spec.name, pos.label, step, after.activeBlockLayoutCount-before.activeBlockLayoutCount)
					}
					if after.otherBlockLayoutCount != before.otherBlockLayoutCount {
						t.Fatalf("%s/%s step %q: otherBlockLayoutCount delta=%d, want 0", spec.name, pos.label, step, after.otherBlockLayoutCount-before.otherBlockLayoutCount)
					}
					if after.imeLocalHitCount-before.imeLocalHitCount != 1 {
						t.Fatalf("%s/%s step %q: imeLocalHitCount delta=%d, want 1", spec.name, pos.label, step, after.imeLocalHitCount-before.imeLocalHitCount)
					}
					if len(state.preview.sourceBlocks) != len(origSourceRanges) {
						t.Fatalf("%s/%s step %q: sourceBlocks count changed", spec.name, pos.label, step)
					}
					for i, sb := range state.preview.sourceBlocks {
						if sb.Start != origSourceRanges[i][0] || sb.End != origSourceRanges[i][1] {
							t.Fatalf("%s/%s step %q: sourceBlocks[%d] mutated (%d..%d != %d..%d)",
								spec.name, pos.label, step, i, sb.Start, sb.End, origSourceRanges[i][0], origSourceRanges[i][1])
						}
					}
				}

				// Trigger multi-line preedit growth and verify following H1/H2 top and non-zero rule shift in lockstep, then shrink back.
				longPreedit := strings.Repeat("pinyinzhongwen", 12)
				_ = composeOneFrame(t, state, hs, driver, longPreedit)
				grownTop := state.preview.blocks[pos.head].top
				grownRule := state.preview.blocks[pos.head].rule
				topDelta := grownTop - origHeadTop
				ruleDelta := grownRule - origHeadRule
				if topDelta <= 0 {
					t.Fatalf("%s/%s: long preedit did not grow block height (topDelta=%v)", spec.name, pos.label, topDelta)
				}
				if math.Abs(float64(topDelta-ruleDelta)) > 0.01 {
					t.Fatalf("%s/%s: heading rule shifted out of sync with top: topDelta=%v ruleDelta=%v", spec.name, pos.label, topDelta, ruleDelta)
				}
				_ = composeOneFrame(t, state, hs, driver, "n")
				if math.Abs(float64(state.preview.blocks[pos.head].top-origHeadTop)) > 0.01 ||
					math.Abs(float64(state.preview.blocks[pos.head].rule-origHeadRule)) > 0.01 {
					t.Fatalf("%s/%s: shrinking preedit did not restore heading top/rule: got (%v,%v) want (%v,%v)",
						spec.name, pos.label, state.preview.blocks[pos.head].top, state.preview.blocks[pos.head].rule, origHeadTop, origHeadRule)
				}
				// Explicit TextCancelComposition leaves source clean and uncommitted.
				if _, err := state.onRenderedTextEvent(app.TextEvent{Kind: app.TextCancelComposition}); err != nil {
					t.Fatal(err)
				}
				settleFrame(t, state, hs, driver)
				if state.session.Current().Dirty() {
					t.Fatalf("%s/%s: document dirtied by uncommitted IME composition", spec.name, pos.label)
				}
			}

			// Unsafe samples (cross-style / link / inline math) must fall back cleanly without committing preedit.
			if spec.name == "1MiB-mixed" {
				for _, unsafeIdx := range []int{2, 3} {
					activatePlainParagraphForIME(t, state, hs, driver, unsafeIdx)
					beforeText := state.session.Current().Text()
					beforeFallback := state.preview.perf.imeLocalFallbackCount
					_ = composeOneFrame(t, state, hs, driver, "nihao")
					if state.preview.perf.imeLocalFallbackCount <= beforeFallback {
						t.Fatalf("unsafe block %d did not trigger fallback counter", unsafeIdx)
					}
					if state.session.Current().Text() != beforeText || state.session.Current().Dirty() {
						t.Fatalf("unsafe block %d prematurely committed preedit", unsafeIdx)
					}
					_, _ = state.onRenderedTextEvent(app.TextEvent{Kind: app.TextCancelComposition})
					settleFrame(t, state, hs, driver)
				}
			}

			// Phase 2: Wall-clock & allocation gate on middle plain paragraph (20 warmup + 200 measured steps).
			activatePlainParagraphForIME(t, state, hs, driver, midPara)
			seq := []string{"n", "ni", "nih", "niha", "nihao"}
			for i := range 20 {
				_ = composeOneFrame(t, state, hs, driver, seq[i%len(seq)])
			}
			runtime.GC()
			var memBefore, memAfter runtime.MemStats
			runtime.ReadMemStats(&memBefore)
			const measuredSteps = 200
			durs := make([]time.Duration, 0, measuredSteps)
			for i := range measuredSteps {
				durs = append(durs, composeOneFrame(t, state, hs, driver, seq[(i+1)%len(seq)]))
			}
			runtime.ReadMemStats(&memAfter)
			_, _ = state.onRenderedTextEvent(app.TextEvent{Kind: app.TextCancelComposition})
			_ = hs.Frame()

			p50 := percentileDur(durs, 50)
			p95 := percentileDur(durs, 95)
			p99 := percentileDur(durs, 99)
			bytesPerOp := (memAfter.TotalAlloc - memBefore.TotalAlloc) / measuredSteps
			allocsPerOp := (memAfter.Mallocs - memBefore.Mallocs) / measuredSteps
			t.Logf("rendered_ime_%s n=%d p50=%v p95=%v p99=%v B/op=%d allocs/op=%d",
				spec.name, len(durs), p50, p95, p99, bytesPerOp, allocsPerOp)

			if raceDetectorEnabled {
				t.Logf("rendered_ime_%s: skipping strict wall-clock budget under -race", spec.name)
				return
			}
			if spec.checkP95 {
				if p95 >= spec.p95Budget {
					t.Fatalf("rendered_ime_%s p95=%v >= budget %v (p50=%v p99=%v)", spec.name, p95, spec.p95Budget, p50, p99)
				}
			} else if p99 >= spec.p99Budget {
				t.Fatalf("rendered_ime_%s p99=%v >= budget %v (p50=%v p95=%v)", spec.name, p99, spec.p99Budget, p50, p95)
			}
		})
	}

	// Phase 1 cache bounded incremental eviction assertion (no full-table clear cliff).
	t.Run("bounded_cache_no_clear_cliff", func(t *testing.T) {
		decoded := make(map[[32]byte]cachedDecodedImage)
		hotDigest := sha256.Sum256([]byte("hot-image"))
		storeDecodedImage(&decoded, hotDigest, gfx.Bitmap{Width: 16, Height: 16}, 64)
		for i := range maxCachedDecodedImages + 20 {
			// Keep hotDigest fresh before overflow.
			if c, ok := decoded[hotDigest]; ok {
				c.lastUsed = decodedImageUseSeq.Add(1)
				decoded[hotDigest] = c
			}
			d := sha256.Sum256([]byte(fmt.Sprintf("img-%d", i)))
			storeDecodedImage(&decoded, d, gfx.Bitmap{Width: 16, Height: 16}, 64)
		}
		if len(decoded) != maxCachedDecodedImages {
			t.Fatalf("decodedImages len=%d, want %d (must evict incrementally, not clear all)", len(decoded), maxCachedDecodedImages)
		}
		if _, ok := decoded[hotDigest]; !ok {
			t.Fatal("hot decoded image was evicted")
		}

		cache := lru.New[int, int](maxCachedVectors)
		cache.Put(0, 999)
		for i := 1; i <= maxCachedVectors+20; i++ {
			_, _ = cache.Get(0)
			cache.Put(i, i)
		}
		if cache.Len() != maxCachedVectors {
			t.Fatalf("vector LRU len=%d, want %d", cache.Len(), maxCachedVectors)
		}
		if v, ok := cache.Get(0); !ok || v != 999 {
			t.Fatalf("hot vector entry evicted: ok=%v v=%d", ok, v)
		}
	})
}

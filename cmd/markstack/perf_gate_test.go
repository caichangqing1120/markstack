//go:build vivahead && perfgate

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"

	"markstack/internal/corpus"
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

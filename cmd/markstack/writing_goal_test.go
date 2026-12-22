package main

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"markstack/internal/editorcore"
	"markstack/internal/markdownmedia"
	"markstack/internal/workspace"
)

func TestWritingGoalProgressAndPresets(t *testing.T) {
	if p := writingGoalProgress(500, 2000); p != 0.25 {
		t.Fatalf("got progress %v, want 0.25", p)
	}
	if p := writingGoalProgress(2500, 2000); p != 1 {
		t.Fatalf("got clamped progress %v, want 1", p)
	}
	state, driver := testDriver(t)
	state.newDocument()
	clickID(t, driver, statusStatsID)
	if !state.chrome.statsOpen {
		t.Fatal("expected stats popover to open")
	}
	clickID(t, driver, writingGoalChipIDs.At(2)) // 1000
	if state.preferences.WritingGoalWords != 1000 {
		t.Fatalf("WritingGoalWords = %d, want 1000", state.preferences.WritingGoalWords)
	}
}

func TestMediaManagerToggleSelectAllOrphans(t *testing.T) {
	state, _ := testDriver(t)
	state.media.manager.result = markdownmedia.AuditResult{
		Orphans: []markdownmedia.AuditedImage{
			{Relative: "assets/a.png"},
			{Relative: "assets/b.png"},
		},
	}
	state.media.toggleSelectAllOrphans()
	if len(state.media.manager.selected) != 2 || !state.media.allTrashableOrphansSelected() {
		t.Fatalf("expected both orphans selected, got %+v", state.media.manager.selected)
	}
	state.media.toggleSelectAllOrphans()
	if len(state.media.manager.selected) != 0 || state.media.allTrashableOrphansSelected() {
		t.Fatalf("expected deselected orphans, got %+v", state.media.manager.selected)
	}
}

func TestH48DocInfoCardProseWordsLazyCacheAndDailyGoalRollover(t *testing.T) {
	dir := workspace.CleanResolvedPath(t.TempDir())
	filePath := filepath.Join(dir, "novel.md")
	initial := "---\ntitle: Chapter One\n---\n\n<!-- hidden comment -->\n\n# 标题\n\n这是**正文**与[链接](https://example.com/very/long/url)。\n"
	if err := os.WriteFile(filePath, []byte(initial), 0644); err != nil {
		t.Fatal(err)
	}

	state, driver := testDriver(t)
	day1 := time.Date(2026, 12, 20, 10, 0, 0, 0, time.Local)
	day2 := time.Date(2026, 12, 21, 9, 0, 0, 0, time.Local)
	state.aux.dailyNoteClock = day1

	m5OpenWorkspace(t, driver, dir)
	if !state.openFile(filePath) {
		t.Fatalf("failed to open file: %s", state.message)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// Verify lazy cache: before opening DocInfoCard, docInfoValid stays false on edits.
	state.stats.Update(initial)
	if state.stats.DocInfoValid {
		t.Fatal("expected docInfoValid to stay false until DocInfoCard opens")
	}

	// Open DocInfoCard -> lazily computes prose words and records day1 baseline (net = 0).
	clickID(t, driver, statusStatsID)
	if !state.chrome.statsOpen || !state.stats.DocInfoValid {
		t.Fatalf("expected DocInfoCard open with docInfoValid=true, got open=%v valid=%v", state.chrome.statsOpen, state.stats.DocInfoValid)
	}
	wantProse1 := editorcore.CountProseWords(initial).Words
	if state.stats.DocInfoProseWords != wantProse1 {
		t.Fatalf("docInfoProseWords = %d, want %d", state.stats.DocInfoProseWords, wantProse1)
	}
	if state.stats.WordCount <= wantProse1 {
		t.Fatalf("expected raw wordCount (%d) > net proseWords (%d)", state.stats.WordCount, wantProse1)
	}
	if !hasText(driver, "净字数") || !hasText(driver, strconv.Itoa(wantProse1)) || !hasText(driver, "今日净增") {
		t.Fatal("DocInfoCard missing net prose words or today's net row")
	}

	// Switch Writing Goal to daily mode ("今日净增") and pick 500 preset.
	clickID(t, driver, writingGoalModeDailyID)
	if state.preferences.WritingGoalMode != "daily" {
		t.Fatalf("WritingGoalMode = %q, want daily", state.preferences.WritingGoalMode)
	}
	clickID(t, driver, writingGoalChipIDs.At(1)) // 500

	// Write 10 more CJK words -> today's net becomes +10.
	updated := initial + "\n新增十个汉字测试今日增量\n"
	state.session.Current().Replace(updated)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	wantProse2 := editorcore.CountProseWords(updated).Words
	wantDelta := wantProse2 - wantProse1
	if wantDelta != 12 {
		t.Fatalf("unexpected delta %d", wantDelta)
	}
	if !hasText(driver, "+"+strconv.Itoa(wantDelta)) {
		t.Fatalf("DocInfoCard missing today's net +%d", wantDelta)
	}

	// Advance clock to next local calendar day -> today's net resets cleanly to 0.
	state.aux.dailyNoteClock = day2
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if hasText(driver, "+"+strconv.Itoa(wantDelta)) {
		t.Fatalf("expected daily net to reset after calendar day rollover, still saw +%d", wantDelta)
	}
}

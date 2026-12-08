//go:build vivahead

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"markstack/internal/crashlog"
	"markstack/internal/diagnostics"
	"markstack/internal/spell"
)

func TestHeadlessSpellUnderlineReplaceUndoAndDict(t *testing.T) {
	state, hs, driver, _ := openV05HeadlessSession(t, 1120, 740)
	t.Cleanup(state.shutdownBackground)

	mock := spell.NewMockChecker(
		map[string]bool{"hello": true, "world": true, "receive": true, "go": true},
		map[string][]string{"recieve": {"receive"}},
	)
	state.aux.spellChecker = spell.NewCachedChecker(mock, 32)

	pumpUntilSpell := func(wantMin int) {
		t.Helper()
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			state.invalidator.Invalidate()
			_ = driver.Pump()
			_ = hs.Rest()
			if state.aux.spellDrawCount >= wantMin {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	doc := state.session.Current()
	doc.ResetCleanContent("note.md", "中文段落 hello recieve world。\n")
	state.mode = renderedMode
	state.rich.active = false

	pumpUntilSpell(1)
	assertV05LayoutClean(t, hs, driver, state, "spell-underline")
	if state.aux.spellDrawCount == 0 {
		t.Fatal("expected wavy spell underline drawn for misspelled word 'recieve'")
	}

	// Verify mixed CJK-Latin + inline code skips inline code in plain BlockView path...
	doc.ResetCleanContent("mixed.md", "使用Go编写recieve函数与 `recieve` 代码。\n")
	state.aux.spellDrawCount = 0
	pumpUntilSpell(1)
	assertV05LayoutClean(t, hs, driver, state, "spell-underline-mixed-plain")
	if state.aux.spellDrawCount != 1 {
		t.Fatalf("expected 1 underline in mixed CJK-Latin block (skipping inline code), got %d", state.aux.spellDrawCount)
	}

	// ...and in block.technical > 0 path (adjacent CJK <-> bold Latin span with CJKVisualSpacing=true)!
	cjkPrefs := state.preferences
	cjkPrefs.CJKVisualSpacing = true
	state.changeSettings(cjkPrefs)
	doc.ResetCleanContent("tech.md", "使用**Go**编写recieve函数与 `recieve` 代码。\n")
	state.aux.spellDrawCount = 0
	pumpUntilSpell(1)
	assertV05LayoutClean(t, hs, driver, state, "spell-underline-mixed-technical")
	if len(state.preview.blocks) == 0 || len(state.preview.blocks[0].technical) == 0 {
		t.Fatal("expected block.technical runs for adjacent CJK/Latin spans")
	}
	if state.aux.spellDrawCount != 1 {
		t.Fatalf("expected 1 underline in technical block (skipping inline code), got %d", state.aux.spellDrawCount)
	}
	doc.ResetCleanContent("mixed.md", "使用Go编写recieve函数与 `recieve` 代码。\n")

	// Verify Source Mode (editMode) wavy underline decorations + source spell target resolution!
	state.cmdReg().setViewMode(editMode)
	state.aux.spellDrawCount = 0
	pumpUntilSpell(1)
	assertV05LayoutClean(t, hs, driver, state, "spell-underline-source-mode")
	if state.aux.spellDrawCount != 1 {
		t.Fatalf("expected 1 underline in source mode, got %d", state.aux.spellDrawCount)
	}
	srcIdx := strings.Index(doc.Text(), "recieve")
	srcTarget := resolveSourceSpellTarget(state, doc.Text(), srcIdx+2)
	if !srcTarget.active || srcTarget.word != "recieve" || len(srcTarget.suggestions) == 0 || srcTarget.suggestions[0] != "receive" {
		t.Fatalf("unexpected source spell target: %+v", srcTarget)
	}
	if !applySpellReplacement(state, srcTarget, "receive") {
		t.Fatal("applySpellReplacement in source mode returned false")
	}
	if got := doc.Text(); got != "使用Go编写receive函数与 `recieve` 代码。\n" {
		t.Fatalf("after source replacement got %q", got)
	}
	doc.Editor.Undo()
	if got := doc.Text(); got != "使用Go编写recieve函数与 `recieve` 代码。\n" {
		t.Fatalf("Undo did not restore original source text: %q", got)
	}
	state.cmdReg().setViewMode(renderedMode)
	doc.ResetCleanContent("note.md", "中文段落 hello recieve world。\n")
	pumpUntilSpell(1)

	// Simulate atomic replacement via ApplyPatches and verify single-step undo!
	idx := strings.Index(doc.Text(), "recieve")
	target := spellContextTarget{
		active:      true,
		word:        "recieve",
		sourceStart: idx,
		sourceEnd:   idx + len("recieve"),
		suggestions: []string{"receive"},
	}
	if !applySpellReplacement(state, target, "receive") {
		t.Fatal("applySpellReplacement returned false")
	}
	if got := doc.Text(); got != "中文段落 hello receive world。\n" {
		t.Fatalf("after replacement got %q", got)
	}
	doc.Editor.Undo()
	if got := doc.Text(); got != "中文段落 hello recieve world。\n" {
		t.Fatalf("undo did not restore original bytes, got %q", got)
	}

	// Disabling spell check clears drawn underlines.
	next := state.preferences
	next.DisableSpellCheck = true
	state.changeSettings(next)
	state.aux.spellDrawCount = 0
	assertV05LayoutClean(t, hs, driver, state, "spell-disabled")
	if state.aux.spellDrawCount != 0 {
		t.Fatalf("expected 0 underlines when spell check disabled, got %d", state.aux.spellDrawCount)
	}
}

func TestHeadlessCrashRecoveryBannerRedactionAndDiagnostics(t *testing.T) {
	state, hs, driver, _ := openV05HeadlessSession(t, 1180, 760)
	t.Cleanup(state.shutdownBackground)

	cfgDir := t.TempDir()
	crashDir := filepath.Join(cfgDir, "crashes")
	store, err := crashlog.NewStoreOnly(crashDir, crashlog.Metadata{Version: "1.3.0", Commit: "testsha", VivaVersion: "v0.6.1"})
	if err != nil {
		t.Fatal(err)
	}
	state.aux.crashStore = store
	state.aux.diag = diagnostics.Open(filepath.Join(cfgDir, "diagnostics.json"))
	recordCommandForCrashLog(state, "format.bold")
	recordCommandForCrashLog(state, "export.pdf")

	doc := state.session.Current()
	doc.ResetCleanContent("draft.md", "# 重要文稿\n\n未丢失的字节。\n")

	reportPath, err := recoverPanicForReport(state, "test:/Users/alice/secret.md", "SECRET DRAFT TEXT", []byte("goroutine 1:\n/Users/alice/markstack/main.go:123\n"))
	if err != nil {
		t.Fatal(err)
	}
	rawBytes, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	raw := string(rawBytes)
	if strings.Contains(raw, "SECRET DRAFT TEXT") || strings.Contains(raw, "alice") || strings.Contains(raw, "secret.md") {
		t.Fatalf("crash report leaked sensitive data:\n%s", raw)
	}
	if doc.Text() != "# 重要文稿\n\n未丢失的字节。\n" {
		t.Fatalf("document bytes altered: %q", doc.Text())
	}

	assertV05LayoutClean(t, hs, driver, state, "crash-banner-visible")
	if !m3HasHit(driver, crashViewBtnID) || !m3HasHit(driver, crashDismissBtnID) {
		t.Fatal("expected crash recovery banner buttons visible")
	}

	// Open viewer modal & verify clean layout.
	clickID(t, driver, crashViewBtnID)
	assertV05LayoutClean(t, hs, driver, state, "crash-modal-open")
	if !state.aux.crashModalOpen {
		t.Fatal("expected crash modal open")
	}
	clickID(t, driver, crashModalCloseID)

	// Dismiss acknowledges crash report so it does not reappear.
	clickID(t, driver, crashDismissBtnID)
	if state.aux.pendingCrash != nil || len(store.PendingReports()) != 0 {
		t.Fatal("expected crash report acknowledged on dismiss")
	}

	// Local diagnostic report (zero telemetry, Help menu entry present).
	rep := exportDiagnosticReport(state)
	if !strings.Contains(rep, "zero document content") || !strings.Contains(rep, "Recorded crashes: 1") {
		t.Fatalf("unexpected diagnostic report:\n%s", rep)
	}
	if !menuContainsTitle(state.menuCtrl().buildNativeMenus(), "反馈问题") {
		t.Fatal("expected Help -> Feedback item in native menu")
	}

	rest, measure := filterStartupArgs([]string{"--measure-startup", "note.md"})
	if !measure || len(rest) != 1 || rest[0] != "note.md" {
		t.Fatalf("filterStartupArgs = (%v, %v)", rest, measure)
	}
}

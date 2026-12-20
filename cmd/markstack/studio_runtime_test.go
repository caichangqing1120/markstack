//go:build vivahead

package main

import (
	"context"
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
	state.aux.setSpellChecker(state, mock)
	rt := state.aux.ensureRuntime()

	pumpUntilSpell := func(wantMin int) {
		t.Helper()
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			state.invalidator.Invalidate()
			_ = driver.Pump()
			_ = hs.Rest()
			if rt.SpellDrawCount() >= wantMin {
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
	if rt.SpellDrawCount() == 0 {
		t.Fatal("expected wavy spell underline drawn for misspelled word 'recieve'")
	}

	// Verify steady-state repaint hits block-relative underline rect cache without re-running block.view.Paint.
	state.preview.reuse.markedCanvas.Reset()
	state.invalidator.Invalidate()
	_ = driver.Pump()
	_ = hs.Rest()
	if rt.SpellDrawCount() == 0 {
		t.Fatal("expected cached underline drawn on steady repaint")
	}
	if rects := state.preview.reuse.markedCanvas.Rectangles(); len(rects) != 0 {
		t.Fatalf("steady repaint re-ran block.view.Paint into markedCanvas (%d rects), want 0", len(rects))
	}

	// Verify mixed CJK-Latin + inline code skips inline code in plain BlockView path...
	doc.ResetCleanContent("mixed.md", "使用Go编写recieve函数与 `recieve` 代码。\n")
	rt.SetSpellDrawCount(0)
	pumpUntilSpell(1)
	assertV05LayoutClean(t, hs, driver, state, "spell-underline-mixed-plain")
	if rt.SpellDrawCount() != 1 {
		t.Fatalf("expected 1 underline in mixed CJK-Latin block (skipping inline code), got %d", rt.SpellDrawCount())
	}

	// ...and in block.technical > 0 path (adjacent CJK <-> bold Latin span with CJKVisualSpacing=true)!
	cjkPrefs := state.preferences
	cjkPrefs.CJKVisualSpacing = true
	state.changeSettings(cjkPrefs)
	doc.ResetCleanContent("tech.md", "使用**Go**编写recieve函数与 `recieve` 代码。\n")
	rt.SetSpellDrawCount(0)
	pumpUntilSpell(1)
	assertV05LayoutClean(t, hs, driver, state, "spell-underline-mixed-technical")
	if len(state.preview.blocks) == 0 || len(state.preview.blocks[0].technical) == 0 {
		t.Fatal("expected block.technical runs for adjacent CJK/Latin spans")
	}
	if rt.SpellDrawCount() != 1 {
		t.Fatalf("expected 1 underline in technical block (skipping inline code), got %d", rt.SpellDrawCount())
	}
	doc.ResetCleanContent("mixed.md", "使用Go编写recieve函数与 `recieve` 代码。\n")

	// Verify Source Mode (editMode) wavy underline decorations + source spell target resolution!
	state.cmdReg().setViewMode(editMode)
	rt.SetSpellDrawCount(0)
	pumpUntilSpell(1)
	assertV05LayoutClean(t, hs, driver, state, "spell-underline-source-mode")
	if rt.SpellDrawCount() != 1 {
		t.Fatalf("expected 1 underline in source mode, got %d", rt.SpellDrawCount())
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
	rt.SetSpellDrawCount(0)
	assertV05LayoutClean(t, hs, driver, state, "spell-disabled")
	if rt.SpellDrawCount() != 0 {
		t.Fatalf("expected 0 underlines when spell check disabled, got %d", rt.SpellDrawCount())
	}
}

type blockingSpellChecker struct {
	entered chan struct{}
}

func (b *blockingSpellChecker) Available() bool { return true }
func (b *blockingSpellChecker) Backend() string { return "blocking-mock" }
func (b *blockingSpellChecker) Check(ctx context.Context, text, lang string) []spell.Misspelling {
	select {
	case b.entered <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return nil
}
func (b *blockingSpellChecker) Suggest(word, lang string) []string { return nil }
func (b *blockingSpellChecker) Learn(word string) error            { return nil }
func (b *blockingSpellChecker) Ignore(word string)                 {}

func TestStudioRuntimeSingleLayerRawCheckerAndShutdown(t *testing.T) {
	// 1. Production wiring check (H51): ensureSpellChecker must construct a raw checker
	//    (not *spell.CachedChecker) so spellservice is the single unified cache layer.
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	state.aux.ensureRuntime().SetSpellDictPath(filepath.Join(t.TempDir(), "dictionary.txt"))

	ch := state.aux.ensureSpellChecker(state)
	if ch == nil {
		t.Fatal("ensureSpellChecker returned nil")
	}
	if _, isLegacyCached := ch.(*spell.CachedChecker); isLegacyCached {
		t.Fatalf("ensureSpellChecker wrapped legacy *spell.CachedChecker; want single-layer spellservice over raw checker")
	}
	if state.aux.rt.SpellService() == nil {
		t.Fatal("expected spellservice bound by ensureSpellChecker")
	}
	state.aux.shutdownRuntime()

	// 2. Shutdown prompt cancellation check (H53 Stage C-1): blocking mock exits < 100ms.
	state2 := newModel()
	blocker := &blockingSpellChecker{entered: make(chan struct{}, 1)}
	svc := state2.aux.setSpellChecker(state2, blocker)
	_, _ = svc.LookupOrSchedule("teh blocking shutdown check", "en")
	select {
	case <-blocker.entered:
	case <-time.After(time.Second):
		t.Fatal("blocking checker did not start")
	}
	start := time.Now()
	state2.aux.shutdownRuntime()
	if elapsed := time.Since(start); elapsed > 100*time.Millisecond {
		t.Fatalf("shutdownRuntime took %v, want < 100ms", elapsed)
	}
	if !svc.Stats().Closed {
		t.Fatal("expected spellservice closed after shutdownRuntime")
	}
}

func TestStudioRuntimeLearnAndIgnoreInvalidateService(t *testing.T) {
	state, hs, driver, _ := openV05HeadlessSession(t, 1120, 740)
	t.Cleanup(state.shutdownBackground)

	mock := spell.NewMockChecker(
		map[string]bool{"hello": true, "world": true},
		nil,
	)
	svc := state.aux.setSpellChecker(state, mock)
	rt := state.aux.ensureRuntime()

	doc := state.session.Current()
	doc.ResetCleanContent("learn.md", "hello recieve world\n")
	state.mode = renderedMode
	state.rich.active = false

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		state.invalidator.Invalidate()
		_ = driver.Pump()
		_ = hs.Rest()
		if rt.SpellDrawCount() == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if rt.SpellDrawCount() != 1 {
		t.Fatalf("expected 1 underline before Learn, got %d", rt.SpellDrawCount())
	}

	seqBefore := svc.Seq()
	if err := state.aux.ensureSpellChecker(state).Learn("recieve"); err != nil {
		t.Fatal(err)
	}
	state.aux.invalidateSpellCache()
	if svc.Seq() <= seqBefore {
		t.Fatalf("expected spellservice generation incremented after invalidateSpellCache")
	}

	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		state.invalidator.Invalidate()
		_ = driver.Pump()
		_ = hs.Rest()
		if res, ok := svc.LookupOrSchedule("hello recieve world", "en"); ok && len(res) == 0 && rt.SpellDrawCount() == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("expected 0 underlines after Learn+Invalidate, got drawCount=%d", rt.SpellDrawCount())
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
	rt := state.aux.ensureRuntime()
	rt.SetCrashStore(store)
	state.aux.setDiag(diagnostics.Open(filepath.Join(cfgDir, "diagnostics.json")))
	rt.RecordCommand("format.bold")
	rt.RecordCommand("export.pdf")

	doc := state.session.Current()
	doc.ResetCleanContent("draft.md", "# 重要文稿\n\n未丢失的字节。\n")

	reportPath, err := rt.RecoverPanic("test:/Users/alice/secret.md", "SECRET DRAFT TEXT", []byte("goroutine 1:\n/Users/alice/markstack/main.go:123\n"), len(state.session.Tabs))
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
	if _, hasPending := rt.PendingCrash(); hasPending || len(store.PendingReports()) != 0 {
		t.Fatal("expected crash report acknowledged on dismiss")
	}

	// Local diagnostic report (zero telemetry, Help menu entry present).
	rep := state.aux.exportDiagnosticReport(state.showToast)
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

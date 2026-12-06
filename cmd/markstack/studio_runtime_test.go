//go:build vivahead

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"markstack/internal/crashlog"
	"markstack/internal/diagnostics"
	"markstack/internal/spell"
)

func TestHeadlessSpellUnderlineReplaceUndoAndDict(t *testing.T) {
	state, hs, driver, _ := openV05HeadlessSession(t, 1120, 740)
	t.Cleanup(state.shutdownBackground)

	mock := spell.NewMockChecker(
		map[string]bool{"hello": true, "world": true, "receive": true},
		map[string][]string{"recieve": {"receive"}},
	)
	state.aux.spellChecker = spell.NewCachedChecker(mock, 32)

	doc := state.session.Current()
	doc.ResetCleanContent("note.md", "中文段落 hello recieve world。\n")
	state.mode = renderedMode
	state.rich.active = false

	assertV05LayoutClean(t, hs, driver, state, "spell-underline")
	if state.aux.spellDrawCount == 0 {
		t.Fatal("expected wavy spell underline drawn for misspelled word 'recieve'")
	}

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
	if !menuContainsTitle(state.buildNativeMenus(), "反馈问题") {
		t.Fatal("expected Help -> Feedback item in native menu")
	}

	rest, measure := filterStartupArgs([]string{"--measure-startup", "note.md"})
	if !measure || len(rest) != 1 || rest[0] != "note.md" {
		t.Fatalf("filterStartupArgs = (%v, %v)", rest, measure)
	}
}

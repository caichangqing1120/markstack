package runtimesvc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"markstack/internal/crashlog"
	"markstack/internal/diagnostics"
	"markstack/internal/spell"
	"markstack/internal/spellservice"
)

func TestRuntimeServiceCrashDiagnosticsAndShutdown(t *testing.T) {
	cfgDir := t.TempDir()
	svc := New()
	defer svc.Shutdown()

	store, err := crashlog.NewStoreOnly(filepath.Join(cfgDir, "crashes"), crashlog.Metadata{
		Version:     "1.3.0",
		Commit:      "testsha",
		VivaVersion: "v0.7.1",
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.SetCrashStore(store)
	svc.SetDiag(diagnostics.Open(filepath.Join(cfgDir, "diagnostics.json")))
	svc.RecordCommand("format.bold")
	svc.RecordCommand("export.pdf")

	reportPath, err := svc.RecoverPanic(
		"test:/Users/alice/secret.md",
		"SECRET PROSE",
		[]byte("goroutine 1:\n/Users/alice/repo/main.go:42\n"),
		3,
	)
	if err != nil {
		t.Fatal(err)
	}
	rawBytes, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawBytes), "SECRET PROSE") || strings.Contains(string(rawBytes), "alice") {
		t.Fatalf("crash report leaked sensitive data:\n%s", string(rawBytes))
	}

	pending, ok := svc.PendingCrash()
	if !ok || pending.Path != reportPath {
		t.Fatalf("PendingCrash = (%+v, %v), want path %s", pending, ok, reportPath)
	}
	if svc.CrashRecoveredCount() != 3 {
		t.Fatalf("CrashRecoveredCount = %d, want 3", svc.CrashRecoveredCount())
	}

	diagReport := svc.FormatDiagnosticReport(crashlog.Metadata{
		Version:     "1.3.0",
		Commit:      "testsha",
		VivaVersion: "v0.7.1",
	}, "")
	if !strings.Contains(diagReport, "Recorded crashes: 1") || !strings.Contains(diagReport, "uninitialized") {
		t.Fatalf("unexpected diagnostic report:\n%s", diagReport)
	}
	if svc.CrashModalReport() != diagReport {
		t.Fatal("FormatDiagnosticReport did not populate CrashModalReport")
	}

	if err := svc.AcknowledgePendingCrash(); err != nil {
		t.Fatal(err)
	}
	if _, ok := svc.PendingCrash(); ok {
		t.Fatal("expected pending crash cleared after acknowledge")
	}
	if len(store.PendingReports()) != 0 {
		t.Fatal("expected crash store pending reports empty after acknowledge")
	}
}

func TestRuntimeServiceSpellBindingAndRebindShutdown(t *testing.T) {
	svc := New()
	mock1 := spell.NewMockChecker(map[string]bool{"hello": true}, nil)
	mock2 := spell.NewMockChecker(map[string]bool{"world": true}, nil)

	s1 := svc.BindSpellService(mock1, spellservice.Config{Workers: 1})
	if s1 == nil || svc.SpellBackend() != "mock" {
		t.Fatalf("unexpected initial spell binding: %v %q", s1, svc.SpellBackend())
	}
	// Re-binding same checker returns identical instance.
	if same := svc.BindSpellService(mock1, spellservice.Config{Workers: 1}); same != s1 {
		t.Fatal("expected identical spellservice instance for same checker")
	}
	// Re-binding different checker shuts down old service cleanly.
	s2 := svc.BindSpellService(mock2, spellservice.Config{Workers: 1})
	if s2 == s1 || !s1.Stats().Closed {
		t.Fatalf("expected old spell service closed on rebind: s1.Closed=%v", s1.Stats().Closed)
	}

	svc.Shutdown()
	if !s2.Stats().Closed {
		t.Fatal("expected active spell service closed on Shutdown")
	}
	// Idempotent shutdown.
	svc.Shutdown()
}

func TestRuntimeServiceStartupInstrumentation(t *testing.T) {
	rest, measure := FilterStartupArgs([]string{"--measure-startup", "note.md", "--flag"})
	if !measure || len(rest) != 2 || rest[0] != "note.md" || rest[1] != "--flag" {
		t.Fatalf("FilterStartupArgs = (%v, %v)", rest, measure)
	}

	svc := New()
	t0 := time.UnixMilli(1700000000000)
	svc.ConfigureStartup(true, t0)

	lines1 := svc.MarkStartupFrame(t0.Add(15*time.Millisecond), t0, false)
	if len(lines1) != 1 || !strings.Contains(lines1[0], "first_frame_ms=15.00") {
		t.Fatalf("first frame lines = %v", lines1)
	}
	lines2 := svc.MarkStartupFrame(t0.Add(42*time.Millisecond), t0, true)
	if len(lines2) != 1 || !strings.Contains(lines2[0], "interactive_ms=42.00") {
		t.Fatalf("interactive frame lines = %v", lines2)
	}
	// Subsequent frames emit nothing once startupLogged == true.
	if lines3 := svc.MarkStartupFrame(t0.Add(80*time.Millisecond), t0, true); len(lines3) != 0 {
		t.Fatalf("expected no further startup lines, got %v", lines3)
	}
}

// Package runtimesvc coordinates MarkStack's pure-Go runtime subsystems:
// crash logging, local-only diagnostics, startup timing, and bounded spell
// checking. It has zero UI/Viva dependencies.
package runtimesvc

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"markstack/internal/crashlog"
	"markstack/internal/diagnostics"
	"markstack/internal/spell"
	"markstack/internal/spellservice"
)

// Service owns lifecycle coordination for crash logging, local diagnostics,
// startup instrumentation, and the bounded spell service.
type Service struct {
	mu sync.Mutex

	spellDictPath  string
	spellDrawCount int
	spell          *spellservice.Service

	crashStore       *crashlog.Store
	pendingCrash     *crashlog.Report
	crashRecoveredN  int
	crashModalReport string

	diag *diagnostics.Store

	measureStartup   bool
	startupBegin     time.Time
	startupLogged    bool
	firstFrameLogged bool
}

// New creates an uninitialized runtime Service.
func New() *Service {
	return &Service{}
}

// Init configures dictionary path, crash logging, and local diagnostics inside configDir.
func (s *Service) Init(configDir string, meta crashlog.Metadata, recoveredDocs int) {
	if s == nil || configDir == "" {
		return
	}
	dictPath := filepath.Join(configDir, "dictionary.txt")
	store, storeErr := crashlog.Install(filepath.Join(configDir, "crashes"), meta)
	diag := diagnostics.Open(filepath.Join(configDir, "diagnostics.json"))

	s.mu.Lock()
	s.spellDictPath = dictPath
	if storeErr == nil && store != nil {
		s.crashStore = store
		s.loadPendingCrashLocked(recoveredDocs)
	}
	s.diag = diag
	hasPendingCrash := s.pendingCrash != nil
	s.mu.Unlock()

	if diag != nil {
		diag.IncSession()
		if hasPendingCrash {
			diag.IncCrash()
		}
		_ = diag.Save()
	}
}

// Shutdown stops the bounded spell service, flushes diagnostics, and closes the crash store.
// Never holds mu while waiting for workers or performing disk I/O.
func (s *Service) Shutdown() {
	if s == nil {
		return
	}
	s.mu.Lock()
	spellSvc := s.spell
	s.spell = nil
	diag := s.diag
	store := s.crashStore
	s.crashStore = nil
	s.mu.Unlock()

	if spellSvc != nil {
		spellSvc.Shutdown()
	}
	if diag != nil {
		_ = diag.Save()
	}
	if store != nil {
		_ = store.Close()
	}
}

// SetSpellDictPath sets the user dictionary path used when initializing the raw system checker.
func (s *Service) SetSpellDictPath(path string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.spellDictPath = path
	s.mu.Unlock()
}

// SpellDictPath returns the configured user dictionary path.
func (s *Service) SpellDictPath() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	p := s.spellDictPath
	s.mu.Unlock()
	return p
}

// SpellDrawCount returns the most recent rendered/source spell underline draw count.
func (s *Service) SpellDrawCount() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	n := s.spellDrawCount
	s.mu.Unlock()
	return n
}

// SetSpellDrawCount records the most recent rendered/source spell underline draw count.
func (s *Service) SetSpellDrawCount(n int) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.spellDrawCount = n
	s.mu.Unlock()
}

// SpellService returns the currently bound spellservice.Service, or nil if none.
func (s *Service) SpellService() *spellservice.Service {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	svc := s.spell
	s.mu.Unlock()
	return svc
}

// SpellChecker returns the underlying spell.Checker of the bound spell service, or nil.
func (s *Service) SpellChecker() spell.Checker {
	svc := s.SpellService()
	if svc == nil {
		return nil
	}
	return svc.Checker()
}

// SpellBackend returns the backend identifier of the active spell checker, or "uninitialized".
func (s *Service) SpellBackend() string {
	ch := s.SpellChecker()
	if ch == nil {
		return "uninitialized"
	}
	return ch.Backend()
}

// BindSpellService ensures a spellservice.Service is bound to checker.
// If the currently bound service already wraps the exact same checker and is open,
// it is returned as-is. Otherwise any prior service is cleanly shut down outside mu.
func (s *Service) BindSpellService(checker spell.Checker, cfg spellservice.Config) *spellservice.Service {
	if s == nil || checker == nil {
		return nil
	}
	s.mu.Lock()
	if s.spell != nil && s.spell.Checker() == checker && !s.spell.Stats().Closed {
		existing := s.spell
		s.mu.Unlock()
		return existing
	}
	old := s.spell
	next := spellservice.New(checker, cfg)
	s.spell = next
	s.mu.Unlock()

	if old != nil {
		old.Shutdown()
	}
	return next
}

// InvalidateSpell invalidates the bound spell service cache if present.
func (s *Service) InvalidateSpell() {
	if svc := s.SpellService(); svc != nil {
		svc.Invalidate()
	}
}

// SetCrashStore replaces the crash store (primarily for tests using crashlog.NewStoreOnly).
func (s *Service) SetCrashStore(store *crashlog.Store) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.crashStore = store
	s.mu.Unlock()
}

// CrashStore returns the active crash store.
func (s *Service) CrashStore() *crashlog.Store {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	st := s.crashStore
	s.mu.Unlock()
	return st
}

// LoadPendingCrash refreshes pendingCrash from crashStore.
func (s *Service) LoadPendingCrash(recoveredDocs int) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.loadPendingCrashLocked(recoveredDocs)
	s.mu.Unlock()
}

func (s *Service) loadPendingCrashLocked(recoveredDocs int) {
	if s.crashStore == nil {
		return
	}
	reports := s.crashStore.PendingReports()
	if len(reports) == 0 {
		return
	}
	latest := reports[0]
	s.pendingCrash = &latest
	s.crashRecoveredN = max(0, recoveredDocs)
}

// PendingCrash returns a copy of the pending crash report, if any.
func (s *Service) PendingCrash() (crashlog.Report, bool) {
	if s == nil {
		return crashlog.Report{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pendingCrash == nil {
		return crashlog.Report{}, false
	}
	return *s.pendingCrash, true
}

// CrashRecoveredCount returns the number of documents recovered after the last crash.
func (s *Service) CrashRecoveredCount() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	n := s.crashRecoveredN
	s.mu.Unlock()
	return n
}

// AcknowledgePendingCrash marks the current pending crash report acknowledged and clears it.
func (s *Service) AcknowledgePendingCrash() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	store := s.crashStore
	var reportPath string
	if s.pendingCrash != nil {
		reportPath = s.pendingCrash.Path
	}
	s.pendingCrash = nil
	s.mu.Unlock()

	if store != nil && reportPath != "" {
		return store.Acknowledge(reportPath)
	}
	return nil
}

// RecordCommand appends a command name to the redacted crash ring buffer.
func (s *Service) RecordCommand(name string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	store := s.crashStore
	s.mu.Unlock()
	if store != nil {
		store.RecordCommand(name)
	}
}

// RecoverPanic writes a redacted crash report synchronously, reloads pendingCrash,
// and records the crash in local diagnostics.
func (s *Service) RecoverPanic(name string, panicVal any, stack []byte, recoveredDocs int) (string, error) {
	if s == nil {
		return "", os.ErrInvalid
	}
	s.mu.Lock()
	store := s.crashStore
	diag := s.diag
	s.mu.Unlock()
	if store == nil {
		return "", os.ErrInvalid
	}
	p, err := store.WriteRecovered(name, panicVal, stack)
	if err != nil {
		return "", err
	}
	s.LoadPendingCrash(recoveredDocs)
	if diag != nil {
		diag.IncCrash()
		_ = diag.Save()
	}
	return p, nil
}

// WriteRecoveredAsync writes a redacted crash report from a background goroutine
// without touching UI-observed pendingCrash state; callers follow up with
// RefreshAfterRecoveredPanic on the UI thread.
func (s *Service) WriteRecoveredAsync(name string, panicVal any, stack []byte) (string, error) {
	if s == nil {
		return "", os.ErrInvalid
	}
	s.mu.Lock()
	store := s.crashStore
	s.mu.Unlock()
	if store == nil {
		return "", os.ErrInvalid
	}
	return store.WriteRecovered(name, panicVal, stack)
}

// RefreshAfterRecoveredPanic reloads pendingCrash and increments local crash diagnostics.
func (s *Service) RefreshAfterRecoveredPanic(recoveredDocs int) {
	if s == nil {
		return
	}
	s.LoadPendingCrash(recoveredDocs)
	if diag := s.Diag(); diag != nil {
		diag.IncCrash()
		_ = diag.Save()
	}
}

// CrashModalReport returns the text currently displayed in the crash/diagnostics modal.
func (s *Service) CrashModalReport() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	r := s.crashModalReport
	s.mu.Unlock()
	return r
}

// SetCrashModalReport sets the text displayed in the crash/diagnostics modal.
func (s *Service) SetCrashModalReport(report string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.crashModalReport = report
	s.mu.Unlock()
}

// Diag returns the local diagnostics store.
func (s *Service) Diag() *diagnostics.Store {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	d := s.diag
	s.mu.Unlock()
	return d
}

// SetDiag replaces the local diagnostics store.
func (s *Service) SetDiag(store *diagnostics.Store) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.diag = store
	s.mu.Unlock()
}

// FormatDiagnosticReport formats a redacted local diagnostic report and stores it
// as the active modal report.
func (s *Service) FormatDiagnosticReport(meta crashlog.Metadata, spellBackend string) string {
	var c diagnostics.Counters
	if diag := s.Diag(); diag != nil {
		c = diag.Snapshot()
	}
	if spellBackend == "" {
		spellBackend = s.SpellBackend()
	}
	report := diagnostics.FormatReport(meta.Version, meta.Commit, meta.VivaVersion, spellBackend, c)
	s.SetCrashModalReport(report)
	return report
}

// ConfigureStartup sets whether startup timing should be logged and its start timestamp.
func (s *Service) ConfigureStartup(measure bool, begin time.Time) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.measureStartup = measure
	s.startupBegin = begin
	s.mu.Unlock()
}

// MarkStartupFrame advances startup instrumentation and returns any metric lines
// that should be printed on this frame.
func (s *Service) MarkStartupFrame(now time.Time, fallbackBegin time.Time, interactive bool) []string {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.measureStartup || s.startupLogged {
		return nil
	}
	start := s.startupBegin
	if start.IsZero() {
		start = fallbackBegin
	}
	elapsed := float64(now.Sub(start).Microseconds()) / 1000.0
	var lines []string
	if !s.firstFrameLogged {
		s.firstFrameLogged = true
		lines = append(lines, fmt.Sprintf("startup_begin_unix_ms=%d\nfirst_frame_ms=%.2f\n", start.UnixMilli(), elapsed))
	}
	if interactive {
		s.startupLogged = true
		lines = append(lines, fmt.Sprintf("interactive_ms=%.2f\n", elapsed))
	}
	return lines
}

// FilterStartupArgs strips --measure-startup from CLI args and reports whether it was present.
func FilterStartupArgs(args []string) (rest []string, measure bool) {
	for _, a := range args {
		if a == "--measure-startup" {
			measure = true
			continue
		}
		rest = append(rest, a)
	}
	return rest, measure
}

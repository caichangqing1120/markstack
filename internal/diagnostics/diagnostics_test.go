package diagnostics

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestStoreRoundTripAndReport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private", "diagnostics.json")
	s := Open(path)
	s.IncSession()
	s.IncModeSwitch()
	s.IncModeSwitch()
	s.IncForcedSourceSwitch()
	s.IncExportPDF()
	s.IncExportDOCX()
	s.IncExportHTML()
	s.IncRichCopy()
	s.IncCrash()
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	reloaded := Open(path).Snapshot()
	if reloaded.Sessions != 1 || reloaded.ModeSwitches != 2 || reloaded.ForcedSourceSwitches != 1 ||
		reloaded.ExportsPDF != 1 || reloaded.ExportsDOCX != 1 || reloaded.ExportsHTML != 1 ||
		reloaded.RichCopies != 1 || reloaded.Crashes != 1 {
		t.Fatalf("unexpected reloaded counters: %+v", reloaded)
	}
	rep := FormatReport("1.2.0", "deadbeef", "v0.6.1", "NSSpellChecker", reloaded)
	if !strings.Contains(rep, "50.0%") || !strings.Contains(rep, "zero document content") {
		t.Fatalf("unexpected report:\n%s", rep)
	}
	u := BuildFeedbackURL("", "1.2.0", "deadbeef")
	if !strings.HasPrefix(u, "https://github.com/caichangqing1120/markstack/issues/new?") {
		t.Fatalf("unexpected url: %s", u)
	}
}

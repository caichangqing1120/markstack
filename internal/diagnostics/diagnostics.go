// Package diagnostics maintains strictly local-only usage counters (zero telemetry,
// zero network uploads) for user-initiated diagnostic reports and feedback.
package diagnostics

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Counters records aggregate session events without storing any document content or paths.
type Counters struct {
	Version              int    `json:"version"`
	Sessions             int    `json:"sessions"`
	ModeSwitches         int    `json:"modeSwitches"`
	ForcedSourceSwitches int    `json:"forcedSourceSwitches"`
	ExportsPDF           int    `json:"exportsPdf"`
	ExportsDOCX          int    `json:"exportsDocx"`
	ExportsHTML          int    `json:"exportsHtml"`
	RichCopies           int    `json:"richCopies"`
	Crashes              int    `json:"crashes"`
	UpdatedAt            string `json:"updatedAt,omitempty"`
}

// Store persists Counters privately (0600) using atomic tmp + Sync + Rename.
type Store struct {
	mu       sync.Mutex
	path     string
	counters Counters
}

// Open loads existing local counters from path or starts fresh if absent.
func Open(path string) *Store {
	s := &Store{path: path, counters: Counters{Version: 1}}
	if path != "" {
		if data, err := os.ReadFile(path); err == nil {
			var loaded Counters
			if json.Unmarshal(data, &loaded) == nil && loaded.Version == 1 {
				s.counters = loaded
			}
		}
	}
	return s
}

func (s *Store) mutate(fn func(*Counters)) {
	if s == nil {
		return
	}
	s.mu.Lock()
	fn(&s.counters)
	s.counters.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	s.mu.Unlock()
}

func (s *Store) IncSession()            { s.mutate(func(c *Counters) { c.Sessions++ }) }
func (s *Store) IncModeSwitch()         { s.mutate(func(c *Counters) { c.ModeSwitches++ }) }
func (s *Store) IncForcedSourceSwitch() { s.mutate(func(c *Counters) { c.ForcedSourceSwitches++ }) }
func (s *Store) IncExportPDF()          { s.mutate(func(c *Counters) { c.ExportsPDF++ }) }
func (s *Store) IncExportDOCX()         { s.mutate(func(c *Counters) { c.ExportsDOCX++ }) }
func (s *Store) IncExportHTML()         { s.mutate(func(c *Counters) { c.ExportsHTML++ }) }
func (s *Store) IncRichCopy()           { s.mutate(func(c *Counters) { c.RichCopies++ }) }
func (s *Store) IncCrash()              { s.mutate(func(c *Counters) { c.Crashes++ }) }

// Snapshot returns a copy of current local counters.
func (s *Store) Snapshot() Counters {
	if s == nil {
		return Counters{Version: 1}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.counters
}

// Save writes current counters atomically to disk (no network transmission ever occurs).
func (s *Store) Save() error {
	if s == nil || s.path == "" {
		return nil
	}
	s.mu.Lock()
	snap := s.counters
	path := s.path
	s.mu.Unlock()

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// FormatReport renders a human-readable, privacy-preserving Markdown report for user export.
func FormatReport(version, commit, vivaVersion, spellBackend string, c Counters) string {
	forcedPct := 0.0
	if c.ModeSwitches > 0 {
		forcedPct = float64(c.ForcedSourceSwitches) * 100 / float64(c.ModeSwitches)
	}
	var b strings.Builder
	b.WriteString("# MarkStack Diagnostic Report (Local Only)\n\n")
	b.WriteString("> Contains zero document content, zero filenames, and zero personal identifiers.\n\n")
	fmt.Fprintf(&b, "- Version: `%s` (`%s`)\n", version, commit)
	fmt.Fprintf(&b, "- Viva: `%s`\n", vivaVersion)
	fmt.Fprintf(&b, "- Platform: `%s/%s` (`%s`)\n", runtime.GOOS, runtime.GOARCH, runtime.Version())
	fmt.Fprintf(&b, "- Spell checker: `%s`\n", spellBackend)
	fmt.Fprintf(&b, "- Sessions: %d\n", c.Sessions)
	fmt.Fprintf(&b, "- Mode switches: %d (forced to source: %d, %.1f%%)\n", c.ModeSwitches, c.ForcedSourceSwitches, forcedPct)
	fmt.Fprintf(&b, "- Exports: PDF %d · DOCX %d · HTML %d · Rich Copy %d\n", c.ExportsPDF, c.ExportsDOCX, c.ExportsHTML, c.RichCopies)
	fmt.Fprintf(&b, "- Recorded crashes: %d\n", c.Crashes)
	return b.String()
}

// BuildFeedbackURL returns a pre-filled GitHub issue URL with environment metadata only.
func BuildFeedbackURL(repoURL, version, commit string) string {
	repoURL = strings.TrimRight(repoURL, "/")
	if repoURL == "" {
		repoURL = "https://github.com/caichangqing1120/markstack"
	}
	body := fmt.Sprintf("### Environment\n- MarkStack: `%s` (`%s`)\n- OS: `%s/%s`\n\n### Feedback / Steps to Reproduce\n\n",
		version, commit, runtime.GOOS, runtime.GOARCH)
	q := url.Values{}
	q.Set("body", body)
	return repoURL + "/issues/new?" + q.Encode()
}

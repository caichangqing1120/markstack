// Package crashlog captures Go fatal crashes (via debug.SetCrashOutput) and
// recovered goroutine panics with strict redaction: zero document content and
// hashed local filesystem paths.
package crashlog

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	maxRecentCommands = 20
	maxReportBytes    = 64 << 10
	ackSuffix         = ".ack"
)

// Metadata describes the running application build without user PII.
type Metadata struct {
	Version     string
	Commit      string
	VivaVersion string
}

// Report represents one unacknowledged local crash log.
type Report struct {
	Path      string
	Name      string
	Timestamp time.Time
	Content   string
}

// Store manages crash output capture, recent command history, and pending reports.
type Store struct {
	dir        string
	meta       Metadata
	mu         sync.Mutex
	commands   []string
	activeFile *os.File
	activeName string
}

// Install initializes dir (0700) and installs debug.SetCrashOutput onto a new file.
// Empty 0-byte crash files are removed automatically on Close so normal exits never
// trigger a false crash-recovery banner.
func Install(dir string, meta Metadata) (*Store, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, os.ErrInvalid
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{dir: dir, meta: meta}
	name := fmt.Sprintf("crash-%s-%d.txt", time.Now().UTC().Format("20060102-150405"), os.Getpid())
	full := filepath.Join(dir, name)
	f, err := os.OpenFile(full, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err == nil {
		if setErr := debug.SetCrashOutput(f, debug.CrashOptions{}); setErr == nil {
			s.activeFile = f
			s.activeName = name
		} else {
			_ = f.Close()
			_ = os.Remove(full)
		}
	}
	return s, nil
}

// NewStoreOnly creates a Store without replacing process-global debug.SetCrashOutput (useful in tests).
func NewStoreOnly(dir string, meta Metadata) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &Store{dir: dir, meta: meta}, nil
}

// Close detaches debug.SetCrashOutput and deletes the active file if it is still empty.
func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	f := s.activeFile
	name := s.activeName
	s.activeFile = nil
	s.activeName = ""
	s.mu.Unlock()
	if f == nil {
		return nil
	}
	_ = debug.SetCrashOutput(nil, debug.CrashOptions{})
	info, err := f.Stat()
	_ = f.Close()
	if err == nil && info.Size() == 0 {
		_ = os.Remove(filepath.Join(s.dir, name))
	}
	return nil
}

// RecordCommand appends a sanitized command name to the 20-entry ring buffer.
func (s *Store) RecordCommand(name string) {
	if s == nil {
		return
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	if len(name) > 80 {
		name = name[:80]
	}
	s.mu.Lock()
	if len(s.commands) >= maxRecentCommands {
		copy(s.commands, s.commands[1:])
		s.commands[len(s.commands)-1] = name
	} else {
		s.commands = append(s.commands, name)
	}
	s.mu.Unlock()
}

// RecentCommands returns a copy of up to the last 20 recorded command names.
func (s *Store) RecentCommands() []string {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.commands)
}

// WriteRecovered writes a strictly redacted report for a recovered panic.
func (s *Store) WriteRecovered(source string, panicVal any, stack []byte) (string, error) {
	if s == nil {
		return "", os.ErrInvalid
	}
	if len(stack) == 0 {
		stack = debug.Stack()
	}
	var b strings.Builder
	now := time.Now().UTC()
	fmt.Fprintf(&b, "MarkStack Crash Report\n")
	fmt.Fprintf(&b, "Time: %s\n", now.Format(time.RFC3339))
	fmt.Fprintf(&b, "Version: %s (commit %s)\n", fallbackStr(s.meta.Version, "dev"), fallbackStr(s.meta.Commit, "unknown"))
	fmt.Fprintf(&b, "Viva: %s\n", fallbackStr(s.meta.VivaVersion, "unknown"))
	fmt.Fprintf(&b, "Platform: %s/%s (Go %s)\n", runtime.GOOS, runtime.GOARCH, runtime.Version())
	fmt.Fprintf(&b, "Source: %s\n", Redact(source))
	fmt.Fprintf(&b, "Panic: %s\n", Redact(fmt.Sprintf("%T", panicVal)))
	cmds := s.RecentCommands()
	if len(cmds) > 0 {
		fmt.Fprintf(&b, "Recent commands (%d): %s\n", len(cmds), strings.Join(cmds, " -> "))
	}
	fmt.Fprintf(&b, "\nStack:\n%s\n", Redact(string(stack)))

	content := b.String()
	if len(content) > maxReportBytes {
		content = content[:maxReportBytes] + "\n...[truncated]\n"
	}
	name := fmt.Sprintf("recovered-%s-%d.txt", now.Format("20060102-150405.000000"), os.Getpid())
	full := filepath.Join(s.dir, name)
	tmp := full + ".tmp"
	if err := os.WriteFile(tmp, []byte(content), 0o600); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, full); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return full, nil
}

// PendingReports returns all non-empty, unacknowledged crash reports sorted newest first.
func (s *Store) PendingReports() []Report {
	if s == nil {
		return nil
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil
	}
	s.mu.Lock()
	active := s.activeName
	s.mu.Unlock()

	var out []Report
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || name == active || !strings.HasSuffix(name, ".txt") || strings.HasSuffix(name, ackSuffix) {
			continue
		}
		info, infoErr := entry.Info()
		if infoErr != nil || info.Size() == 0 {
			continue
		}
		full := filepath.Join(s.dir, name)
		raw, readErr := os.ReadFile(full)
		if readErr != nil {
			continue
		}
		if len(raw) > maxReportBytes {
			raw = raw[:maxReportBytes]
		}
		out = append(out, Report{
			Path:      full,
			Name:      name,
			Timestamp: info.ModTime(),
			Content:   Redact(string(raw)),
		})
	}
	slices.SortFunc(out, func(a, b Report) int {
		if a.Timestamp.After(b.Timestamp) {
			return -1
		}
		if a.Timestamp.Before(b.Timestamp) {
			return 1
		}
		return strings.Compare(b.Name, a.Name)
	})
	return out
}

// Acknowledge marks a pending report so it won't re-trigger the recovery banner.
func (s *Store) Acknowledge(path string) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	return os.Rename(path, path+ackSuffix)
}

var (
	unixPathRe = regexp.MustCompile(`(?:/Users|/home|/private/tmp|/private/var|/var/folders|/tmp)/[^\s:,)"']+`)
	winPathRe  = regexp.MustCompile(`[A-Za-z]:\\[^\s:,)"']+`)
)

// Redact replaces absolute local filesystem paths with short SHA-256 hashes while
// retaining source filenames (.go) for stack trace diagnostics.
func Redact(raw string) string {
	if raw == "" {
		return ""
	}
	replacePath := func(match string) string {
		norm := strings.ReplaceAll(match, "\\", "/")
		sum := sha256.Sum256([]byte(norm))
		tag := hex.EncodeToString(sum[:4])
		base := norm
		if idx := strings.LastIndexByte(norm, '/'); idx >= 0 {
			base = norm[idx+1:]
		}
		if strings.HasSuffix(base, ".go") {
			return "<src:" + tag + ">/" + base
		}
		return "<path:" + tag + ">"
	}
	out := unixPathRe.ReplaceAllStringFunc(raw, replacePath)
	out = winPathRe.ReplaceAllStringFunc(out, replacePath)
	return out
}

// BuildGitHubIssueURL constructs a pre-filled GitHub issue URL with zero document content.
func BuildGitHubIssueURL(repoURL string, report Report) string {
	repoURL = strings.TrimRight(repoURL, "/")
	if repoURL == "" {
		repoURL = "https://github.com/caichangqing1120/markstack"
	}
	body := "### Crash Report (auto-redacted, no document content)\n\n```\n"
	snippet := report.Content
	if len(snippet) > 2600 {
		snippet = snippet[:2600] + "\n...[truncated]\n"
	}
	body += snippet + "\n```\n"
	params := url.Values{}
	params.Set("title", "Crash report: "+report.Name)
	params.Set("body", body)
	return repoURL + "/issues/new?" + params.Encode()
}

func fallbackStr(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

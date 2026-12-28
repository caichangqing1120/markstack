// Package editorhost defines the UI-independent boundary used by embedded
// MarkStack editors. The standalone application and a future Lithe nativeView
// both use the same document safety rules through this package.
package editorhost

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"unicode/utf8"

	"markstack/internal/workspace"
)

var (
	ErrClosed       = errors.New("editor document is closed")
	ErrDirty        = errors.New("editor document has unsaved changes")
	ErrConflict     = workspace.ErrConflict
	ErrInvalidRange = errors.New("editor edit range is invalid")
)

// Document is one host-owned Markdown document. Its snapshot remains the
// source of truth for encoding, BOM, newline style, and disk revision checks.
type Document struct {
	path     string
	snapshot workspace.Snapshot
	text     string
	closed   bool
}

// Path returns the absolute path captured when the document was opened.
func (document *Document) Path() string {
	if document == nil {
		return ""
	}
	return document.path
}

// Text returns the current in-memory Markdown text.
func (document *Document) Text() (string, error) {
	if err := document.ensureOpen(); err != nil {
		return "", err
	}
	return document.text, nil
}

// SetText replaces the in-memory text. It does not write to disk.
func (document *Document) SetText(text string) error {
	if err := document.ensureOpen(); err != nil {
		return err
	}
	if !utf8Text(text) {
		return fmt.Errorf("document is not valid UTF-8 text")
	}
	document.text = text
	return nil
}

// ApplyEdit replaces a UTF-8 byte range in memory. Callers must provide
// rune-boundary offsets, which keeps source-range edits safe for CJK text and
// lets the embedded view reuse the same patch semantics as the standalone app.
func (document *Document) ApplyEdit(start, end int, replacement string) error {
	if err := document.ensureOpen(); err != nil {
		return err
	}
	if start < 0 || end < start || end > len(document.text) ||
		(start < len(document.text) && !utf8.RuneStart(document.text[start])) ||
		(end < len(document.text) && !utf8.RuneStart(document.text[end])) ||
		!utf8.ValidString(replacement) || containsNUL(replacement) {
		return ErrInvalidRange
	}
	document.text = document.text[:start] + replacement + document.text[end:]
	return nil
}

// Dirty reports whether the in-memory text differs from the loaded snapshot.
func (document *Document) Dirty() bool {
	return document != nil && !document.closed && document.text != document.snapshot.Text
}

// Save atomically writes the current text after verifying that the source file
// has not changed since Open. Unchanged text still goes through the snapshot
// encoder and therefore preserves the original bytes exactly.
func (document *Document) Save() error {
	if err := document.ensureOpen(); err != nil {
		return err
	}
	encoded, err := document.snapshot.Encode(document.text)
	if err != nil {
		return err
	}
	next, err := workspace.Write(document.snapshot, encoded)
	if err != nil {
		return err
	}
	document.snapshot = next
	document.text = next.Text
	return nil
}

// Close releases the document handle. Closing a dirty document is rejected so
// an embedded host cannot silently discard edits during view destruction.
func (document *Document) Close() error {
	if document == nil || document.closed {
		return nil
	}
	if document.Dirty() {
		return ErrDirty
	}
	document.closed = true
	return nil
}

func (document *Document) ensureOpen() error {
	if document == nil || document.closed {
		return ErrClosed
	}
	return nil
}

// Workspace is the minimal document and directory service an embedded editor
// needs. A Lithe adapter can implement it with host file APIs without changing
// the editor core.
type Workspace interface {
	Open(path string) (*Document, error)
	List(directory string) ([]Entry, error)
}

// Host bundles workspace access with an optional frame callback. The callback
// is intentionally a function so the package remains independent of Viva and
// can be tested with a fake host.
type Host struct {
	Workspace    Workspace
	RequestFrame func()
}

func NewLocalHost(requestFrame func()) Host {
	return Host{Workspace: LocalWorkspace{}, RequestFrame: requestFrame}
}

func (host Host) Open(path string) (*Document, error) {
	if host.Workspace == nil {
		return nil, errors.New("editor host has no workspace")
	}
	return host.Workspace.Open(path)
}

func (host Host) List(directory string) ([]Entry, error) {
	if host.Workspace == nil {
		return nil, errors.New("editor host has no workspace")
	}
	return host.Workspace.List(directory)
}

func (host Host) Invalidate() {
	if host.RequestFrame != nil {
		host.RequestFrame()
	}
}

// LocalWorkspace opens local Markdown files using the same guarded snapshot
// implementation as the standalone MarkStack application.
type LocalWorkspace struct{}

func (LocalWorkspace) Open(path string) (*Document, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	snapshot, err := workspace.Load(absolute)
	if err != nil {
		return nil, err
	}
	return &Document{path: absolute, snapshot: snapshot, text: snapshot.Text}, nil
}

func (LocalWorkspace) List(directory string) ([]Entry, error) {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return nil, err
	}
	result := make([]Entry, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !workspace.IsMarkdown(entry.Name()) {
			continue
		}
		result = append(result, Entry{Name: entry.Name(), Path: filepath.Join(directory, entry.Name())})
	}
	return result, nil
}

// Entry is a Markdown file returned by a workspace listing.
type Entry struct {
	Name string
	Path string
}

func utf8Text(value string) bool {
	return utf8.ValidString(value) && !containsNUL(value)
}

func containsNUL(value string) bool {
	for i := 0; i < len(value); i++ {
		if value[i] == 0 {
			return true
		}
	}
	return false
}

package main

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"markstack/internal/markdownview"
	"markstack/internal/workspace"
)

func TestStaleOutlineTargetDoesNotSwitchToSource(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# This week\n\n- [ ] Task\n")
	clickID(t, driver, renderedModeID)
	state.outlines = []markdownview.Entry{{Title: "stale title", Level: 1, Rune: 2}}
	if !state.navigateOutline(0) || state.mode != renderedMode || state.session.Current().Text() != "# This week\n\n- [ ] Task\n" || state.message != "" || !state.rich.active {
		t.Fatalf("stale outline changed mode or source: mode=%v message=%q", state.mode, state.message)
	}
}

func TestBacklinkNavigationKeepsRenderedMode(t *testing.T) {
	root := t.TempDir()
	from := filepath.Join(root, "from.md")
	target := filepath.Join(root, "target.md")
	source := strings.Repeat("Filler paragraph\n\n", 20) + "Reference [jump](target.md)\n"
	if err := os.WriteFile(from, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("# Target\n"), 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.session.Root = root
	if _, err := state.session.OpenWorkspaceMarkdown("target.md"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	state.openBacklink(workspace.Backlink{
		Relative: "from.md", Fingerprint: sha256.Sum256([]byte(source)), ByteOffset: strings.Index(source, "[jump]"),
	})
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || state.session.Current().Path != from || state.session.Current().Dirty() || !state.rich.active || state.rich.index != 20 {
		t.Fatalf("backlink changed view or missed paragraph: mode=%v path=%q active=%v index=%d", state.mode, state.session.Current().Path, state.rich.active, state.rich.index)
	}
}

func TestBacklinkNavigationKeepsReadMode(t *testing.T) {
	root := t.TempDir()
	source := strings.Repeat("Filler paragraph\n\n", 20) + "Reference [jump](target.md)\n"
	if err := os.WriteFile(filepath.Join(root, "from.md"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "target.md"), []byte("# Target\n"), 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.session.Root = root
	if _, err := state.session.OpenWorkspaceMarkdown("target.md"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, readModeID)
	state.openBacklink(workspace.Backlink{
		Relative: "from.md", Fingerprint: sha256.Sum256([]byte(source)), ByteOffset: strings.Index(source, "[jump]"),
	})
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.mode != readMode || state.session.Current().Title != "from.md" || state.session.Current().Dirty() || state.previewScroll <= 0 {
		if err := driver.Advance(200 * time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	if state.mode != readMode || state.session.Current().Title != "from.md" || state.session.Current().Dirty() || state.previewScroll <= 0 {
		t.Fatalf("read-mode backlink changed view or missed scroll: mode=%v scroll=%v", state.mode, state.previewScroll)
	}
}

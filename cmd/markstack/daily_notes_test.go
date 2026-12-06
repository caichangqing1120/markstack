package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOpenDailyNoteInWorkspaceUsesCustomTemplateAndIdempotentReopen(t *testing.T) {
	state, driver := testDriver(t)
	root := t.TempDir()
	tplDir := filepath.Join(root, ".markstack", "templates")
	if err := os.MkdirAll(tplDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tplDir, "daily.md"), []byte("# 日记 {{date}} ({{weekday}})\n\n- 晨间计划\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tplDir, "rfc.md"), []byte("# RFC: {{title}} · {{date}}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := state.session.RequestWorkspace(root); err != nil {
		t.Fatal(err)
	}
	state.aux.dailyNoteClock = time.Date(2026, 12, 5, 8, 15, 0, 0, time.UTC)

	state.openDailyNote()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	cur := state.session.Current()
	if cur == nil || !strings.HasSuffix(filepath.ToSlash(cur.Path), "daily/2026-12-05.md") {
		t.Fatalf("active daily note = %+v", cur)
	}
	if !strings.Contains(cur.Text(), "# 日记 2026-12-05 (周六)") {
		t.Fatalf("unexpected daily note body:\n%s", cur.Text())
	}

	// Custom template appears in Command Palette and expands variables cleanly.
	customs := state.workspaceCustomTemplates()
	if len(customs) != 1 || customs[0].Name != "rfc" {
		t.Fatalf("workspaceCustomTemplates = %+v", customs)
	}
	state.newFromWorkspaceTemplate(customs[0])
	if !strings.Contains(state.session.Current().Text(), "# RFC: rfc · 2026-12-05") {
		t.Fatalf("unexpected custom template expansion:\n%s", state.session.Current().Text())
	}

	// Reopening today's daily note switches back to the existing file without overwriting.
	state.openDailyNote()
	if !strings.HasSuffix(filepath.ToSlash(state.session.Current().Path), "daily/2026-12-05.md") {
		t.Fatalf("did not focus existing daily note: %s", state.session.Current().Path)
	}
}

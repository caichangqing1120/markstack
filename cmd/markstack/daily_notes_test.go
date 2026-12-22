package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"markstack/internal/session"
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
	customs := session.CustomTemplates(state.session.Root)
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

func TestDailyNoteTemplatePrecedenceAndSettingsEditReset(t *testing.T) {
	privDir := filepath.Join(t.TempDir(), "private")
	t.Setenv("MARKSTACK_SETTINGS_PATH", filepath.Join(privDir, "settings.json"))
	state, driver := testDriver(t)
	state.aux.dailyNoteClock = time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)

	// 1. Customize global template when no workspace is open.
	openDailyTemplateForEdit(state, true)
	globalDoc := state.session.Current()
	if globalDoc == nil || filepath.Base(globalDoc.Path) != "daily-template.md" || state.mode != editMode {
		t.Fatalf("expected global daily-template.md open in editMode, doc=%+v mode=%v", globalDoc, state.mode)
	}
	globalDoc.Replace("# 全局日记 {{date}} ({{weekday}})\n\n- [ ] 核心任务\n")
	state.saveActive(false)
	if got := session.DailyNoteBody(state.session.Root, state.settingsStore, state.aux.dailyNoteClock, state.effectiveLocale().Chinese()); !strings.Contains(got, "# 全局日记 2026-12-06 (周日)") {
		t.Fatalf("global template did not take effect:\n%s", got)
	}

	// 2. Workspace template overrides global template.
	wsRoot := t.TempDir()
	if _, err := state.session.RequestWorkspace(wsRoot); err != nil {
		t.Fatal(err)
	}
	openDailyTemplateForEdit(state, false)
	wsDoc := state.session.Current()
	if wsDoc == nil || !strings.HasSuffix(filepath.ToSlash(wsDoc.Path), ".markstack/templates/daily.md") {
		t.Fatalf("expected workspace daily.md open, got %+v", wsDoc)
	}
	wsDoc.Replace("# 项目日记 {{date}}\n")
	state.saveActive(false)
	if got := session.DailyNoteBody(state.session.Root, state.settingsStore, state.aux.dailyNoteClock, state.effectiveLocale().Chinese()); got != "# 项目日记 2026-12-06\n" {
		t.Fatalf("workspace template did not override global:\n%s", got)
	}

	// 3. Reset workspace template -> falls back to global; reset global -> falls back to built-in.
	resetDailyTemplate(state, false)
	if got := session.DailyNoteBody(state.session.Root, state.settingsStore, state.aux.dailyNoteClock, state.effectiveLocale().Chinese()); !strings.Contains(got, "# 全局日记 2026-12-06") {
		t.Fatalf("did not fall back to global template after workspace reset:\n%s", got)
	}
	resetDailyTemplate(state, true)
	if got := session.DailyNoteBody(state.session.Root, state.settingsStore, state.aux.dailyNoteClock, state.effectiveLocale().Chinese()); !strings.Contains(got, "## 今日重点") {
		t.Fatalf("did not fall back to built-in template after global reset:\n%s", got)
	}

	// 4. Settings -> Writing exposes the Daily Note Template card cleanly.
	state.openSettingsSection(settingsWriting)
	_ = driver.Pump()
	scrollSettings(t, driver, 1600)
	if !hasText(driver, "今日日记模板") {
		t.Fatal("expected Daily Note Template card in Settings -> Writing")
	}
}

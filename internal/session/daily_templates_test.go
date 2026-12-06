package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExpandTemplateVariablesAndDailyNote(t *testing.T) {
	when := time.Date(2026, 12, 5, 9, 30, 0, 0, time.UTC) // Saturday
	got := ExpandTemplateVariables("# {{title}} ({{date}} {{time}} {{weekday}})", TemplateVars{
		Title: "架构评审",
		Now:   when,
		ZH:    true,
	})
	if got != "# 架构评审 (2026-12-05 09:30 周六)" {
		t.Fatalf("ExpandTemplateVariables = %q", got)
	}
	if rel := filepath.ToSlash(DailyNoteRelativePath(when)); rel != "daily/2026-12-05.md" {
		t.Fatalf("DailyNoteRelativePath = %q", rel)
	}
	daily := DefaultDailyNoteMarkdown(when, true)
	if !strings.Contains(daily, "2026-12-05 · 周六") || !strings.Contains(daily, "tags: [daily]") {
		t.Fatalf("unexpected daily template:\n%s", daily)
	}
}

func TestLoadWorkspaceTemplates(t *testing.T) {
	root := t.TempDir()
	tplDir := filepath.Join(root, ".markstack", "templates")
	if err := os.MkdirAll(tplDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tplDir, "meeting.md"), []byte("# 会议纪要 {{date}}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tplDir, "daily.md"), []byte("# 自定义日记 {{weekday}}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	list, err := LoadWorkspaceTemplates(root)
	if err != nil {
		t.Fatalf("LoadWorkspaceTemplates: %v", err)
	}
	if len(list) != 2 || list[0].Name != "daily" || list[1].Name != "meeting" {
		t.Fatalf("templates = %+v", list)
	}
}

func TestDailyTemplateEnsureLoadAndRemove(t *testing.T) {
	cfgDir := filepath.Join(t.TempDir(), "cfg")
	seed := DefaultDailyNoteTemplate(true)
	if !strings.Contains(seed, "{{date}}") || !strings.Contains(seed, "{{weekday}}") {
		t.Fatalf("default template missing placeholders:\n%s", seed)
	}
	path, created, err := EnsureDailyTemplateFile(cfgDir, GlobalDailyTemplateName, seed)
	if err != nil || !created {
		t.Fatalf("EnsureDailyTemplateFile create: path=%q created=%v err=%v", path, created, err)
	}
	custom := "# 我的每日复盘 {{date}} · {{weekday}}\n"
	if err := os.WriteFile(path, []byte(custom), 0o600); err != nil {
		t.Fatal(err)
	}
	// Second call must preserve existing user template without overwriting.
	_, createdAgain, err := EnsureDailyTemplateFile(cfgDir, GlobalDailyTemplateName, seed)
	if err != nil || createdAgain {
		t.Fatalf("EnsureDailyTemplateFile overwrite guard failed: created=%v err=%v", createdAgain, err)
	}
	loaded, found, err := LoadDailyTemplateFile(cfgDir, GlobalDailyTemplateName)
	if err != nil || !found || loaded != custom {
		t.Fatalf("LoadDailyTemplateFile = %q found=%v err=%v", loaded, found, err)
	}
	removed, err := RemoveDailyTemplateFile(cfgDir, GlobalDailyTemplateName)
	if err != nil || !removed {
		t.Fatalf("RemoveDailyTemplateFile: removed=%v err=%v", removed, err)
	}
	if _, found, err := LoadDailyTemplateFile(cfgDir, GlobalDailyTemplateName); err != nil || found {
		t.Fatalf("expected removed template to be absent: found=%v err=%v", found, err)
	}

	wsRoot := t.TempDir()
	wsPath, wsCreated, err := EnsureWorkspaceDailyTemplate(wsRoot, custom)
	if err != nil || !wsCreated || !strings.HasSuffix(filepath.ToSlash(wsPath), ".markstack/templates/daily.md") {
		t.Fatalf("EnsureWorkspaceDailyTemplate: path=%q created=%v err=%v", wsPath, wsCreated, err)
	}
}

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

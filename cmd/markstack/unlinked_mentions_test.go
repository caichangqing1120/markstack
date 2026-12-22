package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"markstack/internal/workspace"
)

func TestUnlinkedMentionsConvertOneClick(t *testing.T) {
	root := workspace.CleanResolvedPath(t.TempDir())
	target := filepath.Join(root, "架构规划.md")
	other := filepath.Join(root, "日报.md")
	if err := os.WriteFile(target, []byte("# 架构规划\n\n核心内容。\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte("今天梳理了架构规划的接口。\n"), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	m5OpenWorkspace(t, driver, root)
	m5OpenFile(t, driver, target)
	clickID(t, driver, outlineToggleID)
	clickID(t, driver, backlinksTabID)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		_ = driver.Pump()
		if len(state.panels.backlinks.data.unlinked) == 1 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if len(state.panels.backlinks.data.unlinked) != 1 {
		t.Fatalf("expected 1 unlinked mention, got %+v", state.panels.backlinks.data.unlinked)
	}
	clickID(t, driver, unlinkedButtons.At(0))
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		_ = driver.Pump()
		if len(state.panels.backlinks.data.rows) == 1 && len(state.panels.backlinks.data.unlinked) == 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	raw, err := os.ReadFile(other)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "[架构规划](架构规划.md)") {
		t.Fatalf("converted file content = %q", string(raw))
	}
	if len(state.panels.backlinks.data.rows) != 1 || len(state.panels.backlinks.data.unlinked) != 0 {
		t.Fatalf("backlinks did not refresh after linking: rows=%d unlinked=%d", len(state.panels.backlinks.data.rows), len(state.panels.backlinks.data.unlinked))
	}
}

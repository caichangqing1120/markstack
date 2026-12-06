//go:build vivahead

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"markstack/internal/session"
)

func TestHeadlessM28FirstLaunchDefaultsAndStarterWorkspace(t *testing.T) {
	// 1. Verify calm first-launch defaults (zero telemetry, Labs all OFF).
	var prefs session.Preferences
	applyFirstLaunchDefaults(&prefs)
	if !prefs.AutoSave || !prefs.CJKVisualSpacing || !prefs.HideFormatBar {
		t.Fatalf("unexpected defaults: %+v", prefs)
	}
	if !prefs.SpellCheckEnabled() {
		t.Fatal("expected SpellCheckEnabled() == true by default")
	}
	if got := prefs.EffectivePunctCompression(); got != "all" {
		t.Fatalf("EffectivePunctCompression() = %q, want %q", got, "all")
	}
	if prefs.Labs != (session.LabsFlags{}) {
		t.Fatalf("expected all Labs flags OFF on first launch, got %+v", prefs.Labs)
	}

	// 2. Chinese starter workspace creation, no setup wizard modal, clean layout, non-destructive re-run.
	state, hs, driver, _ := openV05HeadlessSession(t, 1200, 780)
	t.Cleanup(state.shutdownBackground)
	state.preferences.Language = "zh-CN"

	docsZH := filepath.Join(t.TempDir(), "Documents")
	wsZH, welcomeZH, created := initFirstLaunchStarterWorkspace(state, docsZH)
	if !created {
		t.Fatal("expected Chinese welcome guide created on first run")
	}
	if filepath.Base(wsZH) != "墨栈" || filepath.Base(welcomeZH) != "欢迎使用 MarkStack.md" {
		t.Fatalf("unexpected ZH starter paths: ws=%q welcome=%q", wsZH, welcomeZH)
	}
	if state.settingsOpen || state.palette.query != nil || state.aux.crashModalOpen {
		t.Fatal("first launch must not display any blocking setup wizard or modal")
	}
	if state.mode != renderedMode {
		t.Fatalf("expected renderedMode on first launch, got %v", state.mode)
	}
	assertV05LayoutClean(t, hs, driver, state, "m28-first-launch-zh")

	// Existing user edits must NEVER be overwritten on re-init.
	customNote := "# 我的自定义欢迎页\n"
	if err := os.WriteFile(welcomeZH, []byte(customNote), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, createdAgain := initFirstLaunchStarterWorkspace(state, docsZH)
	if createdAgain {
		t.Fatal("expected created=false when welcome file already exists")
	}
	disk, err := os.ReadFile(welcomeZH)
	if err != nil || string(disk) != customNote {
		t.Fatalf("existing welcome note was overwritten: got %q err=%v", string(disk), err)
	}

	// 3. English starter workspace creation & clean layout.
	state.preferences.Language = "en"
	docsEN := filepath.Join(t.TempDir(), "DocumentsEN")
	wsEN, welcomeEN, createdEN := initFirstLaunchStarterWorkspace(state, docsEN)
	if !createdEN || filepath.Base(wsEN) != "MarkStack" || filepath.Base(welcomeEN) != "Welcome to MarkStack.md" {
		t.Fatalf("unexpected EN starter result: created=%v ws=%q welcome=%q", createdEN, wsEN, welcomeEN)
	}
	rawEN, err := os.ReadFile(welcomeEN)
	if err != nil || !strings.Contains(string(rawEN), "3-Minute Quick Tour") {
		t.Fatalf("unexpected EN welcome content: err=%v", err)
	}
	assertV05LayoutClean(t, hs, driver, state, "m28-first-launch-en")
}

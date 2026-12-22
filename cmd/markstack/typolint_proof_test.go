package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"markstack/internal/editproposal"
	"markstack/internal/typolint"
	"markstack/internal/workspace"
)

func TestH49TypoLintPanguDefaultOffWorkspaceTermsAndQuotes(t *testing.T) {
	settingsDir := filepath.Join(t.TempDir(), "settings")
	if err := os.MkdirAll(filepath.Join(settingsDir, "writing"), 0700); err != nil {
		t.Fatal(err)
	}
	settingsPath := filepath.Join(settingsDir, "settings.json")
	t.Setenv("MARKSTACK_SETTINGS_PATH", settingsPath)

	// Global terminology dictionary
	globalDict := filepath.Join(settingsDir, "writing", writingDictionaryName)
	if err := os.WriteFile(globalDict, []byte("Github => GlobalGitHub\nK8s => Kubernetes\n"), 0600); err != nil {
		t.Fatal(err)
	}

	// Workspace with overriding .markstack/writing-terms.md
	wsRoot := workspace.CleanResolvedPath(t.TempDir())
	if err := os.MkdirAll(filepath.Join(wsRoot, ".markstack"), 0755); err != nil {
		t.Fatal(err)
	}
	wsDict := filepath.Join(wsRoot, ".markstack", writingDictionaryName)
	if err := os.WriteFile(wsDict, []byte("Github => GitHub\n"), 0644); err != nil {
		t.Fatal(err)
	}

	docPath := filepath.Join(wsRoot, "proof.md")
	initial := "使用Go语言在Github部署K8s，保留 `Github` 与 $Github$ 与 https://Github.com 。\n\n他说“使用 **Go** 语言”。\n\n未闭合“不改。\n"
	if err := os.WriteFile(docPath, []byte(initial), 0644); err != nil {
		t.Fatal(err)
	}

	state, driver := testDriver(t)
	m5OpenWorkspace(t, driver, wsRoot)
	if !state.openFile(docPath) {
		t.Fatalf("failed to open proof.md: %s", state.message)
	}
	state.cmdReg().setViewMode(renderedMode)

	// 1. Default preferences: PanguSpacing is OFF, workspace term overrides global, protected spans untouched.
	if state.preferences.TypographyPanguSpace {
		t.Fatal("default TypographyPanguSpace must be false")
	}
	state.runLocalTypographyLint()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	prop, rev := state.aiCtrl().currentProposal()
	if rev == nil || prop.Status != editproposal.StatusPending {
		t.Fatalf("expected pending typography lint proposal, got %+v (msg=%q)", prop, state.message)
	}
	clickID(t, driver, rev.buttonID(proposalReplace))
	afterDefault := state.session.Current().Text()
	if !strings.Contains(afterDefault, "使用Go语言在GitHub部署Kubernetes") {
		t.Fatalf("default lint must keep Pangu off and apply workspace>global terms, got:\n%s", afterDefault)
	}
	if strings.Contains(afterDefault, "GlobalGitHub") {
		t.Fatalf("workspace rule failed to override global rule:\n%s", afterDefault)
	}
	if !strings.Contains(afterDefault, "`Github`") || !strings.Contains(afterDefault, "$Github$") || !strings.Contains(afterDefault, "https://Github.com") {
		t.Fatalf("protected spans were modified:\n%s", afterDefault)
	}
	if !strings.Contains(afterDefault, "他说“使用 **Go** 语言”。") || !strings.Contains(afterDefault, "未闭合“不改。") {
		t.Fatalf("default quote style should remain unchanged:\n%s", afterDefault)
	}

	// 2. Enable PanguSpacing=true and QuoteStyle="corner": Pangu spacing + balanced quotes across bold + skip unbalanced!
	prefs := state.preferences
	prefs.TypographyPanguSpace = true
	prefs.TypographyQuoteStyle = "corner"
	state.changeSettings(prefs)
	state.runLocalTypographyLint()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	prop, rev = state.aiCtrl().currentProposal()
	if rev == nil || prop.Status != editproposal.StatusPending {
		t.Fatalf("expected pending proposal with Pangu+CornerQuotes, got %+v (msg=%q)", prop, state.message)
	}
	clickID(t, driver, rev.buttonID(proposalReplace))
	afterOptIn := state.session.Current().Text()
	if !strings.Contains(afterOptIn, "使用 Go 语言在 GitHub 部署 Kubernetes") {
		t.Fatalf("explicit PanguSpacing=true did not insert spaces:\n%s", afterOptIn)
	}
	if !strings.Contains(afterOptIn, "他说「使用 **Go** 语言」。") || !strings.Contains(afterOptIn, "未闭合“不改。") {
		t.Fatalf("corner quote conversion failed or corrupted unbalanced quote:\n%s", afterOptIn)
	}

	// 3. Step-by-step runWritingProof also respects QuoteStyle ("curly") & workspace terms.
	prefs.TypographyQuoteStyle = "curly"
	state.changeSettings(prefs)
	runWritingProof(state, false)
	if !strings.Contains(state.message, "「 → “") {
		t.Fatalf("expected runWritingProof to suggest curly quote conversion, got msg=%q", state.message)
	}
	runWritingProof(state, true)
	if !strings.Contains(state.session.Current().Text(), "他说“使用 **Go** 语言」") {
		t.Fatalf("expected first quote replaced by runWritingProof, got:\n%s", state.session.Current().Text())
	}

	// 4. Symlink workspace .markstack/writing-terms.md must be rejected safely.
	outsideTarget := filepath.Join(t.TempDir(), "outside.md")
	if err := os.WriteFile(outsideTarget, []byte("Foo => Bar\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(wsDict); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideTarget, wsDict); err == nil {
		if _, _, err := typolint.ReadWorkspaceDictionary(wsRoot); err == nil {
			t.Fatal("expected symlink .markstack/writing-terms.md to be rejected")
		}
	}
}

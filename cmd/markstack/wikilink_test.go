package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"

	"markstack/internal/workspace"
)

func TestWikiLinkCJKTriggerAndCreateNewNote(t *testing.T) {
	root := workspace.CleanResolvedPath(t.TempDir())
	noteA := filepath.Join(root, "主笔记.md")
	noteB := filepath.Join(root, "架构设计.md")
	if err := os.WriteFile(noteA, []byte("这里引用文字"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(noteB, []byte("# 架构设计\n\n## 存储层\n"), 0644); err != nil {
		t.Fatal(err)
	}

	state, driver := testDriver(t)
	m5OpenWorkspace(t, driver, root)
	waitVaultDaemonReady(t, state.session.Root)
	state.openFile(noteA)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))

	if err := driver.Type(" [[架构#存储"); err != nil {
		t.Fatal(err)
	}
	if !state.wikiLink.open || len(state.wikiLink.matches) != 1 || state.wikiLink.matches[0].Heading != "存储层" {
		t.Fatalf("expected heading match after CJK prefix, got open=%t matches=%+v", state.wikiLink.open, state.wikiLink.matches)
	}
	if !state.applyWikiLinkSelection(0) {
		t.Fatal("expected applyWikiLinkSelection to succeed")
	}
	got := state.session.Current().Text()
	if !strings.Contains(got, "[架构设计 › 存储层](架构设计.md#存储层)") {
		t.Fatalf("expected clean wikilink insertion without CJK corruption, got:\n%s", got)
	}
	_ = driver.Key(gfx.KeyEscape, 0)
	state.wikiLink = wikiLinkState{open: true, docID: state.session.Current().ID}
	state.updateWikiLinkMatches("全新概念笔记")
	if len(state.wikiLink.matches) != 1 || !state.wikiLink.matches[0].CreateNew {
		t.Fatalf("expected create-new option, got %+v", state.wikiLink.matches)
	}
}

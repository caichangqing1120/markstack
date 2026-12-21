package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestDocumentSelectionCannotPromotePreeditToSavedText(t *testing.T) {
	owners := append(append([]compositionCancelCase{}, cancelCompositionCases...), sourceKindCompositionCases...)
	for _, owner := range owners {
		t.Run(owner.name, func(t *testing.T) {
			state, driver, path, original, encode := openMenuSaveFixture(t, owner, "bom-crlf")
			defer state.shutdownBackground()
			if err := driver.SelectText(0, 1); err != nil {
				t.Fatal(err)
			}
			if err := driver.Compose("pinyin"); err != nil {
				t.Fatal(err)
			}
			before := app.TextStateOf(owner.editor(state))
			check := func(stage string, err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
				requireTextState(t, stage, owner.editor(state), before)
				requireNativeComposition(t, driver, compositionFocusByCase[owner.name], before, stage)
				if state.session.Current().Dirty() || len(state.session.RecoverySnapshot().Drafts) != 0 {
					t.Fatalf("%s marked document dirty before IME commit", stage)
				}
			}
			check("selection", driver.SelectText(1, 1))
			check("arrow", driver.Key(gfx.KeyRight, 0))
			check("extend", driver.Key(gfx.KeyLeft, gfx.ModifierShift))
			_, err := driver.ShortcutChord(primaryModifier(), 'a')
			check("select all", err)
			_, err = driver.ShortcutChord(primaryModifier(), 's')
			check("save", err)
			if b, err := os.ReadFile(path); err != nil || !bytes.Equal(b, encode(original)) {
				t.Fatalf("uncommitted text reached disk: %q, %v", b, err)
			}
			if err := driver.Type("中文"); err != nil {
				t.Fatal(err)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(path)
			if err != nil || !bytes.Contains(b, []byte("中文")) || bytes.Contains(b, []byte("pinyin")) || !bytes.Equal(b, encode(state.session.Current().Text())) {
				t.Fatalf("explicit commit changed encoding or kept preedit: %q, %v", b, err)
			}
		})
	}
}

func TestSourceDrawerAndCodeLanguageKeepMarkedSelection(t *testing.T) {
	for _, scenario := range []string{"source-drawer", "code-language"} {
		t.Run(scenario, func(t *testing.T) {
			state, driver := testDriver(t)
			defer state.shutdownBackground()
			var id gfx.ID
			if scenario == "source-drawer" {
				path, _ := inlineImageFixture(t)
				state.openFile(path)
				clickID(t, driver, renderedModeID)
				clickID(t, driver, renderedRows.At(1))
				id = blockDrawerInputID
				clickID(t, driver, id)
			} else {
				state.session.Current().ResetCleanContent("code.md", "```go\ncode\n```\n")
				clickID(t, driver, renderedModeID)
				clickID(t, driver, codeLanguageButtons.At(0))
				id = codeLanguageInputID
			}
			editor := state.codeBlock.languageInput
			if scenario == "source-drawer" {
				editor = state.sourceLocation.editor
			}
			if err := driver.Compose("pinyin"); err != nil {
				t.Fatal(err)
			}
			before := app.TextStateOf(editor)
			if err := driver.SelectText(1, 1); err != nil {
				t.Fatal(err)
			}
			if err := driver.Key(gfx.KeyRight, 0); err != nil {
				t.Fatal(err)
			}
			requireNativeComposition(t, driver, id, before, "select during preedit")
			requireTextState(t, "select during preedit", editor, before)
			if err := driver.Type("go"); err != nil {
				t.Fatal(err)
			}
			if _, active := editor.Composition(); active || strings.Contains(editor.CommittedString(), "pinyin") || !strings.Contains(editor.CommittedString(), "go") {
				t.Fatalf("commit kept marked text: %q", editor.CommittedString())
			}
		})
	}
}

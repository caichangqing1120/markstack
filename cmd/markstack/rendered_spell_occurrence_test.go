package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vivaui/viva/text"
	"markstack/internal/spell"
)

func TestRenderedSpellReplacementTargetsSelectedOccurrence(t *testing.T) {
	for _, tc := range []struct {
		name, source, want string
	}{
		{"repeat", "中文 recieve and recieve.\r\n", "中文 recieve and receive.\r\n"},
		{"after inline code", "中文 `recieve` and recieve.\r\n", "中文 `recieve` and receive.\r\n"},
		{"formatted", "中文 recieve and **recieve**.\r\n", "中文 recieve and **receive**.\r\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const bom, tail = "\xef\xbb\xbf", "\r\nuntouched <unknown>\r\n"
			path := filepath.Join(t.TempDir(), "spell.md")
			if err := os.WriteFile(path, []byte(bom+tc.source+tail), 0o600); err != nil {
				t.Fatal(err)
			}
			state, driver := testDriver(t)
			t.Cleanup(state.shutdownBackground)
			if !state.openFile(path) {
				t.Fatal(state.message)
			}
			state.aux.setSpellChecker(state, spell.NewMockChecker(map[string]bool{"and": true}, map[string][]string{"recieve": {"receive"}}))
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			doc := state.session.Current()
			if !state.rich.active || state.rich.input == nil {
				t.Fatal("rendered editor did not activate")
			}
			visible := state.rich.input.String()
			start := strings.LastIndex(visible, "recieve")
			if start < 0 {
				t.Fatalf("rendered paragraph doesn't contain the test word: %q", visible)
			}
			caret := utf8.RuneCountInString(visible[:start]) + 2
			state.rich.input.SetSelection(text.Range{Start: caret, End: caret})
			menu := renderedContextMenu{
				open: true, target: richInputID, documentID: doc.ID, source: doc.Text(),
				blockStart: state.rich.block.Start, blockEnd: state.rich.block.End, blockKind: state.rich.block.Kind,
				owner: state.rich.input, value: visible, selection: state.rich.input.Selection(),
			}
			state.renderedContext = menu
			target := resolveSpellMenuTarget(state, menu)
			if !target.active || len(target.suggestions) != 1 || !applySpellReplacement(state, target, target.suggestions[0]) {
				t.Fatalf("could not apply suggestion: %+v", target)
			}
			if got := doc.Text(); got != tc.want+tail {
				t.Fatalf("corrected document = %q, want %q", got, tc.want+tail)
			}
			if err := state.session.Save(state.session.Active, ""); err != nil {
				t.Fatal(err)
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != bom+tc.want+tail {
				t.Fatalf("saved bytes = %q, err=%v, want %q", data, err, bom+tc.want+tail)
			}
			doc.Editor.Undo()
			if got := doc.Text(); got != tc.source+tail {
				t.Fatalf("undo = %q, want %q", got, tc.source+tail)
			}
		})
	}
}

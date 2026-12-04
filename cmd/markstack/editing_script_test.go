package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"

	"markstack/internal/markdownsyntax"
)

func TestEditingScriptsBoundaryAndInvariants(t *testing.T) {
	type scriptCase struct {
		name              string
		source            string
		preservedReadonly string
		roundTripHistory  bool
		steps             []func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string)
	}

	stepClickRow := func(row int) func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string) {
		return func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string) {
			t.Helper()
			clickRow(row)
		}
	}
	stepClickCell := func(cell int) func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string) {
		return func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string) {
			t.Helper()
			clickCell(cell)
		}
	}
	stepType := func(text string) func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string) {
		return func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string) {
			t.Helper()
			typeText(text)
		}
	}
	stepKey := func(key gfx.Key, mods gfx.Modifiers, repeat int) func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string) {
		return func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string) {
			t.Helper()
			for range repeat {
				press(key, mods)
			}
		}
	}
	stepChord := func(mods gfx.Modifiers, ch rune) func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string) {
		return func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string) {
			t.Helper()
			chord(mods, ch)
		}
	}
	stepMoveRichCaret := func(pos int) func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string) {
		return func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string) {
			t.Helper()
			if !state.rich.active || state.rich.input == nil {
				t.Fatalf("expected rich editor active before MoveTo(%d)", pos)
			}
			state.rich.input.MoveTo(pos, false)
		}
	}
	stepExpectRich := func(want string, wantCaret int) func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string) {
		return func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string) {
			t.Helper()
			if !state.rich.active || state.rich.input == nil {
				t.Fatalf("expected rich editor active (want %q)", want)
			}
			if got := state.rich.input.String(); got != want {
				t.Fatalf("rich text = %q, want %q (source=%q)", got, want, state.session.Current().Text())
			}
			if wantCaret >= 0 && state.rich.input.Caret() != wantCaret {
				t.Fatalf("rich caret = %d, want %d (val=%q)", state.rich.input.Caret(), wantCaret, state.rich.input.String())
			}
		}
	}
	stepExpectCode := func(want string, wantCaret int) func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string) {
		return func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string) {
			t.Helper()
			if !state.codeBlock.active || state.codeBlock.input == nil {
				t.Fatalf("expected code editor active (want %q)", want)
			}
			if got := state.codeBlock.input.String(); got != want {
				t.Fatalf("code text = %q, want %q", got, want)
			}
			if wantCaret >= 0 && state.codeBlock.input.Caret() != wantCaret {
				t.Fatalf("code caret = %d, want %d", state.codeBlock.input.Caret(), wantCaret)
			}
		}
	}
	stepExpectTable := func(wantRow, wantCol int, want string, wantCaret int) func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string) {
		return func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string) {
			t.Helper()
			if !state.table.active || state.table.input == nil {
				t.Fatalf("expected table cell active")
			}
			if state.table.row != wantRow || state.table.column != wantCol || state.table.input.String() != want {
				t.Fatalf("table cell = (%d,%d) %q, want (%d,%d) %q", state.table.row, state.table.column, state.table.input.String(), wantRow, wantCol, want)
			}
			if wantCaret >= 0 && state.table.input.Caret() != wantCaret {
				t.Fatalf("table caret = %d, want %d", state.table.input.Caret(), wantCaret)
			}
		}
	}
	stepExpectCard := func(wantFirst, wantLast int) func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string) {
		return func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string) {
			t.Helper()
			if !state.selection.active || state.selection.sourceSelection.Card < 0 || state.selection.first != wantFirst || state.selection.last != wantLast {
				t.Fatalf("expected atomic card selection [%d..%d], got active=%v card=%d range=[%d..%d]", wantFirst, wantLast, state.selection.active, state.selection.sourceSelection.Card, state.selection.first, state.selection.last)
			}
		}
	}
	stepExpectSource := func(want string) func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string) {
		return func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string) {
			t.Helper()
			expected := strings.ReplaceAll(want, "\n", nl)
			if got := state.session.Current().Text(); got != expected {
				t.Fatalf("source = %q, want %q", got, expected)
			}
		}
	}

	const mermaidFence = "```mermaid\nsequenceDiagram\n    A->>B: hello\n```"
	centerMarker := markdownsyntax.CenterHeadingMarker

	scripts := []scriptCase{
		{
			name:              "forward-delete-merges-paragraph-upward",
			source:            "Alpha\n\nBeta\n\nTail\n",
			preservedReadonly: "Tail",
			roundTripHistory:  true,
			steps: []func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string){
				stepClickRow(0),
				stepMoveRichCaret(5),
				stepKey(gfx.KeyDelete, 0, 1),
				stepExpectRich("AlphaBeta", 5),
				stepExpectSource("AlphaBeta\n\nTail\n"),
			},
		},
		{
			name:              "forward-delete-merges-next-heading",
			source:            "Alpha\n\n## Beta\n\nTail\n",
			preservedReadonly: "Tail",
			roundTripHistory:  true,
			steps: []func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string){
				stepClickRow(0),
				stepMoveRichCaret(5),
				stepKey(gfx.KeyDelete, 0, 1),
				stepExpectRich("AlphaBeta", 5),
				stepExpectSource("AlphaBeta\n\nTail\n"),
			},
		},
		{
			name:             "forward-delete-centered-heading-preserves-marker",
			source:           "# Head" + centerMarker + "\n\nTail\n",
			roundTripHistory: true,
			steps: []func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string){
				stepClickRow(0),
				stepMoveRichCaret(4),
				stepKey(gfx.KeyDelete, 0, 1),
				stepExpectRich("HeadTail", 4),
				stepExpectSource("# HeadTail" + centerMarker + "\n"),
			},
		},
		{
			name:             "forward-delete-on-empty-paragraph-collapses-to-next",
			source:           "First\n\nMiddle\n\nNext\n",
			roundTripHistory: true,
			steps: []func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string){
				stepClickRow(1),
				stepKey(gfx.KeyBackspace, 0, len("Middle")),
				stepExpectRich("", 0),
				stepKey(gfx.KeyDelete, 0, 1),
				stepExpectRich("Next", 0),
				stepExpectSource("First\n\nNext\n"),
				stepKey(gfx.KeyDelete, 0, 1),
				stepExpectRich("ext", 0),
				stepExpectSource("First\n\next\n"),
			},
		},
		{
			name:             "two-step-backspace-deletes-mermaid-and-undoes",
			source:           "Before\n\n" + mermaidFence + "\n\nAfter\n",
			roundTripHistory: true,
			steps: []func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string){
				stepClickRow(2),
				stepMoveRichCaret(0),
				// 1st Backspace selects Mermaid card without mutating source.
				stepKey(gfx.KeyBackspace, 0, 1),
				stepExpectCard(1, 1),
				stepExpectSource("Before\n\n" + mermaidFence + "\n\nAfter\n"),
				// 2nd Backspace deletes Mermaid atomically.
				stepKey(gfx.KeyBackspace, 0, 1),
				stepExpectSource("Before\n\n\nAfter\n"),
			},
		},
		{
			name:             "two-step-delete-forward-selects-and-removes-hr-card",
			source:           "Above\n\n---\n\nBelow\n",
			roundTripHistory: true,
			steps: []func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string){
				stepClickRow(0),
				stepMoveRichCaret(5),
				stepKey(gfx.KeyDelete, 0, 1),
				stepExpectCard(1, 1),
				stepExpectSource("Above\n\n---\n\nBelow\n"),
				stepKey(gfx.KeyDelete, 0, 1),
				stepExpectSource("Above\n\n\nBelow\n"),
			},
		},
		{
			name:             "two-step-backspace-below-raw-html-then-escape-cancels",
			source:           "<div>opaque</div>\n\nBody\n",
			roundTripHistory: true,
			steps: []func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string){
				stepClickRow(1),
				stepMoveRichCaret(0),
				stepKey(gfx.KeyBackspace, 0, 1),
				stepExpectCard(0, 0),
				stepExpectSource("<div>opaque</div>\n\nBody\n"),
				stepKey(gfx.KeyEscape, 0, 1),
				stepExpectSource("<div>opaque</div>\n\nBody\n"),
			},
		},
		{
			name:             "two-step-delete-forward-image-and-undo-from-card-selection",
			source:           "Text\n\n![pic](assets/a.png)\n\nEnd\n",
			roundTripHistory: false,
			steps: []func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string){
				stepClickRow(0),
				stepMoveRichCaret(4),
				stepKey(gfx.KeyDelete, 0, 1),
				stepExpectCard(1, 1),
				stepKey(gfx.KeyDelete, 0, 1),
				stepExpectSource("Text\n\n\nEnd\n"),
				stepChord(primaryModifier(), 'z'),
				stepExpectSource("Text\n\n![pic](assets/a.png)\n\nEnd\n"),
				stepChord(primaryModifier()|gfx.ModifierShift, 'z'),
				stepExpectSource("Text\n\n\nEnd\n"),
			},
		},
		{
			name:              "arrow-navigation-traverses-paragraph-code-table-hr-paragraph",
			source:            "Top\n\n```go\nx := 1\n```\n\n| A | B |\n| --- | --- |\n| 1 | 2 |\n\n---\n\nBottom\n",
			preservedReadonly: "| 1 | 2 |",
			roundTripHistory:  false,
			steps: []func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string){
				stepClickRow(0),
				stepMoveRichCaret(3),
				// Right at end of Top -> enters code block start.
				stepKey(gfx.KeyRight, 0, 1),
				stepExpectCode("x := 1", 0),
				// Left at offset 0 of code -> returns to end of Top.
				stepKey(gfx.KeyLeft, 0, 1),
				stepExpectRich("Top", 3),
				// Down from Top -> code start, Down from code last line -> table (0,0).
				stepKey(gfx.KeyDown, 0, 1),
				stepExpectCode("x := 1", 0),
				stepKey(gfx.KeyDown, 0, 1),
				stepExpectTable(0, 0, "A", 0),
				// Right crosses table cells: A(end) -> B -> 1 -> 2 -> exits to HR card.
				stepKey(gfx.KeyRight, 0, 1), // at 'A' end (rune len 1)
				stepKey(gfx.KeyRight, 0, 1), // moves to cell (0,1) 'B' caret 0
				stepExpectTable(0, 1, "B", 0),
				stepKey(gfx.KeyDown, 0, 1), // moves down to cell (1,1) '2'
				stepExpectTable(1, 1, "2", 0),
				stepKey(gfx.KeyRight, 0, 1), // moves to end of '2'
				stepKey(gfx.KeyRight, 0, 1), // exits table to HR card (row 3)
				stepExpectCard(3, 3),
				// Down from HR card -> enters Bottom at caret 0.
				stepKey(gfx.KeyDown, 0, 1),
				stepExpectRich("Bottom", 0),
				// Up from Bottom -> selects HR card again.
				stepKey(gfx.KeyUp, 0, 1),
				stepExpectCard(3, 3),
				// Up from HR card -> enters table last cell at end.
				stepKey(gfx.KeyUp, 0, 1),
				stepExpectTable(1, 1, "2", 1),
			},
		},
		{
			name:             "unicode-emoji-grapheme-forward-delete",
			source:           "前缀" + "e\u0301" + "后缀\n",
			roundTripHistory: true,
			steps: []func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string){
				stepClickRow(0),
				stepMoveRichCaret(2), // after "前缀", before e\u0301
				stepKey(gfx.KeyDelete, 0, 1),
				stepExpectSource("前缀后缀\n"),
			},
		},
		{
			name:             "interleaved-typing-enter-delete-backward-forward",
			source:           "Alpha\n\nOmega\n",
			roundTripHistory: true,
			steps: []func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string){
				stepClickRow(0),
				stepMoveRichCaret(5),
				stepKey(gfx.KeyEnter, 0, 1),
				stepType("Mid"),
				stepKey(gfx.KeyBackspace, 0, 3),
				stepKey(gfx.KeyDelete, 0, 1),
				stepExpectRich("Omega", 0),
				stepExpectSource("Alpha\n\nOmega\n"),
			},
		},
		{
			name:             "table-trailing-cell-right-down-opens-paragraph",
			source:           "| A | B |\n| --- | --- |\n| 1 | 2 |\n",
			roundTripHistory: true,
			steps: []func(t *testing.T, state *model, clickRow func(int), clickCell func(int), press func(gfx.Key, gfx.Modifiers), typeText func(string), chord func(gfx.Modifiers, rune), nl string){
				stepClickCell(3), // bottom-right cell "2"
				stepExpectTable(1, 1, "2", 1),
				stepKey(gfx.KeyRight, 0, 1),
				stepExpectRich("", 0),
				stepType("After table"),
				stepExpectSource("| A | B |\n| --- | --- |\n| 1 | 2 |\n\nAfter table"),
			},
		},
	}

	for _, sc := range scripts {
		for _, enc := range []struct {
			name string
			bom  bool
			nl   string
		}{
			{"lf", false, "\n"},
			{"bom-crlf", true, "\r\n"},
		} {
			t.Run(sc.name+"/"+enc.name, func(t *testing.T) {
				body := strings.ReplaceAll(sc.source, "\n", enc.nl)
				original := []byte(body)
				if enc.bom {
					original = append([]byte{0xef, 0xbb, 0xbf}, original...)
				}
				dir := t.TempDir()
				for _, key := range []string{"SETTINGS", "RECOVERY", "SESSION", "RECENT", "AI_CONFIG"} {
					t.Setenv("MARKSTACK_"+key+"_PATH", filepath.Join(dir, strings.ToLower(key)+".json"))
				}
				filename := filepath.Join(dir, "script.md")
				if err := os.WriteFile(filename, original, 0640); err != nil {
					t.Fatal(err)
				}
				state, driver := testDriver(t)
				if !state.openFile(filename) {
					t.Fatal(state.message)
				}
				if err := driver.Resize(1200, 780); err != nil {
					t.Fatal(err)
				}
				clickID(t, driver, renderedModeID)

				clickRow := func(r int) {
					t.Helper()
					clickID(t, driver, renderedRows.At(r))
				}
				clickCell := func(c int) {
					t.Helper()
					clickID(t, driver, renderedTableCells.At(c))
				}
				press := func(k gfx.Key, mods gfx.Modifiers) {
					t.Helper()
					if err := driver.Key(k, mods); err != nil {
						t.Fatal(err)
					}
				}
				typeText := func(txt string) {
					t.Helper()
					if err := driver.Type(txt); err != nil {
						t.Fatal(err)
					}
				}
				chord := func(mods gfx.Modifiers, ch rune) {
					t.Helper()
					if _, err := driver.ShortcutChord(mods, ch); err != nil {
						t.Fatal(err)
					}
				}

				for idx, step := range sc.steps {
					step(t, state, clickRow, clickCell, press, typeText, chord, enc.nl)
					if sc.preservedReadonly != "" && !strings.Contains(state.session.Current().Text(), sc.preservedReadonly) {
						t.Fatalf("step %d corrupted readonly content %q: %q", idx, sc.preservedReadonly, state.session.Current().Text())
					}
				}

				finalSource := state.session.Current().Text()
				wantFinalBytes := []byte(finalSource)
				if enc.bom {
					wantFinalBytes = append([]byte{0xef, 0xbb, 0xbf}, wantFinalBytes...)
				}
				if err := state.session.Save(state.session.Active, ""); err != nil {
					t.Fatal(err)
				}
				if saved, err := os.ReadFile(filename); err != nil || !bytes.Equal(saved, wantFinalBytes) {
					t.Fatalf("save altered BOM/CRLF: got=%q want=%q err=%v", saved, wantFinalBytes, err)
				}

				if sc.roundTripHistory {
					doc := state.session.Current()
					for doc.Editor.CanUndo() {
						if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
							t.Fatal(err)
						}
					}
					if err := state.session.Save(state.session.Active, ""); err != nil {
						t.Fatal(err)
					}
					if saved, err := os.ReadFile(filename); err != nil || !bytes.Equal(saved, original) {
						t.Fatalf("full undo did not restore original bytes: got=%q want=%q err=%v", saved, original, err)
					}
					for doc.Editor.CanRedo() {
						if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'z'); err != nil {
							t.Fatal(err)
						}
					}
					if state.session.Current().Text() != finalSource {
						t.Fatalf("full redo = %q, want %q", state.session.Current().Text(), finalSource)
					}
				}
			})
		}
	}
}

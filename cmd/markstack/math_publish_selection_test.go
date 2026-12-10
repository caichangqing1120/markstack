package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/internal/exporthtml"
)

func publishSelectionModel(t *testing.T, source string, target gfx.ID) *model {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("MARKSTACK_RECOVERY_PATH", filepath.Join(dir, "recovery.json"))
	t.Setenv("MARKSTACK_SESSION_PATH", filepath.Join(dir, "session.json"))
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	if target == codeInputID {
		state.activateCodeBlock(0)
	} else {
		activateTableCell(state, 1)
	}
	if state.fileMenuEditor(target) == nil {
		t.Fatalf("fixture did not activate special editor %v", target)
	}
	return state
}

func TestMathPublishSelectionPreservesFormulaContext(t *testing.T) {
	for _, tc := range []struct {
		name, source, want string
		selection          text.Range
	}{
		{"whole multiline", "$$\na | b\n$$\n\noutside\n", "$$\na | b\n$$", text.Range{Start: 0, End: 5}},
		{"partial formula", "$$\na | b\n$$\n\noutside\n", "$$\na | b\n$$", text.Range{Start: 2, End: 3}},
		{"reversed selection", "$$\na | b\n$$\n\noutside\n", "$$\na | b\n$$", text.Range{Start: 5, End: 0}},
		{"CRLF and Unicode", "$$\r\n甲 | b\r\n$$\r\n\r\noutside\r\n", "$$\r\n甲 | b\r\n$$", text.Range{Start: 5, End: 0}},
		{"single line", "$$a | b$$\n\noutside\n", "$$a | b$$", text.Range{Start: 0, End: 5}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := publishSelectionModel(t, tc.source, codeInputID)
			doc := state.session.Current()
			if !state.codeBlock.block.Code.Math {
				t.Fatal("fixture did not map a math block")
			}
			state.codeBlock.input.SetSelection(tc.selection)
			fragment := selectedMarkdownForCopy(state, doc)
			if fragment != tc.want {
				t.Errorf("selected Markdown = %q, want complete formula %q", fragment, tc.want)
			}
			result, err := exporthtml.RenderPublishHTML([]byte(fragment), exporthtml.PublishOptions{Preset: exporthtml.PublishZhihu})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(result.HTML, "data-formula=") || strings.Contains(result.HTML, "outside") {
				t.Errorf("selected formula lost its publish context: %s", result.HTML)
			}
			if doc.Text() != tc.source {
				t.Fatal("copy changed source bytes")
			}
		})
	}
}

func TestPublishSelectionKeepsCodeAndTableMarkdown(t *testing.T) {
	for _, tc := range []struct {
		name, source, want string
		target             gfx.ID
	}{
		{"fenced code", "```go\nleft pick right\n```\n\noutside\n", "```go\npick\n```", codeInputID},
		{"table cell", "| A |\n| --- |\n| left **pick** right |\n\noutside\n", "**pick**", tableInputID},
	} {
		for _, selection := range []struct {
			name string
			span text.Range
		}{{"forward", text.Range{Start: 5, End: 9}}, {"backward", text.Range{Start: 9, End: 5}}} {
			t.Run(tc.name+"/"+selection.name, func(t *testing.T) {
				state := publishSelectionModel(t, tc.source, tc.target)
				state.fileMenuEditor(tc.target).SetSelection(selection.span)
				if got := selectedMarkdownForCopy(state, state.session.Current()); got != tc.want {
					t.Fatalf("selected Markdown = %q, want %q", got, tc.want)
				}
			})
		}
	}
}

func TestPublishSelectionRejectsSameSourceForeignDocument(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		target       gfx.ID
	}{
		{"math", "$$\na | b\n$$\n\noutside\n", codeInputID},
		{"fenced code", "```go\nleft pick right\n```\n\noutside\n", codeInputID},
		{"table cell", "| A |\n| --- |\n| left **pick** right |\n\noutside\n", tableInputID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := publishSelectionModel(t, tc.source, tc.target)
			state.fileMenuEditor(tc.target).SetSelection(text.Range{Start: 0, End: 4})
			foreign := state.session.NewDocument()
			foreign.Replace(tc.source)
			state.session.Active = 0
			if got := selectedMarkdownForCopy(state, foreign); got != tc.source {
				t.Fatalf("copied another document's special-editor selection: %q", got)
			}
		})
	}
}

func TestPublishSelectionRejectsStaleCodeProjection(t *testing.T) {
	for _, tc := range []struct {
		name, source string
	}{
		{"math", "$$\na | b\n$$\n\noutside\n"},
		{"fenced code", "```go\na | b\n```\n\noutside\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := publishSelectionModel(t, tc.source, codeInputID)
			input := state.codeBlock.input
			input.SetSelection(text.Range{End: input.RuneCount()})
			input.Insert("draft | value")
			input.SetSelection(text.Range{End: input.RuneCount()})
			if got := selectedMarkdownForCopy(state, state.session.Current()); got != tc.source {
				t.Fatalf("stale code projection copied as a table cell: %q, want current source %q", got, tc.source)
			}
			if state.session.Current().Text() != tc.source {
				t.Fatal("copy changed source bytes")
			}
		})
	}
}

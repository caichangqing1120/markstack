package main

import (
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"markstack/internal/markdownedit"
)

func renderedCopyMarkdownDisabled(t *testing.T, driver *app.Driver) bool {
	t.Helper()
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == renderedContextItems.At(renderedContextCopyMarkdown) && hit.Role == gfx.RoleMenuItem {
			return hit.Disabled
		}
	}
	t.Fatal("Copy Markdown context action missing")
	return false
}

func clickRenderedMenuLabel(t *testing.T, driver *app.Driver, label string) {
	t.Helper()
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == label && hit.Role == gfx.RoleMenuItem && !hit.Disabled {
			clickID(t, driver, hit.ID)
			return
		}
	}
	t.Fatalf("enabled context action %q is missing", label)
}

func TestRenderedContextCopiesMarkdownWithoutChangingPlainCopy(t *testing.T) {
	for _, scenario := range []struct {
		name, source, plain, markdown string
	}{
		{"bold", "Alpha **beta** tail\n", "beta", "**beta**"},
		{"link", "Alpha [beta](https://example.com) tail\n", "beta", "[beta](https://example.com)"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace(scenario.source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			if err := driver.SelectText(6, 10); err != nil {
				t.Fatal(err)
			}
			openRenderedContextForTest(t, state, driver, richInputID)
			clickID(t, driver, renderedContextItems.At(renderedContextCopy))
			if got := driver.Clipboard(); got != scenario.plain {
				t.Fatalf("ordinary Copy = %q, want visible %q", got, scenario.plain)
			}
			openRenderedContextForTest(t, state, driver, richInputID)
			clickRenderedMenuLabel(t, driver, state.local("复制 Markdown", "Copy Markdown"))
			if got := driver.Clipboard(); got != scenario.markdown || state.session.Current().Text() != scenario.source || state.mode != renderedMode {
				t.Fatalf("Copy Markdown = %q, source=%q, mode=%v; want %q", got, state.session.Current().Text(), state.mode, scenario.markdown)
			}
		})
	}
}

func TestRenderedTableCellCopiesSelectedMarkdown(t *testing.T) {
	state, driver := tableContextFixture(t)
	if err := driver.SelectText(1, 3); err != nil {
		t.Fatal(err)
	}
	openSpecialEditorContext(t, state, driver, specialEditorSelectedPoint(t, state, driver))
	if renderedCopyMarkdownDisabled(t, driver) {
		t.Fatal("literal table cell disabled Copy Markdown")
	}
	clickRenderedMenuLabel(t, driver, state.local("复制 Markdown", "Copy Markdown"))
	if got := driver.Clipboard(); got != "et" || state.session.Current().Text() != tableContextSource || state.mode != renderedMode {
		t.Fatalf("table Copy Markdown = %q, source=%q, mode=%v", got, state.session.Current().Text(), state.mode)
	}
}

func TestRenderedReadOnlyTableCellCopiesStandaloneMarkdown(t *testing.T) {
	const source = "| A | B |\n| --- | --- |\n| [link](https://example.com) | plain |\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	hit := contextMenuHit(t, driver, renderedTableCells.At(2))
	if err := driver.ClickButton(hit.X+hit.Width-4, hit.Y+hit.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if renderedCopyMarkdownDisabled(t, driver) {
		t.Fatal("standalone formatted table cell disabled Copy Markdown")
	}
	clickRenderedMenuLabel(t, driver, state.local("复制 Markdown", "Copy Markdown"))
	if got := driver.Clipboard(); got != "[link](https://example.com)" || state.session.Current().Text() != source || state.mode != renderedMode {
		t.Fatalf("formatted cell Copy Markdown = %q, source=%q, mode=%v", got, state.session.Current().Text(), state.mode)
	}
}

func TestRenderedReadOnlyTableCellRejectsSemanticChange(t *testing.T) {
	const source = "| A |\n| --- |\n| # **Heading** |\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	hit := contextMenuHit(t, driver, renderedTableCells.At(1))
	if err := driver.ClickButton(hit.X+hit.Width-4, hit.Y+hit.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if !renderedCopyMarkdownDisabled(t, driver) {
		t.Fatalf("table cell offered a fragment that becomes a heading: value=%q markdown=%q", state.renderedContext.value, state.renderedContext.markdown)
	}
	if state.session.Current().Text() != source || state.mode != renderedMode {
		t.Fatal("rejected table copy altered source or mode")
	}
}

func TestRenderedCrossBlockCopyMarkdownUsesVerifiedSourceRange(t *testing.T) {
	state, driver := testDriver(t)
	const source = "First **bold**\n\nSecond\n\nThird\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(3, false)
	if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	selection := state.selection
	if !selection.active || !selection.editable || selection.start < 0 || selection.end > len(source) || selection.start >= selection.end {
		t.Fatalf("fixture requires a verified cross-block source range: %+v", selection)
	}
	openRenderedContextForTest(t, state, driver, renderedSelectionID)
	clickRenderedMenuLabel(t, driver, state.local("复制 Markdown", "Copy Markdown"))
	if got, want := driver.Clipboard(), source[selection.start:selection.end]; got != want || state.session.Current().Text() != source || state.mode != renderedMode {
		t.Fatalf("cross-block Copy Markdown = %q, want %q; source=%q, mode=%v", got, want, state.session.Current().Text(), state.mode)
	}
}

func TestRenderedContextCopiesPartialMarkdownWrappersWithoutEditingSource(t *testing.T) {
	for _, scenario := range []struct {
		name, source, want string
	}{
		{"bold", "Alpha **beta** tail\n", "**et**"},
		{"italic", "Alpha *beta* tail\n", "*et*"},
		{"link", "Alpha [beta](https://example.com) tail\n", "[et](https://example.com)"},
		{"nested link", "Alpha **[beta](https://example.com)** tail\n", "**[et](https://example.com)**"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace(scenario.source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			if err := driver.SelectText(7, 9); err != nil {
				t.Fatal(err)
			}
			openRenderedContextForTest(t, state, driver, richInputID)
			if renderedCopyMarkdownDisabled(t, driver) {
				t.Fatal("supported partial selection disabled Copy Markdown")
			}
			clickRenderedMenuLabel(t, driver, state.local("复制 Markdown", "Copy Markdown"))
			if got := driver.Clipboard(); got != scenario.want || state.session.Current().Text() != scenario.source || state.mode != renderedMode {
				t.Fatalf("Copy Markdown = %q, source=%q, mode=%v; want %q", got, state.session.Current().Text(), state.mode, scenario.want)
			}
		})
	}
}

func TestRenderedContextCopyMarkdownIncludesWholeHeadingAndTaskMarkers(t *testing.T) {
	for _, scenario := range []struct{ source, want string }{
		{"## Heading\n", "## Heading"},
		{"- [ ] Task\n", "- [ ] Task"},
	} {
		state, driver := testDriver(t)
		state.session.Current().Replace(scenario.source)
		clickID(t, driver, renderedModeID)
		clickID(t, driver, renderedRows.At(0))
		if err := driver.SelectText(0, len([]rune(state.rich.input.String()))); err != nil {
			t.Fatal(err)
		}
		openRenderedContextForTest(t, state, driver, richInputID)
		clickRenderedMenuLabel(t, driver, state.local("复制 Markdown", "Copy Markdown"))
		if got := driver.Clipboard(); got != scenario.want || state.session.Current().Text() != scenario.source || state.mode != renderedMode {
			t.Fatalf("whole block Markdown = %q, source=%q, mode=%v; want %q", got, state.session.Current().Text(), state.mode, scenario.want)
		}
	}
}

func TestRenderedContextCopyMarkdownRejectsStaleAndComposingSelection(t *testing.T) {
	for _, composing := range []bool{false, true} {
		t.Run(map[bool]string{false: "stale", true: "IME"}[composing], func(t *testing.T) {
			state, driver := testDriver(t)
			const source = "Alpha **beta** tail\n"
			state.session.Current().Replace(source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			if err := driver.SelectText(7, 9); err != nil {
				t.Fatal(err)
			}
			openRenderedContextForTest(t, state, driver, richInputID)
			context := state.renderedContext
			if composing {
				if err := driver.Compose("pin"); err != nil {
					t.Fatal(err)
				}
			} else {
				state.session.Current().Replace(source + "Changed\n")
			}
			if result := performRenderedContextAction(state, context, renderedContextCopyMarkdown); result.ClipboardText != "" || state.mode != renderedMode {
				t.Fatalf("refused Copy Markdown = %+v, mode=%v", result, state.mode)
			}
		})
	}
}

func TestRenderedContextCopiesFencedCodeMarkdown(t *testing.T) {
	state, driver := testDriver(t)
	const source = "```go\nbody\n```\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if !state.codeBlock.active || state.codeBlock.input == nil {
		t.Fatal("code fixture did not activate")
	}
	if err := driver.SelectText(0, 4); err != nil {
		t.Fatal(err)
	}
	_ = driver.Snapshot()
	if len(state.renderedContext.selectionHits) == 0 {
		t.Fatal("code selection has no hit rectangle")
	}
	hit := state.renderedContext.selectionHits[0]
	if err := driver.ClickButton(hit.X+hit.Width/2, hit.Y+hit.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	_ = contextMenuHit(t, driver, renderedContextItems.At(renderedContextSelectAll))
	if renderedCopyMarkdownDisabled(t, driver) {
		t.Fatal("verified fenced code disabled Copy Markdown")
	}
	clickRenderedMenuLabel(t, driver, state.local("复制 Markdown", "Copy Markdown"))
	if got := driver.Clipboard(); got != "```go\nbody\n```" || state.session.Current().Text() != source || state.mode != renderedMode {
		t.Fatalf("fenced code Copy Markdown = %q, source=%q, mode=%v", got, state.session.Current().Text(), state.mode)
	}
}

func TestCopyFencedCodeMarkdownPreservesStandaloneSemantics(t *testing.T) {
	for _, scenario := range []struct {
		name, source, selected, want string
	}{
		{"CRLF tilde", "~~~go title=\"x\"\r\nbody\r\n~~~\r\n", "body", "~~~go title=\"x\"\r\nbody\r\n~~~"},
		{"nested backticks", "````go\nline\n```\nend\n````\n", "line\n```\nend", "````go\nline\n```\nend\n````"},
		{"partial selection", "```go\nstart middle end\n```\n", "middle", "```go\nmiddle\n```"},
		{"trailing newline", "```go\na\nb\n```\n", "a\n", "```go\na\n\n```"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			blocks := markdownedit.Parse([]byte(scenario.source))
			if len(blocks) != 1 || blocks[0].Kind != markdownedit.FencedCode || !blocks[0].Code.Editable {
				t.Fatalf("invalid code fixture: %+v", blocks)
			}
			got, ok := markdownedit.CopyFencedCode([]byte(scenario.source), blocks[0].Code, scenario.selected)
			if !ok || got != scenario.want {
				t.Fatalf("code fragment = %q, ok=%v; want %q", got, ok, scenario.want)
			}
		})
	}
}

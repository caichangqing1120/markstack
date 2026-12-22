package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/cmd/markstack/editoradapter"
	"markstack/internal/markdownedit"
)

func surfaces(state *model) activeSurfaceController {
	return activeSurfaceController{state: state}
}

func resetSurfaceFixture(t *testing.T) *model {
	t.Helper()
	state, _ := testDriver(t)
	state.session.Current().Replace("# 标题\n\n段落内容\n\n尾段\n")
	state.mode = renderedMode
	state.parseEditableMarkdown(state.session.Current().Text())
	return state
}

func setSurfaceActive(state *model, kind surfaceKind) {
	current := state.session.Current()
	source := current.Text()
	switch kind {
	case surfaceRich:
		state.rich = renderedEditor{
			active: true, documentID: current.ID, source: source,
			block:       markdownedit.Block{Kind: markdownedit.Paragraph, Start: 0, End: len(source), Visible: source, Editable: true},
			input:       text.NewEditor(source),
			markers:     &renderedMarkerView{},
			revealState: renderedRevealState{active: &markdownedit.InlineReveal{}},
		}
	case surfaceTable:
		state.table = tableEditor{active: true, documentID: current.ID, source: source, input: text.NewEditor("x"), block: markdownedit.Block{Kind: markdownedit.Table}, cell: markdownedit.Cell{Visible: "x", Editable: true}}
	case surfaceCodeBlock:
		state.codeBlock = codeBlockEditor{active: true, documentID: current.ID, source: source, input: text.NewEditor("code"), block: markdownedit.Block{Kind: markdownedit.FencedCode, Code: markdownedit.CodeBody{Visible: "code", Editable: true}}}
	case surfaceHTML:
		state.html = richHTMLView{active: true, documentID: current.ID, source: source, input: text.NewEditor("html")}
	case surfaceSelection:
		state.selection = renderedSelection{active: true, documentID: current.ID, source: source}
	case surfaceSourceLocation:
		state.sourceLocation = &sourceLocation{documentID: current.ID, source: source, editor: text.NewEditor(""), blockStart: 0, blockEnd: 0}
	}
}

func TestH85SurfaceControllerAllThirtyExclusiveTransitions(t *testing.T) {
	kinds := []surfaceKind{surfaceRich, surfaceTable, surfaceCodeBlock, surfaceHTML, surfaceSelection, surfaceSourceLocation}
	state := resetSurfaceFixture(t)
	for _, from := range kinds {
		for _, to := range kinds {
			if from == to {
				continue
			}
			state.rich = renderedEditor{}
			state.table = tableEditor{}
			state.codeBlock = codeBlockEditor{}
			state.html = richHTMLView{}
			state.selection = renderedSelection{}
			state.sourceLocation = nil
			state.focusRequest = gfx.ID{}
			setSurfaceActive(state, from)
			if !surfaces(state).active(from) {
				t.Fatalf("fixture %v not active", from)
			}
			if !surfaces(state).ActivateExclusive(to) {
				t.Fatalf("ActivateExclusive(%v) failed while %v active", to, from)
			}
			if surfaces(state).active(from) {
				t.Fatalf("transition %v -> %v left source surface active", from, to)
			}
			setSurfaceActive(state, to)
			activeCount := 0
			for _, kind := range kinds {
				if surfaces(state).active(kind) {
					activeCount++
				}
			}
			if activeCount != 1 {
				t.Fatalf("transition %v -> %v active surfaces = %d, want 1", from, to, activeCount)
			}
			if to != surfaceRich && (state.rich.markers != nil || state.rich.revealState.active != nil || state.rich.revealState.live != nil) {
				t.Fatalf("transition %v -> %v left rich marker/reveal state", from, to)
			}
		}
	}
}

func TestH85SurfaceControllerFlushesValidDraftAndBlocksInvalidDraft(t *testing.T) {
	const source = "```go\ncode\n```\n\n尾段\n"
	state, _ := testDriver(t)
	state.session.Current().Replace(source)
	state.mode = renderedMode
	state.parseEditableMarkdown(source)
	if result := state.activateCodeBlock(0); !result.Handled || !state.codeBlock.active {
		t.Fatalf("code block did not activate: %+v", result)
	}
	state.codeBlock.input.Insert("X")
	if !surfaces(state).ActivateExclusive(surfaceRich) {
		t.Fatal("valid code draft blocked surface switch")
	}
	if state.codeBlock.active {
		t.Fatal("code block remained active after switch")
	}
	if got := state.session.Current().Text(); !strings.Contains(got, "codeX") {
		t.Fatalf("code draft was not flushed: %q", got)
	}

	// A dirty source drawer draft blocks switching and keeps its focus request.
	state.sourceLocation = &sourceLocation{
		documentID: state.session.Current().ID, source: state.session.Current().Text(),
		editor: text.NewEditor("changed"), blockStart: 0, blockEnd: 4,
	}
	state.focusRequest = gfx.ID{}
	if surfaces(state).ActivateExclusive(surfaceRich) {
		t.Fatal("dirty source drawer draft allowed switch")
	}
	if state.sourceLocation == nil || state.focusRequest != blockDrawerInputID {
		t.Fatalf("dirty source drawer lost focus guard: loc=%v focus=%v", state.sourceLocation != nil, state.focusRequest)
	}
	// Composition also blocks switching and preserves the composing focus.
	state.sourceLocation.editor = text.NewEditor("changed")
	state.sourceLocation.editor.SetMarkedText("zhong", text.Range{})
	if surfaces(state).ActivateExclusive(surfaceRich) {
		t.Fatal("composition allowed surface switch")
	}
	if state.rich.active || state.focusRequest != blockDrawerInputID {
		t.Fatalf("composition switch lost focus: rich=%v focus=%v", state.rich.active, state.focusRequest)
	}
}

func TestH85SurfaceControllerModeAndTabSwitchDeactivateAll(t *testing.T) {
	state := resetSurfaceFixture(t)
	setSurfaceActive(state, surfaceRich)
	state.rich.input = text.NewEditor(state.rich.block.Visible)
	state.cmdReg().setViewMode(editMode)
	if state.mode != editMode {
		t.Fatalf("mode = %v, want edit", state.mode)
	}
	for _, kind := range []surfaceKind{surfaceRich, surfaceTable, surfaceCodeBlock, surfaceHTML, surfaceSelection, surfaceSourceLocation} {
		if surfaces(state).active(kind) {
			t.Fatalf("surface %v stayed active after mode switch", kind)
		}
	}
	setSurfaceActive(state, surfaceTable)
	state.resetDocumentView()
	for _, kind := range []surfaceKind{surfaceRich, surfaceTable, surfaceCodeBlock, surfaceHTML, surfaceSelection, surfaceSourceLocation} {
		if surfaces(state).active(kind) {
			t.Fatalf("surface %v stayed active after resetDocumentView", kind)
		}
	}
}

func TestH86SurfaceControllerComposingAcrossEveryInputSurface(t *testing.T) {
	for _, tc := range []struct {
		name string
		want gfx.ID
		set  func(state *model, editor *text.Editor)
	}{
		{"source", sourceID, func(state *model, editor *text.Editor) { state.session.Current().Editor = editoradapter.Wrap(editor) }},
		{"rich", richInputID, func(state *model, editor *text.Editor) {
			state.rich = renderedEditor{active: true, documentID: state.session.Current().ID, source: state.session.Current().Text(), input: editor, block: markdownedit.Block{Kind: markdownedit.Paragraph, Visible: "段落内容", Editable: true}}
		}},
		{"table", tableInputID, func(state *model, editor *text.Editor) {
			state.table = tableEditor{active: true, documentID: state.session.Current().ID, source: state.session.Current().Text(), input: editor}
		}},
		{"code", codeInputID, func(state *model, editor *text.Editor) {
			state.codeBlock = codeBlockEditor{active: true, documentID: state.session.Current().ID, source: state.session.Current().Text(), input: editor}
		}},
		{"codeLanguage", codeLanguageInputID, func(state *model, editor *text.Editor) {
			state.codeBlock = codeBlockEditor{languageInput: editor}
		}},
		{"tableText", renderedSelectionID, func(state *model, editor *text.Editor) {
			state.selection = renderedSelection{active: true, documentID: state.session.Current().ID, tableText: &tableTextSelection{input: editor}}
		}},
		{"html", htmlInputID, func(state *model, editor *text.Editor) {
			state.html = richHTMLView{active: true, documentID: state.session.Current().ID, input: editor}
		}},
		{"sourceLocation", blockDrawerInputID, func(state *model, editor *text.Editor) {
			state.sourceLocation = &sourceLocation{editor: editor}
		}},
		{"liveSpan", richInputID, func(state *model, editor *text.Editor) {
			state.rich = renderedEditor{active: true, documentID: state.session.Current().ID, source: state.session.Current().Text(), input: editor, block: markdownedit.Block{Kind: markdownedit.Paragraph, Visible: "段落内容", Editable: true}, revealState: renderedRevealState{live: &markdownedit.InlineDraft{}}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := resetSurfaceFixture(t)
			editor := text.NewEditor("x")
			editor.SetMarkedText("zhong", text.Range{})
			tc.set(state, editor)
			id, composing := surfaces(state).Composing()
			if !composing || id != tc.want {
				t.Fatalf("Composing() = (%v, %v), want (%v, true)", id, composing, tc.want)
			}
			if !state.documentComposing(state.session.Current()) {
				t.Fatal("documentComposing missed active composition")
			}
			if !(mcpCoordinator{state: state}).documentComposing(state.session.Current()) {
				t.Fatal("mcp documentComposing missed active composition")
			}
			if got := state.pendingCompositionFocus(); got != tc.want {
				t.Fatalf("pendingCompositionFocus = %v, want %v", got, tc.want)
			}
			// Clicking another block must keep the composing focus and text.
			before := editor.String()
			res := state.activateRendered(1)
			if !res.Handled || res.Focus != tc.want || editor.String() != before {
				t.Fatalf("activateRendered during composition: res=%+v focus=%v value=%q", res, res.Focus, editor.String())
			}
			// Auto-save must not schedule a dirty document while composing.
			state.preferences.AutoSave = true
			state.session.Current().Path = "/tmp/surface-controller.md"
			state.session.Current().Replace("changed\n")
			state.persistence.stopAutoSave()
			state.scheduleAutoSave()
			state.persistence.stopAutoSave()
			if pending, ok := state.persistence.autoSave.pending[state.session.Current().ID]; ok {
				t.Fatalf("auto-save queued while composing: %+v", pending)
			}
		})
	}
}

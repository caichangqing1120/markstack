package main

import (
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"

	"markstack/cmd/markstack/editoradapter"
	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"markstack/internal/markdownview"
	"markstack/internal/session"
)

type renderedLocatorCache struct {
	entries [2]renderedLocatorEntry
	next    int
	builds  uint64
}

type renderedLocatorEntry struct {
	documentID int
	source     string
	locator    *markdownedit.Locator
	valid      bool
}

// readOnlyLocator returns a cached read-only Locator for unchanged (documentID, source).
// Two slots keep the previous revision alive, so a type/undo pair that returns to
// the same source never rebuilds the whole-document projection.
// Callers MUST treat the returned Locator as immutable and MUST NOT call Locator.Shift on it.
func (rich *renderedEditor) readOnlyLocator(documentID int, source string) *markdownedit.Locator {
	if rich != nil {
		for i := range rich.locatorCache.entries {
			entry := &rich.locatorCache.entries[i]
			if entry.valid && entry.documentID == documentID && entry.source == source {
				return entry.locator
			}
		}
	}
	locator := markdownedit.NewLocator([]byte(source))
	if rich != nil {
		slot := &rich.locatorCache.entries[rich.locatorCache.next]
		*slot = renderedLocatorEntry{documentID: documentID, source: source, locator: locator, valid: true}
		rich.locatorCache.next = (rich.locatorCache.next + 1) % len(rich.locatorCache.entries)
		rich.locatorCache.builds++
	}
	return locator
}

func (cache renderedLocatorCache) locatorFor(documentID int, source string) *markdownedit.Locator {
	for i := range cache.entries {
		if entry := &cache.entries[i]; entry.valid && entry.documentID == documentID && entry.source == source {
			return entry.locator
		}
	}
	return nil
}

func (state *model) captureViewTarget(current *session.Document) session.ViewTarget {
	return state.captureViewAt(current, nil)
}

// Structural commands already have the exact source selection on both sides
// of the edit. Keep presentation metadata without projecting the same caret
// back through every inline in the document.
func (state *model) captureViewAt(current *session.Document, known *editing.Selection) session.ViewTarget {
	t := session.ViewTarget{Index: -1, Cell: -1, BackspaceUndo: true}
	if current == nil {
		return t
	}
	if state.selection.active && state.selection.documentID == current.ID && state.selection.source == current.Text() {
		t.Selection = state.selection.sourceSelection
		t.CrossBlock = state.selection.tableText != nil || !state.selection.editable
		t.Index = state.selection.anchorIndex
		at := utf8.RuneCountInString(markdownview.Plain(&state.parsed, t.Index)[:min(state.selection.anchorOffset, len(markdownview.Plain(&state.parsed, t.Index)))])
		t.InputSelection = text.Range{Start: at, End: at}
		if v := state.selection.anchorVirtual; v != nil {
			t.Virtual = &session.VirtualSelection{Kind: string(v.Kind), Start: v.Start, End: v.End, Depth: v.Depth, SuffixBytes: len(v.Suffix), Insert: v.Insert, Literal: v.Literal, AfterListDeletion: v.AfterListDeletion}
		}
		return t
	}
	if state.table.active && state.table.source == current.Text() {
		t.Index, t.Cell = state.table.renderedIndex, 0
		for i, c := range state.table.block.Cells {
			if c.Row == state.table.row && c.Column == state.table.column {
				t.Cell = i
				break
			}
		}
		t.InputSelection = directedCodeSelection(state.table.input)
		t.Selection = tableSourceSelection(current.Text(), state.table.cell, t.InputSelection)
		return t
	}
	if state.codeBlock.active && state.codeBlock.source == current.Text() {
		t.Index = state.codeBlock.renderedIndex
		t.InputSelection = directedCodeSelection(state.codeBlock.input)
		r := codeSelectionInSource(current.Text(), state.codeBlock.block.Code.Start, state.codeBlock.block.Code.Visible, t.InputSelection)
		t.Selection = editing.TextSelection(current.Editor.ByteOffset(r.Start), current.Editor.ByteOffset(r.End))
		return t
	}
	rich := &state.rich
	if rich.active && rich.input != nil && rich.documentID == current.ID && rich.source == current.Text() {
		t.Index, t.InputSelection = rich.index, directedCodeSelection(rich.input)
		if rich.atInlineExit() {
			t.InlineExit = rich.caretState.inlineExit
		}
		t.Reveal, t.ContinueLink, t.LinkSourceEnd = rich.revealState.active != nil, rich.linkTail.continuePending || rich.linkTail.outside, rich.linkTail.continueSourceEnd
		if rich.virtual {
			t.Virtual = &session.VirtualSelection{Kind: string(rich.block.Kind), Start: rich.virtualBlock.start, End: rich.virtualBlock.end, Depth: rich.virtualBlock.depth, SuffixBytes: len(rich.virtualBlock.suffix), Insert: strings.Clone(rich.virtualBlock.insert), Literal: rich.virtualBlock.literal, AfterListDeletion: rich.virtualBlock.afterListDeletion}
			a, b := byteOffsetOfRune(rich.block.Visible, t.InputSelection.Start), byteOffsetOfRune(rich.block.Visible, t.InputSelection.End)
			if rich.virtualBlock.literal {
				a = len(markdownedit.LiteralMarkdown(rich.block.Visible[:a]))
				b = len(markdownedit.LiteralMarkdown(rich.block.Visible[:b]))
			}
			t.Selection = editing.TextSelection(rich.virtualBlock.start+a, rich.virtualBlock.start+b)
			return t
		}
		if known != nil {
			t.Selection = *known
			return t
		}
		if rich.revealState.active != nil {
			t.Selection = revealSelection(rich.revealState.active, rich.input)
			return t
		}
		if rich.block.Start >= 0 && rich.block.End <= len(rich.source) && rich.source[rich.block.Start:rich.block.End] == rich.block.Visible {
			a, b := byteOffsetOfRune(rich.block.Visible, t.InputSelection.Start), byteOffsetOfRune(rich.block.Visible, t.InputSelection.End)
			t.Selection = editing.TextSelection(rich.block.Start+a, rich.block.Start+b)
			t.Selection.Affinity = editing.AffinityFromUpstream(rich.caretState.upstream)
			return t
		}
		if sel, ok := state.markdownCommandSelection(vivaapp.TextEvent{}); ok {
			t.Selection = sel
			return t
		}
	}
	t.Selection = editing.TextSelection(current.Editor.ByteOffset(current.Editor.Selection().Start), current.Editor.ByteOffset(current.Editor.Selection().End))
	if current.Editor.Caret() == current.Editor.Selection().Start {
		t.Selection.Anchor, t.Selection.Head = t.Selection.Head, t.Selection.Anchor
	}
	return t
}

func (state *model) rememberCurrentView(before bool) {
	if current := state.session.Current(); current != nil {
		current.RememberViewTarget(state.captureViewTarget(current), before)
	}
}

func (state *model) restoreViewTarget(t session.ViewTarget) bool {
	current := state.session.Current()
	if current == nil || t.Selection.Validate(current.Text()) != nil {
		return false
	}
	if t.Selection.Card >= 0 || t.CrossBlock {
		return restoreRenderedAtomicSelection(state, t.Selection, t.Index, t.InputSelection.End)
	}
	if t.Index < 0 {
		return false
	}
	var v *markdownview.VirtualBlock
	if p := t.Virtual; p != nil {
		source := current.Text()
		if p.Start < 0 || p.End < p.Start || p.End > len(source) || p.SuffixBytes < 0 || p.SuffixBytes > p.End-p.Start {
			return false
		}
		suffix := source[p.End-p.SuffixBytes : p.End]
		v = &markdownview.VirtualBlock{Kind: markdownedit.Kind(p.Kind), Start: p.Start, End: p.End, Depth: p.Depth, Suffix: suffix, Insert: p.Insert, Literal: p.Literal, AfterListDeletion: p.AfterListDeletion}
	}
	state.restoreFormatTarget(markdownview.FormatTarget{Index: t.Index, Cell: t.Cell, Selection: t.InputSelection, Virtual: v, ContinueLink: t.ContinueLink})
	_, input := state.renderedStructureInput()
	if input == nil {
		return false
	}
	if t.Reveal && state.rich.active {
		inlines := state.preview.parseInlines(current.Text())
		if p := markdownedit.BuildInlineReveal(current.Text(), state.rich.block, inlines, t.Selection.Head); p != nil {
			state.rich.installInlineRevealSelection(t.Selection, p, inlines)
		}
	}
	if state.rich.active {
		state.rich.linkTail.continueSourceEnd = t.LinkSourceEnd
		if t.InlineExit > state.rich.block.Start && t.InlineExit <= state.rich.block.End {
			state.rich.caretState.inlineExit, state.rich.caretState.exitCaret = t.InlineExit, input.Caret()
		}
	}
	return true
}

func (state *model) stepSourceHistory(command vivaapp.TextCommand, _ bool) vivaapp.TextState {
	current := state.session.Current()
	if current == nil {
		return vivaapp.TextState{}
	}
	undo := command == vivaapp.TextUndo
	if current.StepListStyle(undo) {
		_, input := state.renderedStructureInput()
		state.invalidator.Invalidate()
		return renderedInputState(input)
	}
	if !state.stepMarkdownEdit(current, undo) {
		_, input := state.renderedStructureInput()
		return renderedInputState(input)
	}
	// Keep the native selection exactly as restored, including its direction.
	previous := state.rich
	native := directedCodeSelection(editoradapter.Native(current.Editor))
	state.rich, state.table, state.codeBlock, state.selection = renderedEditor{}, tableEditor{}, codeBlockEditor{}, renderedSelection{}
	state.parseEditableMarkdown(current.Text())
	state.preview.layoutKey = previewLayoutKey{}
	target, ok := current.ViewTarget(undo)
	restored := ok && state.restoreViewTarget(target)
	if !restored {
		restored = state.restoreNativeViewSelection(current)
	}
	if restored && previous.active && previous.input != nil && state.rich.active && previous.index == state.rich.index && previous.virtual == state.rich.virtual {
		next := state.rich.input
		previous.input.SetSelection(text.Range{End: previous.input.RuneCount()})
		previous.input.Insert(next.String())
		previous.input.ClearHistory()
		previous.input.SetSelection(directedCodeSelection(next))
		state.rich.input = previous.input
	}
	current.Editor.SetSelection(native)
	if !restored {
		state.rich, state.table, state.codeBlock, state.selection = renderedEditor{}, tableEditor{}, codeBlockEditor{}, renderedSelection{}
		state.focusRequest = renderedModeID
		sel := editing.TextSelection(current.Editor.ByteOffset(native.Start), current.Editor.ByteOffset(native.End))
		state.focusMarkdownSource(sel.Anchor, sel.Head, true)
	}
	state.historyReveal = restored
	state.message = ""
	_, input := state.renderedStructureInput()
	return renderedInputState(input)
}

func (state *model) restoreNativeViewSelection(current *session.Document) bool {
	defer state.invalidator.Invalidate()
	src := current.Text()
	native := directedCodeSelection(editoradapter.Native(current.Editor))
	sel := editing.TextSelection(current.Editor.ByteOffset(native.Start), current.Editor.ByteOffset(native.End))
	a, b := sel.Range()
	blocks := markdownedit.Parse([]byte(src))
	for row := range state.parsed.Blocks {
		for _, block := range blocks {
			if !markdownview.SpecialBlockMatches(src, &state.parsed, row, block) {
				continue
			}
			if block.Kind == markdownedit.FencedCode && a >= block.Code.Start && b <= block.Code.End {
				if visible, valid := codeSourceHistorySelection(current, block); valid {
					state.activateCodeBlock(row)
					if state.codeBlock.input != nil {
						state.codeBlock.input.SetSelection(visible)
						state.focusRequest = codeInputID
						return true
					}
				}
			}
			if block.Kind == markdownedit.Table {
				for index, cell := range block.Cells {
					if !cell.Editable || a < cell.Start || b > cell.End {
						continue
					}
					hit := index
					for r := 0; r < row; r++ {
						if state.parsed.Blocks[r].Kind == markdown.Table {
							hit += len(state.parsed.Cells(&state.parsed.Blocks[r]))
						}
					}
					activateTableCell(state, hit)
					if state.table.input != nil {
						state.table.input.SetSelection(text.Range{Start: utf8.RuneCountInString(cell.Visible[:markdownedit.CellVisibleOffset(src, cell, sel.Anchor)]), End: utf8.RuneCountInString(cell.Visible[:markdownedit.CellVisibleOffset(src, cell, sel.Head)])})
						state.focusRequest = tableInputID
						return true
					}
				}
			}
		}
	}
	// Do not turn a source selection of hidden syntax into a visible selection.
	if restoreRenderedTextSelection(state, sel) {
		return true
	}
	for _, block := range blocks {
		if a < block.Start || b > block.End || !block.Editable || block.IsCard() {
			continue
		}
		if _, _, err := markdownedit.VisibleRangeAtSource([]byte(src), block, a, b); err == nil {
			return state.restoreMarkdownCommandCaret(sel)
		}
	}
	if a == b && (a == len(src) || strings.Trim(src[a:markdownedit.SourceLineEnd(src, a)], " \t\r\n") == "") {
		return state.restoreMarkdownCommandCaret(sel)
	}
	return false
}

func (state *model) deactivateRenderedView(current *session.Document) {
	empty := state.rich.emptyTargetSnapshot(current)
	state.rich = renderedEditor{virtualBlock: renderedVirtualBlock{emptyTarget: empty}}
	state.selection = renderedSelection{}
	if current != nil {
		state.rich.documentID, state.rich.source = current.ID, current.Text()
	}
}

// Navigation carries no history of its own. Each document owns its view journal.
func (state *model) storeDocumentView() {
	if d := state.documentView.document; d != nil && state.documentView.sameEditor(d) {
		captureLongDocument(state, d)
		state.rich.storeNavigationView(d)
	}
}
func (state *model) restoreDocumentView() {
	state.documentView = identifyDocument(state.session.Current())
	if d := state.documentView.document; d != nil {
		state.rich = renderedEditor{documentID: d.ID, source: d.Text()}
		if t, ok := d.NavigationView(); ok && t.Virtual != nil {
			p := t.Virtual
			state.rich.virtualBlock.emptyTarget = &renderedEmptyTarget{index: t.Index, start: p.Start, end: p.End, depth: p.Depth, insert: p.Insert, afterListDeletion: p.AfterListDeletion}
		}
	}
	restoreLongDocument(state)
}
func (state *model) syncDocumentView() {
	current := state.session.Current()
	if state.documentView.document == nil && current != nil {
		state.documentView = identifyDocument(current)
		syncLongDocument(state)
		return
	}
	if !state.documentView.sameEditor(current) {
		state.resetDocumentView()
	}
}
func (state *renderedEditor) storeNavigationView(d *session.Document) {
	if e := state.emptyTargetSnapshot(d); e != nil {
		d.RememberNavigationView(session.ViewTarget{Index: e.index, Cell: -1, Selection: editing.TextSelection(e.start, e.start), Virtual: &session.VirtualSelection{Kind: string(markdownedit.Paragraph), Start: e.start, End: e.end, Depth: e.depth, Insert: e.insert, AfterListDeletion: e.afterListDeletion}})
	}
}
func (state *renderedEditor) syncInactiveViewSource(current *session.Document, before string) {
	if current != nil && !state.active && state.source == before {
		state.source = current.Text()
	}
}

// Ordinary typing uses the document's native coalescing, including virtual
// paragraphs. The disposable projection editor never decides source Undo units.
func (state *model) applyRenderedTyping(current *session.Document, before string, block markdownedit.Block, after string) error {
	var target session.ViewTarget
	if state.rich.imeState.pendingView != nil {
		target = *state.rich.imeState.pendingView
		state.rich.imeState.pendingView = nil
	} else {
		target = state.captureViewTarget(current)
	}
	current.RememberViewTarget(target, true)
	patches := command.Diff([]byte(before), []byte(after))
	if len(patches) == 0 {
		return nil
	}
	afterCaret := patches[0].Start + len(patches[0].Text)
	rich := &state.rich
	if rich.virtual {
		afterCaret = rich.virtualBlock.start + byteOffsetOfRune(rich.input.String(), rich.input.Caret())
	} else if block.Start >= 0 && block.End <= len(before) && before[block.Start:block.End] == block.Visible {
		afterCaret = block.Start + byteOffsetOfRune(rich.input.String(), rich.input.Caret())
	} else {
		blocks := []markdownedit.Block(nil)
		if rich.commandSnapshot != nil && string(rich.commandSnapshot.Source) == after {
			blocks = rich.commandSnapshot.Blocks
		} else {
			blocks = markdownedit.Parse([]byte(after))
		}
		if rich.input.String() == "" {
			afterCaret = rich.block.Start
		} else if rich.sourceIndex >= 0 && rich.sourceIndex < len(blocks) && blocks[rich.sourceIndex].Visible == rich.input.String() {
			afterCaret = blocks[rich.sourceIndex].CaretSourceOffsetIn(after, byteOffsetOfRune(rich.input.String(), rich.input.Caret()))
		}
	}
	start, end, inserted := renderedInputSourceEdit(before, after, afterCaret)
	if before[:start]+inserted+before[end:] != after {
		patches := command.Diff([]byte(before), []byte(after))
		if len(patches) == 0 {
			return nil
		}
		if len(patches) != 1 {
			return applyRenderedSource(current, before, block, after)
		}
		p := patches[0]
		start, end, inserted = p.Start, p.End, p.Text
	}
	operation := session.TypingInsert
	if rich.imeState.pendingCommand == vivaapp.TextDeleteBackward && target.InputSelection.Start == target.InputSelection.End {
		operation = session.TypingBackspace
	} else if rich.imeState.pendingCommand == vivaapp.TextDeleteForward && target.InputSelection.Start == target.InputSelection.End {
		operation = session.TypingDelete
	}
	// Rendered typing never composes on the document editor (IME preedit lives
	// in rich.input). Keeping tentative composition off there avoids Viva's
	// composition-history compaction on every history trim.
	current.Editor.DisableTentativeComposition()
	if err := current.ApplyTypingPatch(session.Patch{Start: start, End: end, Text: inserted}, operation); err != nil {
		return err
	}
	afterSource := current.Text()
	state.stats.ApplyLocalLineEdit(before, afterSource, start, end, start+len(inserted))
	state.outlinePanel.ApplyTypingShift(before, afterSource, start, end, block.Kind == markdownedit.Heading)
	return nil
}

func (state *model) applyRenderedTypingPatch(current *session.Document, patch session.Patch) error {
	var target session.ViewTarget
	if state.rich.imeState.pendingView != nil {
		target = *state.rich.imeState.pendingView
		state.rich.imeState.pendingView = nil
	} else {
		target = state.captureViewTarget(current)
	}
	current.RememberViewTarget(target, true)
	operation := session.TypingInsert
	if state.rich.imeState.pendingCommand == vivaapp.TextDeleteBackward && target.InputSelection.Start == target.InputSelection.End {
		operation = session.TypingBackspace
	} else if state.rich.imeState.pendingCommand == vivaapp.TextDeleteForward && target.InputSelection.Start == target.InputSelection.End {
		operation = session.TypingDelete
	}
	current.Editor.DisableTentativeComposition()
	if err := current.ApplyTypingPatch(patch, operation); err != nil {
		return err
	}
	beforeSource := state.rich.source
	afterSource := current.Text()
	state.stats.ApplyLocalLineEdit(beforeSource, afterSource, patch.Start, patch.End, patch.Start+len(patch.Text))
	if state.rich.block.Start <= patch.Start && patch.End <= state.rich.block.End {
		state.outlinePanel.ApplyTypingShift(beforeSource, afterSource, patch.Start, patch.End, state.rich.block.Kind == markdownedit.Heading)
	}
	return nil
}

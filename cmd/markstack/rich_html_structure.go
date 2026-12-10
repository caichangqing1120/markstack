package main

import (
	"crypto/sha256"
	"github.com/vivaui/viva/gfx"
	"markstack/internal/editing"
	"markstack/internal/richedit"
	htmlcommand "markstack/internal/richedit/command"
	"unicode/utf8"
)

func (state *richHTMLView) htmlRange() (first, start, last, end int) {
	v := state
	if s := v.crossSelection; s != nil {
		return s.blockIndex, s.start, s.lastBlock, s.end
	}
	s := v.input.Selection()
	value := v.input.CommittedString()
	return v.blockIndex, byteOffsetOfRune(value, s.Start), v.blockIndex, byteOffsetOfRune(value, s.End)
}
func (state *model) insertHTMLParagraph() gfx.EventResult {
	v := &state.html
	if v.atomic {
		return state.insertHTMLAtomicParagraph()
	}
	d := state.session.Current()
	if d == nil || !v.active || v.input == nil {
		return gfx.EventResult{}
	}
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: htmlInputID}
	if _, composing := v.input.Composition(); composing {
		return result
	}
	a, x, b, y := state.html.htmlRange()
	block := v.parsed.Blocks[a]
	if a == b && x == y && block.Kind == richedit.ListItem && block.Visible == "" {
		return state.exitHTMLListItem()
	}
	if e := state.applyHTMLCommand(htmlcommand.Split([]byte(v.source), a, x, b, y, d.Newline())); e != nil {
		state.message = state.local("此 HTML 结构无法安全拆段；原文未改：", "This HTML structure cannot be split safely; the source is unchanged: ") + e.Error()
	}
	return result
}
func (state *model) exitHTMLListItem() gfx.EventResult {
	v := &state.html
	d := state.session.Current()
	before := v.source
	beforeSel, _ := v.sourceSelection()
	next, index, e := richedit.ExitEmptyListItem([]byte(v.source), v.parsed, v.blockIndex, d.Newline())
	if e == nil {
		parsed := richedit.Parse(next)
		at, err := richedit.SourceOffset(next, parsed.Blocks[index], 0)
		e = err
		if e == nil {
			e = state.applyHTMLCommand(htmlcommand.Result{Patches: htmlcommand.Diff([]byte(v.source), next), Sel: htmlSourceCaret(at)})
		}
	}
	if e == nil {
		reverse := htmlcommand.Diff(next, []byte(before))
		size := 0
		for _, p := range reverse {
			size += len(p.Text)
		}
		// A bounded one-use autoformat reversal, not an Undo stack or document snapshot.
		if size <= 1024 {
			v.listExit = &htmlListExitHint{digest: sha256.Sum256(next), patches: reverse, selection: beforeSel}
		}
	}
	if e != nil {
		state.message = state.local("空列表项无法安全退出；原文未改：", "Could not exit the empty list item safely; the source is unchanged: ") + e.Error()
	}
	return gfx.EventResult{Handled: true, Repaint: true, Focus: htmlInputID}
}
func (state *model) mergeHTMLParagraph() bool {
	v := &state.html
	if !v.active || v.input == nil || v.input.Caret() != 0 || v.input.Selection().Start != v.input.Selection().End || v.crossSelection != nil {
		return false
	}
	if _, composing := v.input.Composition(); composing {
		return false
	}
	if v.blockIndex <= 0 {
		return false
	}
	if e := state.applyHTMLCommand(htmlcommand.MergeBackward([]byte(v.source), v.blockIndex, state.session.Current().Newline())); e != nil {
		state.message = state.local("无法安全合并 HTML 段落；原文未改：", "Could not merge HTML paragraphs safely; the source is unchanged: ") + e.Error()
	}
	return true
}
func htmlLeafAtVisible(block richedit.Block, offset int) (int, int) {
	at := 0
	for i, l := range block.Leaves {
		end := at + len(l.Visible)
		if offset < end || i == len(block.Leaves)-1 {
			local := max(0, min(offset-at, len(l.Visible)))
			return i, utf8.RuneCountInString(l.Visible[:local])
		}
		at = end
	}
	return 0, 0
}

type htmlListExitHint struct {
	digest    [32]byte
	patches   []htmlcommand.Patch
	selection editing.Selection
}

func (state *model) reverseHTMLListExit() bool {
	v := &state.html
	h := v.listExit
	if h == nil || v.input == nil || v.input.String() != "" || v.input.Caret() != 0 || v.crossSelection != nil {
		return false
	}
	if _, composing := v.input.Composition(); composing {
		return false
	}
	if sha256.Sum256([]byte(v.source)) != h.digest {
		return false
	}
	if e := state.applyHTMLCommand(htmlcommand.Result{Patches: h.patches, Sel: h.selection}); e != nil {
		state.message = e.Error()
	}
	return true
}

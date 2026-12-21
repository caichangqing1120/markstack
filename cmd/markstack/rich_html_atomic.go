package main

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"html"
	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/editing"
	"markstack/internal/richedit"
	htmlcommand "markstack/internal/richedit/command"
	"strings"
)

func htmlSourceCaret(at int) editing.Selection { return editing.TextSelection(at, at) }
func (state *richHTMLView) selectHTMLCard(start, end int) gfx.EventResult {
	if state.input != nil && state.htmlComposing() {
		return gfx.EventResult{Handled: true, Focus: htmlInputID}
	}

	v := state
	v.active = false
	v.atomic = true
	v.selection = editing.Selection{Anchor: start, Head: end, Card: start}
	v.input = text.NewEditor("")
	v.crossSelection = nil
	return gfx.EventResult{Handled: true, Repaint: true, Focus: htmlInputID}
}
func (state *richHTMLView) selectHTMLBlock(index int) gfx.EventResult {
	if index < 0 || index >= len(state.parsed.Blocks) {
		return gfx.EventResult{}
	}
	b := state.parsed.Blocks[index]
	return state.selectHTMLCard(b.Start, b.End)
}
func (state *richHTMLView) htmlAtomicGap(kind editing.GapKind) gfx.EventResult {
	v := state
	a, b := v.selection.Range()
	if v.selection.IsGap() {
		a, b = v.atomicStart, v.atomicEnd
	} else {
		v.atomicStart, v.atomicEnd = a, b
	}
	s, e := editing.GapCursor(v.source, a, b, kind)
	if e == nil {
		v.selection = s
		v.atomic = true
		v.active = false
		v.input = text.NewEditor("")
	}
	return gfx.EventResult{Handled: true, Repaint: true, Focus: htmlInputID}
}
func (state *model) insertHTMLAtomic(value string) error {
	v := &state.html
	s := v.selection
	a, b := s.Range()
	if s.IsGap() {
		a, b = s.Head, s.Head
	}
	if strings.ContainsAny(value, "\x00") {
		return richedit.ErrReadOnlyLeaf
	}
	nl := state.session.Current().Newline()
	body := html.EscapeString(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(value))
	body = strings.ReplaceAll(body, "\n", "<br>")
	inline := false
	for _, block := range v.parsed.Blocks {
		if a >= block.OpenEnd && b <= block.CloseStart && block.Kind != richedit.Image && !block.ReadOnly {
			inline = true
			break
		}
	}
	if inline && value == "" {
		return richedit.ErrReadOnlyLeaf
	}
	inserted := body
	caret := a + len(inserted)
	if !inline {
		if body == "" {
			body = "<br>"
		}
		inserted = "<p>" + body + "</p>"
		if s.Gap == editing.GapBeforeBlock {
			inserted += nl
		} else if s.Gap == editing.GapAfterBlock {
			inserted = nl + inserted
		}
		caret = a + strings.Index(inserted, ">") + 1
		if value != "" {
			caret = a + strings.Index(inserted, "</p>")
		}
	}
	return state.applyHTMLCommand(htmlcommand.Result{Patches: []htmlcommand.Patch{{Start: a, End: b, Text: inserted}}, Sel: htmlSourceCaret(caret)})
}
func (state *model) insertHTMLAtomicParagraph() gfx.EventResult {
	if !state.html.selection.IsGap() {
		state.html.htmlAtomicGap(editing.GapAfterBlock)
	}
	if e := state.insertHTMLAtomic(""); e != nil {
		state.message = e.Error()
	}
	return gfx.EventResult{Handled: true, Repaint: true, Focus: htmlInputID}
}
func (state *model) onHTMLAtomicText(event vivaapp.TextEvent) (vivaapp.TextState, error) {
	v := &state.html
	switch event.Kind {
	case vivaapp.TextSetMarked:
		state.message = state.local("请先按 Enter 插入段落再使用输入法；行内图片旁可先直接输入文字", "Press Enter to insert a paragraph before using IME; next to an inline image, you can type text directly")

	case vivaapp.TextInsert, vivaapp.TextPaste:
		if e := state.insertHTMLAtomic(event.Text); e != nil {
			state.message = e.Error()
		}
	case vivaapp.TextCommandEvent:
		switch event.Command {
		case vivaapp.TextDeleteBackward, vivaapp.TextDeleteForward:
			if v.selection.Card >= 0 {
				a, b := v.selection.Range()
				s := htmlSourceCaret(a)
				next := htmlcommand.Apply([]byte(v.source), []htmlcommand.Patch{{Start: a, End: b}})
				doc := richedit.Parse(next)
				found := false
				for _, block := range doc.Blocks {
					if !block.ReadOnly && block.Kind != richedit.Image {
						at, e := richedit.SourceOffset(next, block, 0)
						if e == nil {
							s = htmlSourceCaret(at)
							found = true
							break
						}
					}
				}
				if !found {
					s.Gap = editing.GapAfterBlock
				}
				if e := state.applyHTMLCommand(htmlcommand.Result{Patches: []htmlcommand.Patch{{Start: a, End: b}}, Sel: s}); e != nil {
					state.message = e.Error()
				}
			}
		case vivaapp.TextMoveLeft, vivaapp.TextMoveDocumentStart:
			state.html.htmlAtomicGap(editing.GapBeforeBlock)
		case vivaapp.TextMoveRight, vivaapp.TextMoveDocumentEnd:
			state.html.htmlAtomicGap(editing.GapAfterBlock)
		case vivaapp.TextInsertNewline, vivaapp.TextInsertLineBreak:
			state.insertHTMLAtomicParagraph()
		}
	}
	return v.nativeTextState(), nil
}
func (state *richHTMLView) htmlBlockClick(index int) gfx.EventResult {
	return state.selectHTMLBlock(index)
}
func (state *model) openHTMLAtomicInterior() gfx.EventResult {
	v := &state.html
	for _, b := range v.parsed.Blocks {
		if b.Start == v.selection.Card && (b.ReadOnly || b.Kind == richedit.Unknown) {
			state.revealSourceLocation(b.Start, b.End, "此 HTML 块包含未知或只读结构；可整体删除，或在前后插入段落。编辑内部结构可打开对应源码位置。")
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		for _, l := range b.Leaves {
			if l.Start == v.selection.Card && l.ImageSource != "" && l.SafeAsset {
				if bitmap, ok := state.richHTMLBitmap(l.ImageSource); ok {
					state.openImageInspectorBitmap(state.session.Current(), markdownPreviewImage{bitmap: bitmap, alt: l.Visible})
					return gfx.EventResult{Handled: true, Repaint: true}
				}
			}
		}
	}
	return gfx.EventResult{}
}

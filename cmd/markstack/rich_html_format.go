package main

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/internal/keybindings"
	htmlcommand "markstack/internal/richedit/command"
	"markstack/internal/workspace"
)

func (state *model) canFormatHTML() bool {
	d := state.session.Current()
	return d != nil && d.Kind == workspace.RichHTMLKind && !d.ReadOnly() && state.mode == renderedMode && (state.html.active || state.html.atomic) && state.html.input != nil
}
func htmlFormatStyle(command formatCommand) string {
	switch command {
	case cmdBold:
		return "bold"
	case cmdItalic:
		return "italic"
	case cmdUnderline:
		return "underline"
	case cmdStrike:
		return "strike"
	case cmdInlineCode:
		return "code"
	}
	return ""
}
func htmlFormatSupported(command formatCommand) bool {
	return htmlFormatStyle(command) != "" || command == cmdLink || command == cmdUndo || command == cmdRedo || command == cmdSave
}
func (state *model) runHTMLFormat(command formatCommand) {
	if state.html.htmlComposing() {
		state.message = state.local("请先完成输入法组合，再修改格式", "Finish IME composition before changing formatting")
		return
	}
	if command == cmdUndo || command == cmdRedo {
		state.html.stepHistory(state.session.Current(), command == cmdUndo)
		return
	}
	if command == cmdSave {
		state.saveActive(false)
		return
	}
	v := &state.html
	if v.atomic {
		state.message = state.local("请先选择可编辑的 HTML 文字，再修改行内格式", "Select editable HTML text before changing inline formatting")
		return
	}
	a, x, b, y := state.html.htmlRange()
	if a != b || x == y {
		state.message = state.local("请在同一 HTML 块内选择要修改格式的文字", "Select text within the same HTML block to change formatting")
		return
	}
	if command == cmdLink {
		state.openLinkEditor()
		state.sourceLink = sourceLinkSelection{document: state.session.Current(), source: v.source, selection: text.Range{Start: x, End: y}, htmlBlock: a, html: true}
		return
	}
	style := htmlFormatStyle(command)
	if style == "" {
		return
	}
	if e := state.applyHTMLCommand(htmlcommand.ToggleHTMLInline([]byte(v.source), a, x, y, style, state.session.Current().Newline())); e != nil {
		state.message = e.Error()
	}
}
func (state *model) onHTMLFormatShortcut(event gfx.KeyEvent, action keybindings.Action) gfx.EventResult {
	if event.Target != htmlInputID || !state.canFormatHTML() {
		return gfx.EventResult{}
	}
	command, ok := formatCommandForAction(action)
	if !ok || !htmlFormatSupported(command) {
		return gfx.EventResult{}
	}
	state.runHTMLFormat(command)
	focus := state.focusRequest
	if focus.IsZero() {
		focus = htmlInputID
	}
	return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}
}

func (state *model) htmlFormatBarVisible() bool {
	d := state.session.Current()
	return d != nil && d.Kind == workspace.RichHTMLKind && state.mode == renderedMode && !d.ReadOnly()
}

package main

import (
	"strings"

	"github.com/vivaui/viva/text"

	"markstack/internal/aicontext"
	"markstack/internal/workspace"
)

func (state *model) runWorkspacePrompt(wp aicontext.WorkspacePrompt) {
	if !state.ai.aiEnabled() {
		msg := state.local("请先在设置中启用并配置 AI 模型", "Enable and configure an AI provider in Settings first")
		state.message = msg
		state.showToast(msg, msg)
		return
	}
	cur := state.session.Current()
	docText := ""
	docTitle := ""
	selectedText := ""
	if cur != nil {
		docText = cur.Text()
		docTitle = cur.Title
		sel := cur.Editor.Selection()
		if sel.Start != sel.End {
			lo, hi := min(sel.Start, sel.End), max(sel.Start, sel.End)
			bStart := byteOffsetOfRune(docText, lo)
			bEnd := byteOffsetOfRune(docText, hi)
			if bStart >= 0 && bEnd <= len(docText) && bStart < bEnd {
				selectedText = docText[bStart:bEnd]
			}
		}
	}
	expanded := wp.Prompt
	expanded = strings.ReplaceAll(expanded, "{{title}}", docTitle)
	expanded = strings.ReplaceAll(expanded, "{{selection}}", selectedText)
	expanded = strings.ReplaceAll(expanded, "{{document}}", docText)

	if wp.Mode == "chat" || cur == nil || cur.Kind != workspace.MarkdownKind || cur.ReadOnly() {
		state.panes.Outline = true
		state.aiCtrl().selectRightPane("ai")
		state.aiChat.editor = text.NewEditor("")
		state.aiCtrl().sendAIChat(expanded)
		return
	}

	// Proposal mode: edit selection if non-empty, otherwise full document
	target, committed, err := state.aiCtrl().prepareAITarget()
	if err != nil {
		state.aiCtrl().aiFeedback(err)
		return
	}
	startB, endB := 0, len(committed)
	wholeDoc := true
	if selectedText != "" {
		sel := cur.Editor.Selection()
		lo, hi := min(sel.Start, sel.End), max(sel.Start, sel.End)
		sb := byteOffsetOfRune(committed, lo)
		eb := byteOffsetOfRune(committed, hi)
		if sb >= 0 && eb <= len(committed) && sb < eb {
			startB, endB = sb, eb
			wholeDoc = false
		}
	}
	target.start, target.end = startB, endB
	state.aiCtrl().runAI(aiRunParams{
		Target:      target,
		Instruction: expanded,
		WholeDoc:    wholeDoc,
	})
}

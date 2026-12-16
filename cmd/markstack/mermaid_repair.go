package main

import (
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/diagramrender"
	"markstack/internal/editproposal"
	"markstack/internal/i18n"
	"markstack/internal/markdownedit"
)

const mermaidNoteHeight = 34

func mermaidInvalidMessage(state *model) string {
	return i18n.Text(state.effectiveLocale(), "ui.mermaid.error.invalid")
}

func mermaidMessage(locale string, d *diagramrender.Diagnostic) string {
	lang := i18n.Locale(locale)
	return i18n.Text(lang, "ui.mermaid.error.line", d.Line, i18n.Text(lang, "ui.mermaid.error."+d.Reason))
}

func canRepairMermaid(state *model, d *diagramrender.Diagnostic) bool {
	current := state.session.Current()
	return current != nil && !current.ReadOnly() && state.ai.aiEnabled() && d.Reason != "limit" && d.Reason != "header" && state.proposals.queue.StreamingID(current.ID) == ""
}

func paintMermaidDiagnostic(state *model, canvas *gfx.Canvas, palette colors, row ui.Rect, index int, d *diagramrender.Diagnostic) {
	locale := state.effectiveLocale()
	label := mermaidMessage(string(locale), d)
	right := row.Right() - 6
	button := func(id gfx.ID, caption, hint string) {
		w := canvas.TextWidthStyle(caption, gfx.TextStyle{Size: palette.textSize(11.5), Weight: gfx.WeightMedium}) + 18
		if right-w < row.X+60 {
			return
		}
		r := ui.Rect{X: right - w, Y: row.Y + 3, Width: w, Height: 28}
		paintCodeHeaderButton(canvas, palette, id, r, caption, hint, gfx.Icon{}, false, true, false)
		right = r.X - 4
	}
	if !state.codeBlock.codeBlockComposing() && state.codeBlock.input != nil && state.codeBlock.input.String() == state.codeBlock.block.Code.Visible {
		jump := i18n.Text(locale, "ui.mermaid.error.jump")
		button(mermaidJumpButtons.At(index), jump, jump)
		if canRepairMermaid(state, d) {
			button(mermaidRepairButtons.At(index), i18n.Text(locale, "ui.mermaid.error.repair"), i18n.Text(locale, "ui.mermaid.error.request"))
		}
	}
	r := ui.Rect{X: row.X + 10, Y: row.Y, Width: max(0, right-row.X-10), Height: row.Height}
	canvas.Label(ellipsize(canvas, label, r.Width, 12), r, gfx.TextStyle{Size: 12, Color: palette.inkSecondary})
}

func handleMermaidDiagnostic(state *model, index int, repair bool) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: codeInputID}
	code, current := &state.codeBlock, state.session.Current()
	if focus := state.pendingCompositionFocus(); !focus.IsZero() {
		result.Focus = focus
		return result
	}
	if state.mode != renderedMode || !code.active || code.renderedIndex != index || code.input == nil || current == nil || current.ID != code.documentID || code.source != current.Text() {
		return result
	}
	body := code.block.Code
	if !body.Editable || !strings.EqualFold(markdownedit.FenceLanguage(body.Info), "mermaid") || body.Visible != code.input.String() || strings.TrimSpace(body.Visible) == "" {
		return result
	}
	_, err := diagramrender.Layout(body.Visible, nil)
	d, ok := err.(*diagramrender.Diagnostic)
	if !ok {
		return result
	}
	if !repair {
		from := 0
		for line := 1; line < d.Line; line++ {
			pos := strings.IndexByte(body.Visible[from:], '\n')
			if pos < 0 {
				return result
			}
			from += pos + 1
		}
		line, _, _ := strings.Cut(body.Visible[from:], "\n")
		start := utf8.RuneCountInString(body.Visible[:from])
		code.input.SetSelection(text.Range{Start: start, End: start + utf8.RuneCountInString(line)})
		state.historyReveal = true
		return result
	}
	if !canRepairMermaid(state, d) {
		return result
	}
	ctrl := state.aiCtrl()
	target, source, err := ctrl.prepareAITarget()
	if err != nil {
		ctrl.aiFeedback(err)
		return result
	}
	if source != code.source || body.Start < 0 || body.End > len(source) || body.End <= body.Start {
		return result
	}
	// Leave the fence and its terminating newline outside the proposal range.
	target.start = body.Start
	content := strings.TrimSuffix(strings.TrimSuffix(source[body.Start:body.End], "\n"), "\r")
	target.end = body.Start + len(content)
	if target.end <= target.start || strings.ReplaceAll(source[target.start:target.end], "\r\n", "\n") != body.Visible {
		return result
	}
	ctrl.runAI(aiRunParams{Target: target, MermaidRepair: true, Instruction: d.Error()})
	return result
}

// Accept raw diagram text or one complete Mermaid fence, without commentary.
func normalizeMermaidRepair(value string) (string, error) {
	body := strings.Trim(strings.ReplaceAll(value, "\r\n", "\n"), "\n")
	if strings.HasPrefix(body, "```") || strings.HasPrefix(body, "~~~") {
		blocks := markdownedit.Parse([]byte(body))
		if len(blocks) != 1 || blocks[0].Kind != markdownedit.FencedCode || !blocks[0].Code.Editable || !strings.EqualFold(markdownedit.FenceLanguage(blocks[0].Code.Info), "mermaid") {
			return "", diagramrender.ErrUnsupported
		}
		body = blocks[0].Code.Visible
	}
	_, err := diagramrender.Layout(body, nil)
	return body, err
}

func validMermaidReplacement(source string, p editproposal.Proposal, replacement string) bool {
	normalized := strings.ReplaceAll(replacement, "\r\n", "\n")
	if _, err := diagramrender.Layout(normalized, nil); err != nil {
		return false
	}
	for _, block := range markdownedit.Parse([]byte(source)) {
		if block.Kind != markdownedit.FencedCode || !block.Code.Editable || block.Code.Start != p.Start || !strings.EqualFold(markdownedit.FenceLanguage(block.Code.Info), "mermaid") {
			continue
		}
		next, err := markdownedit.ReplaceCode([]byte(source), block, normalized)
		return err == nil && string(next) == source[:p.Start]+replacement+source[p.End:]
	}
	return false
}

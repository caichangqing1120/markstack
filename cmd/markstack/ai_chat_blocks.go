package main

import (
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/aiclient"
	"markstack/internal/codehighlight"
	"markstack/internal/icons"
	"markstack/internal/workspace"
)

var (
	aiChatCodeCopyIDs     = controlTree.Sub(page, controlTree.Name("ai-chat-code-copy"))
	aiChatCodeInsertIDs   = controlTree.Sub(page, controlTree.Name("ai-chat-code-insert"))
	aiChatReasonToggleIDs = controlTree.Sub(page, controlTree.Name("ai-chat-reason-toggle"))
	aiChatRetryIDs        = controlTree.Sub(page, controlTree.Name("ai-chat-retry"))
	aiChatAttachSelID     = controlTree.ID(page, "ai-chat-attach-selection")
)

type aiCodeSpan struct {
	text string
	hex  string
}

func parseCodeColorHex(hex string, fallback ui.Color) ui.Color {
	if len(hex) != 6 {
		return fallback
	}
	v, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return fallback
	}
	return ui.RGB(uint8(v>>16), uint8((v>>8)&0xff), uint8(v&0xff))
}

func aiDarkCodeColor(lightHex string, dark bool, fallback ui.Color) ui.Color {
	if lightHex == "" {
		return fallback
	}
	if dark {
		switch strings.ToUpper(lightHex) {
		case "6E7781":
			lightHex = "8B949E"
		case "0A3069":
			lightHex = "A5D6FF"
		case "0550AE":
			lightHex = "79C0FF"
		case "953800":
			lightHex = "FFA657"
		case "CF222E":
			lightHex = "FF7B72"
		case "8250DF":
			lightHex = "D2A8FF"
		}
	}
	return parseCodeColorHex(lightHex, fallback)
}

func ensureAIChatMessageBlocks(message *aiChatMessage) {
	if message.blocksText == message.text && (message.text == "" || len(message.blocks) > 0) {
		return
	}
	message.blocksText = message.text
	message.blocks = aiclient.ParseMessageBlocks(message.text)
}

func aiMessageHasCodeBlocks(message *aiChatMessage) bool {
	for _, b := range message.blocks {
		if b.Kind == aiclient.BlockCode {
			return true
		}
	}
	return false
}

func aiMessageIsSingleCodeOnly(message *aiChatMessage) bool {
	if len(message.blocks) != 1 || message.blocks[0].Kind != aiclient.BlockCode {
		return false
	}
	return strings.TrimSpace(message.blocks[0].Text) != ""
}

func aiReasonExpanded(message *aiChatMessage) bool {
	if message.reasoning == "" {
		return false
	}
	if message.streaming && message.text == "" {
		return true
	}
	return message.reasoningExpanded
}

func splitHighlightLines(source, lang string) [][]aiCodeSpan {
	if source == "" {
		return [][]aiCodeSpan{{}}
	}
	var spans []codehighlight.Span
	if lang != "" {
		spans = codehighlight.Highlight(source, lang)
	}
	if len(spans) == 0 {
		spans = []codehighlight.Span{{Text: source}}
	}
	lines := [][]aiCodeSpan{{}}
	for _, sp := range spans {
		parts := strings.Split(sp.Text, "\n")
		for idx, part := range parts {
			if idx > 0 {
				lines = append(lines, nil)
			}
			if part != "" {
				last := len(lines) - 1
				lines[last] = append(lines[last], aiCodeSpan{text: part, hex: sp.Hex})
			}
		}
	}
	return lines
}

func measureAIChatBodyHeight(canvas *gfx.Canvas, message *aiChatMessage, width, size, lineHeight float32) float32 {
	var bodyH float32
	if message.reasoning != "" {
		bodyH += 24
		if aiReasonExpanded(message) {
			rows := canvas.WrapRows(nil, message.reasoning, paletteOrSmall(size), gfx.WeightRegular, max(40, width-16))
			bodyH += float32(len(rows))*max(15, lineHeight-2) + 12
		}
	}
	ensureAIChatMessageBlocks(message)
	if !aiMessageHasCodeBlocks(message) && message.role != "assistant" {
		if message.wrappedText != message.text || message.wrapWidth != width || message.wrapSize != size || message.wrapFontGeneration != canvas.FontGeneration() {
			message.wrappedText, message.wrapWidth, message.wrapSize = message.text, width, size
			message.wrapFontGeneration = canvas.FontGeneration()
			message.wrapped = message.wrapped[:0]
			if message.text != "" {
				message.wrapped = canvas.WrapRows(message.wrapped, message.text, size, gfx.WeightRegular, width)
			}
		}
		bodyH += lineHeight * float32(len(message.wrapped))
		return bodyH
	}

	codeSize := max(11, size-0.5)
	codeLineH := max(16, size+3)
	if message.codeSize != 0 {
		codeSize, codeLineH = message.codeSize, max(16, message.codeSize+3)
	}
	codeMaxW := max(60, width-16)
	message.wrapWidth = width
	for i, b := range message.blocks {
		if b.Kind == aiclient.BlockCode {
			wrappedLines := wrapAICodeLines(canvas, splitHighlightLines(strings.ReplaceAll(b.Text, "\t", "  "), b.Language), codeMaxW, codeSize, message.codeFace)
			bodyH += 26 + float32(len(wrappedLines))*codeLineH + 10
		} else {
			bodyH += layoutAIChatProse(canvas, message, i, b.Text, width, size, lineHeight).view.Height()
		}
		if i < len(message.blocks)-1 {
			bodyH += 6
		}
	}
	return bodyH
}

func wrapAICodeLines(canvas *gfx.Canvas, lines [][]aiCodeSpan, maxW, codeSize float32, face ...gfx.MonoFace) [][]aiCodeSpan {
	if maxW <= 0 {
		return lines
	}
	style := gfx.TextStyle{Size: codeSize, Mono: true}
	if len(face) != 0 {
		style.MonoFace = face[0]
	}
	measure := func(s string) float32 {
		return canvas.TextWidthStyle(s, style)
	}
	var out [][]aiCodeSpan
	for _, segs := range lines {
		if len(segs) == 0 {
			out = append(out, nil)
			continue
		}
		tokens := make([]aiclient.StyledToken, len(segs))
		for i, seg := range segs {
			tokens[i] = aiclient.StyledToken{Text: seg.text, Hex: seg.hex}
		}
		wrapped := aiclient.WrapStyledLine(tokens, maxW, measure)
		for _, wLine := range wrapped {
			row := make([]aiCodeSpan, len(wLine))
			for i, tok := range wLine {
				row[i] = aiCodeSpan{text: tok.Text, hex: tok.Hex}
			}
			out = append(out, row)
		}
	}
	return out
}

func paletteOrSmall(size float32) float32 {
	return max(10.5, size-1)
}

func (ctrl aiController) paintAIChatReasoning(canvas *gfx.Canvas, palette colors, viewport ui.Rect, index int, message *aiChatMessage, line ui.Rect, size, lineHeight float32) float32 {
	if message.reasoning == "" {
		return 0
	}
	expanded := aiReasonExpanded(message)
	toggleLabel := ctrl.state.local("思考过程", "Reasoning")
	toggleRect := ui.Rect{X: line.X, Y: line.Y, Width: line.Width, Height: 22}
	if toggleRect.Bottom() >= viewport.Y && toggleRect.Y <= viewport.Bottom() {
		id := aiChatReasonToggleIDs.At(index)
		if canvas.Hovered() == id || canvas.FocusVisible() == id {
			canvas.Rounded(toggleRect, radiusSM, palette.hover)
		}
		chevron := icons.ChevronRight
		if expanded {
			chevron = icons.ChevronDown
		}
		canvas.DrawIcon(chevron, ui.Rect{X: toggleRect.X + 4, Y: toggleRect.Y + 4, Width: 13, Height: 13}, palette.muted)
		canvas.Label(toggleLabel, ui.Rect{X: toggleRect.X + 20, Y: toggleRect.Y, Width: toggleRect.Width - 24, Height: 22}, gfx.TextStyle{Size: palette.textSize(11), Weight: gfx.WeightMedium, Color: palette.muted})
		canvas.HitWithOptions(id, toggleRect, toggleLabel, gfx.HitOptions{Role: gfx.RoleButton, Expanded: expanded})
		if canvas.Clicked(id) {
			message.reasoningExpanded = !expanded
			ctrl.state.invalidator.Invalidate()
		}
	}
	used := float32(24)
	if !expanded {
		return used
	}

	rSize := paletteOrSmall(size)
	rLineH := max(15, lineHeight-2)
	rows := canvas.WrapRows(nil, message.reasoning, rSize, gfx.WeightRegular, max(40, line.Width-16))
	boxH := float32(len(rows))*rLineH + 10
	box := ui.Rect{X: line.X, Y: line.Y + used, Width: line.Width, Height: boxH}
	if box.Y+box.Height > viewport.Y && box.Y < viewport.Y+viewport.Height {
		canvas.Rounded(box, radiusSM, palette.bar)
		canvas.Fill(ui.Rect{X: box.X, Y: box.Y + 4, Width: 2.5, Height: max(0, box.Height-8)}, palette.accent.WithAlpha(0.5))
		paintAIChatRows(canvas, ui.Rect{X: box.X + 8, Y: box.Y + 5, Width: box.Width - 14, Height: rLineH}, message.reasoning, rows, rSize, rLineH, palette.muted, viewport)
	}
	return used + boxH + 4
}

func (ctrl aiController) paintAIChatBody(canvas *gfx.Canvas, palette colors, viewport ui.Rect, index int, message *aiChatMessage, line ui.Rect, size, lineHeight float32, canInsert bool) float32 {
	ensureAIChatMessageBlocks(message)
	if !aiMessageHasCodeBlocks(message) && message.role != "assistant" {
		ink := palette.ink
		if message.text == "" {
			ink = palette.muted
		}
		paintAIChatRows(canvas, line, message.wrappedText, message.wrapped, size, lineHeight, ink, viewport)
		return lineHeight * float32(len(message.wrapped))
	}

	var total float32
	codeSize := max(11, size-0.5)
	codeLineH := max(16, size+3)
	if message.codeSize != 0 {
		codeSize, codeLineH = message.codeSize, max(16, message.codeSize+3)
	}
	for bIdx, b := range message.blocks {
		curLine := ui.Rect{X: line.X, Y: line.Y + total, Width: line.Width, Height: lineHeight}
		if b.Kind != aiclient.BlockCode {
			total += ctrl.paintAIChatProse(canvas, palette, viewport, index, bIdx, message, curLine, size, lineHeight)
		} else {
			codeText := strings.ReplaceAll(b.Text, "\t", "  ")
			codeLines := wrapAICodeLines(canvas, splitHighlightLines(codeText, b.Language), max(60, line.Width-16), codeSize, message.codeFace)
			cardH := 26 + float32(len(codeLines))*codeLineH + 10
			card := ui.Rect{X: line.X, Y: line.Y + total, Width: line.Width, Height: cardH}
			if card.Y+card.Height > viewport.Y && card.Y < viewport.Y+viewport.Height {
				canvas.RoundedBorder(card, radiusSM, 1, palette.border, palette.bar)
				headerRect := ui.Rect{X: card.X, Y: card.Y, Width: card.Width, Height: 24}
				canvas.Fill(ui.Rect{X: card.X + 1, Y: card.Y + 24, Width: card.Width - 2, Height: 1}, palette.border)
				langLabel := b.Language
				if langLabel == "" {
					langLabel = "code"
				}
				canvas.Label(langLabel, ui.Rect{X: headerRect.X + 8, Y: headerRect.Y, Width: max(40, headerRect.Width-104), Height: 24}, gfx.TextStyle{Size: palette.textSize(10.5), Weight: gfx.WeightSemibold, Color: palette.muted, Mono: true, MonoFace: message.codeFace})
				rawBlock := b.Text
				copyRect := ui.Rect{X: card.X + card.Width - 46, Y: card.Y + 3, Width: 42, Height: 18}
				paintAIButton(canvas, palette, aiChatCodeCopyIDs.At(index*32+bIdx), ctrl.state.local("复制", "Copy"), copyRect, false, func() {
					ctrl.copyAIChatReply(rawBlock)
				})
				if canInsert {
					insRect := ui.Rect{X: copyRect.X - 46, Y: card.Y + 3, Width: 42, Height: 18}
					paintAIButton(canvas, palette, aiChatCodeInsertIDs.At(index*32+bIdx), ctrl.state.local("插入", "Insert"), insRect, false, func() {
						ctrl.enqueueAIChatReply(rawBlock, false)
					})
				}

				textArea := ui.Rect{X: card.X + 8, Y: card.Y + 29, Width: card.Width - 16, Height: cardH - 34}
				canvas.Clip(textArea)
				cy := textArea.Y
				for _, segs := range codeLines {
					if cy+codeLineH > viewport.Y && cy < viewport.Y+viewport.Height {
						cx := textArea.X
						for _, seg := range segs {
							if seg.text == "" {
								continue
							}
							col := aiDarkCodeColor(seg.hex, ctrl.state.dark, palette.ink)
							style := gfx.TextStyle{Size: codeSize, Color: col, Mono: true, MonoFace: message.codeFace}
							w := canvas.TextWidthStyle(seg.text, style)
							canvas.Label(seg.text, ui.Rect{X: cx, Y: cy, Width: w + 2, Height: codeLineH}, style)
							cx += w
						}
					}
					cy += codeLineH
				}
				canvas.Unclip()
			}
			total += cardH
		}
		if bIdx < len(message.blocks)-1 {
			total += 6
		}
	}
	return total
}

func (ctrl aiController) retryAIChatMessage(index int) bool {
	panel := &ctrl.state.aiChat
	if panel.cancel != nil || ctrl.state.aiChat.aiChatComposing() || index <= 0 || index >= len(panel.messages) {
		return false
	}
	if panel.messages[index].role != "assistant" || panel.messages[index-1].role != "user" {
		return false
	}
	prompt := panel.messages[index-1].text
	panel.retryMessage = index
	return ctrl.sendAIChat(prompt)
}

func (ctrl aiController) selectedTextForAI() (string, bool) {
	current := ctrl.state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind {
		return "", false
	}
	committed := current.Editor.CommittedString()
	start, end, ok := ctrl.aiDocumentRange(committed, gfx.ID{})
	if !ok || start < 0 || end <= start || end > len(committed) {
		return "", false
	}
	return committed[start:end], true
}

package main

import (
	"strings"

	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
)

var aiChatTextIDs = controlTree.Sub(page, controlTree.Name("ai-chat-selectable-text"))

// The provider reply limit and minimum fence length bound prose-block counts
// below this stride, keeping each message's text hit IDs independent.
const aiChatBlockStride = 65536

type aiChatProse struct {
	document                markdown.Document
	view                    components.MarkdownView
	text                    string
	width, size, lineHeight float32
	face                    gfx.MonoFace
	codeSize                float32
	fontGeneration          uint32
}

type aiChatTextSelection struct {
	message, block int
	source         string
	span           base.TextRange
	dragging       bool
}

func layoutAIChatProse(canvas *gfx.Canvas, message *aiChatMessage, index int, value string, width, size, lineHeight float32) *aiChatProse {
	if len(message.prose) != len(message.blocks) {
		message.prose = make([]aiChatProse, len(message.blocks))
	}
	prose := &message.prose[index]
	if prose.text != value || prose.width != width || prose.size != size || prose.lineHeight != lineHeight || prose.face != message.codeFace || prose.codeSize != message.codeSize || prose.fontGeneration != canvas.FontGeneration() {
		prose.text, prose.width, prose.size, prose.lineHeight = value, width, size, lineHeight
		prose.face, prose.codeSize, prose.fontGeneration = message.codeFace, message.codeSize, canvas.FontGeneration()
		prose.document.Parse(value)
		// Image callbacks and interactive HTML are deliberately absent. The
		// native view lays out image alt text and never reads files or URLs.
		prose.view.Layout(canvas, components.MarkdownStyle{Size: size, LineHeight: lineHeight, MonoFace: message.codeFace, CodeSize: message.codeSize}, &prose.document, width)
	}
	return prose
}

func (ctrl aiController) paintAIChatProse(canvas *gfx.Canvas, palette colors, viewport ui.Rect, messageIndex, blockIndex int, message *aiChatMessage, bounds ui.Rect, size, lineHeight float32) float32 {
	prose := layoutAIChatProse(canvas, message, blockIndex, message.blocks[blockIndex].Text, bounds.Width, size, lineHeight)
	bounds.Height = prose.view.Height()
	look := assistantMarkdownLook(palette)
	look.Selection = palette.accent.WithAlpha(.25)
	selection := ctrl.state.aiChat.textSelection
	span := base.TextRange{}
	if selection.message == messageIndex && selection.block == blockIndex && selection.source == message.text {
		span = selection.span
	}
	prose.view.Paint(canvas, components.MarkdownPaint{X: bounds.X, Y: bounds.Y, Clip: viewport, Look: look, Selection: span})
	if bounds.Bottom() >= viewport.Y && bounds.Y <= viewport.Bottom() {
		id := aiChatTextIDs.At(messageIndex*aiChatBlockStride + blockIndex)
		visible := ui.Rect{X: max(bounds.X, viewport.X), Y: max(bounds.Y, viewport.Y)}
		visible.Width, visible.Height = max(0, min(bounds.Right(), viewport.Right())-visible.X), max(0, min(bounds.Bottom(), viewport.Bottom())-visible.Y)
		canvas.HitWithOptions(id, visible, ctrl.state.local("AI 回复文字", "AI reply text"), gfx.HitOptions{Role: gfx.RoleTextField, Value: prose.view.PlainText(), Hint: ctrl.state.local("拖动选择文字后复制", "Drag to select text, then copy"), Cursor: gfx.PointerCursorText})
	}
	return bounds.Height
}

func (ctrl aiController) selectedAIChatProse() (*aiChatProse, bool) {
	selection := &ctrl.state.aiChat.textSelection
	if selection.message < 0 || selection.message >= len(ctrl.state.aiChat.messages) {
		return nil, false
	}
	message := &ctrl.state.aiChat.messages[selection.message]
	if message.text != selection.source || selection.block < 0 || selection.block >= len(message.prose) {
		return nil, false
	}
	return &message.prose[selection.block], true
}

func (ctrl aiController) onAIChatTextPointer(event gfx.PointerEvent) gfx.EventResult {
	if !ctrl.aiChatVisible() {
		return gfx.EventResult{}
	}
	selection := &ctrl.state.aiChat.textSelection
	if event.Kind == gfx.PointerDown {
		index, ok := event.Target.In(aiChatTextIDs)
		if !ok || event.Button != gfx.PointerButtonPrimary || ctrl.state.aiChat.aiChatComposing() {
			return gfx.EventResult{}
		}
		messageIndex, blockIndex := index/aiChatBlockStride, index%aiChatBlockStride
		if messageIndex >= len(ctrl.state.aiChat.messages) || blockIndex >= len(ctrl.state.aiChat.messages[messageIndex].prose) {
			return gfx.EventResult{}
		}
		message := &ctrl.state.aiChat.messages[messageIndex]
		offset, ok := message.prose[blockIndex].view.OffsetAt(gfx.Point{X: event.X, Y: event.Y})
		if !ok {
			return gfx.EventResult{}
		}
		*selection = aiChatTextSelection{message: messageIndex, block: blockIndex, source: message.text, span: base.TextRange{Anchor: offset, Focus: offset}, dragging: true}
		return gfx.EventResult{Handled: true, Repaint: true, Focus: event.Target}
	}
	if selection.dragging && (event.Kind == gfx.PointerMove || event.Kind == gfx.PointerUp) {
		if prose, ok := ctrl.selectedAIChatProse(); ok {
			if offset, valid := prose.view.OffsetAt(gfx.Point{X: event.X, Y: event.Y}); valid {
				selection.span.Focus = offset
			}
		}
		selection.dragging = event.Kind != gfx.PointerUp
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return gfx.EventResult{}
}

func (ctrl aiController) onAIChatTextKey(event gfx.KeyEvent) gfx.EventResult {
	if !ctrl.aiChatVisible() || event.Release {
		return gfx.EventResult{}
	}
	if _, ok := event.Target.In(aiChatTextIDs); !ok {
		return gfx.EventResult{}
	}
	prose, ok := ctrl.selectedAIChatProse()
	if !ok {
		return gfx.EventResult{}
	}
	selection := &ctrl.state.aiChat.textSelection
	if event.Modifiers == primaryModifier() {
		switch strings.ToLower(event.Text) {
		case "a":
			selection.span = base.TextRange{Anchor: 0, Focus: prose.view.TextLen()}
			return gfx.EventResult{Handled: true, Repaint: true}
		case "c":
			ctrl.copyAIChatReply(prose.view.SelectedText(selection.span))
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	if event.Key == gfx.KeyEscape && event.Modifiers == 0 {
		selection.span, selection.dragging = base.TextRange{}, false
		return gfx.EventResult{Handled: true, Repaint: true, Focus: aiChatInputID}
	}
	return gfx.EventResult{}
}

// Use the same emphasis and code colors for chat and change previews.
func assistantMarkdownLook(palette colors) components.MarkdownLook {
	return components.MarkdownLook{
		Text: palette.ink, Muted: palette.muted, Link: palette.accent,
		Heading: palette.ink.Mix(palette.accent, .2), Strong: palette.ink,
		InlineCodeText: ensureWCAGContrast(palette.ink.Mix(palette.accent, .35), palette.well, palette.ink, 4.5),
		CodeFill:       palette.bar, InlineCodeFill: palette.well, Line: palette.border, Radius: radiusSM,
	}
}

package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"markstack/internal/icons"
	"markstack/internal/workspace"
)

func (ctrl aiController) paintAIChat(canvas *gfx.Canvas, palette colors, bounds ui.Rect) {
	panel := &ctrl.state.aiChat
	panel.messagesRect = ui.Rect{}
	inner := bounds.Inset(gfx.Insets{Top: 42, Right: 10, Bottom: 10, Left: 10})
	if inner.Height < 28 || inner.Width < 120 {
		return
	}
	const buttonHeight = float32(24)
	topButton := func(id gfx.ID, label string, offset float32, action func()) {
		paintAIButton(canvas, palette, id, label, ui.Rect{X: inner.X + inner.Width - offset, Y: inner.Y, Width: 44, Height: buttonHeight}, false, action)
	}
	topButton(aiChatSettingsID, ctrl.state.local("设置", "Settings"), 44, ctrl.openAIChatSettings)
	topButton(aiChatClearID, ctrl.state.local("清空", "Clear"), 92, ctrl.clearAIChat)
	ctrl.paintAISwitcherTrigger(canvas, palette, aiChatSwitcherID, aiChatInputID, ui.Rect{X: inner.X, Y: inner.Y, Width: inner.Width - 98, Height: buttonHeight})
	canvas.Fill(ui.Rect{X: inner.X, Y: inner.Y + 30, Width: inner.Width, Height: 1}, palette.border)
	bodyY, bottom := inner.Y+36, inner.Y+inner.Height
	if !ctrl.state.ai.aiEnabled() {
		if bottom-bodyY < 55 {
			return
		}
		hint := ctrl.state.local("配置 AI 服务商后即可开始对话", "Configure a provider to start chatting")
		if len(ctrl.aiDisplayProviders()) > 0 {
			hint = ctrl.state.local("可点击上方选择已保存服务商，或前往设置", "Select a saved provider above or open Settings")
		}
		proposalLabel(canvas, palette, ui.Rect{X: inner.X, Y: bodyY, Width: inner.Width, Height: 24}, hint, palette.muted, 12)
		paintAIButton(canvas, palette, aiChatConfigureID, ctrl.state.local("前往设置配置", "Configure in Settings"), ui.Rect{X: inner.X, Y: bodyY + 30, Width: inner.Width, Height: buttonHeight}, true, ctrl.openAIChatSettings)
		ctrl.focusAIChatControl(canvas, aiChatConfigureID)
		return
	}
	footerHeight := float32(140)
	if bottom-bodyY < footerHeight {
		return
	}
	footerY := bottom - footerHeight
	panel.messagesRect = ui.Rect{X: inner.X, Y: bodyY, Width: inner.Width, Height: max(0, footerY-bodyY-6)}
	if panel.context != nil && panel.context.visible {
		ctrl.paintAIChatContext(canvas, palette, panel.messagesRect)
	} else if len(panel.messages) == 0 {
		starters := make([]aiAction, 0, len(aiChatStarters)+1)
		starters = append(starters, aiChatStarters[:]...)
		if ctrl.state.labEnabled(labGraph) {
			starters = append(starters, aiChatGraphStarter)
		}
		for index, starter := range starters {
			prompt := ctrl.state.local(starter.zh, starter.en)
			y := bodyY + float32(index)*30
			if y+buttonHeight <= footerY-6 {
				paintAIButton(canvas, palette, aiChatStarterIDs.At(index), prompt, ui.Rect{X: inner.X, Y: y, Width: inner.Width, Height: buttonHeight}, false, func() { ctrl.sendAIChat(prompt) })
			}
		}
	} else {
		ctrl.paintAIChatMessages(canvas, palette, panel.messagesRect)
	}
	ctrl.paintAIChatComposer(canvas, palette, ui.Rect{X: inner.X, Y: footerY, Width: inner.Width, Height: footerHeight})
}
func (ctrl aiController) paintAIChatComposer(canvas *gfx.Canvas, palette colors, bounds ui.Rect) {
	panel := &ctrl.state.aiChat
	y := bounds.Y
	include := ctrl.state.local("附带当前文档", "Attach current document")
	if document := ctrl.state.session.Current(); document != nil {
		include += " · " + document.Title
		if len(document.Editor.CommittedString()) > aiChatContextItemBytes {
			include += ctrl.state.local(" · 已截断", " · Truncated")
		}
	}
	includeWidth := bounds.Width - 84
	paintAIButton(canvas, palette, aiChatReferencesID, ctrl.state.local("@ 附加", "@ Attach"), ui.Rect{X: bounds.X + includeWidth + 4, Y: y, Width: 80, Height: 24}, false, ctrl.openAIChatAttachmentPicker)
	includeIcon := icons.FileText
	if panel.includeDoc {
		includeIcon = icons.Check
	}
	paintSoftToggle(canvas, aiChatIncludeID, include, include, includeIcon, ui.Rect{X: bounds.X, Y: y, Width: includeWidth, Height: 24}, panel.includeDoc, false, palette, func() {
		canvas.AfterPaint(func() { panel.includeDoc = !panel.includeDoc })
	})
	y += 28
	referenceCount := len(panel.vaultRefs) + len(panel.resources)
	if panel.includeDoc {
		referenceCount++
	}
	if panel.includeSelection {
		referenceCount++
	}
	referenceWidth := bounds.Width
	if ctrl.state.session.Root != "" {
		referenceWidth -= 92
		paintSoftToggle(canvas, aiChatRecallID, ctrl.state.local("自动召回", "Auto recall"), ctrl.state.local("发送前查看并移除自动召回的引用", "Review and remove recalled references before sending"), gfx.Icon{}, ui.Rect{X: bounds.Right() - 88, Y: y, Width: 88, Height: 24}, !panel.disableRecall, false, palette, func() {
			canvas.AfterPaint(func() {
				panel.disableRecall = !panel.disableRecall
				if panel.context != nil {
					prompt := panel.editor.CommittedString()
					if panel.editorialReview {
						prompt = panel.context.seed.prompt
					}
					ctrl.prepareAIChatContext(prompt)
				}
			})
		})
	}
	caption := fmt.Sprintf(ctrl.state.local("本次引用 %d · 上限 32 KiB", "References %d · 32 KiB limit"), referenceCount)
	paintAIButton(canvas, palette, aiChatContextID, caption, ui.Rect{X: bounds.X, Y: y, Width: referenceWidth, Height: 24}, false, func() {
		prompt := panel.editor.CommittedString()
		if panel.editorialReview && panel.context != nil {
			prompt = panel.context.seed.prompt
		}
		seed := ctrl.chatContextSeed(prompt)
		if panel.context == nil || !panel.context.seed.same(seed) {
			ctrl.prepareAIChatContext(prompt)
		} else {
			panel.context.visible = !panel.context.visible
			ctrl.state.invalidator.Invalidate()
		}
	})
	y += 28
	field := ui.Rect{X: bounds.X, Y: y, Width: bounds.Width, Height: 54}
	content := field.Inset(gfx.All(6))
	size := palette.textSize(12)
	focused := canvas.Focused() == aiChatInputID
	border := palette.borderControl
	if focused {
		border = palette.accent
	}
	canvas.RoundedBorder(field, radiusSM, 1, border, palette.elevated)
	value := panel.editor.String()
	label := ctrl.state.local("AI 对话输入", "AI chat prompt")
	canvas.HitWithOptions(aiChatInputID, field, label, gfx.HitOptions{Role: gfx.RoleTextField, Value: value, TextBounds: content, TextSize: size, TextColor: palette.ink, Multiline: true})
	if value == "" {
		proposalLabel(canvas, palette, content, ctrl.state.local("输入问题…", "Ask a question…"), palette.muted, 12)
	} else if !focused {
		canvas.Clip(content)
		paintAIChatRows(canvas, content, value, canvas.WrapRows(nil, value, size, gfx.WeightRegular, content.Width), size, size+4, palette.ink, content)
		canvas.Unclip()
	}
	ctrl.focusAIChatControl(canvas, aiChatInputID)
	if bounds.Width >= 164 {
		selIcon := gfx.Icon{}
		if panel.includeSelection {
			selIcon = icons.Check
		}
		selLabel := ctrl.state.local("附带选区", "Selection")
		paintSoftToggle(canvas, aiChatAttachSelID, selLabel, selLabel, selIcon, ui.Rect{X: bounds.X, Y: y + 60, Width: 82, Height: 24}, panel.includeSelection, false, palette, func() {
			canvas.AfterPaint(func() { panel.includeSelection = !panel.includeSelection })
		})
		if bounds.Width >= 220 && panel.cancel == nil {
			paintAIButton(canvas, palette, aiChatReviewBtnID, ctrl.state.local("审校", "Review"), ui.Rect{X: bounds.X + 86, Y: y + 60, Width: 56, Height: 24}, false, ctrl.runAIEditorialReview)
		}
	}
	actionLabel := ctrl.state.local("发送", "Send")
	if panel.editorialReview {
		actionLabel = ctrl.state.local("开始审校", "Review")
	}
	action := ctrl.sendAIChatComposer
	if panel.cancel != nil {
		actionLabel = ctrl.state.local("停止", "Stop")
		action = ctrl.stopAIChat
	}
	paintAIButton(canvas, palette, aiChatSendID, actionLabel, ui.Rect{X: bounds.X + bounds.Width - 64, Y: y + 60, Width: 64, Height: 24}, true, action)
}
func (ctrl aiController) paintAIChatMessages(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	if viewport.Height <= 0 {
		return
	}
	panel := &ctrl.state.aiChat
	size := palette.textSize(12)
	lineHeight := max(palette.scaled(18), size+3)
	width := viewport.Width - 20
	var total float32
	heights := make([]float32, len(panel.messages))
	for index := range panel.messages {
		message := &panel.messages[index]
		message.codeFace, message.codeSize = ctrl.state.codeFace(), float32(ctrl.state.preferences.CodeSize)
		bodyH := measureAIChatBodyHeight(canvas, message, width, size, lineHeight)
		height := lineHeight + bodyH + 20
		if message.streaming {
			height += lineHeight
		}
		if message.errText != "" {
			height += lineHeight
		}
		if message.recovery.kind != "" {
			height += 28
		}
		if len(message.reviews) > 0 && !message.streaming {
			height += measureAIReviewCardsHeight(canvas, palette, ctrl.state.local, message.reviews, width)
		}
		if len(message.citations) > 0 && !message.streaming {
			height += 24
		}
		if aiMessageShowsFooterActions(message) {
			height += 28
		}
		total += height + 6
		heights[index] = height
	}
	panel.maxScroll = max(0, total-viewport.Height)
	panel.scroll = min(panel.scroll, panel.maxScroll)
	if panel.autoFollow {
		panel.scroll = panel.maxScroll
	}
	canvas.Clip(viewport)
	defer canvas.Unclip()
	y := viewport.Y - panel.scroll
	for index, height := range heights {
		if y >= viewport.Y+viewport.Height {
			break
		}
		if y+height > viewport.Y {
			ctrl.paintAIChatMessage(canvas, palette, viewport, index, y, height, size, lineHeight, width)
		}
		y += height + 6
	}
}
func (ctrl aiController) paintAIChatMessage(canvas *gfx.Canvas, palette colors, viewport ui.Rect, index int, y, height, size, lineHeight, width float32) {
	message := &ctrl.state.aiChat.messages[index]
	fill, header := palette.well, ctrl.state.local("你", "You")
	if message.role == "assistant" {
		fill, header = palette.elevated, message.providerLabel
	}
	canvas.Rounded(ui.Rect{X: viewport.X, Y: y, Width: viewport.Width - 4, Height: height}, radiusSM, fill)
	line := ui.Rect{X: viewport.X + 8, Y: y + 8, Width: width, Height: lineHeight}
	headerWidth := width
	if message.role == "assistant" && !message.streaming && (message.text != "" || message.errText != "") && index > 0 && ctrl.state.aiChat.messages[index-1].role == "user" {
		headerWidth = max(40, width-50)
		if line.Y+20 > viewport.Y && line.Y < viewport.Y+viewport.Height {
			paintAIButton(canvas, palette, aiChatRetryIDs.At(index), ctrl.state.local("重试", "Retry"), ui.Rect{X: line.X + width - 46, Y: line.Y - 1, Width: 46, Height: 19}, false, func() {
				ctrl.retryAIChatMessage(index)
			})
		}
	}
	proposalLabel(canvas, palette, ui.Rect{X: line.X, Y: line.Y, Width: headerWidth, Height: line.Height}, header, palette.muted, 11)
	line.Y += lineHeight
	if message.streaming {
		proposalLabel(canvas, palette, line, ctrl.aiStreamStatus(message.stage, "", message.text, time.Since(message.startedAt)), palette.inkSecondary, 11)
		line.Y += lineHeight
	}
	canWrite, canReplace := false, false
	if document := ctrl.state.session.Current(); document != nil && document.Kind == workspace.MarkdownKind && !document.ReadOnly() && !document.Composing() && ctrl.state.pendingCompositionFocus().IsZero() {
		canWrite = true
		_, _, canReplace = ctrl.aiDocumentRange(document.Editor.CommittedString(), gfx.ID{})
	}
	line.Y += ctrl.paintAIChatReasoning(canvas, palette, viewport, index, message, line, size, lineHeight)
	line.Y += ctrl.paintAIChatBody(canvas, palette, viewport, index, message, line, size, lineHeight, canWrite)
	if len(message.reviews) > 0 && !message.streaming {
		line.Y += ctrl.paintAIReviewCards(canvas, palette, viewport, index, message.reviews, line.X, line.Y, width)
	}
	if message.errText != "" {
		proposalLabel(canvas, palette, line, message.errText, palette.muted, 11)
		line.Y += lineHeight
	}
	if message.recovery.kind != "" {
		paintAIRecoveryAction(canvas, palette, ctrl.state, message.recovery, aiChatRecoveryIDs.At(index), ui.Rect{X: line.X, Y: line.Y, Width: line.Width, Height: 24})
		line.Y += 28
	}
	if len(message.citations) > 0 && !message.streaming {
		if line.Y+22 > viewport.Y && line.Y < viewport.Y+viewport.Height {
			paintAISoftChipRow(canvas, palette, line.X, line.Y+1, line.Width, len(message.citations), func(ci int) (gfx.ID, string, bool, func()) {
				cite := message.citations[ci]
				short := strings.TrimSuffix(filepath.Base(cite.Relative), filepath.Ext(cite.Relative))
				return aiChatCitationIDs.At(index*8 + ci), "[[" + short + "]]", false, func() {
					if ctrl.state.lastPointerModifiers&gfx.ModifierAlt != 0 {
						ctrl.state.openPathInReferencePane(cite.Path)
						return
					}
					if ctrl.state.prepareDocumentNavigation() && ctrl.state.openFile(cite.Path) {
						ctrl.state.deferEditingFocus()
					}
				}
			})
		}
		line.Y += 24
	}
	if !aiMessageShowsFooterActions(message) || line.Y+3 < viewport.Y || line.Y+27 > viewport.Y+viewport.Height {
		return
	}
	value := message.text
	truncated := message.attachedDocTruncated
	hasCode := aiMessageHasCodeBlocks(message)
	currentDoc := ctrl.state.session.Current()
	canReplaceDoc := canWrite && !canReplace && currentDoc != nil &&
		message.attachedDoc && message.attachedDocID == currentDoc.ID &&
		len(currentDoc.Editor.CommittedString()) > 0
	type replyChip struct {
		id       gfx.ID
		label    string
		selected bool
		run      func()
	}
	var chips []replyChip
	if canReplaceDoc {
		chips = append(chips,
			replyChip{
				id:       aiChatReplaceDocIDs.At(index),
				label:    ctrl.state.local("对比替换", "Diff Replace"),
				selected: true,
				run:      func() { ctrl.enqueueAIChatReplyWithMode(value, aiChatApplyReplaceDocument, truncated) },
			},
			replyChip{
				id:    aiChatReplyIDs.At(index*3 + 0),
				label: ctrl.state.local("追加", "Append"),
				run:   func() { ctrl.enqueueAIChatReply(value, false) },
			},
			replyChip{
				id:    aiChatReplyIDs.At(index*3 + 2),
				label: ctrl.state.local("复制", "Copy"),
				run:   func() { ctrl.copyAIChatReply(value) },
			},
		)
	} else {
		insertLabel := ctrl.state.local("插入文档", "Insert")
		copyLabel := ctrl.state.local("复制", "Copy")
		if hasCode {
			insertLabel = ctrl.state.local("插入回复", "Insert Reply")
			copyLabel = ctrl.state.local("复制回复", "Copy Reply")
		}
		if canWrite {
			chips = append(chips, replyChip{
				id:    aiChatReplyIDs.At(index*3 + 0),
				label: insertLabel,
				run:   func() { ctrl.enqueueAIChatReply(value, false) },
			})
		}
		if canReplace {
			chips = append(chips, replyChip{
				id:    aiChatReplyIDs.At(index*3 + 1),
				label: ctrl.state.local("替换选区", "Replace"),
				run:   func() { ctrl.enqueueAIChatReply(value, true) },
			})
		}
		chips = append(chips, replyChip{
			id:    aiChatReplyIDs.At(index*3 + 2),
			label: copyLabel,
			run:   func() { ctrl.copyAIChatReply(value) },
		})
	}
	paintAIChipRow(canvas, palette, line.X, line.Y+3, line.Width, len(chips), func(buttonIndex int) (gfx.ID, string, bool, func()) {
		c := chips[buttonIndex]
		return c.id, c.label, c.selected, c.run
	})
}
func paintAIChatRows(canvas *gfx.Canvas, line ui.Rect, value string, rows []gfx.TextRow, size, lineHeight float32, ink ui.Color, viewport ui.Rect) {
	first := max(0, int((viewport.Y-line.Y)/lineHeight))
	line.Y += float32(first) * lineHeight
	for index := first; index < len(rows) && line.Y < viewport.Y+viewport.Height; index++ {
		row := rows[index]
		canvas.Label(value[row.Start:row.End], line, gfx.TextStyle{Size: size, Color: ink})
		line.Y += lineHeight
	}
}

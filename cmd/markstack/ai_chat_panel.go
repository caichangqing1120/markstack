package main

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"markstack/internal/aiclient"
	"markstack/internal/editproposal"
	"markstack/internal/icons"
	"markstack/internal/workspace"
)

var (
	aiChatTabID         = controlTree.ID(page, "ai-chat-tab")
	aiChatToggleID      = controlTree.ID(page, "ai-chat-toggle")
	aiChatInputID       = controlTree.ID(page, "ai-chat-input")
	aiChatClearID       = controlTree.ID(page, "ai-chat-clear")
	aiChatSettingsID    = controlTree.ID(page, "ai-chat-settings")
	aiChatConfigureID   = controlTree.ID(page, "ai-chat-configure")
	aiChatIncludeID     = controlTree.ID(page, "ai-chat-include-document")
	aiChatReferencesID  = controlTree.ID(page, "ai-chat-references")
	aiChatSendID        = controlTree.ID(page, "ai-chat-send")
	aiChatStarterIDs    = controlTree.Sub(page, controlTree.Name("ai-chat-starters"))
	aiChatReplyIDs      = controlTree.Sub(page, controlTree.Name("ai-chat-reply-actions"))
	aiChatReplaceDocIDs = controlTree.Sub(page, controlTree.Name("ai-chat-replace-doc"))
	aiChatCitationIDs   = controlTree.Sub(page, controlTree.Name("ai-chat-citations"))
	aiChatRecoveryIDs   = controlTree.Sub(page, controlTree.Name("ai-chat-recovery"))
)

const (
	aiChatHistoryBytes   = 48 << 10
	aiChatPromptBytes    = 16 << 10
	aiChatHistoryTurns   = 8
	aiChatStoredMessages = 48
)

var aiChatStarters = [...]aiAction{
	{zh: "总结当前文档要点", en: "Summarize this document"},
	{zh: "润色并优化结构", en: "Polish and improve structure"},
	{zh: "检查逻辑与错别字", en: "Check logic and typos"},
	{zh: "生成 Mermaid 思维导图", en: "Generate a Mermaid mindmap"},
}

var aiChatGraphStarter = aiAction{
	zh: "提取 [[双链]] 与 #标签（完善知识图谱）",
	en: "Suggest [[wikilinks]] & #tags for Knowledge Graph",
}

type aiChatMessage struct {
	role, text, reasoning, providerLabel, errText string
	stage                                         aiclient.StreamStage
	startedAt                                     time.Time
	elapsed                                       time.Duration
	streaming                                     bool
	attachedDoc                                   bool
	attachedDocID                                 int
	attachedDocTruncated                          bool
	reasoningExpanded                             bool
	blocks                                        []aiclient.MessageBlock
	prose                                         []aiChatProse
	recovery                                      aiErrorRecovery
	blocksText                                    string
	wrapped                                       []gfx.TextRow
	wrappedText                                   string
	wrapWidth, wrapSize                           float32
	wrapFontGeneration                            uint32
	codeFace                                      gfx.MonoFace
	codeSize                                      float32
	citations                                     []workspace.NoteSnippet
	reviews                                       []aiReviewNote
}

type aiChatPanel struct {
	selected          bool
	messages          []aiChatMessage
	includeDoc        bool
	includeSelection  bool
	editor            *text.Editor
	input             app.TextInput
	resources         []mcpResourceRef
	vaultRefs         []aiVaultCapsule
	scroll, maxScroll float32
	autoFollow        bool
	messagesRect      ui.Rect
	cancel            context.CancelFunc
	seq               int
	textSelection     aiChatTextSelection
	context           *aiChatContextPreview
	disableRecall     bool
	editorialReview   bool
	retryMessage      int // assistant index awaiting reference review; zero means a new turn
}

func (ctrl aiController) aiChatVisible() bool {
	return ctrl.state.outline && ctrl.state.aiChat.selected && !ctrl.state.settingsOpen && ctrl.state.palette.query == nil && ctrl.state.session.Pending() == nil
}

func (ctrl aiController) toggleAIChatPanel() {
	if !ctrl.state.pendingCompositionFocus().IsZero() || ctrl.state.aiChat.aiChatComposing() {
		return
	}
	wasOpen := ctrl.state.outline && ctrl.state.aiChat.selected
	if ctrl.state.zen.active {
		ctrl.state.toggleZen()
	}
	if wasOpen {
		ctrl.state.outline = false
		ctrl.restoreAIChatFocus()
		ctrl.state.syncBacklinks()
	} else {
		ctrl.state.outline = true
		ctrl.selectRightPane("ai")
	}
	ctrl.state.invalidator.Invalidate()
}

func (ctrl aiController) selectRightPane(tab string) {
	if ctrl.state.aiChat.aiChatComposing() {
		return
	}
	if tab != "ai" && ctrl.state.aiChat.selected {
		ctrl.closeAISwitcher(false)
		ctrl.restoreAIChatFocus()
	}
	ctrl.state.aiChat.selected = tab == "ai"
	ctrl.state.panels.backlinks.selected = tab == "backlinks"
	ctrl.state.tags.selected = tab == "tags"
	ctrl.state.panels.backlinks.rows, ctrl.state.tags.rows, ctrl.state.outlinePanel.rowsRect = ui.Rect{}, ui.Rect{}, ui.Rect{}
	if ctrl.state.aiChat.selected {
		ctrl.closeAIBar()
		ctrl.state.mcpCoord().closePicker()
		ctrl.state.focusRequest = aiChatInputID
	}
	ctrl.state.syncBacklinks()
	ctrl.state.syncTags()
	ctrl.state.invalidator.Invalidate()
}

func (ctrl aiController) toggleOutlinePane() {
	if ctrl.state.aiChat.aiChatComposing() {
		return
	}
	if ctrl.state.outline && ctrl.state.aiChat.selected {
		ctrl.selectRightPane("outline")
	} else {
		ctrl.state.outline = !ctrl.state.outline
		if ctrl.state.outline && ctrl.state.aiChat.selected {
			ctrl.selectRightPane("outline")
		}
		ctrl.state.syncBacklinks()
	}
}

func (ctrl aiController) restoreAIChatFocus() {
	if ctrl.state.mcp.picker != nil && ctrl.state.mcp.picker.returnFocus == aiChatInputID {
		ctrl.state.mcpCoord().closePicker()
	}
	ctrl.state.focusRequest = ctrl.aiDocumentFocus()
}

func (ctrl aiController) focusAIChatControl(canvas *gfx.Canvas, id gfx.ID) {
	if ctrl.state.focusRequest == aiChatInputID && ctrl.aiChatVisible() && ctrl.state.mcp.picker == nil {
		if _, eventPass := canvas.ClickTarget(); !eventPass {
			canvas.RequestFocus(id)
			ctrl.state.focusRequest = gfx.ID{}
		}
	}
}

func (state *aiChatPanel) aiChatComposing() bool {
	if state.editor == nil {
		return false
	}
	_, composing := state.editor.Composition()
	return composing
}

func aiChatBoundedText(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	for !utf8.RuneStart(value[limit]) {
		limit--
	}
	return strings.Clone(value[:limit])
}

func (panel *aiChatPanel) history() []aiclient.ChatMessage {
	var messages []aiclient.ChatMessage
	remaining := aiChatHistoryBytes
	for index := len(panel.messages) - 1; index > 0 && len(messages) < 2*aiChatHistoryTurns; index-- {
		user, assistant := &panel.messages[index-1], &panel.messages[index]
		if user.role != "user" || assistant.role != "assistant" || assistant.text == "" || assistant.streaming {
			continue
		}
		prompt := aiChatBoundedText(user.text, aiChatPromptBytes)
		reply := aiChatBoundedText(assistant.text, aiChatPromptBytes)
		remaining -= len(prompt) + len(reply)
		if remaining < 0 {
			break
		}
		messages = append(messages, aiclient.ChatMessage{Role: "assistant", Content: reply}, aiclient.ChatMessage{Role: "user", Content: prompt})
		index--
	}
	slices.Reverse(messages)
	return messages
}

func (ctrl aiController) sendAIChat(prompt string) bool {
	panel := &ctrl.state.aiChat
	prompt = strings.TrimSpace(prompt)
	if !ctrl.aiChatVisible() || !ctrl.state.ai.aiEnabled() || panel.cancel != nil || prompt == "" || ctrl.state.aiChat.aiChatComposing() {
		return false
	}
	if len(prompt) > aiChatPromptBytes {
		ctrl.state.showToast("提问过长，请缩短后发送", "Message is too long. Shorten it before sending.")
		return false
	}
	panel.editorialReview = false
	attachments, ready := ctrl.chatContextForSend(prompt)
	if !ready {
		if panel.editor.CommittedString() != prompt {
			panel.editor = text.NewEditor(prompt)
			panel.editor.MoveTo(panel.editor.RuneCount(), false)
		}
		return false
	}
	previous := panel.messages
	if index := panel.retryMessage; index > 0 && index < len(panel.messages) && panel.messages[index].role == "assistant" && panel.messages[index-1].role == "user" && panel.messages[index-1].text == prompt {
		panel.messages = slices.Delete(slices.Clone(previous), index-1, index+1)
	} else {
		panel.retryMessage = 0
	}
	req := aiclient.ChatRequest{SystemPrompt: "You are a Markdown writing assistant. Answer the user's question in Markdown.", Prompt: prompt, Messages: panel.history()}
	attachedDoc, attachedDocID, attachedDocTruncated := false, 0, false
	var citations []workspace.NoteSnippet
	for _, item := range attachments {
		req.SystemPrompt += aiChatReferenceInstruction(item.marker)
		req.Prompt += aiChatReference(item, item.text)
		if item.kind == "document" {
			attachedDoc, attachedDocID, attachedDocTruncated = true, item.documentID, item.truncated
		}
		if item.relative != "" {
			citations = append(citations, workspace.NoteSnippet{Path: filepath.Join(ctrl.state.session.Root, filepath.FromSlash(item.relative)), Relative: item.relative, Heading: item.heading, Snippet: boundedUTF8Slice(item.text, 360)})
		}
	}
	if panel.context != nil {
		panel.context.visible = false
	}
	cfg := ctrl.state.ai.config
	stream, cancel := context.WithCancel(context.Background())
	endStream := ctrl.beginAIStream()
	panel.cancel = func() { cancel(); endStream() }
	panel.seq++
	seq := panel.seq
	if len(panel.messages) >= aiChatStoredMessages {
		panel.messages = slices.Delete(slices.Clone(panel.messages), 0, 2)
	}
	panel.messages = append(panel.messages,
		aiChatMessage{role: "user", text: prompt},
		aiChatMessage{
			role:                 "assistant",
			streaming:            true,
			attachedDoc:          attachedDoc,
			attachedDocID:        attachedDocID,
			attachedDocTruncated: attachedDocTruncated,
			stage:                aiclient.StageConnecting,
			providerLabel:        ctrl.activeAIStatusLabel(),
			startedAt:            time.Now(),
			citations:            citations,
		},
	)
	if !ctrl.startAIStream(stream, cancel, cfg, ctrl.state.mcp.clientManager, nil, req, func(update aiStreamUpdate) {
		if panel.seq != seq || panel.cancel == nil {
			return
		}
		message := &panel.messages[len(panel.messages)-1]
		if update.stage != "" {
			message.stage = update.stage
		}
		message.reasoning = aiTextTail(message.reasoning+update.reasoning, 2000)
		message.text += update.text
		if update.done {
			message.recovery = aiRecoveryForError(update.err, aiSecrets(cfg)...)
			message.errText = message.recovery.detail
			if message.recovery.kind != "" {
				title, _, _ := aiRecoveryLabels(message.recovery, ctrl.state.local)
				message.errText = title + " · " + message.recovery.detail
			}
			if update.err == nil {
				clearAIErrorRecovery(ctrl.state)
			}
			if message.text == "" && message.errText == "" {
				message.errText = ctrl.state.local("AI 未返回正文", "AI returned no text")
			}
			ctrl.finishAIChat()
		}
	}) {
		ctrl.finishAIChat()
		panel.messages = previous
		return false
	}
	panel.retryMessage = 0
	panel.editor = text.NewEditor("")
	panel.vaultRefs = nil
	ctrl.state.ai.closeAIMention()
	panel.autoFollow = true
	ctrl.state.focusRequest = aiChatInputID
	ctrl.state.invalidator.Invalidate()
	return true
}

func (ctrl aiController) finishAIChat() {
	panel := &ctrl.state.aiChat
	if panel.cancel == nil {
		return
	}
	panel.cancel()
	panel.cancel = nil
	message := &panel.messages[len(panel.messages)-1]
	message.streaming, message.elapsed = false, time.Since(message.startedAt)
	ctrl.state.invalidator.Invalidate()
}

func (ctrl aiController) stopAIChat() {
	if ctrl.state.aiChat.cancel != nil {
		message := &ctrl.state.aiChat.messages[len(ctrl.state.aiChat.messages)-1]
		message.errText = ctrl.state.local("已停止生成", "Generation stopped")
		ctrl.finishAIChat()
	}
}

func (ctrl aiController) clearAIChat() {
	if ctrl.state.aiChat.aiChatComposing() {
		return
	}
	ctrl.finishAIChat()
	panel := &ctrl.state.aiChat
	if panel.context != nil && panel.context.cancel != nil {
		panel.context.cancel()
	}
	panel.context, panel.textSelection = nil, aiChatTextSelection{}
	panel.editorialReview = false
	panel.retryMessage = 0
	panel.messages, panel.resources, panel.vaultRefs = nil, nil, nil
	ctrl.state.ai.closeAIMention()
	panel.editor = text.NewEditor("")
	panel.scroll, panel.maxScroll, panel.autoFollow = 0, 0, true
	ctrl.state.focusRequest = aiChatInputID
	ctrl.state.invalidator.Invalidate()
}

func (ctrl aiController) aiChatTextInput() *app.TextInput {
	panel := &ctrl.state.aiChat
	if panel.input.OnEvent == nil {
		panel.input.OnEvent = ctrl.state.runtime.uiTextHandler(func(event app.TextEvent) (app.TextState, error) {
			editor := panel.editor
			if !ctrl.aiChatVisible() || !ctrl.state.ai.aiEnabled() {
				return app.TextStateOf(editor), nil
			}
			_, composing := editor.Composition()
			if event.Kind == app.TextCommandEvent && event.Command == app.TextInsertNewline {
				if !composing {
					if ctrl.state.preferences.AISendKey == "primary-enter" {
						editor.Insert("\n")
						panel.editorialReview = false
					} else {
						ctrl.sendAIChatComposer()
					}
				}
			} else {
				event.Apply(editor)
				panel.editorialReview = false
				if !composing {
					ctrl.syncAIMentionFromEditor(aiChatInputID, nil, editor)
				}
			}
			result := app.TextStateOf(panel.editor)
			result.Redraw = true
			return result, nil
		})
	}
	panel.input.State = app.TextStateOf(panel.editor)
	return &panel.input
}

func (ctrl aiController) onAIChatKey(event gfx.KeyEvent) gfx.EventResult {
	if event.Release || ctrl.state.aiChat.aiChatComposing() {
		return gfx.EventResult{}
	}
	switch {
	case event.Key == gfx.KeyEnter && event.Modifiers == gfx.ModifierShift:
		ctrl.state.aiChat.editor.Insert("\n")
		ctrl.state.aiChat.editorialReview = false
		return gfx.EventResult{Handled: true, Repaint: true}
	case event.Key == gfx.KeyEnter && event.Modifiers == 0:
		if ctrl.state.preferences.AISendKey == "primary-enter" {
			ctrl.state.aiChat.editor.Insert("\n")
			ctrl.state.aiChat.editorialReview = false
		} else {
			ctrl.sendAIChatComposer()
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	case event.Key == gfx.KeyEnter && event.Modifiers == primaryModifier() && ctrl.state.preferences.AISendKey == "primary-enter":
		ctrl.sendAIChatComposer()
		return gfx.EventResult{Handled: true, Repaint: true}
	case event.Key == gfx.KeyEscape && event.Modifiers == 0:
		ctrl.restoreAIChatFocus()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: ctrl.state.focusRequest}
	}
	return gfx.EventResult{}
}

func (ctrl aiController) sendAIChatComposer() {
	if ctrl.state.aiChat.editorialReview {
		ctrl.runAIEditorialReview()
		return
	}
	ctrl.sendAIChat(ctrl.state.aiChat.editor.CommittedString())
}

func (ctrl aiController) onAIChatScroll(event gfx.ScrollEvent) gfx.EventResult {
	panel := &ctrl.state.aiChat
	if !ctrl.aiChatVisible() || panel.messagesRect.Width <= 0 || !contains(panel.messagesRect, ui.Point{X: event.X, Y: event.Y}) {
		return gfx.EventResult{}
	}
	if preview := panel.context; preview != nil && preview.visible {
		preview.scroll = min(preview.maxScroll, max(0, preview.scroll+event.StepY(40)))
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	panel.scroll = min(panel.maxScroll, max(0, panel.scroll+event.StepY(30)))
	panel.autoFollow = panel.scroll >= panel.maxScroll-1
	return gfx.EventResult{Handled: true, Repaint: true}
}

type aiChatApplyMode uint8

const (
	aiChatApplyInsert aiChatApplyMode = iota
	aiChatApplyReplaceSelection
	aiChatApplyReplaceDocument
)

// unwrapOuterMarkdownFence strips a single outer ```markdown / ```md fence when
// the entire AI reply is wrapped in one (even if nested code fences like
// ```mermaid appear inside in balanced pairs).
func unwrapOuterMarkdownFence(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "```") {
		return raw
	}
	nl := strings.IndexByte(trimmed, '\n')
	if nl < 0 {
		return raw
	}
	firstLine := strings.TrimSuffix(trimmed[:nl], "\r")
	fenceLen := 0
	for fenceLen < len(firstLine) && firstLine[fenceLen] == '`' {
		fenceLen++
	}
	if fenceLen < 3 {
		return raw
	}
	info := strings.ToLower(strings.TrimSpace(firstLine[fenceLen:]))
	if info != "markdown" && info != "md" {
		return raw
	}
	rest := trimmed[nl+1:]
	lines := strings.Split(rest, "\n")
	if len(lines) == 0 {
		return raw
	}
	last := strings.TrimSpace(strings.TrimSuffix(lines[len(lines)-1], "\r"))
	if len(last) < fenceLen || strings.Trim(last, "`") != "" {
		return raw
	}
	bodyLines := lines[:len(lines)-1]
	inNested := false
	nestedLen := 0
	for _, line := range bodyLines {
		t := strings.TrimLeft(strings.TrimSuffix(line, "\r"), " \t")
		if !strings.HasPrefix(t, "```") {
			continue
		}
		n := 0
		for n < len(t) && t[n] == '`' {
			n++
		}
		tail := strings.TrimSpace(t[n:])
		if !inNested {
			if tail == "" && n >= fenceLen {
				// Outer fence closed before the last line (trailing prose follows).
				return raw
			}
			inNested = true
			nestedLen = n
		} else if tail == "" && n >= nestedLen {
			inNested = false
			nestedLen = 0
		}
	}
	if inNested {
		return raw
	}
	return strings.Join(bodyLines, "\n")
}

func aiMessageShowsFooterActions(message *aiChatMessage) bool {
	if message.role != "assistant" || message.streaming || message.text == "" || len(message.reviews) > 0 {
		return false
	}
	if !aiMessageIsSingleCodeOnly(message) {
		return true
	}
	return message.attachedDoc && unwrapOuterMarkdownFence(message.text) != message.text
}

func (ctrl aiController) enqueueAIChatReplyWithMode(value string, mode aiChatApplyMode, truncated bool) {
	if ctrl.state.aiChat.aiChatComposing() {
		return
	}
	target, committed, err := ctrl.prepareAITarget()
	if err != nil {
		ctrl.aiFeedback(err)
		return
	}
	proposed := value
	summary := ctrl.state.local("AI 助手回复", "AI assistant reply")
	proposalMode := editproposal.ModeReplace
	switch mode {
	case aiChatApplyReplaceDocument:
		target.start, target.end = 0, len(committed)
		proposed = unwrapOuterMarkdownFence(value)
		if strings.HasSuffix(committed, "\n") && proposed != "" && !strings.HasSuffix(proposed, "\n") {
			proposed += "\n"
		}
		summary = ctrl.state.local("AI 对比替换全文（支持逐段采纳/驳回）", "AI replace full document (review diff)")
		if truncated {
			summary += ctrl.state.local(" · 引用曾截断（单项 12KiB / 总预算 32KB），请核对全文", " · Reference truncated (12KiB per item / 32KB total); verify the whole document")
		}
	case aiChatApplyReplaceSelection:
		start, end, selected := ctrl.aiDocumentRange(committed, gfx.ID{})
		if !selected {
			return
		}
		target.start, target.end = start, end
	default:
		_, end, _ := ctrl.aiDocumentRange(committed, gfx.ID{})
		target.start, target.end = end, end
		proposalMode = editproposal.ModeInsertAfter
	}
	proposal, _, err := ctrl.newAIProposal(target, editproposal.SourceAI)
	if err == nil {
		proposal.Status, proposal.ProposedText = editproposal.StatusPending, proposed
		proposal.Summary = summary
		proposal.Mode = proposalMode
		err = ctrl.enqueueEditProposal(proposal, nil)
	}
	if err != nil {
		ctrl.aiFeedback(err)
	}
}

func (ctrl aiController) enqueueAIChatReply(value string, replace bool) {
	mode := aiChatApplyInsert
	if replace {
		mode = aiChatApplyReplaceSelection
	}
	ctrl.enqueueAIChatReplyWithMode(value, mode, false)
}

func (ctrl aiController) copyAIChatReply(value string) {
	if err := app.SetClipboardText(value); err != nil {
		ctrl.aiFeedback(err)
		return
	}
	ctrl.state.showToast("已复制回复", "Reply copied")
}

func (ctrl aiController) openAIChatSettings() {
	if !ctrl.state.aiChat.aiChatComposing() {
		ctrl.state.openSettingsSection(settingsAI)
		ctrl.state.focusRequest = aiChatInputID
	}
}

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

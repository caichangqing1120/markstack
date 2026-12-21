package main

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/aiclient"
	"markstack/internal/aicontext"
	"markstack/internal/editproposal"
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
	input             vivaapp.TextInput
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
			citations = append(citations, workspace.NoteSnippet{Path: filepath.Join(ctrl.state.session.Root, filepath.FromSlash(item.relative)), Relative: item.relative, Heading: item.heading, Snippet: aicontext.BoundedUTF8Slice(item.text, 360)})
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
	if !ctrl.startAIStream(stream, cancel, cfg, ctrl.state.mcp.runtime.ClientManager, nil, req, func(update aiStreamUpdate) {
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

func (ctrl aiController) aiChatTextInput() *vivaapp.TextInput {
	panel := &ctrl.state.aiChat
	if panel.input.OnEvent == nil {
		panel.input.OnEvent = ctrl.state.runtime.uiTextHandler(func(event vivaapp.TextEvent) (vivaapp.TextState, error) {
			editor := panel.editor
			if !ctrl.aiChatVisible() || !ctrl.state.ai.aiEnabled() {
				return vivaapp.TextStateOf(editor), nil
			}
			_, composing := editor.Composition()
			if event.Kind == vivaapp.TextCommandEvent && event.Command == vivaapp.TextInsertNewline {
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
			result := vivaapp.TextStateOf(panel.editor)
			result.Redraw = true
			return result, nil
		})
	}
	panel.input.State = vivaapp.TextStateOf(panel.editor)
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
	if err := vivaapp.SetClipboardText(value); err != nil {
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

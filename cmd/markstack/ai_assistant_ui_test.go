package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"

	"markstack/internal/aiclient"
	"markstack/internal/editproposal"
)

func TestAIAssistantQuickPrompt(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.preferences.HideFormatBar = false
	state.ai.config = aiclient.DefaultConfig()
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, formatAIID)
	if !state.settingsOpen || state.settings.section != settingsAI {
		t.Fatal("the formatting toolbar AI button did not open AI settings")
	}
	state.settingsOpen = false
	shortcut := gfx.KeyEvent{Text: "j", Modifiers: primaryModifier(), Target: sourceID}
	if !state.onShortcut(shortcut).Handled || state.settings.section != settingsAI || !state.settingsOpen {
		t.Fatal("disabled AI shortcut did not open AI settings")
	}
	state.settingsOpen = false
	state.ai.config.Provider = "openai"
	document := state.session.Current()
	document.Editor.Insert("a中文z")
	document.Editor.SetSelection(text.Range{Start: 1, End: 3})
	state.mode = editMode
	state.onShortcut(shortcut)
	if bar := state.aiCtrl().visibleAIBar(); bar == nil || bar.target.start != 1 || bar.target.end != 7 || state.focusRequest != aiInputID {
		t.Fatalf("wrong source prompt target: %+v", bar)
	}
	state.aiCtrl().closeAIBar()
	for _, mode := range []viewMode{renderedMode, readMode} {
		state.mode = mode
		state.aiCtrl().openAIQuickPrompt()
		if bar := state.aiCtrl().visibleAIBar(); bar == nil || bar.target.start != len(document.Text()) || bar.target.end != len(document.Text()) {
			t.Fatalf("mode %v did not target the document end: %+v", mode, bar)
		}
		state.aiCtrl().closeAIBar()
	}
}

func TestAIAssistantProposalProgressAndUnchangedLayout(t *testing.T) {
	state, driver, capture := aiAssistantLayoutDriver(t)
	document := state.session.Current()
	document.Replace("原文")
	document.Editor.SetSelection(text.Range{Start: 0, End: 2})
	allowAnswer := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(writer, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\""+strings.Repeat("中", 900)+"\\n核对原文\"}}]}\n\n")
		writer.(http.Flusher).Flush()
		select {
		case <-allowAnswer:
			io.WriteString(writer, "data: {\"choices\":[{\"delta\":{\"content\":\"原文\"}}]}\n\ndata: [DONE]\n\n")
		case <-request.Context().Done():
		}
	}))
	t.Cleanup(server.Close)
	t.Cleanup(state.shutdownBackground)
	configureAIAssistantTest(state, server.URL)
	state.aiCtrl().openAIQuickPrompt()
	pumpProposal(t, driver)
	capture("ai-quick-prompt")
	if err := driver.Type("keep it as is"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	pumpAIUntil(t, driver, func() bool {
		_, review := state.aiCtrl().currentProposal()
		return review != nil && strings.HasSuffix(review.reasoning, "核对原文")
	})
	proposal, review := state.aiCtrl().currentProposal()
	if proposal.Status != editproposal.StatusStreaming || review.stage != aiclient.StageThinking || len(review.reasoning) > 2000 || !hasText(driver, "核对原文") || !hasText(driver, "AI 生成中") {
		t.Fatal("streaming reasoning and state were not presented")
	}
	elapsedLabel := regexp.MustCompile(`\d+\.\d+s`)
	visibleElapsed := func() string {
		for _, label := range driver.Snapshot().Labels {
			if strings.Contains(label.Value, "正在思考") {
				return elapsedLabel.FindString(label.Value)
			}
		}
		return ""
	}
	initialElapsed := visibleElapsed()
	if initialElapsed == "" {
		t.Fatal("missing elapsed time on the review card")
	}
	pumpAIUntil(t, driver, func() bool { return visibleElapsed() != initialElapsed })
	capture("ai-proposal-thinking")
	done := state.ai.ticker.done
	close(allowAnswer)
	pumpAIUntil(t, driver, func() bool { return state.aiCtrl().proposalStatus(proposal.ID) == editproposal.StatusPending })
	capture("ai-proposal-unchanged")
	if !hasText(driver, "AI 未对原文作修改") || !hasText(driver, "返回结果与原文一致") || hasText(driver, "排队 0 条") {
		t.Fatal("unchanged review summary or queue visibility is wrong")
	}
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == review.buttonID(proposalReplace) || hit.ID == review.buttonID(proposalInsert) {
			t.Fatal("unchanged review exposed an editing action")
		}
	}
	select {
	case <-done:
	default:
		t.Fatal("completed proposal left the ticker running")
	}
}

func TestAIAssistantChatFlow(t *testing.T) {
	state, driver, capture := aiAssistantLayoutDriver(t)
	var requestCount atomic.Int32
	requests := make(chan []aiclient.ChatMessage, 3)
	allowText := make(chan struct{})
	peerCancelled := make(chan struct{})
	reply := strings.Repeat("中英 mixed text, wraps across the panel. ", 38)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var body struct{ Messages []aiclient.ChatMessage }
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		turn := requestCount.Add(1)
		requests <- body.Messages
		writer.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(writer, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"整理文档结构\"}}]}\n\n")
		writer.(http.Flusher).Flush()
		if turn == 1 {
			select {
			case <-allowText:
				fmt.Fprintf(writer, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\ndata: [DONE]\n\n", reply)
			case <-request.Context().Done():
			}
		} else {
			<-request.Context().Done()
			if turn == 2 {
				close(peerCancelled)
			}
		}
	}))
	t.Cleanup(server.Close)
	t.Cleanup(state.shutdownBackground)
	state.panes.Outline = true
	state.invalidator.Invalidate()
	pumpProposal(t, driver)
	clickID(t, driver, backlinksTabID)
	if !state.panels.backlinks.selected || state.aiChat.selected {
		t.Fatal("backlink tab is not exclusive")
	}
	if handled, err := driver.ShortcutChord(primaryModifier(), 'l'); err != nil || !handled || !state.aiChat.selected || state.panels.backlinks.selected {
		t.Fatalf("AI shortcut did not switch tabs: %v, %v", handled, err)
	}
	clickID(t, driver, aiChatConfigureID)
	if !state.settingsOpen || state.settings.section != settingsAI {
		t.Fatal("unconfigured chat did not link to AI settings")
	}
	state.dismissSettings()
	configureAIAssistantTest(state, server.URL)
	state.invalidator.Invalidate()
	pumpProposal(t, driver)
	clickID(t, driver, outlineTabID)
	if state.panels.backlinks.selected || state.aiChat.selected {
		t.Fatal("outline tab is not exclusive")
	}
	clickID(t, driver, aiChatTabID)
	pumpProposal(t, driver)
	if driver.Snapshot().Focused != aiChatInputID || !state.aiChat.includeDoc {
		t.Fatal("chat did not focus the composer or attach the document by default")
	}
	if _, width := state.panes.Widths(1050, state.aiChat.selected); width != 320 {
		t.Fatalf("default chat width = %v", width)
	}
	state.onPaneKey(gfx.KeyEvent{Target: outlineResizeID, Key: gfx.KeyLeft})
	if state.panes.ChatWidth != 336 || state.panes.OutlineWidth != 0 {
		t.Fatal("resizing AI changed the outline width")
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'l'); err != nil || state.panes.Outline {
		t.Fatalf("AI shortcut did not close the pane: %v", err)
	}
	clickID(t, driver, aiChatToggleID)
	document := state.session.Current()
	document.Replace("# 原文 only in first request")
	state.aiChat.editor.SetMarkedText("ni", text.Range{Start: 2, End: 2})
	if result := state.onKey(gfx.KeyEvent{Target: aiChatInputID, Key: gfx.KeyEnter}); result.Handled || len(state.aiChat.messages) != 0 || !state.aiChat.aiChatComposing() {
		t.Fatal("enter interrupted IME composition")
	}
	state.aiChat.editor.CancelComposition()
	if err := driver.Type("first question"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("extra line"); err != nil {
		t.Fatal(err)
	}
	if state.aiChat.editor.CommittedString() != "first question\nextra line" {
		t.Fatalf("multiline composer = %q", state.aiChat.editor.CommittedString())
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	pumpAIUntil(t, driver, func() bool { return len(state.aiChat.messages) == 2 && state.aiChat.messages[1].reasoning != "" })
	if !hasText(driver, "正在思考") || !hasText(driver, "整理文档结构") {
		t.Fatal("streaming chat stage and reasoning are missing")
	}
	first := <-requests
	if !strings.Contains(first[len(first)-1].Content, document.Text()) {
		t.Fatal("request omitted the current document")
	}
	close(allowText)
	pumpAIUntil(t, driver, func() bool { return state.aiChat.cancel == nil })
	if state.aiChat.messages[1].text != reply || state.aiChat.scroll <= 0 || state.aiChat.scroll != state.aiChat.maxScroll {
		t.Fatal("reply did not wrap and follow the bottom")
	}
	capture("ai-chat-reply")
	messagePane := state.aiChat.messagesRect
	if err := driver.Scroll(gfx.ScrollEvent{X: messagePane.X + 15, Y: messagePane.Y + 15, DeltaY: -120}); err != nil || state.aiChat.autoFollow {
		t.Fatalf("chat wheel did not scroll away from the end: %v", err)
	}
	state.aiChat.autoFollow = true
	state.invalidator.Invalidate()
	pumpProposal(t, driver)
	clickID(t, driver, aiChatReplyIDs.At(5))
	if driver.Clipboard() != reply {
		t.Fatal("copy failed to reproduce the reply")
	}
	before := document.Text()
	document.Editor.MoveTo(len([]rune(before)), false)
	clickID(t, driver, aiChatReplyIDs.At(3))
	pumpAIUntil(t, driver, func() bool {
		proposal, _ := state.aiCtrl().currentProposal()
		return proposal.Status == editproposal.StatusPending
	})
	proposal, review := state.aiCtrl().currentProposal()
	if proposal.Source != editproposal.SourceAI || document.Text() != before {
		t.Fatal("chat insert did not pass through review")
	}
	clickID(t, driver, review.buttonID(proposalInsert))
	if document.Text() != before+"\n"+reply {
		t.Fatal("review did not insert the reply")
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || document.Text() != before {
		t.Fatalf("reply did not undo in one step: %v", err)
	}
	clickID(t, driver, aiChatIncludeID)
	if !state.aiCtrl().sendAIChat("second question") {
		t.Fatal("could not start the second turn")
	}
	pumpAIUntil(t, driver, func() bool { return len(state.aiChat.messages) == 4 && state.aiChat.messages[3].reasoning != "" })
	second := <-requests
	if len(second) != 4 || second[1].Role != "user" || second[1].Content != "first question\nextra line" || second[2].Role != "assistant" || second[2].Content != reply || second[3].Content != "second question" {
		t.Fatal("second request lost history or attached the document after opting out")
	}
	clickID(t, driver, aiChatSendID)
	select {
	case <-peerCancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("stop did not cancel the in-flight request")
	}
	if state.aiChat.cancel != nil || state.ai.ticker.done != nil {
		t.Fatal("stopped chat retained a stream or timer")
	}
	if !state.aiCtrl().sendAIChat("third question") {
		t.Fatal("could not restart after stopping")
	}
	pumpProposal(t, driver)
	clickID(t, driver, aiChatClearID)
	if len(state.aiChat.messages) != 0 || state.ai.ticker.done != nil || state.aiChat.cancel != nil {
		t.Fatal("clear did not reset chat and stop the stream")
	}
}

func configureAIAssistantTest(state *model, endpoint string) {
	state.ai.config.Provider, state.ai.config.BaseURL, state.ai.config.Model = "openai", endpoint, "test-model"
	state.ai.config.ProviderName = "OpenAI"
}

func aiAssistantLayoutDriver(t *testing.T) (*model, *app.Driver, func(string)) {
	t.Helper()
	state := newModel()
	var canvas gfx.Canvas
	session, err := headless.Open(newConfig(state), &canvas, headless.Options{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(session.Close)
	if err := session.Resize(1050, 720); err != nil {
		t.Fatal(err)
	}
	return state, session.Driver(), func(name string) {
		t.Helper()
		pumpProposal(t, session.Driver())
		if err := session.Rest(); err != nil {
			t.Fatal(err)
		}
		for _, problem := range headless.CheckLayout(session.Snapshot()) {
			if problem.Kind == headless.LayoutOverlap || problem.Kind == headless.LayoutSpill {
				t.Fatalf("%s: %+v", name, problem)
			}
		}
		if directory := os.Getenv("MARKSTACK_AI_ASSISTANT_SHOTS"); directory != "" {
			if err := session.Screenshot(filepath.Join(directory, name+".png")); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestAIAssistantStreamTickerAndUnchangedReview(t *testing.T) {
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	stopFirst := state.aiCtrl().beginAIStream()
	stopSecond := state.aiCtrl().beginAIStream()
	done := state.ai.ticker.done
	stopFirst()
	select {
	case <-done:
		t.Fatal("ticker stopped with a stream still active")
	default:
	}
	stopSecond()
	select {
	case <-done:
	default:
		t.Fatal("ticker was not joined on the last stream")
	}
	state.aiCtrl().beginAIStream()
	done = state.ai.ticker.done
	state.shutdownBackground()
	select {
	case <-done:
	default:
		t.Fatal("shutdown did not join the ticker")
	}
	state.ai.config.Provider = "openai"
	proposal := editproposal.Proposal{ID: "same", Source: editproposal.SourceAI, OriginalText: "same", ProposedText: "same", Status: editproposal.StatusPending}
	state.ai.replay = map[string]aiRunParams{proposal.ID: {}}
	review := &proposalReview{}
	buttons := state.aiCtrl().editProposalButtons(proposal, review)
	if len(buttons) != 2 || buttons[0].action != proposalReject || buttons[1].action != proposalRegenerate {
		t.Fatalf("wrong unchanged review buttons: %v", buttons)
	}
	proposal.Status = editproposal.StatusStreaming
	if buttons = state.aiCtrl().editProposalButtons(proposal, review); len(buttons) != 1 || buttons[0].action != proposalStop {
		t.Fatalf("streaming review lost stop action: %v", buttons)
	}
	status := state.aiCtrl().aiStreamStatus(aiclient.StageGenerating, "OpenAI · test", "中文", time.Second)
	if !strings.Contains(status, "2") || !strings.Contains(status, "1.0s") || !strings.Contains(status, "OpenAI · test") {
		t.Fatalf("wrong streaming status: %q", status)
	}
}

func TestAIAssistantQuickPromptClipboardDoesNotMutateSelection(t *testing.T) {
	state, driver, check := aiAssistantLayoutDriver(t)
	t.Cleanup(state.shutdownBackground)
	configureAIAssistantTest(state, "http://127.0.0.1:1")
	const initial = "First paragraph.\n\nSecond paragraph."
	document := state.session.Current()
	document.Editor.Insert(initial)
	state.mode = renderedMode
	check("quick-prompt-clip-before")
	state.selection = renderedSelection{
		active: true, editable: true, documentID: document.ID, source: initial,
		start: 0, end: len(initial),
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'j'); err != nil {
		t.Fatal(err)
	}
	if state.aiCtrl().visibleAIBar() == nil || driver.Snapshot().Focused != aiInputID {
		t.Fatalf("quick prompt did not open with focus on aiInputID: bar=%v focus=%v", state.aiCtrl().visibleAIBar(), driver.Snapshot().Focused)
	}
	for _, key := range []rune{'c', 'x', 'v'} {
		if _, err := driver.ShortcutChord(primaryModifier(), key); err != nil {
			t.Fatal(err)
		}
		if document.Text() != initial {
			t.Fatalf("shortcut %c on aiInputID mutated document: %q", key, document.Text())
		}
	}
}

func TestAIAssistantNarrowToolbarNoOverlap(t *testing.T) {
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	state.preferences.HideFormatBar = false
	state.mode = renderedMode
	state.panes.Sidebar = true
	state.panes.SidebarWidth = 210
	var canvas gfx.Canvas
	session, err := headless.Open(newConfig(state), &canvas, headless.Options{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(session.Close)
	if err := session.Resize(740, 560); err != nil {
		t.Fatal(err)
	}
	if err := session.Rest(); err != nil {
		t.Fatal(err)
	}
	snap := session.Snapshot()
	var aiRect, undoRect gfx.Rect
	for _, hit := range snap.Hits {
		switch hit.ID {
		case formatAIID:
			aiRect = hit.Bounds
		case formatUndoID:
			undoRect = hit.Bounds
		}
	}
	if aiRect.Width <= 0 || undoRect.Width <= 0 {
		t.Fatalf("missing toolbar hits: ai=%+v undo=%+v", aiRect, undoRect)
	}
	if aiRect.Right() > undoRect.X {
		t.Fatalf("formatAIID overlaps formatUndoID at 740px: ai=%+v undo=%+v", aiRect, undoRect)
	}
}

func TestAIAssistantCoffeeMermaidVisualShot(t *testing.T) {
	state, driver, check := aiAssistantLayoutDriver(t)
	t.Cleanup(state.shutdownBackground)
	const sample = "# 咖啡点单时序图\n\n```mermaid\nsequenceDiagram\n    autonumber\n    actor 用户\n    participant 门店 as ☕ 咖啡小程序\n    participant 订单 as 订单服务\n    participant 库存 as 库存服务\n    participant 支付 as 支付平台\n    participant 吧台 as 咖啡师工作台\n    用户->>门店: 下单：冰拿铁 × 1\n    门店->>订单: 创建订单（幂等键）\n    activate 订单\n    订单->>库存: 预留咖啡豆、牛奶与杯子\n    alt 库存不足\n        库存-->>订单: 预留失败\n        订单-->>门店: 返回售罄提示\n        门店-->>用户: 换一杯试试?\n    else 库存充足\n        库存-->>订单: 预留成功（有效期 5 分钟）\n        订单->>支付: 创建支付单\n        支付-->>订单: 返回支付链接\n        订单-->>门店: 返回待支付订单\n        门店-->>用户: 请在 5 分钟内支付\n    end\n    deactivate 订单\n    opt 已创建待支付订单\n        用户->>支付: 确认支付\n        支付-->>订单: 异步通知支付结果\n        activate 订单\n        Note over 订单,支付: 校验签名、金额与订单号<br/>重复通知只处理一次\n        alt 支付成功且订单仍有效\n            订单->>库存: 将预留转为实际扣减\n            库存-->>订单: 扣减成功\n            订单->>订单: 更新订单为已支付\n            par 安排制作\n                订单-->>吧台: 推送制作任务（订单号去重）\n                吧台-->>用户: 开始制作，预计 3 分钟\n            end\n        end\n        deactivate 订单\n    end\n```\n"
	state.session.Current().Editor.Insert(sample)
	clickID(t, driver, renderedModeID)
	check("coffee-mermaid-rendered")
	if len(state.preview.blocks) < 2 || state.preview.blocks[1].vector.Width == 0 {
		t.Fatalf("coffee mermaid did not render as native vector: blocks=%d", len(state.preview.blocks))
	}
}

func TestAIAssistantSwitcherChangesProviderAndModel(t *testing.T) {
	srvA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"id": "alpha-fast"}, {"id": "alpha-pro"}},
			})
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srvA.Close)
	srvB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"id": "beta-mini"}, {"id": "beta-reason"}},
			})
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srvB.Close)

	state, driver, capture := aiAssistantLayoutDriver(t)
	t.Cleanup(state.shutdownBackground)
	aiDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	state.ai.store = &aiclient.Store{Path: filepath.Join(aiDir, "private", "ai.json"), Secrets: applicationSecretStore()}
	cfg := aiclient.DefaultConfig()
	cfg.Providers = []aiclient.AIProviderProfile{
		{ID: "p-alpha", Name: "Alpha API", Provider: "openai", BaseURL: srvA.URL, Model: "alpha-fast"},
		{ID: "p-beta", Name: "Beta API", Provider: "openai", BaseURL: srvB.URL, Model: "beta-mini"},
	}
	cfg = cfg.WithProfile(cfg.Providers[0])
	cfg.ActiveProviderID = "p-alpha"
	cfg = cfg.Normalize()
	if !state.aiCtrl().saveAIConfig(cfg) {
		t.Fatalf("failed to save multi-provider config: %s", state.message)
	}

	clickID(t, driver, aiChatToggleID)
	clickID(t, driver, aiChatSwitcherID)
	pumpAIUntil(t, driver, func() bool {
		return hasText(driver, "Beta API") && hasText(driver, "alpha-pro")
	})
	capture("ai-switcher-popover")

	clickID(t, driver, aiSwitcherProviderIDs.At(1))
	pumpAIUntil(t, driver, func() bool {
		return state.ai.config.ActiveProviderID == "p-beta" && hasText(driver, "beta-reason")
	})
	clickID(t, driver, aiSwitcherModelIDs.At(1))
	if state.ai.switcher.open || state.ai.config.Model != "beta-reason" || state.ai.config.Providers[1].Model != "beta-reason" {
		t.Fatalf("switcher did not persist selected model: open=%v model=%q profiles=%+v", state.ai.switcher.open, state.ai.config.Model, state.ai.config.Providers)
	}

	clickID(t, driver, aiChatToggleID)
	state.aiCtrl().openAIQuickPrompt()
	pumpProposal(t, driver)
	clickID(t, driver, aiBarSwitcherID)
	pumpAIUntil(t, driver, func() bool { return hasText(driver, "beta-mini") })
	clickID(t, driver, aiSwitcherModelIDs.At(0))
	if state.ai.switcher.open || state.ai.config.Model != "beta-mini" || driver.Snapshot().Focused != aiInputID {
		t.Fatalf("aiBar switcher failed to switch model cleanly: open=%v model=%q focus=%v", state.ai.switcher.open, state.ai.config.Model, driver.Snapshot().Focused)
	}
}

func TestAIAssistantSummonInFlowchartAndTable(t *testing.T) {
	state, driver, capture := aiAssistantLayoutDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.ai.config.Provider = "openai"
	state.ai.config.ProviderName = "Codex"
	const flowchartBody = `flowchart TD
    A["一个模糊的想法"] --> B

    subgraph S1["第一步：把问题问清楚"]
        B["为谁解决什么问题"] --> C["定义可衡量的成功标准"]
        C --> D["明确时间、资源与边界"]
    end

    D --> E

    subgraph S2["第二步：用最小成本验证"]
        E["找出最关键的假设"] --> F["制作最小可用原型"]
        F --> G["收集真实用户反馈"]
        G --> H{"关键假设成立？"}
        H -->|否| I["根据证据调整方案"]
        I --> E
    end

    H -->|是| J

    subgraph S3["第三步：把成果交付出去"]
        J["完善核心功能与异常处理"] --> K["检查质量与验收标准"]
        K --> L{"达到交付要求？"}
        L -->|否| J
        L -->|是| M["发布并观察实际效果"]
    end`
	const doc = "# 流程与表格\n\n```mermaid\n" + flowchartBody + "\n```\n\n| 字段 | 说明 |\n| --- | --- |\n| status | active |\n"
	state.session.Current().Replace(doc)
	clickID(t, driver, renderedModeID)
	capture("subgraph-flowchart-rendered")

	if len(state.preview.blocks) < 3 || state.preview.blocks[1].vector.Width == 0 {
		t.Fatalf("subgraph flowchart did not render visually: %+v", state.preview.blocks)
	}
	if !hasText(driver, "第一步：把问题问清楚") || hasText(driver, "不支持的 Mermaid 语法") {
		t.Fatal("rendered subgraph diagram missing title or fell back to source")
	}

	// Activate flowchart code block, verify Line 1 visible & AI button works.
	clickID(t, driver, renderedRows.At(1))
	pumpProposal(t, driver)
	if !state.codeBlock.active || !hasText(driver, "flowchart TD") {
		t.Fatalf("flowchart code block failed to activate with Line 1 visible: active=%v", state.codeBlock.active)
	}
	capture("subgraph-flowchart-active")

	if _, err := driver.ShortcutChord(primaryModifier(), 'j'); err != nil {
		t.Fatal(err)
	}
	bar := state.aiCtrl().visibleAIBar()
	if bar == nil || strings.TrimSpace(doc[bar.target.start:bar.target.end]) != "```mermaid\n"+flowchartBody+"\n```" {
		t.Fatalf("Cmd+J inside flowchart did not target the code block: %+v", bar)
	}
	state.aiCtrl().closeAIBar()

	quick := state.cmdReg().mustSpec(cmdIDAIQuickPrompt)
	want := state.preferences.Shortcuts.Hint(state.local(quick.zh, quick.en), quick.action)
	if hit, ok := findHitBounds(driver, codeAIButtons.At(1)); !ok || hit.Label != want {
		t.Errorf("code block action label = %q, want %q", hit.Label, want)
	}
	clickID(t, driver, codeAIButtons.At(1))
	if bar = state.aiCtrl().visibleAIBar(); bar == nil || !strings.HasPrefix(doc[bar.target.start:bar.target.end], "```mermaid") {
		t.Fatalf("header AI button inside code block failed to open prompt: %+v", bar)
	}
	state.aiCtrl().closeAIBar()

	// Select subtext inside codeInputID and verify selection target & right-click context menu.
	selPos := strings.Index(flowchartBody, "第一步")
	if selPos < 0 {
		t.Fatal("missing substring in flowchartBody")
	}
	runeStart := len([]rune(flowchartBody[:selPos]))
	runeEnd := runeStart + len([]rune("第一步"))
	state.codeBlock.input.SetSelection(text.Range{Start: runeStart, End: runeEnd})
	if err := driver.Key(gfx.KeyRight, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if s, e, ok := state.aiCtrl().aiSelectionRange(codeInputID); !ok || s >= e || !strings.HasPrefix(doc[s:e], "第一步") {
		t.Fatalf("codeInputID selection did not map to source: %d..%d ok=%v", s, e, ok)
	}

	// Activate table cell and verify Cmd+J & floating table AI button.
	state.codeBlock.input.SetSelection(text.Range{})
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	for range 16 {
		visible := false
		for _, hit := range driver.Snapshot().Hits {
			if hit.ID == renderedTableCells.At(2) {
				visible = true
				break
			}
		}
		if visible {
			break
		}
		if err := driver.Scroll(gfx.ScrollEvent{X: state.previewRect.X + state.previewRect.Width - 12, Y: state.previewRect.Y + 80, DeltaY: 260, Precise: true}); err != nil {
			t.Fatal(err)
		}
	}
	clickID(t, driver, renderedTableCells.At(2))
	if !state.table.active {
		t.Fatal("table cell did not activate")
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'j'); err != nil {
		t.Fatal(err)
	}
	bar = state.aiCtrl().visibleAIBar()
	if bar == nil || !strings.Contains(doc[bar.target.start:bar.target.end], "| status | active |") {
		t.Fatalf("Cmd+J inside table did not target the table: %+v", bar)
	}
	capture("table-ai-quick-prompt")
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}

	clickID(t, driver, tableAIActionID)
	if bar = state.aiCtrl().visibleAIBar(); bar == nil || !strings.Contains(doc[bar.target.start:bar.target.end], "| status | active |") {
		t.Fatalf("tableAIActionID failed to open prompt for table: %+v", bar)
	}
	state.aiCtrl().closeAIBar()

	// Verify right-click context menu inside table without selection exposes AI Assistant.
	menu := renderedContextMenu{open: true, target: tableInputID, documentID: state.session.Current().ID, source: state.session.Current().Text(), owner: state.table.input, value: state.table.input.String(), blockStart: state.table.cell.Start, blockEnd: state.table.cell.End, tableRow: state.table.row, tableColumn: state.table.column}
	if !state.renderedContextCanAI(menu) {
		t.Fatal("renderedContextCanAI returned false for table without selection")
	}
}

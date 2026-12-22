package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/internal/aiclient"
	"markstack/internal/aicontext"
)

func TestAIChatContextRefreshesUnsavedTabsAndBudgetsVisibleItems(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	first := state.session.Current()
	first.Replace(strings.Repeat("已提交中文🙂", 5000))
	first.Editor.SetMarkedText("not committed", text.Range{})
	second := state.session.NewDocument()
	second.Replace("unsaved tab body")
	state.aiChat.includeDoc = false
	state.aiChat.vaultRefs = []aicontext.VaultCapsule{{DocumentID: first.ID, Label: "first"}, {DocumentID: second.ID, Label: "second"}, {DocumentID: first.ID, Label: "duplicate"}}
	before := first.Editor.CommittedString()
	state.aiCtrl().prepareAIChatContext("question")
	if context := state.aiChat.context; context == nil || context.loading || len(context.items) != 2 || !context.items[0].truncated || strings.Contains(context.items[0].text, "not committed") {
		t.Fatalf("bad visible context snapshot: %+v", context)
	}
	if first.Editor.CommittedString() != before || !first.Composing() {
		t.Fatal("preparing context committed IME or changed the source")
	}
	second.Editor.Insert(" changed")
	if _, ready := state.aiCtrl().chatContextForSend("question"); ready {
		t.Fatal("changed unsaved tab was sent before its visible context refreshed")
	}
	state.panes.Outline, state.aiChat.selected = true, true
	state.ai.config.Provider = "openai"
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	items, ready := state.aiCtrl().chatContextForSend("question")
	if !ready || len(items) != 2 || items[1].text != "unsaved tab body changed" {
		t.Fatalf("refreshed context was not the displayed snapshot: ready=%v %+v", ready, items)
	}
	bytes := 0
	for _, item := range items {
		bytes += len(item.text)
	}
	if bytes > aiChatContextBytes || len(items[0].text) > aiChatContextItemBytes {
		t.Fatal("visible attachment bytes exceeded the shared budget")
	}
}

func TestAIChatContextVisibleItemsMatchProviderRequest(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	requests := make(chan []aiclient.ChatMessage, 1)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var body struct{ Messages []aiclient.ChatMessage }
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		requests <- body.Messages
		writer.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(writer, "data: {\"choices\":[{\"delta\":{\"content\":\"ack\"}}]}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)
	configureAIAssistantTest(state, server.URL)
	first := state.session.Current()
	first.Replace(strings.Repeat("中文 reference body. ", 2000))
	second := state.session.NewDocument()
	second.Replace("EXCLUDED-REFERENCE-MUST-NOT-LEAVE")
	state.panes.Outline, state.aiChat.selected, state.aiChat.includeDoc = true, true, false
	state.aiChat.vaultRefs = []aicontext.VaultCapsule{{DocumentID: first.ID}, {DocumentID: second.ID}}
	if state.aiCtrl().sendAIChat("question") {
		t.Fatal("provider called before reference review")
	}
	if state.aiChat.editor.CommittedString() != "question" {
		t.Fatal("reference preparation lost the starter prompt before the real Send action")
	}
	select {
	case <-requests:
		t.Fatal("reference preparation called the provider")
	default:
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	preview := state.aiChat.context
	preview.items[1].excluded = true
	state.aiCtrl().budgetAIChatContext(preview)
	expected := preview.items[0].text
	state.aiCtrl().sendAIChatComposer()
	if len(state.aiChat.messages) != 2 {
		t.Fatal("reviewed context did not send")
	}
	pumpAIUntil(t, driver, func() bool { return state.aiChat.cancel == nil })
	messages := <-requests
	prompt := messages[len(messages)-1].Content
	if !strings.Contains(prompt, expected) || strings.Contains(prompt, second.Text()) || !strings.Contains(prompt, "[... omitted ...]") {
		t.Fatal("provider references differ from the visible, budgeted, selected items")
	}
}

func TestAIChatContextEditorialReviewUsesVisibleReferencesAndKeepsComposer(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "reference.md"), []byte("EXCLUDED-EDITORIAL-REFERENCE"), 0600); err != nil {
		t.Fatal(err)
	}
	state.session.Root = root
	state.session.Current().Replace("A sentence to review.")
	state.aiChat.editor = text.NewEditor("Keep my separate chat draft")
	state.aiChat.disableRecall = true
	state.aiChat.vaultRefs = []aicontext.VaultCapsule{{Relative: "reference.md", Label: "reference"}}
	requests := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		requests <- string(body)
		writeMockSSEContent(writer, `[{"quote":"A sentence","category":"精炼表达","comment":"Clearer","replacement":"A concise sentence"}]`)
	}))
	t.Cleanup(server.Close)
	configureAIAssistantTest(state, server.URL)
	state.aiCtrl().runAIEditorialReview()
	select {
	case <-requests:
		t.Fatal("editorial review bypassed the visible reference preparation")
	default:
	}
	pumpAIUntil(t, driver, func() bool {
		return state.aiChat.context != nil && !state.aiChat.context.loading && state.aiChat.context.presented
	})
	preview := state.aiChat.context
	for index := range preview.items {
		if preview.items[index].kind == "file" {
			preview.items[index].excluded = true
		}
	}
	state.aiCtrl().budgetAIChatContext(preview)
	state.aiCtrl().sendAIChatComposer()
	pumpAIUntil(t, driver, func() bool { return state.aiChat.cancel == nil && len(state.aiChat.messages) == 2 })
	body := <-requests
	if strings.Contains(body, "EXCLUDED-EDITORIAL-REFERENCE") || !strings.Contains(body, "A sentence to review.") || state.aiChat.editor.CommittedString() != "Keep my separate chat draft" || len(state.aiChat.messages[1].reviews) != 1 {
		t.Fatal("editorial review sent hidden content, lost its JSON behavior, or changed the chat draft")
	}
}

func TestAIChatIMEAndSendKeyPreference(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	requests := make(chan struct{}, 2)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests <- struct{}{}
		writer.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(writer, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)
	configureAIAssistantTest(state, server.URL)
	state.panes.Outline, state.aiChat.selected, state.aiChat.includeDoc = true, true, false
	state.preferences.AISendKey = "primary-enter"
	state.aiChat.editor = text.NewEditor("line")
	state.aiChat.editor.MoveTo(4, false)
	ctrl := state.aiCtrl()
	ctrl.onAIChatKey(gfx.KeyEvent{Key: gfx.KeyEnter})
	if state.aiChat.editor.CommittedString() != "line\n" {
		t.Fatal("plain Enter did not insert a newline")
	}
	if _, err := ctrl.aiChatTextInput().OnEvent(app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextInsertNewline}); err != nil {
		t.Fatal(err)
	}
	if state.aiChat.editor.CommittedString() != "line\n\n" {
		t.Fatal("native Enter ignored the send-key preference")
	}
	state.aiChat.editor.SetMarkedText("候选", text.Range{Start: 2, End: 2})
	if ctrl.onAIChatKey(gfx.KeyEvent{Key: gfx.KeyEnter, Modifiers: primaryModifier()}).Handled {
		t.Fatal("candidate Enter was intercepted")
	}
	select {
	case <-requests:
		t.Fatal("IME or plain Enter sent a request")
	default:
	}
	state.aiChat.editor.CancelComposition()
	ctrl.onAIChatKey(gfx.KeyEvent{Key: gfx.KeyEnter, Modifiers: primaryModifier()})
	pumpAIUntil(t, driver, func() bool { return state.aiChat.cancel == nil && len(state.aiChat.messages) == 2 })
	select {
	case <-requests:
	default:
		t.Fatal("primary Enter did not send")
	}
}

func TestAIChatContextRejectsWorkspaceEscapeAndAllowsRemovingAnItem(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.md")
	if err := os.WriteFile(outside, []byte("must not be sent"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape.md")); err != nil {
		t.Fatal(err)
	}
	state.session.Root = root
	state.panes.Outline, state.aiChat.selected = true, true
	state.ai.config.Provider = "openai"
	state.aiChat.includeDoc, state.aiChat.disableRecall = false, true
	state.aiChat.vaultRefs = []aicontext.VaultCapsule{{Path: outside, Relative: "escape.md", Label: "escape"}}
	state.aiCtrl().prepareAIChatContext("question")
	pumpAIUntil(t, driver, func() bool { return state.aiChat.context != nil && !state.aiChat.context.loading })
	context := state.aiChat.context
	if len(context.items) != 1 || context.items[0].errText == "" || strings.Contains(context.items[0].text, "must not be sent") {
		t.Fatalf("escaped file did not fail visibly: %+v", context.items)
	}
	if _, ready := state.aiCtrl().chatContextForSend("question"); ready {
		t.Fatal("an unavailable selected attachment was silently omitted")
	}
	context.items[0].excluded = true
	state.aiCtrl().budgetAIChatContext(context)
	if items, ready := state.aiCtrl().chatContextForSend("question"); !ready || len(items) != 0 {
		t.Fatalf("explicitly removed attachment still blocked sending: %+v %v", items, ready)
	}
	context.loadError = "Reference preparation timed out"
	state.aiCtrl().budgetAIChatContext(context)
	if _, ready := state.aiCtrl().chatContextForSend("question"); ready {
		t.Fatal("removing a different item cleared a preparation failure and silently omitted unresolved references")
	}
}

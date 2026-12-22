package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/vivaui/viva/gfx"

	"markstack/internal/aiclient"
	"markstack/internal/aicontext"
)

func TestAIGhostFIMOverlapAndNaturalSentence(t *testing.T) {
	for _, test := range []struct{ prefix, suffix, generated, want string }{
		{"Before text", "\nAfter text", "Before text continues. After text", " continues."},
		{"中文开头", "下一段保留", "中文开头新的句子。下一段保留", "新的句子。"},
		{"Hello", "", "love this", "love this"},
		{"copycat", "", "catalog", "catalog"},
	} {
		if got := aicontext.TrimGhostOverlap(test.prefix, test.suffix, test.generated); got != test.want {
			t.Errorf("trim overlap=%q want%q", got, test.want)
		}
	}
	for _, test := range []struct{ input, chunk, rest string }{
		{"这是第一句。下一句。", "这是第一句。", "下一句。"},
		{"He said, “Done!” Next.", "He said, “Done!”", " Next."},
		{"Value 3.14 is exact. Next.", "Value 3.14 is exact.", " Next."},
		{"Use e.g. a table. Next.", "Use e.g. a table.", " Next."},
	} {
		chunk, rest := aicontext.NextGhostSentence(test.input)
		if chunk != test.chunk || rest != test.rest {
			t.Errorf("sentence=(%q,%q) want(%q,%q)", chunk, rest, test.chunk, test.rest)
		}
	}
}

func TestAIGhostSentenceAcceptanceRejectsChangedBaseline(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.preferences.Labs.GhostText = true
	state.ai.config.Provider = "openai"
	state.mode = editMode
	document := state.session.Current()
	document.Replace("Prefix\nSuffix")
	document.Editor.MoveTo(len("Prefix"), false)
	ghost := &state.ai.ghost
	ghost.docID, ghost.generation, ghost.caretByte = document.ID, state.documentGeneration(document), len("Prefix")
	ghost.source, ghost.suggestion, ghost.active = document.Editor.CommittedString(), " first sentence. Next sentence.", true
	if !state.aiCtrl().onAIGhostKey(gfx.KeyEvent{Target: sourceID, Key: gfx.KeyRight, Modifiers: gfx.ModifierAlt | gfx.ModifierShift}).Handled {
		t.Fatal("sentence shortcut did not accept")
	}
	if document.Text() != "Prefix first sentence.\nSuffix" || ghost.suggestion != " Next sentence." || !state.aiCtrl().ghostSuggestionValid() {
		t.Fatalf("sentence acceptance=%q remaining=%q", document.Text(), ghost.suggestion)
	}
	// Change bytes elsewhere while restoring the same caret. Generation and
	// caret equality alone cannot authorize the old suggestion.
	caret := document.Editor.Caret()
	document.Editor.MoveTo(document.Editor.RuneCount(), false)
	document.Editor.Insert("changed")
	document.Editor.MoveTo(caret, false)
	if state.aiCtrl().ghostSuggestionValid() || state.aiCtrl().acceptAIGhost(false) {
		t.Fatal("changed source accepted a stale FIM completion")
	}
	sequence := ghost.seq
	state.aiCtrl().clearAIGhost()
	if ghost.seq <= sequence || ghost.source != "" {
		t.Fatal("cancel did not invalidate queued ghost results")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(document.Text(), "Suffixchanged") {
		t.Fatal("ghost cancellation changed document text")
	}
}

func TestH71AIGhostMidParagraphManualAndLabsGating(t *testing.T) {
	keyboardAuditEnvironment(t)
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)

	var reqCount atomic.Int32
	prompts := make(chan string, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqCount.Add(1)
		var payload struct{ Messages []aiclient.ChatMessage }
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
			return
		}
		if len(payload.Messages) > 0 {
			prompts <- payload.Messages[len(payload.Messages)-1].Content
		}
		writeMockSSEContent(w, "amazing ")
	}))
	t.Cleanup(server.Close)
	configureAIAssistantTest(state, server.URL)

	doc := state.session.Current()
	const src = "Hello world\nSecond line"
	doc.Replace(src)
	state.mode = editMode
	doc.Editor.MoveTo(len("Hello "), false) // mid-paragraph

	// 1. Default LabsFlags{} (GhostText OFF): zero requests, zero debounce timers at mid-paragraph and EOL.
	state.preferences.Labs.GhostText = false
	state.preferences.AIGhostText = false
	state.aiCtrl().onEditorTypingForGhost()
	if state.ai.ghost.debounce != nil || state.ai.ghost.cancel != nil {
		t.Fatal("ghost timer/request started while Labs.GhostText is off")
	}
	for _, ev := range []gfx.KeyEvent{
		{Target: sourceID, Text: "\\", Modifiers: gfx.ModifierAlt},
		{Target: sourceID, Key: gfx.KeySpace, Modifiers: gfx.ModifierAlt},
	} {
		if res := state.aiCtrl().onAIGhostKey(ev); res.Handled {
			t.Fatalf("manual ghost key %+v handled while Labs.GhostText is off", ev)
		}
	}
	if state.aiCtrl().requestAIGhostCompletionWithMode(true) || reqCount.Load() != 0 {
		t.Fatalf("manual ghost request executed while Labs.GhostText is off: count=%d", reqCount.Load())
	}

	// 2. Labs.GhostText ON in editMode at mid-paragraph:
	//    - typing pause does NOT trigger mid-paragraph (non-intrusive)
	//    - Alt+\ / Alt+Space triggers FIM with prefix+suffix and Tab inserts losslessly via Document.EditRange
	state.preferences.Labs.GhostText = true
	state.aiCtrl().onEditorTypingForGhost()
	if state.ai.ghost.debounce != nil {
		t.Fatal("typing pause unexpectedly scheduled ghost debounce mid-paragraph")
	}
	if _, ok := state.aiCtrl().currentGhostCaretByte(false); ok {
		t.Fatal("auto caret check should reject mid-paragraph position")
	}
	if off, ok := state.aiCtrl().currentGhostCaretByte(true); !ok || off != len("Hello ") {
		t.Fatalf("manual caret check=(%d,%v), want (%d,true)", off, ok, len("Hello "))
	}

	res := state.aiCtrl().onAIGhostKey(gfx.KeyEvent{Target: sourceID, Text: "\\", Modifiers: gfx.ModifierAlt})
	if !res.Handled {
		t.Fatal("Alt+\\ manual ghost trigger not handled at mid-paragraph")
	}
	pumpAIUntil(t, driver, func() bool { return state.ai.ghost.active })
	prompt := <-prompts
	if !strings.Contains(prompt, "Prefix:\nHello ") || !strings.Contains(prompt, "Suffix:\nworld\nSecond line") {
		t.Fatalf("FIM prompt missing expected mid-paragraph prefix/suffix: %q", prompt)
	}
	if !state.aiCtrl().ghostSuggestionValid() {
		t.Fatal("mid-paragraph manual ghost suggestion should be valid before Tab")
	}
	if !state.aiCtrl().onAIGhostKey(gfx.KeyEvent{Target: sourceID, Key: gfx.KeyTab}).Handled {
		t.Fatal("Tab did not accept mid-paragraph manual ghost suggestion")
	}
	if got := doc.Text(); got != "Hello amazing world\nSecond line" {
		t.Fatalf("mid-paragraph ghost insertion = %q, want %q", got, "Hello amazing world\nSecond line")
	}
	if !doc.Editor.Undo() || doc.Text() != src {
		t.Fatalf("single Undo did not restore original source: %q", doc.Text())
	}

	// 3. Labs.GhostText ON in renderedMode at mid-paragraph: maps via VisibleToSource and preserves Markdown syntax.
	const richSrc = "Hello **bold** world"
	doc.Replace(richSrc)
	state.mode = renderedMode
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	state.activateRendered(0)
	if !state.rich.active || state.rich.input == nil {
		t.Fatal("failed to activate rendered paragraph editor")
	}
	// Visible text is "Hello bold world"; place caret right after "Hello bold " (11 runes).
	state.rich.input.MoveTo(len("Hello bold "), false)
	if _, ok := state.aiCtrl().currentGhostCaretByte(false); ok {
		t.Fatal("auto caret check should reject mid-paragraph position in renderedMode")
	}
	wantRichSourceOff := len("Hello **bold** ")
	if off, ok := state.aiCtrl().currentGhostCaretByte(true); !ok || off != wantRichSourceOff {
		t.Fatalf("renderedMode manual caret byte=(%d,%v) want (%d,true)", off, ok, wantRichSourceOff)
	}
	if !state.aiCtrl().onAIGhostKey(gfx.KeyEvent{Target: richInputID, Key: gfx.KeySpace, Modifiers: gfx.ModifierAlt}).Handled {
		t.Fatal("Alt+Space manual ghost trigger not handled in renderedMode mid-paragraph")
	}
	pumpAIUntil(t, driver, func() bool { return state.ai.ghost.active })
	richPrompt := <-prompts
	if !strings.Contains(richPrompt, "Prefix:\nHello **bold** ") || !strings.Contains(richPrompt, "Suffix:\nworld") {
		t.Fatalf("renderedMode FIM prompt did not map through VisibleToSource: %q", richPrompt)
	}
	if !state.aiCtrl().onAIGhostKey(gfx.KeyEvent{Target: richInputID, Key: gfx.KeyTab}).Handled {
		t.Fatal("Tab did not accept renderedMode mid-paragraph ghost suggestion")
	}
	if got := doc.Text(); got != "Hello **bold** amazing world" {
		t.Fatalf("renderedMode mid-paragraph insertion = %q, want %q", got, "Hello **bold** amazing world")
	}
}

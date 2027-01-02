package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func TestAIChatMarkdownUsesNativeLayoutWithoutEditingDocument(t *testing.T) {
	state, driver, canvas, engine := fontSlotDriver(t, "\ufeff# Original\r\n\r\nUnchanged.\r\n")
	state.panes.Outline, state.aiChat.selected = true, true
	state.ai.config.Provider = "openai"
	state.aiChat.messages = []aiChatMessage{{role: "assistant", text: "# Heading\n\n- **Bold** and [link](https://example.com)\n- 中文\n\n| A | B |\n|---|---|\n| one | two |\n\n![alt](https://example.com/private.png)\n\n中英文混排需要根据所选字体重新换行。 Mixed text long enough to wrap across lines.\n\n<script>never execute</script>"}}
	document := state.session.Current()
	before, dirty, selection := document.Text(), document.Dirty(), document.Editor.Selection()
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	message := &state.aiChat.messages[0]
	if len(message.prose) == 0 || !strings.Contains(message.prose[0].view.PlainText(), "Bold and link") || strings.Contains(message.prose[0].view.PlainText(), "**Bold**") {
		t.Fatal("assistant prose did not use native Markdown layout")
	}
	if strings.Contains(message.prose[0].view.PlainText(), "never execute") {
		t.Fatal("assistant reply exposed hidden script content")
	}
	firstHeight := message.prose[0].view.Height()
	engine.uiFactor, engine.generation = 2, engine.generation+1
	measureAIChatBodyHeight(canvas, message, message.wrapWidth, 12, 18)
	if message.prose[0].view.Height() <= firstHeight {
		t.Fatal("Markdown chat kept stale font-generation geometry")
	}
	if document.Text() != before || document.Dirty() != dirty || document.Editor.Selection() != selection {
		t.Fatal("chat layout changed the active document")
	}
}

func TestAIChatMarkdownSelectionCopiesOnlyChatText(t *testing.T) {
	state, driver, _, _ := fontSlotDriver(t, "untouched")
	state.panes.Outline, state.aiChat.selected = true, true
	state.ai.config.Provider = "openai"
	state.aiChat.messages = []aiChatMessage{{role: "assistant", text: "**Selected** chat text"}}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	id := aiChatTextIDs.At(0)
	var bounds ui.Rect
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == id {
			bounds = hit.Bounds
		}
	}
	if bounds.Width == 0 {
		t.Fatal("chat prose has no selectable hit")
	}
	state.aiCtrl().onAIChatTextPointer(gfx.PointerEvent{Kind: gfx.PointerDown, Button: gfx.PointerButtonPrimary, Target: id, X: bounds.X + 1, Y: bounds.Y + 2})
	if result := state.aiCtrl().onAIChatTextKey(gfx.KeyEvent{Target: id, Text: "a", Modifiers: primaryModifier()}); !result.Handled {
		t.Fatal("chat Select All did not stay in the chat")
	}
	if result := state.aiCtrl().onAIChatTextKey(gfx.KeyEvent{Target: id, Text: "c", Modifiers: primaryModifier()}); !result.Handled || driver.Clipboard() != "Selected chat text" {
		t.Fatalf("chat copy = %q, handled=%v", driver.Clipboard(), result.Handled)
	}
	if state.session.Current().Text() != "untouched" {
		t.Fatal("chat selection/copy modified the document")
	}
}

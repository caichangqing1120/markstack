package main

import (
	"testing"

	"markstack/internal/aiclient"
)

func TestAIChatBlocksAndReasoningMeasure(t *testing.T) {
	state, driver := testDriver(t)
	_ = driver
	if state.aiChat.includeSelection {
		t.Fatal("includeSelection should default to false")
	}
	msg := aiChatMessage{
		role:          "assistant",
		providerLabel: "TestAI",
		reasoning:     "First analyze imports, then write idiomatic Go.",
		text:          "Here is a snippet:\n\n```go\nfunc hello() {}\n```\n",
	}
	state.ensureAIChatMessageBlocks(&msg)
	if !aiMessageHasCodeBlocks(&msg) {
		t.Fatal("expected parsed code block")
	}
	if len(msg.blocks) != 2 || msg.blocks[1].Kind != aiclient.BlockCode || msg.blocks[1].Language != "go" {
		t.Fatalf("unexpected blocks: %+v", msg.blocks)
	}
	if aiReasonExpanded(&msg) {
		t.Fatal("finished message reasoning should start collapsed")
	}
	msg.reasoningExpanded = true
	if !aiReasonExpanded(&msg) {
		t.Fatal("expanded reasoning should report true")
	}
}

package main

import (
	"strings"
	"testing"

	"markstack/internal/aicontext"
	"markstack/internal/editproposal"
)

func TestUnwrapOuterMarkdownFence(t *testing.T) {
	simple := "```markdown\n# Title\n\nBody text\n```"
	if got := aicontext.UnwrapMarkdownFence(simple); got != "# Title\n\nBody text" {
		t.Fatalf("simple unwrap = %q", got)
	}
	nestedFour := "````markdown\n# Title\n\n```mermaid\nflowchart TD\n  A-->B\n```\n````"
	wantNested := "# Title\n\n```mermaid\nflowchart TD\n  A-->B\n```"
	if got := aicontext.UnwrapMarkdownFence(nestedFour); got != wantNested {
		t.Fatalf("nested 4-tick unwrap = %q, want %q", got, wantNested)
	}
	nestedThree := "```md\n# Title\n\n```mermaid\nsequenceDiagram\n  A->>B: ok\n```\n```"
	wantThree := "# Title\n\n```mermaid\nsequenceDiagram\n  A->>B: ok\n```"
	if got := aicontext.UnwrapMarkdownFence(nestedThree); got != wantThree {
		t.Fatalf("nested 3-tick unwrap = %q, want %q", got, wantThree)
	}
	withTrailingProse := "```markdown\n# Title\n```\n\n以上是修改说明。"
	if got := aicontext.UnwrapMarkdownFence(withTrailingProse); got != withTrailingProse {
		t.Fatalf("should not unwrap reply with trailing prose: %q", got)
	}
	mermaidOnly := "```mermaid\nmindmap\n  root((Topic))\n```"
	if got := aicontext.UnwrapMarkdownFence(mermaidOnly); got != mermaidOnly {
		t.Fatalf("should not unwrap non-markdown fence: %q", got)
	}
}

func TestAIChatDiffReplaceFullDocumentAndGraphGating(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.ai.config.Provider = "openai"
	state.ai.config.APIKey = "test-key"
	state.ai.config.Model = "mock"

	doc := state.session.Current()
	original := "# 原标题\n\n原始第一段内容。\n"
	doc.Replace(original)
	state.panes.Outline = true
	state.aiChat.selected = true
	state.aiChat.includeDoc = true
	state.invalidator.Invalidate()
	_ = driver.Pump()

	hasPaletteTitle := func(needle string) bool {
		for _, cmd := range state.paletteCtrl().commands() {
			if strings.Contains(cmd.zh, needle) || strings.Contains(cmd.en, needle) {
				return true
			}
		}
		return false
	}
	// Empty state shows Mermaid mindmap starter, hides Knowledge Graph starter while labGraph is OFF.
	if !hasText(driver, "生成 Mermaid 思维导图") {
		t.Fatal("expected Mermaid mindmap starter in AI chat panel")
	}
	if hasText(driver, "知识图谱") {
		t.Fatal("Knowledge Graph starter leaked into AI chat while Labs.Graph is false")
	}
	if hasPaletteTitle("提取双链与标签") {
		t.Fatal("Knowledge Graph AI command leaked into palette while Labs.Graph is false")
	}

	// Enabling Labs.Graph exposes both AI chat starter and Command Palette AI action.
	state.preferences.Labs.Graph = true
	state.invalidator.Invalidate()
	_ = driver.Pump()
	if !hasText(driver, "提取 [[双链]] 与 #标签") {
		t.Fatal("expected Knowledge Graph starter when Labs.Graph is enabled")
	}
	if !hasPaletteTitle("提取双链与标签") {
		t.Fatal("expected Knowledge Graph AI command in palette when Labs.Graph is enabled")
	}

	// Simulate an assistant full-document polish reply when the document was attached.
	polished := "# 润色后标题\n\n更清晰的第一段内容。\n"
	state.aiChat.messages = []aiChatMessage{
		{role: "user", text: "帮我润色全文"},
		{
			role:                 "assistant",
			text:                 "```markdown\n" + polished + "```",
			attachedDoc:          true,
			attachedDocID:        doc.ID,
			attachedDocTruncated: true,
		},
	}
	state.aiChat.autoFollow = true
	state.invalidator.Invalidate()
	_ = driver.Pump()

	if !m3HasHit(driver, aiChatReplaceDocIDs.At(1)) {
		t.Fatal("expected primary '对比替换' button for assistant reply attached to current document")
	}
	clickID(t, driver, aiChatReplaceDocIDs.At(1))
	_ = driver.Pump()

	proposal, review := state.aiCtrl().currentProposal()
	if proposal.Status != editproposal.StatusPending || proposal.Mode != editproposal.ModeReplace {
		t.Fatalf("expected pending ModeReplace proposal, got %+v", proposal)
	}
	if proposal.Start != 0 || proposal.End != len(original) || proposal.OriginalText != original {
		t.Fatalf("expected full-document target range 0..%d, got %d..%d", len(original), proposal.Start, proposal.End)
	}
	if proposal.ProposedText != polished {
		t.Fatalf("expected unwrapped markdown fence %q, got %q", polished, proposal.ProposedText)
	}
	if !strings.Contains(proposal.Summary, "32KB") {
		t.Fatalf("expected truncation warning in summary, got %q", proposal.Summary)
	}

	// Applying the review replaces the document cleanly without duplicating original content.
	clickID(t, driver, review.buttonID(proposalReplace))
	if got := doc.Text(); got != polished {
		t.Fatalf("document after diff replace = %q, want %q (must not duplicate)", got, polished)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || doc.Text() != original {
		t.Fatalf("single undo did not restore original document: %q (err=%v)", doc.Text(), err)
	}

	// Switching to a different tab hides '对比替换' so user cannot accidentally overwrite another file.
	other := state.session.NewDocument()
	other.Replace("# 另一篇文档\n")
	state.invalidator.Invalidate()
	_ = driver.Pump()
	if m3HasHit(driver, aiChatReplaceDocIDs.At(1)) {
		t.Fatal("diff replace button should be hidden when viewing a different document than attached")
	}
}

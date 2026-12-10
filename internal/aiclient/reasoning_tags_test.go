package aiclient

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestThinkTagsSplitAcrossChunksKeepMarkdownLiteral(t *testing.T) {
	for _, tc := range []struct {
		name            string
		chunks          []string
		text, reasoning string
	}{
		{"leading-think", []string{" \n<thi", "nk>先", "核对</th", "ink>正文"}, "正文", "先核对"},
		{"leading-thinking", []string{"<thinking", ">确认</think", "ing>结果"}, "结果", "确认"},
		{"normal-prose", []string{"请解释 ", "<think>", " 标签"}, "请解释 <think> 标签", ""},
		{"fenced-code", []string{"```xml\n<thi", "nk>literal</think>\n```"}, "```xml\n<think>literal</think>\n```", ""},
		{"inline-code", []string{"`<think>", "literal</think>`"}, "`<think>literal</think>`", ""},
		{"incomplete-literal", []string{"<thi"}, "<thi", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var wire strings.Builder
			for _, delta := range tc.chunks {
				encoded, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]string{"content": delta}}}})
				fmt.Fprintf(&wire, "data: %s\n\n", encoded)
			}
			wire.WriteString("data: [DONE]\n\n")
			var text, reasoning strings.Builder
			err := readStreamWithProgress(strings.NewReader(wire.String()), "openai-chat", func(s string) { text.WriteString(s) }, func(p StreamProgress) { reasoning.WriteString(p.Reasoning) })
			if err != nil || text.String() != tc.text || reasoning.String() != tc.reasoning {
				t.Fatalf("text=%q reasoning=%q err=%v", text.String(), reasoning.String(), err)
			}
		})
	}
}

func TestThinkTagsUnclosedNeverBecomeDocumentText(t *testing.T) {
	wire := "data: {\"choices\":[{\"delta\":{\"content\":\"<think>尚未完成\"}}]}\n\ndata: [DONE]\n\n"
	var text, reasoning strings.Builder
	err := readStreamWithProgress(strings.NewReader(wire), "openai-chat", func(s string) { text.WriteString(s) }, func(p StreamProgress) { reasoning.WriteString(p.Reasoning) })
	if err == nil || !strings.Contains(err.Error(), "unclosed") || text.Len() != 0 || reasoning.String() != "尚未完成" {
		t.Fatalf("unclosed reasoning leaked or reported success: text=%q reasoning=%q err=%v", text.String(), reasoning.String(), err)
	}
}

func TestThinkNativeReasoningSharesResponseBudget(t *testing.T) {
	wire := fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"reasoning_content\":%q}}]}\n\ndata: [DONE]\n\n", strings.Repeat("a", (256<<10)+1))
	var emitted int
	err := readStreamWithProgress(strings.NewReader(wire), "openai-chat", nil, func(p StreamProgress) { emitted += len(p.Reasoning) })
	if !errors.Is(err, ErrResponseTooLarge) || emitted != 0 {
		t.Fatalf("native reasoning bypassed response limit: emitted=%d err=%v", emitted, err)
	}
	wire = "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"invalid\\u0000reasoning\"}}]}\n\ndata: [DONE]\n\n"
	if err := readStreamWithProgress(strings.NewReader(wire), "openai-chat", nil, nil); err == nil {
		t.Fatal("invalid reasoning was silently discarded")
	}
}

func TestThinkTagsCLIUsesSameDocumentBoundary(t *testing.T) {
	wire := "{\"type\":\"text\",\"part\":{\"type\":\"text\",\"text\":\"<thi\"}}\n" +
		"{\"type\":\"text\",\"part\":{\"type\":\"text\",\"text\":\"nk>核对</think>正文\"}}\n" +
		"{\"type\":\"step_finish\",\"part\":{\"reason\":\"stop\"}}\n"
	var text, reasoning strings.Builder
	err := readCLIEventsWithProgress(strings.NewReader(wire), "opencode-cli", func(s string) { text.WriteString(s) }, func(p StreamProgress) { reasoning.WriteString(p.Reasoning) })
	if err != nil || text.String() != "正文" || reasoning.String() != "核对" {
		t.Fatalf("CLI text=%q reasoning=%q err=%v", text.String(), reasoning.String(), err)
	}
}

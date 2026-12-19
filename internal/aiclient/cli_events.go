package aiclient

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

var errCLIForbiddenTool = fmt.Errorf("%w: unexpected tool event", errCLIIncompatible)

func readCLIEvents(reader io.Reader, provider string, onDelta func(string)) error {
	return readCLIEventsWithProgress(reader, provider, onDelta, nil)
}

func readCLIEventsWithProgress(reader io.Reader, provider string, onDelta func(string), onProgress func(StreamProgress)) error {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 4096), (1<<20)+1)
	parser := cliEventParser{
		provider:       provider,
		blocks:         make(map[int]bool),
		codexAgent:     make(map[string]string),
		codexReasoning: make(map[string]string),
	}
	text := streamText{onDelta: onDelta, onProgress: onProgress}
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		delta, progress, err := parser.parseWithProgress(line)
		if err != nil {
			return err
		}
		if err := text.write(delta, progress); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			return ErrResponseTooLarge
		}
		return err
	}
	if !parser.done {
		return io.ErrUnexpectedEOF
	}
	return text.finish()
}

type cliEventParser struct {
	provider       string
	blocks         map[int]bool
	codexAgent     map[string]string
	codexReasoning map[string]string
	piDelta        bool
	anyText        bool
	done           bool
}

type cliTextBlock struct {
	Type     string
	Text     string
	Thinking string
}

func (parser *cliEventParser) parse(line []byte) (string, error) {
	text, _, err := parser.parseWithProgress(line)
	return text, err
}

func incrementalText(seen map[string]string, id, full string) string {
	if full == "" {
		return ""
	}
	if seen == nil {
		return full
	}
	if id == "" {
		id = "_"
	}
	prev := seen[id]
	if prev == "" {
		seen[id] = full
		return full
	}
	if strings.HasPrefix(full, prev) {
		seen[id] = full
		return full[len(prev):]
	}
	if full == prev {
		return ""
	}
	seen[id] = full
	return full
}

func (parser *cliEventParser) parseWithProgress(line []byte) (text string, progress StreamProgress, err error) {
	var event struct {
		Type, Subtype, Result string
		IsError               bool `json:"is_error"`
		Event                 json.RawMessage
		Item                  struct{ ID, Type, Text string }
		Part                  struct{ Type, Text, Reason string }
		Message               json.RawMessage
		Pi                    struct{ Type, Delta string } `json:"assistantMessageEvent"`
	}
	if json.Unmarshal(line, &event) != nil || event.Type == "" {
		return "", StreamProgress{}, errCLIIncompatible
	}
	if event.IsError || event.Type == "error" || event.Type == "turn.failed" || event.Pi.Type == "error" {
		return "", StreamProgress{}, classifyCLIError(string(line))
	}
	// System notices may use a plain string for message. Decode a structured
	// message only when consuming an assistant snapshot or a Pi completion.
	var message struct {
		Role, StopReason string
		Content          json.RawMessage
	}
	if event.Type == "assistant" || event.Type == "message_end" && len(event.Message) > 0 {
		if json.Unmarshal(event.Message, &message) != nil {
			return "", StreamProgress{}, errCLIIncompatible
		}
	}
	defer func() { parser.anyText = parser.anyText || text != "" }()
	snapshot := func() (string, StreamProgress, error) {
		var blocks []cliTextBlock
		if json.Unmarshal(message.Content, &blocks) != nil {
			return "", StreamProgress{}, errCLIIncompatible
		}
		var buffer strings.Builder
		for index, block := range blocks {
			if forbiddenCLIEvent(block.Type) {
				return "", StreamProgress{}, errCLIForbiddenTool
			}
			if block.Type == "text" && !parser.blocks[index] {
				buffer.WriteString(block.Text)
			}
		}
		return buffer.String(), StreamProgress{}, nil
	}
	switch parser.provider {
	case "claude-code-cli", "qoder-cli":
		switch event.Type {
		case "stream_event":
			// Claude also sends system/ui_invalidate with a string event.
			// Only stream events carry the structured message delta.
			var stream struct {
				Type  string
				Index int
				Block cliTextBlock `json:"content_block"`
				Delta cliTextBlock
			}
			if json.Unmarshal(event.Event, &stream) != nil || stream.Type == "" {
				return "", StreamProgress{}, errCLIIncompatible
			}
			if stream.Type == "message_start" {
				clear(parser.blocks)
				progress = StreamProgress{Stage: StageThinking}
			}
			if forbiddenCLIEvent(stream.Block.Type) {
				return "", StreamProgress{}, errCLIForbiddenTool
			}
			if stream.Type == "content_block_start" && stream.Block.Type == "text" {
				text = stream.Block.Text
			} else if stream.Type == "content_block_delta" {
				switch stream.Delta.Type {
				case "text_delta":
					text = stream.Delta.Text
				case "thinking_delta":
					progress = StreamProgress{Stage: StageThinking, Reasoning: stream.Delta.Thinking}
				}
			}
			if text != "" {
				parser.blocks[stream.Index] = true
			}
		case "assistant":
			return snapshot()
		case "result":
			if event.Subtype != "success" {
				return "", StreamProgress{}, classifyCLIError(string(line))
			}
			parser.done = true
			if !parser.anyText {
				text = event.Result
			}
		}
	case "codex-cli":
		if forbiddenCLIEvent(event.Item.Type) {
			return "", StreamProgress{}, errCLIForbiddenTool
		}
		switch event.Type {
		case "thread.started", "turn.started":
			progress = StreamProgress{Stage: StageThinking}
		case "item.started", "item.updated", "item.completed":
			switch event.Item.Type {
			case "agent_message":
				if event.Type == "item.updated" || event.Type == "item.completed" {
					text = incrementalText(parser.codexAgent, event.Item.ID, event.Item.Text)
				}
			case "reasoning":
				delta := incrementalText(parser.codexReasoning, event.Item.ID, event.Item.Text)
				progress = StreamProgress{Stage: StageThinking, Reasoning: delta}
			}
		case "turn.completed":
			parser.done = true
		}
	case "opencode-cli":
		if forbiddenCLIEvent(event.Type) || forbiddenCLIEvent(event.Part.Type) {
			return "", StreamProgress{}, errCLIForbiddenTool
		}
		switch event.Type {
		case "text":
			text = event.Part.Text
		case "reasoning":
			progress = StreamProgress{Stage: StageThinking, Reasoning: event.Part.Text}
		case "step_finish":
			switch event.Part.Reason {
			case "stop", "length", "max_tokens":
				parser.done = true
			}
		}
	case "pi-cli":
		if forbiddenCLIEvent(event.Type) {
			return "", StreamProgress{}, errCLIForbiddenTool
		}
		switch event.Type {
		case "message_start":
			parser.piDelta = false
			progress = StreamProgress{Stage: StageThinking}
		case "message_update":
			switch event.Pi.Type {
			case "text_delta":
				parser.piDelta = true
				text = event.Pi.Delta
			case "thinking_delta":
				progress = StreamProgress{Stage: StageThinking, Reasoning: event.Pi.Delta}
			}
		case "message_end":
			if message.Role == "assistant" {
				if message.StopReason == "error" || message.StopReason == "aborted" {
					return "", StreamProgress{}, classifyCLIError(string(line))
				}
				final, prog, err := snapshot()
				if !parser.piDelta || err != nil {
					return final, prog, err
				}
			}
		case "agent_end", "agent_settled":
			parser.done = true
		}
	}
	return text, progress, nil
}

func forbiddenCLIEvent(kind string) bool {
	switch strings.ToLower(kind) {
	case "tool", "tool_use", "tool_result", "tool_execution_start", "tool_execution_update", "tool_execution_end", "toolcall", "command_execution", "file_change", "mcp_tool_call", "collab_tool_call", "web_search":
		return true
	}
	return false
}

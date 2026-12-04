package aiclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestStreamChatProviders(t *testing.T) {
	for _, fixture := range []struct {
		provider, base, path, stream string
		temperature                  float64
	}{
		{"openai", "/proxy/v1/", "/proxy/v1/chat/completions", ": heartbeat\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"你好\"}}]}\n\ndata: [DONE]\n\n", 2},
		{"anthropic", "/proxy/", "/proxy/v1/messages", "event: content_block_delta\ndata: {\"delta\":{\"text\":\"你好\"}}\n\ndata: {\"type\":\"message_stop\"}\n\n", 1},
		{"ollama", "/", "/api/chat", "{\"message\":{\"content\":\"你好\"},\"done\":true}\n", 2},
	} {
		t.Run(fixture.provider, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				var payload map[string]any
				if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
					t.Error(err)
				}
				if request.URL.Path != fixture.path || payload["stream"] != true || payload["model"] != "test" {
					t.Errorf("invalid request: %s %v", request.URL.Path, payload)
				}
				if fixture.provider == "ollama" {
					payload, _ = payload["options"].(map[string]any)
				}
				if payload["temperature"] != fixture.temperature {
					t.Errorf("temperature: %v", payload["temperature"])
				}
				if fixture.provider == "anthropic" && (request.Header.Get("x-api-key") != "test-key" || request.Header.Get("anthropic-version") != "2023-06-01") {
					t.Error("missing Anthropic headers")
				}
				io.WriteString(writer, fixture.stream)
			}))
			defer server.Close()
			temperature := 2.5
			if fixture.provider == "anthropic" {
				temperature = 1.8
			}
			cfg := Config{Provider: fixture.provider, BaseURL: server.URL + fixture.base, Model: "test", APIKey: "test-key", Temperature: temperature}
			var output strings.Builder
			if err := StreamChat(t.Context(), cfg, ChatRequest{Prompt: "test"}, func(delta string) { output.WriteString(delta) }); err != nil || output.String() != "你好" {
				t.Fatalf("stream: %q, %v", output.String(), err)
			}
			if err := TestConnection(t.Context(), cfg); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestStreamChatProgressAndMessages(t *testing.T) {
	const systemPrompt = "Answer clearly\n\nKeep it short"
	requestMessages := []ChatMessage{
		{Role: " user ", Content: "一杯咖啡"},
		{Role: "assistant", Content: "请选择杯型"},
		{Role: "system", Content: "discard this history entry"},
		{Role: "user", Content: " \t "},
		{Role: "user", Content: "大杯\n不加糖"},
	}
	wantMessages := []ChatMessage{
		{Role: "user", Content: "一杯咖啡"},
		{Role: "assistant", Content: "请选择杯型"},
		{Role: "user", Content: "大杯\n不加糖"},
	}
	for _, fixture := range []struct {
		provider, protocol, path, stream, messageField, systemField string
	}{
		{
			provider: "openai", protocol: "openai-chat", path: "/v1/chat/completions", messageField: "messages",
			stream: `data: {"choices":[{"delta":{"reasoning_content":"核对订单"}}]}

data: {"choices":[{"delta":{"content":"咖啡"}}]}

data: {"choices":[{"delta":{"content":"完成"}}]}

data: [DONE]

`,
		},
		{
			provider: "openai", protocol: "openai-responses", path: "/v1/responses", messageField: "input", systemField: "instructions",
			stream: `event: response.reasoning_summary_text.delta
data: {"delta":"核对订单"}

data: {"type":"response.output_text.delta","delta":"咖啡"}

data: {"type":"response.output_text.delta","delta":"完成"}

data: {"type":"response.completed"}

`,
		},
		{
			provider: "anthropic", protocol: "anthropic-messages", path: "/v1/messages", messageField: "messages", systemField: "system",
			stream: `event: content_block_delta
data: {"delta":{"type":"thinking_delta","thinking":"核对订单"}}

data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"咖啡"}}

data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"完成"}}

data: {"type":"message_stop"}

`,
		},
		{
			provider: "ollama", protocol: "ollama-chat", path: "/api/chat", messageField: "messages",
			stream: `{"message":{"thinking":"核对订单"},"done":false}
{"message":{"content":"咖啡"},"done":false}
{"message":{"content":"完成"},"done":true}
`,
		},
	} {
		t.Run(fixture.protocol, func(t *testing.T) {
			for _, prompt := range []string{"", "请确认"} {
				name := "history-only"
				if prompt != "" {
					name = "append-prompt"
				}
				t.Run(name, func(t *testing.T) {
					server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
						if request.URL.Path != fixture.path {
							t.Errorf("request path=%q, want %q", request.URL.Path, fixture.path)
						}
						var payload map[string]json.RawMessage
						if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
							t.Error(err)
							writer.WriteHeader(http.StatusBadRequest)
							return
						}
						var messages []ChatMessage
						if err := json.Unmarshal(payload[fixture.messageField], &messages); err != nil {
							t.Error(err)
						}
						expected := slices.Clone(wantMessages)
						if prompt != "" {
							expected = append(expected, ChatMessage{Role: "user", Content: prompt})
						}
						if fixture.systemField == "" {
							expected = append([]ChatMessage{{Role: "system", Content: systemPrompt}}, expected...)
						} else {
							var system string
							if err := json.Unmarshal(payload[fixture.systemField], &system); err != nil || system != systemPrompt {
								t.Errorf("%s=%q, error=%v", fixture.systemField, system, err)
							}
						}
						if !slices.Equal(messages, expected) || (fixture.messageField == "input" && payload["messages"] != nil) {
							t.Errorf("%s=%+v, want %+v", fixture.messageField, messages, expected)
						}
						io.WriteString(writer, fixture.stream)
					}))
					defer server.Close()
					cfg := Config{Provider: fixture.provider, APIProtocol: fixture.protocol, BaseURL: server.URL, Model: "test", SystemPrompt: "Answer clearly"}
					var progress []StreamProgress
					var deltas []string
					req := ChatRequest{SystemPrompt: "Keep it short", Prompt: prompt, Messages: requestMessages, OnProgress: func(event StreamProgress) {
						progress = append(progress, event)
					}}
					err := StreamChat(t.Context(), cfg, req, func(delta string) {
						if len(progress) == 0 || progress[len(progress)-1].Stage != StageGenerating {
							t.Errorf("text arrived before generating stage: %q", delta)
						}
						deltas = append(deltas, delta)
					})
					want := []StreamProgress{{Stage: StageConnecting}, {Stage: StageThinking}, {Stage: StageThinking, Reasoning: "核对订单"}, {Stage: StageGenerating}}
					if err != nil || !slices.Equal(deltas, []string{"咖啡", "完成"}) || !slices.Equal(progress, want) {
						t.Fatalf("deltas=%q progress=%+v want progress=%+v error=%v", deltas, progress, want, err)
					}
				})
			}
		})
	}
}

func TestStreamChatBoundsAndRedaction(t *testing.T) {
	const secret = "top-secret-key"
	const limit = 256 << 10
	for _, fixture := range []struct {
		name, provider, body string
		wantBytes            int
		oversized            bool
	}{
		{"long-line", "openai", fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\ndata: [DONE]\n", strings.Repeat("a", limit)), limit, false},
		{"oversized", "openai", fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n", "saved", strings.Repeat("a", limit+1)), 5, true},
		{"anthropic-error", "anthropic", "event: error\ndata: {\"error\":{\"message\":\"invalid " + secret + "\"}}\n", 0, false},
		{"ollama-error", "ollama", "{\"error\":\"invalid " + secret + "\"}\n", 0, false},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
				io.WriteString(writer, fixture.body)
			}))
			defer server.Close()
			var size int
			err := StreamChat(t.Context(), Config{Provider: fixture.provider, BaseURL: server.URL, Model: "test", APIKey: secret}, ChatRequest{}, func(delta string) { size += len(delta) })
			if size != fixture.wantBytes || errors.Is(err, ErrResponseTooLarge) != fixture.oversized {
				t.Fatalf("output bytes=%d, error=%v", size, err)
			}
			if strings.HasSuffix(fixture.name, "-error") && (err == nil || strings.Contains(err.Error(), secret)) {
				t.Fatalf("unredacted provider failure: %v", err)
			}
		})
	}
}

func TestStreamChatCancellationAndSSRF(t *testing.T) {
	closed := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Query().Has("redirect") {
			http.Redirect(writer, request, "http://localhost:1/", http.StatusTemporaryRedirect)
			return
		}
		io.WriteString(writer, "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n")
		writer.(http.Flusher).Flush()
		<-request.Context().Done()
		close(closed)
	}))
	defer server.Close()
	cfg := Config{Provider: "openai", BaseURL: server.URL, Model: "test"}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	err := StreamChat(ctx, cfg, ChatRequest{}, func(string) { cancel() })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("response was not closed")
	}
	for _, endpoint := range []string{server.URL + "?redirect=1", "https://192.168.1.1"} {
		cfg.BaseURL = endpoint
		if err := TestConnection(t.Context(), cfg); err == nil || !strings.Contains(err.Error(), "forbidden") {
			t.Fatalf("unsafe endpoint: %v", err)
		}
	}
}

package aiclient

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestExplicitProtocolsAndModelCatalog(t *testing.T) {
	for _, fixture := range []struct {
		protocol, suffix, catalog, style, stream string
	}{
		{"openai-chat", "/chat/completions", "/models", "x-api-key", "data: {\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\ndata: [DONE]\n\n"},
		{"openai-responses", "/responses", "/models", "x-api-key", "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hel\"}\n\nevent: response.refusal.delta\ndata: {\"delta\":\"lo\"}\n\ndata: {\"type\":\"response.completed\"}\n\n"},
		{"anthropic-messages", "/messages", "/models", "bearer", "event: content_block_delta\ndata: {\"delta\":{\"text\":\"hello\"}}\n\nevent: message_stop\ndata: {}\n\n"},
		{"ollama-chat", "/api/chat", "/api/tags", "bearer", "{\"message\":{\"content\":\"hello\"},\"done\":true}\n"},
	} {
		t.Run(fixture.protocol, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				key, bearer := request.Header.Get("X-Api-Key"), request.Header.Get("Authorization")
				if fixture.style == "x-api-key" && (key != "test-provider-key" || bearer != "") || fixture.style == "bearer" && (key != "" || bearer != "Bearer test-provider-key") {
					t.Error("request did not use exactly one configured authentication header")
				}
				if request.Header.Get("X-Custom") != "test-custom-header" {
					t.Error("missing custom header")
				}
				if fixture.protocol == "anthropic-messages" && request.Header.Get("Anthropic-Version") != "2023-06-01" {
					t.Error("missing Anthropic protocol version")
				}
				if request.Method == http.MethodGet {
					if request.URL.Path != "/proxy/v1"+fixture.catalog {
						t.Error("catalog lost the base path")
					}
					if fixture.protocol == "ollama-chat" {
						io.WriteString(writer, `{"models":[{"name":"z"},{"model":"a"},{"name":"z"}]}`)
					} else {
						io.WriteString(writer, `{"data":[{"id":"z"},{"id":"a"},{"id":"z"}]}`)
					}
					return
				}
				if request.URL.Path != "/proxy/v1"+fixture.suffix {
					t.Error("chat lost the base path")
				}
				var payload map[string]any
				if json.NewDecoder(request.Body).Decode(&payload) != nil || payload["stream"] != true {
					t.Error("invalid streaming request")
				}
				if fixture.protocol == "openai-responses" && (payload["store"] != false || payload["instructions"] != "Write Markdown" || payload["input"] == nil || payload["max_output_tokens"] != float64(4096)) {
					t.Error("invalid Responses payload")
				}
				if fixture.protocol == "openai-chat" && (payload["max_completion_tokens"] != float64(4096) || payload["max_tokens"] != nil) {
					t.Error("incorrect reasoning model token field")
				}
				io.WriteString(writer, fixture.stream)
			}))
			defer server.Close()
			cfg := DefaultConfig()
			cfg.Provider, cfg.APIProtocol, cfg.AuthStyle = "custom", fixture.protocol, fixture.style
			cfg.BaseURL, cfg.Model, cfg.APIKey = server.URL+"/proxy/v1"+fixture.suffix+"/", "gateway/gpt-5-mini", "test-provider-key"
			cfg.CustomHeaders = map[string]string{"X-Custom": "test-custom-header"}
			var output strings.Builder
			if err := StreamChat(context.Background(), cfg, ChatRequest{SystemPrompt: "Write Markdown", Prompt: "Say hello"}, func(delta string) { output.WriteString(delta) }); err != nil || output.String() != "hello" {
				t.Fatalf("stream yielded %q and %v", output.String(), err)
			}
			if models, err := ListModels(context.Background(), cfg); err != nil || !slices.Equal(models, []string{"a", "z"}) {
				t.Fatalf("models = %v, %v", models, err)
			}
		})
	}
}

func TestCustomHeadersValidationAndErrorRedaction(t *testing.T) {
	cfg := DefaultConfig()
	for _, header := range []string{"host", "CONTENT-LENGTH", "Transfer-Encoding", "Connection", "Authorization", "X-API-KEY", "Proxy-Authorization", "Anthropic-Version", "invalid header", strings.Repeat("x", 65)} {
		cfg.CustomHeaders = map[string]string{header: "fixture-value"}
		if cfg.Validate() == nil {
			t.Fatalf("accepted disallowed header %q", header)
		}
	}
	for _, value := range []string{"value\n", "value\r", "value\x00", strings.Repeat("x", 4097)} {
		cfg.CustomHeaders = map[string]string{"X-Secret": value}
		if cfg.Validate() == nil {
			t.Fatal("accepted invalid header value")
		}
	}
	const secret = "sensitive-custom-header"
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		fmt.Fprintf(writer, "data: {\"type\":\"error\",\"message\":%q}\n\n", request.Header.Get("X-Secret"))
	}))
	defer server.Close()
	cfg.Provider, cfg.APIProtocol, cfg.BaseURL, cfg.Model = "custom", "openai-responses", server.URL, "test"
	cfg.CustomHeaders = map[string]string{"X-Secret": secret}
	if err := TestConnection(context.Background(), cfg); err == nil || strings.Contains(err.Error(), secret) {
		t.Fatal("custom header leaked or stream error was ignored")
	}
}

func TestChatPayloadUppercaseReasoningAndEmptyResponsesInstructions(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Provider, cfg.APIProtocol, cfg.Model = "custom", "openai-chat", "Gateway/GPT-5-Mini"
	raw, err := chatPayload(cfg, ChatRequest{Prompt: "hi"}, 128)
	if err != nil {
		t.Fatal(err)
	}
	var chat map[string]any
	if json.Unmarshal(raw, &chat) != nil || chat["max_completion_tokens"] != float64(128) || chat["temperature"] != nil {
		t.Fatalf("uppercase GPT-5 payload = %s", raw)
	}

	cfg.APIProtocol = "openai-responses"
	raw, err = chatPayload(cfg, ChatRequest{Prompt: "hi"}, 128)
	if err != nil {
		t.Fatal(err)
	}
	var resp map[string]any
	if json.Unmarshal(raw, &resp) != nil {
		t.Fatal("invalid responses JSON")
	}
	if _, exists := resp["instructions"]; exists {
		t.Fatalf("empty instructions should be omitted: %s", raw)
	}
}

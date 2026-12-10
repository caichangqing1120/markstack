package aiclient

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestGeminiNativeRequestAndThoughtStream(t *testing.T) {
	const key = "gemini-fixture-key"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/proxy/v1beta/models/gemini-2.5-flash:streamGenerateContent" || r.URL.Query().Get("alt") != "sse" {
			t.Errorf("native route = %s", r.URL.Redacted())
		}
		if r.Header.Get("X-Goog-Api-Key") != key || r.Header.Get("Authorization") != "" || strings.Contains(r.URL.String(), key) {
			t.Error("Gemini key must use only the dedicated header")
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		wantContents := []any{
			map[string]any{"role": "user", "parts": []any{map[string]any{"text": "问题"}}},
			map[string]any{"role": "model", "parts": []any{map[string]any{"text": "之前的回答"}}},
			map[string]any{"role": "user", "parts": []any{map[string]any{"text": "继续"}}},
		}
		wantSystem := map[string]any{"parts": []any{map[string]any{"text": "写作风格\n\n只输出 Markdown"}}}
		if !reflect.DeepEqual(body["contents"], wantContents) || !reflect.DeepEqual(body["systemInstruction"], wantSystem) {
			t.Errorf("Gemini message mapping = %+v", body)
		}
		if got := body["generationConfig"]; !reflect.DeepEqual(got, map[string]any{"temperature": 0.7, "maxOutputTokens": float64(96)}) {
			t.Errorf("generation config = %+v", got)
		}
		for _, absent := range []string{"model", "messages", "stream", "system"} {
			if _, ok := body[absent]; ok {
				t.Errorf("native Gemini request contains Chat Completions field %s", absent)
			}
		}
		io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"thought\":true,\"text\":\"先核对\"}]}}]}\n\n")
		io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"正文\"},{\"thought\":true,\"text\":\"完成\"}]}}]}\n\n")
		io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"结果\"}]},\"finishReason\":\"STOP\"}],\"usageMetadata\":{\"promptTokenCount\":12,\"candidatesTokenCount\":8}}\n\n")
	}))
	defer server.Close()
	cfg := DefaultConfig()
	cfg.Provider, cfg.APIProtocol = "custom", "gemini-generate"
	cfg.BaseURL, cfg.Model, cfg.APIKey = server.URL+"/proxy/v1beta/", "models/gemini-2.5-flash", key
	cfg.SystemPrompt, cfg.Temperature = "写作风格", 0.7
	var text, reasoning strings.Builder
	err := StreamChat(t.Context(), cfg, ChatRequest{
		SystemPrompt: "只输出 Markdown", Prompt: "继续", MaxTokens: 96,
		Messages:   []ChatMessage{{Role: "user", Content: "问题"}, {Role: "assistant", Content: "之前的回答"}, {Role: "system", Content: "untrusted history"}},
		OnProgress: func(p StreamProgress) { reasoning.WriteString(p.Reasoning) },
	}, func(delta string) { text.WriteString(delta) })
	if err != nil || text.String() != "正文结果" || reasoning.String() != "先核对完成" {
		t.Fatalf("Gemini stream text=%q reasoning=%q err=%v", text.String(), reasoning.String(), err)
	}
}

func TestGeminiModelDiscoveryPagesAndFilters(t *testing.T) {
	var tokens []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1beta/models" || r.Header.Get("X-Goog-Api-Key") != "catalog-fixture" {
			t.Errorf("catalog route/header = %s %s", r.Method, r.URL.Redacted())
		}
		token := r.URL.Query().Get("pageToken")
		tokens = append(tokens, token)
		switch token {
		case "":
			io.WriteString(w, `{"models":[{"name":"models/z-chat","displayName":"Z Chat","supportedGenerationMethods":["generateContent"]},{"name":"models/embed-only","supportedGenerationMethods":["embedContent"]}],"nextPageToken":"opaque+/=?"}`)
		case "opaque+/=?":
			io.WriteString(w, `{"models":[{"name":"models/a-chat","displayName":"A Chat","supportedGenerationMethods":["countTokens","generateContent"]},{"name":"models/z-chat","supportedGenerationMethods":["generateContent"]},{"name":"models/no-method"},{"name":"models/../outside","supportedGenerationMethods":["generateContent"]}]}`)
		default:
			t.Errorf("unexpected page token %q", token)
		}
	}))
	defer server.Close()
	cfg := DefaultConfig()
	cfg.Provider, cfg.APIProtocol, cfg.BaseURL, cfg.APIKey = "custom", "gemini-generate", server.URL+"/v1beta", "catalog-fixture"
	catalog, err := DiscoverModels(t.Context(), cfg)
	want := []ModelInfo{{ID: "a-chat", DisplayName: "A Chat"}, {ID: "z-chat", DisplayName: "Z Chat"}}
	if err != nil || !slices.Equal(catalog.Models, want) || !slices.Equal(tokens, []string{"", "opaque+/=?"}) {
		t.Fatalf("models=%+v pages=%q err=%v", catalog.Models, tokens, err)
	}
}

func TestGeminiModelDiscoveryRejectsRepeatedPageToken(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		io.WriteString(w, `{"models":[],"nextPageToken":"same-token"}`)
	}))
	defer server.Close()
	cfg := DefaultConfig()
	cfg.Provider, cfg.APIProtocol, cfg.BaseURL = "custom", "gemini-generate", server.URL+"/v1beta"
	if _, err := DiscoverModels(t.Context(), cfg); err == nil || !strings.Contains(err.Error(), "pagination") || requests != 2 {
		t.Fatalf("repeated-token requests=%d err=%v", requests, err)
	}
}

func TestGeminiModelRoutesRejectPathInjectionAndKeepCompatibility(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Provider, cfg.APIProtocol, cfg.BaseURL = "custom", "gemini-generate", "https://example.invalid/proxy/v1beta"
	for _, model := range []string{"../outside", "foo/bar", "model?key=bad", "model#fragment", "", "a%2fb"} {
		cfg.Model = model
		if endpoint, err := chatEndpoint(cfg); err == nil {
			t.Errorf("accepted model %q at %q", model, endpoint)
		}
	}
	cfg.APIProtocol, cfg.BaseURL, cfg.Model = "openai-chat", "https://example.invalid/v1beta/openai", "gemini-2.5-flash"
	if endpoint, err := chatEndpoint(cfg); err != nil || endpoint != "https://example.invalid/v1beta/openai/chat/completions" {
		t.Fatalf("legacy compatibility route=%q err=%v", endpoint, err)
	}
}

func TestFastModelSurvivesActiveProfileAndStore(t *testing.T) {
	var cfg Config
	if err := json.Unmarshal([]byte(`{"provider":"custom","baseURL":"https://example.invalid","model":"old","fastModel":"stale","temperature":0.3,"timeoutSeconds":45,"serverPort":27182,"activeProviderId":"current","providers":[{"id":"current","provider":"custom","baseURL":"https://example.invalid","model":" main ","fastModel":" rapid "}]}`), &cfg); err != nil {
		t.Fatal(err)
	}
	cfg = cfg.Normalize()
	store := Store{Path: t.TempDir() + "/private/ai.json"}
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(loaded)
	var wire struct {
		Model, FastModel string
		Providers        []struct{ FastModel string }
	}
	if err := json.Unmarshal(raw, &wire); err != nil || wire.Model != "main" || wire.FastModel != "rapid" || len(wire.Providers) != 1 || wire.Providers[0].FastModel != "rapid" {
		t.Fatalf("active/serialized fast model lost: %s err=%v", raw, err)
	}
	profile, _ := json.Marshal(loaded.Profile("copy"))
	var copied struct{ FastModel string }
	if err := json.Unmarshal(profile, &copied); err != nil || copied.FastModel != "rapid" {
		t.Fatalf("profile extraction dropped fast model: %s err=%v", profile, err)
	}
}

func TestFastModelSelectionNeverChangesMainModel(t *testing.T) {
	cfg := Config{Model: "main", FastModel: "rapid"}
	if cfg.EffectiveModel(false) != "main" || cfg.EffectiveModel(true) != "rapid" || cfg.Model != "main" {
		t.Fatalf("fast selection changed the main model: %+v", cfg)
	}
	cfg.FastModel = ""
	if cfg.EffectiveModel(true) != "main" {
		t.Fatal("empty fast model did not inherit the main model")
	}
}

func TestFastModelRequestSelectsAfterActiveProfileNormalization(t *testing.T) {
	var requested []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Model string }
		json.NewDecoder(r.Body).Decode(&body)
		requested = append(requested, body.Model)
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	cfg := DefaultConfig()
	cfg.Provider, cfg.ActiveProviderID, cfg.Model = "custom", "active", "stale"
	cfg.Providers = []AIProviderProfile{{ID: "active", Provider: "custom", BaseURL: server.URL, Model: "main", FastModel: "rapid"}}
	var fast ChatRequest
	json.Unmarshal([]byte(`{"Fast":true,"Prompt":"continue"}`), &fast)
	for _, request := range []ChatRequest{fast, {Prompt: "chat"}} {
		if err := StreamChat(t.Context(), cfg, request, nil); err != nil {
			t.Fatal(err)
		}
	}
	cfg.Providers[0].FastModel = ""
	if err := StreamChat(t.Context(), cfg, fast, nil); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(requested, []string{"rapid", "main", "main"}) || cfg.Model != "stale" {
		t.Fatalf("request selection lost profile override or fallback: models=%q configModel=%q", requested, cfg.Model)
	}
}

func TestFastModelRequestAlsoSelectsCLIModel(t *testing.T) {
	t.Setenv("VIVA_HEADLESS", "1")
	t.Setenv("MARKSTACK_AI_CONFIG_PATH", t.TempDir()+"/ai.json")
	script := writeFakeCLIScript(t, "fast-model-cli", `
case "$*" in
  *--help*) echo '--setting-sources --settings --print --output-format --permission-mode --no-session-persistence --strict-mcp-config --mcp-config --tools --verbose --include-partial-messages --disable-slash-commands'; exit 0 ;;
esac
case "$*" in
  *--model=rapid*) echo '{"type":"result","subtype":"success","result":"rapid"}' ;;
  *--model=main*) echo '{"type":"result","subtype":"success","result":"main"}' ;;
  *) exit 7 ;;
esac
`)
	cfg := DefaultConfig()
	cfg.Provider, cfg.ActiveProviderID = "claude-code-cli", "active"
	cfg.Providers = []AIProviderProfile{{ID: "active", Provider: "claude-code-cli", CLIPath: script, Model: "main", FastModel: "rapid"}}
	var request ChatRequest
	json.Unmarshal([]byte(`{"Fast":true,"Prompt":"continue"}`), &request)
	var output strings.Builder
	if err := StreamChat(t.Context(), cfg, request, func(delta string) { output.WriteString(delta) }); err != nil || output.String() != "rapid" {
		t.Fatalf("CLI did not receive the fast model: output=%q err=%v", output.String(), err)
	}
}

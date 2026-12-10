package aiclient

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPErrorClassificationAndRedaction(t *testing.T) {
	for _, tc := range []struct {
		name                string
		status              int
		code, message, want string
	}{
		{"authentication", 401, "invalid_api_key", "invalid fixture-api-key", "authentication"},
		{"permission", 403, "permission_denied", "model access denied", "permission"},
		{"endpoint-or-model", 404, "not_found", "unknown endpoint", "endpoint or model"},
		{"quota", 429, "insufficient_quota", "balance exhausted", "quota"},
		{"rate-limit", 429, "rate_limit_exceeded", "too many requests", "rate limit"},
		{"unavailable", 503, "unavailable", "upstream unavailable", "temporarily unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": tc.code, "message": tc.message}})
			}))
			defer server.Close()
			cfg := DefaultConfig()
			cfg.Provider, cfg.BaseURL, cfg.Model, cfg.APIKey = "openai", server.URL, "fixture", "fixture-api-key"
			err := StreamChat(t.Context(), cfg, ChatRequest{Prompt: "hello"}, nil)
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), cfg.APIKey) {
				t.Fatalf("wrong or unredacted error: %v", err)
			}
			if _, catalogErr := DiscoverModels(t.Context(), cfg); catalogErr == nil || !strings.Contains(catalogErr.Error(), tc.want) {
				t.Fatalf("catalog used a different HTTP error boundary: %v", catalogErr)
			}
		})
	}
}

func TestHTTPErrorTypeSurvivesRedaction(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		io.WriteString(w, `{"error":{"code":"fixture-api-key","message":"rejected fixture-api-key"}}`)
	}))
	defer server.Close()
	cfg := DefaultConfig()
	cfg.Provider, cfg.BaseURL, cfg.Model, cfg.APIKey = "openai", server.URL, "fixture", "fixture-api-key"
	err := StreamChat(t.Context(), cfg, ChatRequest{}, nil)
	var classified *HTTPError
	if !errors.As(err, &classified) || classified.StatusCode != 401 || classified.Kind != ErrorAuthentication || strings.Contains(classified.Code, cfg.APIKey) || strings.Contains(classified.Error(), cfg.APIKey) {
		t.Fatalf("HTTP error classification was lost or secret survived redaction: %v", err)
	}
}

func TestGeminiProviderStreamErrorKeepsClassification(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "data: {\"error\":{\"code\":429,\"status\":\"RESOURCE_EXHAUSTED\",\"message\":\"quota exceeded for fixture-api-key\"}}\n\n")
	}))
	defer server.Close()
	cfg := DefaultConfig()
	cfg.Provider, cfg.APIProtocol, cfg.BaseURL, cfg.Model, cfg.APIKey = "custom", "gemini-generate", server.URL, "fixture", "fixture-api-key"
	err := StreamChat(t.Context(), cfg, ChatRequest{}, nil)
	var classified *HTTPError
	if !errors.As(err, &classified) || classified.StatusCode != 429 || classified.Kind != ErrorQuota || classified.Code != "RESOURCE_EXHAUSTED" || strings.Contains(err.Error(), cfg.APIKey) {
		t.Fatalf("Gemini stream error lost status or quota classification: %v", err)
	}
}

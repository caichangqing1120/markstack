package aiclient

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func TestEmbeddingProvidersKeepLoopbackAndPayload(t *testing.T) {
	for _, provider := range []string{"openai", "ollama", "gemini"} {
		t.Run(provider, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var payload map[string]any
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Error(err)
					return
				}
				switch provider {
				case "openai":
					if r.URL.Path != "/v1/embeddings" || r.Header.Get("Authorization") != "Bearer embedding-fixture-key" || !reflect.DeepEqual(payload["input"], []any{"中文样本"}) {
						t.Error("OpenAI embedding request changed")
					}
					io.WriteString(w, `{"data":[{"index":0,"embedding":[3,4]}]}`)
				case "ollama":
					if r.URL.Path != "/api/embed" || !reflect.DeepEqual(payload["input"], []any{"中文样本"}) {
						t.Error("Ollama embedding request changed")
					}
					io.WriteString(w, `{"embeddings":[[3,4]]}`)
				case "gemini":
					if r.URL.Path != "/v1beta/models/embed-fixture:embedContent" || r.Header.Get("X-Goog-Api-Key") != "embedding-fixture-key" || r.URL.RawQuery != "" || !reflect.DeepEqual(payload["content"], map[string]any{"parts": []any{map[string]any{"text": "中文样本"}}}) {
						t.Error("Gemini embedding request changed")
					}
					io.WriteString(w, `{"embedding":{"values":[3,4]}}`)
				}
			}))
			defer server.Close()
			path := "/v1"
			if provider == "ollama" {
				path = "/api/embed"
			}
			if provider == "gemini" {
				path = "/v1beta"
			}
			vectors, err := EmbedTexts(t.Context(), EmbeddingConfig{Provider: provider, Endpoint: server.URL + path, Model: "embed-fixture", APIKey: "embedding-fixture-key"}, []string{"中文样本"})
			if err != nil || !reflect.DeepEqual(vectors, [][]float32{{0.6, 0.8}}) {
				t.Fatalf("vectors=%v err=%v", vectors, err)
			}
		})
	}
}

func TestEmbeddingRejectsRedirectBeforeSendingCredentials(t *testing.T) {
	var redirected atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirected.Add(1)
		io.WriteString(w, `{"data":[{"index":0,"embedding":[1]}]}`)
	}))
	defer other.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/embeddings", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	_, err := EmbedTexts(t.Context(), EmbeddingConfig{Provider: "openai", Endpoint: server.URL, Model: "fixture", APIKey: "embedding-fixture-key"}, []string{"sample"})
	if err == nil || !strings.Contains(err.Error(), "forbidden") || redirected.Load() != 0 {
		t.Fatalf("cross-origin embedding redirect accepted: calls=%d err=%v", redirected.Load(), err)
	}
}

func TestEmbeddingErrorsAreClassifiedAndRedacted(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(403)
		io.WriteString(w, `{"error":{"message":"denied embedding-fixture-key","code":"permission_denied"}}`)
	}))
	defer server.Close()
	_, err := EmbedTexts(t.Context(), EmbeddingConfig{Provider: "openai", Endpoint: server.URL, Model: "fixture", APIKey: "embedding-fixture-key"}, []string{"sample"})
	var classified *HTTPError
	if !errors.As(err, &classified) || classified.Kind != ErrorPermission || strings.Contains(err.Error(), "embedding-fixture-key") {
		t.Fatalf("embedding bypassed error/redaction boundary: %v", err)
	}
}

package aiclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"
)

// EmbeddingConfig configures a real neural embedding endpoint (OpenAI-compatible, Ollama, or Gemini).
type EmbeddingConfig struct {
	Provider string // "openai", "ollama", or "gemini"
	Endpoint string // e.g. "http://127.0.0.1:11434/api/embed" or "https://api.openai.com/v1/embeddings"
	Model    string // e.g. "bge-m3", "nomic-embed-text", "text-embedding-3-small", "text-embedding-004"
	APIKey   string
}

// EmbedTexts calls the configured neural embedding endpoint and returns L2-normalized vectors.
func EmbedTexts(ctx context.Context, cfg EmbeddingConfig, texts []string) (_ [][]float32, err error) {
	defer func(caller context.Context) { err = safeAIError(caller, err, []string{cfg.APIKey}) }(ctx)
	if len(texts) == 0 {
		return nil, nil
	}
	endpoint := strings.TrimSpace(cfg.Endpoint)
	model := strings.TrimSpace(cfg.Model)
	if endpoint == "" || model == "" {
		return nil, errors.New("embedding endpoint and model are required")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	provider := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if provider == "" {
		switch {
		case strings.Contains(endpoint, "/api/embed"):
			provider = "ollama"
		case strings.Contains(endpoint, "generativelanguage.googleapis.com") || strings.Contains(endpoint, ":embedContent"):
			provider = "gemini"
		default:
			provider = "openai"
		}
	}

	switch provider {
	case "ollama":
		return callOllamaEmbed(ctx, endpoint, model, cfg.APIKey, texts)
	case "gemini":
		return callGeminiEmbed(ctx, endpoint, model, cfg.APIKey, texts)
	default:
		return callOpenAIEmbed(ctx, endpoint, model, cfg.APIKey, texts)
	}
}

func callOpenAIEmbed(ctx context.Context, endpoint, model, apiKey string, texts []string) ([][]float32, error) {
	if !strings.HasSuffix(endpoint, "/embeddings") {
		endpoint = strings.TrimRight(endpoint, "/") + "/embeddings"
	}
	body, err := json.Marshal(map[string]any{
		"model": model,
		"input": texts,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(apiKey) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))
	}
	raw, err := readEmbeddingResponse(req, 16<<20)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	if len(parsed.Data) != len(texts) {
		return nil, fmt.Errorf("embedding count mismatch: got %d want %d", len(parsed.Data), len(texts))
	}
	out := make([][]float32, len(texts))
	for i, item := range parsed.Data {
		idx := item.Index
		if idx < 0 || idx >= len(texts) {
			idx = i
		}
		out[idx] = normalizeFloat32Vec(item.Embedding)
	}
	return out, nil
}

func callOllamaEmbed(ctx context.Context, endpoint, model, apiKey string, texts []string) ([][]float32, error) {
	body, err := json.Marshal(map[string]any{
		"model": model,
		"input": texts,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(apiKey) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))
	}
	raw, err := readEmbeddingResponse(req, 16<<20)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Embeddings [][]float32 `json:"embeddings"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	if len(parsed.Embeddings) != len(texts) {
		return nil, fmt.Errorf("ollama embedding count mismatch: got %d want %d", len(parsed.Embeddings), len(texts))
	}
	out := make([][]float32, len(texts))
	for i, vec := range parsed.Embeddings {
		out[i] = normalizeFloat32Vec(vec)
	}
	return out, nil
}

func callGeminiEmbed(ctx context.Context, endpoint, model, apiKey string, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, txt := range texts {
		url := endpoint
		if !strings.Contains(url, ":embedContent") {
			url = strings.TrimRight(url, "/") + "/models/" + strings.TrimPrefix(model, "models/") + ":embedContent"
		}
		body, err := json.Marshal(map[string]any{
			"model": "models/" + strings.TrimPrefix(model, "models/"),
			"content": map[string]any{
				"parts": []map[string]string{{"text": txt}},
			},
		})
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		if strings.TrimSpace(apiKey) != "" {
			req.Header.Set("x-goog-api-key", strings.TrimSpace(apiKey))
		}
		raw, err := readEmbeddingResponse(req, 8<<20)
		if err != nil {
			return nil, err
		}
		var parsed struct {
			Embedding struct {
				Values []float32 `json:"values"`
			} `json:"embedding"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return nil, err
		}
		out[i] = normalizeFloat32Vec(parsed.Embedding.Values)
	}
	return out, nil
}

func readEmbeddingResponse(request *http.Request, limit int64) ([]byte, error) {
	client, err := NewSafeHTTPClient(20*time.Second, request.URL.String(), true)
	if err != nil {
		return nil, err
	}
	defer client.CloseIdleConnections()
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, readHTTPError(response)
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > limit {
		return nil, errors.New("embedding response exceeds the size limit")
	}
	return raw, nil
}

func normalizeFloat32Vec(v []float32) []float32 {
	if len(v) == 0 {
		return nil
	}
	var sum float64
	for _, x := range v {
		sum += float64(x * x)
	}
	out := slices.Clone(v)
	if sum > 0 {
		inv := float32(1.0 / math.Sqrt(sum))
		for i := range out {
			out[i] *= inv
		}
	}
	return out
}

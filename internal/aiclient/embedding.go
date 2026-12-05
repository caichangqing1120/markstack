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
func EmbedTexts(ctx context.Context, cfg EmbeddingConfig, texts []string) ([][]float32, error) {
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
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("embedding HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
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
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("ollama embed HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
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
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		raw, rErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if rErr != nil {
			return nil, rErr
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("gemini embed HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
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

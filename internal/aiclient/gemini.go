package aiclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

func geminiEndpoint(endpoint *url.URL, model string, models bool) (string, error) {
	path := strings.TrimRight(endpoint.EscapedPath(), "/")
	if index := strings.LastIndex(path, "/models/"); index >= 0 {
		path = path[:index]
	}
	path = strings.TrimSuffix(path, "/models")
	if path == "" {
		path = "/v1beta"
	}
	path += "/models"
	query := endpoint.Query()
	query.Del("alt")
	if !models {
		model = strings.TrimPrefix(model, "models/")
		if !validGeminiModelID(model) {
			return "", errors.New("invalid Gemini model name")
		}
		path += "/" + url.PathEscape(model) + ":streamGenerateContent"
		query.Set("alt", "sse")
	}
	var err error
	endpoint.RawPath = path
	endpoint.Path, err = url.PathUnescape(path)
	if err != nil {
		return "", err
	}
	endpoint.RawQuery, endpoint.Fragment = query.Encode(), ""
	return endpoint.String(), nil
}

func validGeminiModelID(model string) bool {
	return validModelID(model) && model != "." && model != ".." && !strings.ContainsAny(model, "/\\%?#")
}

func geminiPayload(messages []chatMessage, system string, temperature float64, maxTokens int) ([]byte, error) {
	contents := make([]any, 0, len(messages))
	for _, message := range messages {
		role := "user"
		if message.Role == "assistant" {
			role = "model"
		}
		contents = append(contents, map[string]any{
			"role": role, "parts": []map[string]string{{"text": message.Content}},
		})
	}
	payload := map[string]any{
		"contents":         contents,
		"generationConfig": map[string]any{"temperature": temperature, "maxOutputTokens": maxTokens},
	}
	if system != "" {
		payload["systemInstruction"] = map[string]any{"parts": []map[string]string{{"text": system}}}
	}
	return json.Marshal(payload)
}

func decodeGeminiChunk(data []byte) (string, string, bool, bool, error) {
	var chunk struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text    string
					Thought bool
				}
			}
			FinishReason string
		}
		PromptFeedback struct{ BlockReason string }
	}
	if err := json.Unmarshal(data, &chunk); err != nil {
		return "", "", false, false, errors.New("invalid Gemini stream message")
	}
	if chunk.PromptFeedback.BlockReason != "" {
		return "", "", false, false, errors.New("Gemini blocked the prompt")
	}
	if len(chunk.Candidates) == 0 {
		return "", "", false, false, nil
	}
	candidate := chunk.Candidates[0]
	if candidate.FinishReason != "" && candidate.FinishReason != "STOP" && candidate.FinishReason != "MAX_TOKENS" {
		return "", "", false, false, fmt.Errorf("Gemini stopped generation (%s)", candidate.FinishReason)
	}
	var text, reasoning strings.Builder
	for _, part := range candidate.Content.Parts {
		if part.Thought {
			reasoning.WriteString(part.Text)
		} else {
			text.WriteString(part.Text)
		}
	}
	finished := candidate.FinishReason != ""
	return text.String(), reasoning.String(), false, finished, nil
}

func discoverGeminiModels(ctx context.Context, client *http.Client, endpoint string, cfg Config) (ModelCatalog, error) {
	catalogURL, _ := url.Parse(endpoint)
	transport := client.Transport.(*endpointTransport)
	checkURL := transport.checkURL
	// Pagination tokens come from this catalog, never from a user's endpoint or a redirect.
	transport.checkURL = func(target *url.URL) error {
		if target.Path != catalogURL.Path {
			return checkURL(target)
		}
		clean := *target
		query := clean.Query()
		query.Del("pageToken")
		clean.RawQuery = query.Encode()
		return checkURL(&clean)
	}
	byID := make(map[string]ModelInfo)
	seenTokens := make(map[string]bool)
	for page := 0; page < 20; page++ {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, catalogURL.String(), nil)
		if err != nil {
			return ModelCatalog{}, err
		}
		setAPIHeaders(request, cfg)
		response, err := client.Do(request)
		if err != nil {
			return ModelCatalog{}, err
		}
		data, readErr := io.ReadAll(io.LimitReader(response.Body, (4<<20)+1))
		response.Body.Close()
		if readErr != nil {
			return ModelCatalog{}, readErr
		}
		if response.StatusCode != http.StatusOK {
			return ModelCatalog{}, providerHTTPError(response.StatusCode, data)
		}
		var catalog struct {
			Models []struct {
				Name, DisplayName          string
				SupportedGenerationMethods []string
			}
			NextPageToken string
		}
		if len(data) > 4<<20 || json.Unmarshal(data, &catalog) != nil {
			return ModelCatalog{}, errors.New("invalid or oversized AI model catalog")
		}
		for _, model := range catalog.Models {
			id := strings.TrimPrefix(strings.TrimSpace(model.Name), "models/")
			if !validGeminiModelID(id) || !slices.Contains(model.SupportedGenerationMethods, "generateContent") {
				continue
			}
			if existing, ok := byID[id]; !ok || existing.DisplayName == "" {
				byID[id] = ModelInfo{ID: id, DisplayName: strings.TrimSpace(model.DisplayName)}
			}
			if len(byID) > maxDiscoveredModels {
				return ModelCatalog{}, errors.New("AI model pagination exceeds the model limit")
			}
		}
		token := catalog.NextPageToken
		if token == "" {
			models := make([]ModelInfo, 0, len(byID))
			for _, model := range byID {
				models = append(models, model)
			}
			slices.SortFunc(models, func(a, b ModelInfo) int { return strings.Compare(a.ID, b.ID) })
			return ModelCatalog{Models: models}, nil
		}
		if len(token) > 4096 || seenTokens[token] {
			return ModelCatalog{}, errors.New("invalid or repeated AI model pagination token")
		}
		seenTokens[token] = true
		query := catalogURL.Query()
		query.Set("pageToken", token)
		catalogURL.RawQuery = query.Encode()
	}
	return ModelCatalog{}, errors.New("AI model pagination exceeds the page limit")
}

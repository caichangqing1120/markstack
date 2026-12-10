package aiclient

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

const (
	maxResponseBytes = 256 << 10
	maxStreamLine    = 512 << 10
	defaultMaxTokens = 4096
)

var ErrResponseTooLarge = errors.New("AI response exceeds 256 KiB")

type StreamStage string

const (
	StageConnecting StreamStage = "connecting"
	StageThinking   StreamStage = "thinking"
	StageGenerating StreamStage = "generating"
)

type StreamProgress struct {
	Stage     StreamStage
	Reasoning string
	Detail    string
}

type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ChatRequest struct {
	SystemPrompt string
	Prompt       string
	Messages     []ChatMessage
	MaxTokens    int
	Fast         bool
	OnProgress   func(StreamProgress)
}

type chatMessage = ChatMessage

func reportProgress(fn func(StreamProgress), progress StreamProgress) {
	if fn != nil {
		fn(progress)
	}
}

func chatEndpoint(cfg Config) (string, error) {
	return apiEndpoint(cfg, false)
}

func apiEndpoint(cfg Config, models bool) (string, error) {
	base := cfg.BaseURL
	var fallback, suffix string
	protocol := cfg.EffectiveAPIProtocol()
	if cfg.Provider == "disabled" || IsCLIProvider(cfg.Provider) {
		return "", errors.New("select an AI provider first")
	}
	switch protocol {
	case "openai-chat":
		fallback, suffix = "https://api.openai.com", "/chat/completions"
	case "openai-responses":
		fallback, suffix = "https://api.openai.com", "/responses"
	case "anthropic-messages":
		fallback, suffix = "https://api.anthropic.com", "/v1/messages"
	case "ollama-chat":
		fallback, suffix = "http://127.0.0.1:11434", "/api/chat"
	case "gemini-generate":
		fallback = "https://generativelanguage.googleapis.com/v1beta"
	default:
		return "", errors.New("select an AI provider first")
	}
	if base == "" {
		if cfg.Provider == "custom" {
			return "", errors.New("custom AI provider needs a service URL")
		}
		base = fallback
	}
	endpoint, _, err := ValidateEndpointURL(base, true)
	if err != nil {
		return "", err
	}
	path := strings.TrimRight(endpoint.EscapedPath(), "/")
	switch protocol {
	case "openai-chat", "openai-responses":
		for _, known := range []string{"/chat/completions", "/responses"} {
			if stripped, found := strings.CutSuffix(path, known); found {
				path = strings.TrimRight(stripped, "/")
				break
			}
		}
		if path == "" {
			path = "/v1"
		}
		if models {
			suffix = "/models"
		}
	case "anthropic-messages":
		path = strings.TrimRight(strings.TrimSuffix(path, "/messages"), "/")
		path = strings.TrimRight(strings.TrimSuffix(path, "/v1"), "/")
		if models {
			suffix = "/v1/models"
		}
	case "ollama-chat":
		path = strings.TrimRight(strings.TrimSuffix(path, "/api/chat"), "/")
		if models {
			suffix = "/api/tags"
		}
	case "gemini-generate":
		return geminiEndpoint(endpoint, cfg.Model, models)
	}
	endpoint.RawPath, endpoint.Fragment = path+suffix, ""
	endpoint.Path, err = url.PathUnescape(endpoint.RawPath)
	if err != nil {
		return "", err
	}
	return endpoint.String(), nil
}

func chatPayload(cfg Config, req ChatRequest, maxTokens int) ([]byte, error) {
	upper := 2.0
	protocol := cfg.EffectiveAPIProtocol()
	if protocol == "anthropic-messages" {
		upper = 1
	}
	if math.IsNaN(cfg.Temperature) {
		return nil, errors.New("invalid AI temperature")
	}
	temperature := min(max(0, cfg.Temperature), upper)
	system := strings.TrimSpace(cfg.SystemPrompt + "\n\n" + req.SystemPrompt)
	messages := make([]chatMessage, 0, len(req.Messages)+2)
	if system != "" && protocol != "anthropic-messages" && protocol != "openai-responses" && protocol != "gemini-generate" {
		messages = append(messages, chatMessage{Role: "system", Content: system})
	}
	for _, msg := range req.Messages {
		role := strings.TrimSpace(msg.Role)
		if role != "user" && role != "assistant" {
			continue
		}
		if strings.TrimSpace(msg.Content) == "" {
			continue
		}
		messages = append(messages, chatMessage{Role: role, Content: msg.Content})
	}
	if len(req.Messages) == 0 || req.Prompt != "" {
		messages = append(messages, chatMessage{Role: "user", Content: req.Prompt})
	}
	payload := map[string]any{"model": cfg.Model, "messages": messages, "stream": true}
	switch protocol {
	case "anthropic-messages":
		payload["max_tokens"], payload["temperature"] = maxTokens, temperature
		if system != "" {
			payload["system"] = system
		}
	case "ollama-chat":
		options := map[string]any{"temperature": temperature}
		if req.MaxTokens > 0 || maxTokens == 1 {
			options["num_predict"] = maxTokens
		}
		payload["options"] = options
	case "openai-chat":
		model := strings.ToLower(cfg.Model[strings.LastIndex(cfg.Model, "/")+1:])
		if strings.HasPrefix(model, "gpt-5") || reasoningModel(model) {
			payload["max_completion_tokens"] = maxTokens
		} else {
			payload["temperature"] = temperature
			if req.MaxTokens > 0 || maxTokens == 1 {
				payload["max_tokens"] = maxTokens
			}
		}
	case "openai-responses":
		delete(payload, "messages")
		if system != "" {
			payload["instructions"] = system
		}
		payload["input"] = messages
		payload["max_output_tokens"], payload["store"] = max(16, maxTokens), false
	case "gemini-generate":
		return geminiPayload(messages, system, temperature, maxTokens)
	}
	return json.Marshal(payload)
}

func reasoningModel(model string) bool {
	for _, prefix := range []string{"o1", "o3", "o4"} {
		if model == prefix || strings.HasPrefix(model, prefix+"-") {
			return true
		}
	}
	return false
}

func StreamChat(ctx context.Context, cfg Config, req ChatRequest, onDelta func(string)) error {
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = defaultMaxTokens
	}
	return streamChat(ctx, cfg, req, maxTokens, onDelta)
}

func TestConnection(ctx context.Context, cfg Config) error {
	return streamChat(ctx, cfg, ChatRequest{Prompt: "Reply OK."}, 1, nil)
}

func streamChat(ctx context.Context, cfg Config, req ChatRequest, maxTokens int, onDelta func(string)) (err error) {
	secrets := cfg.Secrets()
	cfg = cfg.Normalize()
	cfg.Model = cfg.EffectiveModel(req.Fast)
	defer func() { err = safeAIError(ctx, err, append(secrets, cfg.Secrets()...)) }()
	validation := cfg
	if !math.IsNaN(validation.Temperature) {
		validation.Temperature = min(max(0, validation.Temperature), 2)
	}
	if err := validation.Validate(); err != nil {
		return err
	}
	if IsCLIProvider(cfg.Provider) {
		return runCLI(ctx, cfg, req, onDelta, maxTokens == 1)
	}
	endpoint, err := chatEndpoint(cfg)
	if err != nil {
		return err
	}
	if cfg.Model == "" || cfg.TimeoutSeconds < 1 {
		return errors.New("AI model and a positive timeout are required")
	}
	timeout := time.Duration(min(cfg.TimeoutSeconds, 86400)) * time.Second
	client, err := NewSafeStreamingHTTPClient(timeout, endpoint, true)
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()
	limitSecretRedirects(client, cfg)
	data, err := chatPayload(cfg, req, maxTokens)
	if err != nil {
		return err
	}
	streamCtx, streamCancel := context.WithCancel(ctx)
	defer streamCancel()
	request, err := http.NewRequestWithContext(streamCtx, http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	if cfg.EffectiveAPIProtocol() != "ollama-chat" {
		request.Header.Set("Accept", "text/event-stream")
	}
	setAPIHeaders(request, cfg)
	reportProgress(req.OnProgress, StreamProgress{Stage: StageConnecting})
	response, err := client.Do(request)
	if err != nil {
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() && !errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("%v: %w", err, context.DeadlineExceeded)
		}
		return err
	}
	defer response.Body.Close()
	stop := context.AfterFunc(ctx, func() { response.Body.Close() })
	defer stop()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return readHTTPError(response)
	}
	reportProgress(req.OnProgress, StreamProgress{Stage: StageThinking})
	body := newIdleTimeoutReader(response.Body, timeout, func() {
		streamCancel()
		_ = response.Body.Close()
	})
	return readStreamWithProgress(body, cfg.EffectiveAPIProtocol(), onDelta, req.OnProgress)
}

type idleTimeoutReader struct {
	reader   io.Reader
	timeout  time.Duration
	onIdle   func()
	timedOut atomic.Bool
}

func newIdleTimeoutReader(reader io.Reader, timeout time.Duration, onIdle func()) *idleTimeoutReader {
	return &idleTimeoutReader{reader: reader, timeout: timeout, onIdle: onIdle}
}

func (r *idleTimeoutReader) Read(p []byte) (int, error) {
	if r.timedOut.Load() {
		return 0, fmt.Errorf("AI stream idle timeout: %w", context.DeadlineExceeded)
	}
	if r.timeout <= 0 {
		return r.reader.Read(p)
	}
	timer := time.AfterFunc(r.timeout, func() {
		r.timedOut.Store(true)
		if r.onIdle != nil {
			r.onIdle()
		}
	})
	n, err := r.reader.Read(p)
	timer.Stop()
	if r.timedOut.Load() && err != nil && !errors.Is(err, io.EOF) {
		return n, fmt.Errorf("AI stream idle timeout: %w", context.DeadlineExceeded)
	}
	return n, err
}

func safeAIError(ctx context.Context, err error, secrets []string) error {
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err == nil {
		return nil
	}
	var httpErr *HTTPError
	if errors.As(err, &httpErr) {
		redacted := *httpErr
		redacted.detail = RedactError(errors.New(httpErr.detail), secrets...)
		redacted.Code = RedactError(errors.New(httpErr.Code), secrets...)
		return &redacted
	}
	message := RedactError(err, secrets...)
	for _, kind := range []error{ErrResponseTooLarge, context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, kind) {
			return redactedStreamError{message: message, kind: kind}
		}
	}
	return errors.New(message)
}

func setAPIHeaders(request *http.Request, cfg Config) {
	for name, value := range cfg.CustomHeaders {
		request.Header.Set(name, value)
	}
	if cfg.EffectiveAPIProtocol() == "anthropic-messages" {
		request.Header.Set("anthropic-version", "2023-06-01")
	}
	if cfg.APIKey != "" {
		switch cfg.EffectiveAuthStyle() {
		case "x-api-key", "x-goog-api-key":
			request.Header.Set(cfg.EffectiveAuthStyle(), cfg.APIKey)
		default:
			request.Header.Set("Authorization", "Bearer "+cfg.APIKey)
		}
	}
}

func limitSecretRedirects(client *http.Client, cfg Config) {
	if len(cfg.CustomHeaders) == 0 && cfg.APIKey == "" {
		return
	}
	check := client.CheckRedirect
	client.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		original := via[0].URL
		if request.URL.Host != original.Host || request.URL.Scheme != original.Scheme {
			return errors.New("AI endpoint credentials cannot cross origins")
		}
		return check(request, via)
	}
}

type ModelInfo struct {
	ID          string
	DisplayName string
}

type ModelCatalog struct {
	Models      []ModelInfo
	Unsupported bool
}

func ListModels(ctx context.Context, cfg Config) ([]string, error) {
	catalog, err := DiscoverModels(ctx, cfg)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(catalog.Models))
	for _, model := range catalog.Models {
		names = append(names, model.ID)
	}
	return names, nil
}

func DiscoverModels(ctx context.Context, cfg Config) (_ ModelCatalog, err error) {
	secrets := cfg.Secrets()
	cfg = cfg.Normalize()
	defer func() { err = safeAIError(ctx, err, append(secrets, cfg.Secrets()...)) }()
	if err := cfg.Validate(); err != nil {
		return ModelCatalog{}, err
	}
	if IsCLIProvider(cfg.Provider) {
		return discoverCLIModels(ctx, cfg)
	}
	endpoint, err := apiEndpoint(cfg, true)
	if err != nil {
		return ModelCatalog{}, err
	}
	client, err := NewSafeHTTPClient(time.Duration(min(cfg.TimeoutSeconds, 86400))*time.Second, endpoint, true)
	if err != nil {
		return ModelCatalog{}, err
	}
	defer client.CloseIdleConnections()
	limitSecretRedirects(client, cfg)
	if cfg.EffectiveAPIProtocol() == "gemini-generate" {
		return discoverGeminiModels(ctx, client, endpoint, cfg)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return ModelCatalog{}, err
	}
	setAPIHeaders(request, cfg)
	response, err := client.Do(request)
	if err != nil {
		return ModelCatalog{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return ModelCatalog{}, readHTTPError(response)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, (4<<20)+1))
	if err != nil {
		return ModelCatalog{}, err
	}
	var catalog struct {
		Data []struct {
			ID          string `json:"id"`
			DisplayName string `json:"display_name"`
			CamelName   string `json:"displayName"`
		} `json:"data"`
		Models []struct {
			Name  string `json:"name"`
			Model string `json:"model"`
		} `json:"models"`
	}
	if len(data) > 4<<20 || json.Unmarshal(data, &catalog) != nil {
		return ModelCatalog{}, errors.New("invalid or oversized AI model catalog")
	}
	byID := make(map[string]ModelInfo, len(catalog.Data)+len(catalog.Models))
	for _, model := range catalog.Data {
		id := strings.TrimSpace(model.ID)
		if !validModelID(id) {
			continue
		}
		display := strings.TrimSpace(model.DisplayName)
		if display == "" {
			display = strings.TrimSpace(model.CamelName)
		}
		if existing, ok := byID[id]; !ok || (existing.DisplayName == "" && display != "") {
			byID[id] = ModelInfo{ID: id, DisplayName: display}
		}
	}
	for _, model := range catalog.Models {
		id := strings.TrimSpace(model.Name)
		if id == "" {
			id = strings.TrimSpace(model.Model)
		}
		if !validModelID(id) {
			continue
		}
		if _, ok := byID[id]; !ok {
			byID[id] = ModelInfo{ID: id}
		}
	}
	ids := make([]string, 0, len(byID))
	for id := range byID {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	if len(ids) > maxDiscoveredModels {
		ids = ids[:maxDiscoveredModels]
	}
	result := make([]ModelInfo, 0, len(ids))
	for _, id := range ids {
		result = append(result, byID[id])
	}
	return ModelCatalog{Models: result}, nil
}

type redactedStreamError struct {
	message string
	kind    error
}

func (err redactedStreamError) Error() string        { return err.message }
func (err redactedStreamError) Is(target error) bool { return err.kind == target }

func readStream(body io.Reader, provider string, onDelta func(string)) error {
	return readStreamWithProgress(body, provider, onDelta, nil)
}

func readStreamWithProgress(body io.Reader, provider string, onDelta func(string), onProgress func(StreamProgress)) error {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 64<<10), maxStreamLine)
	var event string
	var data bytes.Buffer
	var finishedCleanly bool
	text := streamText{onDelta: onDelta, onProgress: onProgress}
	consume := func(payload []byte) (bool, error) {
		delta, reasoning, done, finished, err := decodeStreamChunk(provider, event, payload)
		if err != nil {
			return false, err
		}
		if finished {
			finishedCleanly = true
		}
		var progress StreamProgress
		if reasoning != "" {
			progress = StreamProgress{Stage: StageThinking, Reasoning: reasoning}
		}
		if err := text.write(delta, progress); err != nil {
			return false, err
		}
		return done, nil
	}
	for scanner.Scan() {
		line := scanner.Bytes()
		if (provider == "ollama" || provider == "ollama-chat") && len(bytes.TrimSpace(line)) != 0 {
			if done, err := consume(line); done || err != nil {
				if err != nil {
					return err
				}
				return text.finish()
			}
			continue
		}
		switch {
		case len(line) == 0:
			if data.Len() != 0 {
				if done, err := consume(data.Bytes()); done || err != nil {
					if err != nil {
						return err
					}
					return text.finish()
				}
				data.Reset()
			}
			event = ""
		case bytes.HasPrefix(line, []byte("event:")):
			event = strings.TrimSpace(string(line[len("event:"):]))
		case bytes.HasPrefix(line, []byte("data:")):
			payload := bytes.TrimSpace(line[len("data:"):])
			if data.Len() == 0 && (json.Valid(payload) || bytes.Equal(payload, []byte("[DONE]"))) {
				if done, err := consume(payload); done || err != nil {
					if err != nil {
						return err
					}
					return text.finish()
				}
				event = ""
				continue
			}
			if data.Len()+len(payload)+1 > maxStreamLine {
				return errors.New("AI stream event exceeds 512 KiB")
			}
			data.Write(payload)
			data.WriteByte('\n')
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if data.Len() != 0 {
		if done, err := consume(data.Bytes()); done || err != nil {
			if err != nil {
				return err
			}
			return text.finish()
		}
	}
	if finishedCleanly {
		return text.finish()
	}
	return io.ErrUnexpectedEOF
}

func decodeStreamChunk(provider, event string, data []byte) (string, string, bool, bool, error) {
	if (provider == "openai" || provider == "openai-chat") && bytes.Equal(data, []byte("[DONE]")) {
		return "", "", true, true, nil
	}
	var chunk struct {
		Type    string          `json:"type"`
		Done    bool            `json:"done"`
		Error   json.RawMessage `json:"error"`
		Delta   json.RawMessage `json:"delta"`
		Message json.RawMessage `json:"message"`
		Choices []struct {
			Delta struct {
				Role             string `json:"role"`
				Content          string `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
				Reasoning        string `json:"reasoning"`
			} `json:"delta"`
			Message      chatMessage `json:"message"`
			FinishReason string      `json:"finish_reason"`
		} `json:"choices"`
	}
	if json.Unmarshal(data, &chunk) != nil {
		return "", "", false, false, errors.New("invalid AI stream message")
	}
	if len(chunk.Error) != 0 && !bytes.Equal(chunk.Error, []byte("null")) || event == "error" || chunk.Type == "error" {
		return "", "", false, false, providerHTTPError(0, data)
	}
	switch provider {
	case "gemini-generate":
		return decodeGeminiChunk(data)
	case "openai-responses":
		kind := chunk.Type
		if kind == "" {
			kind = event
		}
		switch kind {
		case "response.output_text.delta", "response.refusal.delta":
			var delta string
			if json.Unmarshal(chunk.Delta, &delta) != nil {
				return "", "", false, false, errors.New("invalid AI Responses delta")
			}
			return delta, "", false, false, nil
		case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
			var reasoning string
			if json.Unmarshal(chunk.Delta, &reasoning) == nil {
				return "", reasoning, false, false, nil
			}
			return "", "", false, false, nil
		case "response.completed", "response.incomplete":
			return "", "", true, true, nil
		case "response.failed":
			return "", "", false, false, errors.New("AI Responses request failed")
		}
		return "", "", false, false, nil
	case "anthropic", "anthropic-messages":
		if chunk.Type == "content_block_delta" || event == "content_block_delta" {
			var delta struct {
				Type     string `json:"type"`
				Text     string `json:"text"`
				Thinking string `json:"thinking"`
			}
			if json.Unmarshal(chunk.Delta, &delta) != nil {
				return "", "", false, false, errors.New("invalid Anthropic delta")
			}
			if delta.Type == "thinking_delta" {
				return "", delta.Thinking, false, false, nil
			}
			return delta.Text, "", false, false, nil
		}
		done := chunk.Type == "message_stop" || event == "message_stop"
		return "", "", done, done, nil
	case "ollama", "ollama-chat":
		var message struct {
			Role     string `json:"role"`
			Content  string `json:"content"`
			Thinking string `json:"thinking"`
		}
		if len(chunk.Message) != 0 && json.Unmarshal(chunk.Message, &message) != nil {
			return "", "", false, false, errors.New("invalid Ollama message")
		}
		return message.Content, message.Thinking, chunk.Done, chunk.Done, nil
	default:
		if len(chunk.Choices) != 0 {
			choice := chunk.Choices[0]
			content := choice.Delta.Content
			if content == "" && choice.Message.Content != "" {
				content = choice.Message.Content
			}
			reasoning := choice.Delta.ReasoningContent
			if reasoning == "" {
				reasoning = choice.Delta.Reasoning
			}
			finished := choice.FinishReason != ""
			return content, reasoning, false, finished, nil
		}
		return "", "", false, false, nil
	}
}

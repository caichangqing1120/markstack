package aiclient

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"markstack/internal/childprocess"
)

const (
	maxDiscoveredModels = 2000
	maxModelOutput      = 16 << 20
	maxModelLine        = 1 << 20
	maxCodexModelPages  = 50
)

var (
	errCLIModelDiscovery    = errors.New("cli: model_discovery_failed")
	errCLIModelsUnsupported = errors.New("cli: model_discovery_unsupported")
)

var cliModelDiscoveryAdapters = map[string]func(context.Context, *cliRun) ([]ModelInfo, error){
	"codex-cli":       discoverCodexModels,
	"claude-code-cli": discoverClaudeModels,
	"opencode-cli":    discoverOpenCodeModels,
	"pi-cli":          discoverPiModels,
	"qoder-cli":       discoverQoderModels,
}

func validModelID(name string) bool {
	return name != "" && utf8.ValidString(name) && utf8.RuneCountInString(name) <= 200 &&
		!strings.ContainsFunc(name, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
}

func helpHasCommand(raw []byte, command string) bool {
	for line := range strings.SplitSeq(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && (fields[0] == command || len(fields) > 1 && fields[1] == command) {
			return true
		}
	}
	return false
}

// discoverCLIModels queries the installed CLI's metadata-only model catalog
// inside the isolated runtime environment. `default` always remains first so
// discovering a catalog never alters the CLI's default routing.
func discoverCLIModels(parent context.Context, cfg Config) (_ ModelCatalog, err error) {
	discover, ok := cliModelDiscoveryAdapters[cfg.Provider]
	if !ok {
		return ModelCatalog{}, errCLIIncompatible
	}
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	run, cleanup, err := setupCLIRun(ctx, cfg)
	if err != nil {
		return ModelCatalog{}, err
	}
	defer cleanup()
	defer func() { err = safeAIError(ctx, err, append(cfg.Secrets(), run.secrets...)) }()

	discovered, err := discover(ctx, run)
	if ctx.Err() != nil {
		return ModelCatalog{}, ctx.Err()
	}
	if errors.Is(err, errCLIModelsUnsupported) {
		return ModelCatalog{Models: []ModelInfo{{ID: "default"}}, Unsupported: true}, nil
	}
	if err != nil {
		return ModelCatalog{}, err
	}
	result := []ModelInfo{{ID: "default"}}
	seen := map[string]bool{"default": true}
	for _, info := range discovered {
		id := strings.TrimSpace(info.ID)
		if !validModelID(id) || seen[id] {
			continue
		}
		seen[id] = true
		result = append(result, ModelInfo{ID: id, DisplayName: strings.TrimSpace(info.DisplayName)})
		if len(result) > maxDiscoveredModels {
			return ModelCatalog{}, errCLIModelDiscovery
		}
	}
	return ModelCatalog{Models: result}, nil
}

func discoverCodexModels(parent context.Context, run *cliRun) ([]ModelInfo, error) {
	help, err := run.capture(parent, withCodexControls([]string{"--help"}, run.codexMCP))
	if err != nil {
		return nil, err
	}
	if !helpHasCommand(help, "app-server") {
		return nil, errCLIModelsUnsupported
	}
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()

	args := withCodexControls([]string{"app-server", "--listen", "stdio://"}, run.codexMCP)
	command := run.command(args)
	command.WaitDelay = 2 * time.Second
	stdin, err := command.StdinPipe()
	if err != nil {
		return nil, errCLIModelDiscovery
	}
	defer stdin.Close()
	stdout, err := command.StdoutPipe()
	if err != nil {
		return nil, errCLIModelDiscovery
	}
	defer stdout.Close()
	stderr := boundedCLIOutput{limit: 64 << 10}
	command.Stderr = &stderr

	terminate, err := childprocess.Start(command)
	if err != nil {
		return nil, errCLIModelDiscovery
	}
	kill := sync.OnceFunc(terminate)
	stop := context.AfterFunc(ctx, kill)
	defer stop()
	defer func() {
		cancel()
		kill()
		_ = command.Wait()
	}()

	models, err := readCodexModelCatalog(stdin, io.LimitReader(stdout, maxModelOutput))
	if parent.Err() != nil {
		return nil, parent.Err()
	}
	if errors.Is(err, errCLIModelsUnsupported) {
		return nil, err
	}
	if err != nil {
		if classified := classifyCLIError(stderr.String()); errors.Is(classified, errCLILogin) {
			return nil, classified
		}
		return nil, errCLIModelDiscovery
	}
	return models, nil
}

func readCodexModelCatalog(stdin io.Writer, stdout io.Reader) ([]ModelInfo, error) {
	requests, replies := json.NewEncoder(stdin), json.NewDecoder(stdout)
	if err := requests.Encode(map[string]any{
		"id":     1,
		"method": "initialize",
		"params": map[string]any{"clientInfo": map[string]string{"name": "markstack", "title": "MarkStack", "version": "1"}},
	}); err != nil {
		return nil, err
	}
	var models []ModelInfo
	seen := map[string]bool{"default": true}
	cursors := make(map[string]bool)
	pages := 0
	for id := 1; ; {
		var reply struct {
			ID     *int            `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
		}
		if err := replies.Decode(&reply); err != nil {
			return nil, err
		}
		if reply.ID == nil || *reply.ID != id {
			continue
		}
		if id > 1 && len(reply.Error) > 0 {
			var rpcError struct {
				Code int `json:"code"`
			}
			if json.Unmarshal(reply.Error, &rpcError) == nil && rpcError.Code == -32601 {
				return nil, errCLIModelsUnsupported
			}
		}
		if len(reply.Result) == 0 || len(reply.Error) > 0 {
			return nil, errCLIModelDiscovery
		}
		params := map[string]any{"includeHidden": false, "limit": 100}
		if id == 1 {
			if err := requests.Encode(map[string]string{"method": "initialized"}); err != nil {
				return nil, err
			}
		} else {
			pages++
			if pages > maxCodexModelPages {
				return nil, errCLIModelDiscovery
			}
			var page struct {
				Data []struct {
					Model       string `json:"model"`
					DisplayName string `json:"displayName"`
					Hidden      bool   `json:"hidden"`
				} `json:"data"`
				NextCursor string `json:"nextCursor"`
			}
			if json.Unmarshal(reply.Result, &page) != nil || page.Data == nil {
				return nil, errCLIModelDiscovery
			}
			for _, item := range page.Data {
				model := strings.TrimSpace(item.Model)
				if item.Hidden || !validModelID(model) || seen[model] {
					continue
				}
				seen[model] = true
				models = append(models, ModelInfo{ID: model, DisplayName: strings.TrimSpace(item.DisplayName)})
				if len(models) > maxDiscoveredModels {
					return nil, errCLIModelDiscovery
				}
			}
			if page.NextCursor == "" {
				return models, nil
			}
			if cursors[page.NextCursor] {
				return nil, errCLIModelDiscovery
			}
			cursors[page.NextCursor] = true
			params["cursor"] = page.NextCursor
		}
		id++
		if err := requests.Encode(map[string]any{"id": id, "method": "model/list", "params": params}); err != nil {
			return nil, err
		}
	}
}

func discoverClaudeModels(ctx context.Context, run *cliRun) ([]ModelInfo, error) {
	help, err := run.capture(ctx, append(run.settingsArgs(), "--help"))
	if err != nil {
		return nil, err
	}
	if !supportsCLIFlags(help, "--input-format") {
		return nil, errCLIModelsUnsupported
	}
	args := append(run.settingsArgs(),
		"--print", "--verbose",
		"--input-format", "stream-json",
		"--output-format", "stream-json",
		"--no-session-persistence",
		"--disable-slash-commands",
		"--strict-mcp-config", "--mcp-config", run.mcp,
		"--tools", "",
		"--permission-mode", "dontAsk",
	)
	first := map[string]any{
		"type":       "control_request",
		"request_id": "markstack-models",
		"request":    map[string]string{"subtype": "initialize"},
	}
	var models []ModelInfo
	err = queryCLIModelProtocol(ctx, run, args, first, func(raw []byte) (bool, error) {
		var response struct {
			Type     string `json:"type"`
			Response struct {
				ID       string `json:"request_id"`
				Subtype  string `json:"subtype"`
				Response struct {
					Models []struct {
						Value       string `json:"value"`
						DisplayName string `json:"displayName"`
					} `json:"models"`
				} `json:"response"`
			} `json:"response"`
		}
		if json.Unmarshal(raw, &response) != nil {
			return false, errCLIModelDiscovery
		}
		if response.Type != "control_response" || response.Response.ID != "markstack-models" {
			return false, nil
		}
		if response.Response.Subtype != "success" {
			return false, errCLIModelDiscovery
		}
		if response.Response.Response.Models == nil {
			return false, errCLIModelsUnsupported
		}
		for _, item := range response.Response.Response.Models {
			models = append(models, ModelInfo{
				ID:          strings.TrimSpace(item.Value),
				DisplayName: strings.TrimSpace(item.DisplayName),
			})
		}
		return true, nil
	})
	return models, err
}

func discoverOpenCodeModels(ctx context.Context, run *cliRun) ([]ModelInfo, error) {
	prefix := []string{"--pure"}
	if run.openV2 {
		prefix = []string{"--standalone"}
	}
	help, err := run.capture(ctx, append(slices.Clone(prefix), "--help"))
	if err != nil {
		return nil, err
	}
	if !helpHasCommand(help, "models") {
		return nil, errCLIModelsUnsupported
	}
	if _, err := run.capture(ctx, append(slices.Clone(prefix), "models", "--help")); err != nil {
		return nil, err
	}
	raw, err := run.captureLimited(ctx, 20*time.Second, maxModelOutput, append(slices.Clone(prefix), "models"))
	if err != nil {
		return nil, err
	}
	var models []ModelInfo
	for line := range strings.SplitSeq(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !validModelID(line) || !strings.Contains(line, "/") {
			return nil, errCLIModelDiscovery
		}
		models = append(models, ModelInfo{ID: line})
	}
	return models, nil
}

func discoverPiModels(ctx context.Context, run *cliRun) ([]ModelInfo, error) {
	run.isolation["PI_OFFLINE"] = "1"
	help, err := run.capture(ctx, append(slices.Clone(piIsolationFlags), "--help"))
	if err != nil {
		return nil, err
	}
	if !supportsCLIFlags(help, "--mode") {
		return nil, errCLIModelsUnsupported
	}
	args := append([]string{"--mode", "rpc"}, piIsolationFlags...)
	first := map[string]string{"id": "markstack-models", "type": "get_available_models"}
	var models []ModelInfo
	err = queryCLIModelProtocol(ctx, run, args, first, func(raw []byte) (bool, error) {
		var response struct {
			Type    string `json:"type"`
			ID      string `json:"id"`
			Success bool   `json:"success"`
			Error   string `json:"error"`
			Data    struct {
				Models []struct {
					Provider string `json:"provider"`
					ID       string `json:"id"`
					Name     string `json:"name"`
				} `json:"models"`
			} `json:"data"`
		}
		if json.Unmarshal(raw, &response) != nil {
			return false, errCLIModelDiscovery
		}
		if response.Type != "response" || response.ID != "markstack-models" {
			return false, nil
		}
		if !response.Success {
			if strings.HasPrefix(strings.ToLower(response.Error), "unknown command:") {
				return false, errCLIModelsUnsupported
			}
			return false, errCLIModelDiscovery
		}
		if response.Data.Models == nil {
			return false, errCLIModelsUnsupported
		}
		for _, item := range response.Data.Models {
			if validModelID(item.Provider) && validModelID(item.ID) {
				models = append(models, ModelInfo{
					ID:          item.Provider + "/" + item.ID,
					DisplayName: strings.TrimSpace(item.Name),
				})
			}
		}
		return true, nil
	})
	return models, err
}

func discoverQoderModels(ctx context.Context, run *cliRun) ([]ModelInfo, error) {
	run.isolation["NO_BROWSER"] = "1"
	run.isolation["NO_COLOR"] = "1"
	help, err := run.capture(ctx, append(run.settingsArgs(), "--help"))
	if err != nil {
		return nil, err
	}
	if !supportsCLIFlags(help, "--list-models") {
		return nil, errCLIModelsUnsupported
	}
	args := append(run.settingsArgs(), "--strict-mcp-config", "--mcp-config", run.mcp, "--tools", "", "--list-models")
	raw, err := run.captureLimited(ctx, 20*time.Second, maxModelOutput, args)
	if err != nil {
		return nil, err
	}
	return parseQoderModels(raw)
}

func parseQoderModels(raw []byte) ([]ModelInfo, error) {
	var parsed []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if json.Unmarshal(raw, &parsed) == nil && parsed != nil {
		models := make([]ModelInfo, 0, len(parsed))
		for _, item := range parsed {
			models = append(models, ModelInfo{
				ID:          strings.TrimSpace(item.ID),
				DisplayName: strings.TrimSpace(item.Name),
			})
		}
		return models, nil
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "MODEL" {
		return nil, errCLIModelDiscovery
	}
	var models []ModelInfo
	for _, line := range lines[1:] {
		entry := strings.TrimSpace(line)
		if entry == "" {
			continue
		}
		name, display := entry, ""
		if idx := strings.LastIndex(entry, " ("); idx >= 0 && strings.HasSuffix(entry, ")") {
			display = strings.TrimSpace(entry[:idx])
			name = entry[idx+2 : len(entry)-1]
			// Qoder abbreviates long custom keys with an ellipsis. Reject an
			// abbreviated selector rather than persist an uncallable model ID.
			if strings.HasSuffix(name, "…") {
				return nil, errCLIModelDiscovery
			}
		}
		if !validModelID(name) {
			return nil, errCLIModelDiscovery
		}
		models = append(models, ModelInfo{ID: name, DisplayName: display})
	}
	return models, nil
}

func queryCLIModelProtocol(ctx context.Context, run *cliRun, args []string, first any, receive func([]byte) (bool, error)) error {
	childCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	command := run.command(args)
	command.WaitDelay = 2 * time.Second
	stdin, err := command.StdinPipe()
	if err != nil {
		return errCLIModelDiscovery
	}
	defer stdin.Close()
	stdout, err := command.StdoutPipe()
	if err != nil {
		return errCLIModelDiscovery
	}
	defer stdout.Close()
	stderr := boundedCLIOutput{limit: 64 << 10}
	command.Stderr = &stderr

	terminate, err := childprocess.Start(command)
	if err != nil {
		return errCLIModelDiscovery
	}
	kill := sync.OnceFunc(terminate)
	stop := context.AfterFunc(childCtx, kill)
	defer stop()
	defer func() {
		cancel()
		kill()
		_ = command.Wait()
	}()

	if json.NewEncoder(stdin).Encode(first) != nil {
		return errCLIModelDiscovery
	}
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 4096), maxModelLine)
	total := 0
	for scanner.Scan() {
		line := scanner.Bytes()
		total += len(line) + 1
		if total > maxModelOutput {
			return errCLIModelDiscovery
		}
		if len(strings.TrimSpace(string(line))) == 0 {
			continue
		}
		if !json.Valid(line) {
			return errCLIModelDiscovery
		}
		done, err := receive(line)
		if err != nil {
			return err
		}
		if done {
			return nil
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if classified := classifyCLIError(stderr.String()); errors.Is(classified, errCLILogin) {
		return classified
	}
	return errCLIModelDiscovery
}

package aiclient

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

func (run *cliRun) copyClaudeCredentials(ctx context.Context, source, destination string) error {
	data, err := readCLIData(source, ".credentials.json", 1<<20)
	if err != nil {
		return err
	}
	if data == nil && source != "" {
		data = readClaudeKeychain(ctx)
	}
	if data == nil {
		return nil
	}
	var credentials struct {
		OAuth json.RawMessage `json:"claudeAiOauth"`
	}
	if json.Unmarshal(data, &credentials) != nil {
		return errCLIIncompatible
	}
	if len(credentials.OAuth) == 0 {
		return nil
	}
	var oauth map[string]any
	if json.Unmarshal(credentials.OAuth, &oauth) != nil || oauth == nil {
		return errCLIIncompatible
	}
	run.collectSecretStrings(oauth)
	_, err = writeCLIJSON(destination, ".credentials.json", credentials)
	return err
}
func (run *cliRun) copyPiCredentials(source, destination string) error {
	return copyPiCredentialsWithSecrets(source, destination, &run.secrets)
}
func copyPiCredentials(source, destination string) error {
	return copyPiCredentialsWithSecrets(source, destination, nil)
}
func copyPiCredentialsWithSecrets(source, destination string, secrets *[]string) error {
	for _, name := range []string{"auth.json", "models.json"} {
		data, err := readCLIData(source, name, 1<<20)
		if err != nil {
			return err
		}
		if data == nil {
			continue
		}
		var values map[string]any
		if json.Unmarshal(data, &values) != nil || values == nil || !piDataOnly(values) {
			return errCLIIncompatible
		}
		if secrets != nil {
			collectNestedSecrets(values, secrets)
		}
		if _, err := writeCLIJSON(destination, name, values); err != nil {
			return err
		}
	}
	return nil
}
func (run *cliRun) collectSecretStrings(value any) {
	collectNestedSecrets(value, &run.secrets)
}
func collectNestedSecrets(value any, secrets *[]string) {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			lower := strings.ToLower(key)
			if s, ok := child.(string); ok {
				if len(s) >= 8 && (strings.Contains(lower, "token") || strings.Contains(lower, "key") || strings.Contains(lower, "secret") || strings.Contains(lower, "auth")) {
					*secrets = append(*secrets, s)
				}
				continue
			}
			if lower == "headers" {
				if headers, ok := child.(map[string]any); ok {
					for _, raw := range headers {
						if s, ok := raw.(string); ok && len(s) >= 4 {
							*secrets = append(*secrets, s)
						}
					}
					continue
				}
			}
			collectNestedSecrets(child, secrets)
		}
	case []any:
		for _, child := range typed {
			collectNestedSecrets(child, secrets)
		}
	}
}

var codexProviderIDPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

// writeSanitizedCodexConfig preserves only non-executable model routing keys
// from ~/.codex/config.toml inside the isolated CODEX_HOME so custom Codex
// providers and model discovery work without inheriting user hooks, MCP
// servers, plugins, sandbox overrides, or approval policies.
func (run *cliRun) writeSanitizedCodexConfig(raw []byte, dir string, forwardEnv bool) error {
	if len(raw) == 0 {
		return nil
	}
	sanitized := run.sanitizeCodexConfig(raw, forwardEnv)
	if sanitized == "" {
		return nil
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(sanitized), 0600); err != nil {
		return errCLIIncompatible
	}
	return nil
}
func (run *cliRun) sanitizeCodexConfig(raw []byte, forwardEnv bool) string {
	var rootLines []string
	type providerSection struct {
		lines       []string
		httpHeaders []string
		queryParams []string
	}
	providers := make(map[string]*providerSection)
	var providerOrder []string
	ensureProvider := func(id string) *providerSection {
		if sec, ok := providers[id]; ok {
			return sec
		}
		sec := &providerSection{}
		providers[id] = sec
		providerOrder = append(providerOrder, id)
		return sec
	}

	sectionKind := "root" // "root", "provider", "headers", "query", "ignore"
	sectionProvider := ""

	for line := range strings.SplitSeq(string(raw), "\n") {
		trimmed := strings.TrimSpace(stripTOMLComment(line))
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "[[") {
			sectionKind, sectionProvider = "ignore", ""
			continue
		}
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			header := strings.TrimSpace(trimmed[1 : len(trimmed)-1])
			sectionKind, sectionProvider = parseCodexSectionHeader(header)
			if sectionProvider != "" {
				ensureProvider(sectionProvider)
			}
			continue
		}
		if sectionKind == "ignore" {
			continue
		}
		key, val, ok := strings.Cut(trimmed, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		if unquoted, err := parseTOMLString(key); err == nil {
			key = unquoted
		}
		switch sectionKind {
		case "root":
			switch key {
			case "model", "model_provider", "model_reasoning_effort", "openai_base_url":
				if str, err := parseTOMLString(val); err == nil && safeTOMLString(str) {
					rootLines = append(rootLines, key+" = "+strconv.Quote(str))
				}
			}
		case "provider":
			sec := ensureProvider(sectionProvider)
			switch key {
			case "name", "base_url", "wire_api", "env_key", "experimental_bearer_token":
				if str, err := parseTOMLString(val); err == nil && safeTOMLString(str) {
					sec.lines = append(sec.lines, key+" = "+strconv.Quote(str))
					if key == "experimental_bearer_token" && str != "" {
						run.secrets = append(run.secrets, str)
					}
					if key == "env_key" && forwardEnv && safeCodexForwardedEnvKey(str) {
						if envVal := os.Getenv(str); envVal != "" && !strings.ContainsAny(envVal, "\r\n\x00") {
							if run.isolation == nil {
								run.isolation = make(map[string]string)
							}
							run.isolation[str] = envVal
							run.secrets = append(run.secrets, envVal)
						}
					}
				}
			case "requires_openai_auth":
				if val == "true" || val == "false" {
					sec.lines = append(sec.lines, key+" = "+val)
				}
			case "http_headers":
				for _, entry := range parseTOMLInlineStringTable(val) {
					sec.httpHeaders = append(sec.httpHeaders, strconv.Quote(entry[0])+" = "+strconv.Quote(entry[1]))
					if entry[1] != "" {
						run.secrets = append(run.secrets, entry[1])
					}
				}
			case "query_params":
				for _, entry := range parseTOMLInlineStringTable(val) {
					sec.queryParams = append(sec.queryParams, strconv.Quote(entry[0])+" = "+strconv.Quote(entry[1]))
					if entry[1] != "" {
						run.secrets = append(run.secrets, entry[1])
					}
				}
			}
		case "headers":
			if safeTOMLString(key) && key != "" {
				if str, err := parseTOMLString(val); err == nil && safeTOMLString(str) {
					sec := ensureProvider(sectionProvider)
					sec.httpHeaders = append(sec.httpHeaders, strconv.Quote(key)+" = "+strconv.Quote(str))
					if str != "" {
						run.secrets = append(run.secrets, str)
					}
				}
			}
		case "query":
			if safeTOMLString(key) && key != "" {
				if str, err := parseTOMLString(val); err == nil && safeTOMLString(str) {
					sec := ensureProvider(sectionProvider)
					sec.queryParams = append(sec.queryParams, strconv.Quote(key)+" = "+strconv.Quote(str))
					if str != "" {
						run.secrets = append(run.secrets, str)
					}
				}
			}
		}
	}

	var out strings.Builder
	for _, line := range rootLines {
		out.WriteString(line)
		out.WriteByte('\n')
	}
	for _, id := range providerOrder {
		sec := providers[id]
		if len(sec.lines) == 0 && len(sec.httpHeaders) == 0 && len(sec.queryParams) == 0 {
			continue
		}
		if out.Len() > 0 {
			out.WriteByte('\n')
		}
		out.WriteString("[model_providers.")
		out.WriteString(strconv.Quote(id))
		out.WriteString("]\n")
		for _, line := range sec.lines {
			out.WriteString(line)
			out.WriteByte('\n')
		}
		if len(sec.httpHeaders) > 0 {
			out.WriteString("\n[model_providers.")
			out.WriteString(strconv.Quote(id))
			out.WriteString(".http_headers]\n")
			for _, line := range sec.httpHeaders {
				out.WriteString(line)
				out.WriteByte('\n')
			}
		}
		if len(sec.queryParams) > 0 {
			out.WriteString("\n[model_providers.")
			out.WriteString(strconv.Quote(id))
			out.WriteString(".query_params]\n")
			for _, line := range sec.queryParams {
				out.WriteString(line)
				out.WriteByte('\n')
			}
		}
	}
	return out.String()
}
func parseCodexSectionHeader(header string) (string, string) {
	parts := splitTOMLHeaderParts(header)
	if len(parts) < 2 || parts[0] != "model_providers" {
		return "ignore", ""
	}
	id := parts[1]
	if !codexProviderIDPattern.MatchString(id) {
		return "ignore", ""
	}
	if len(parts) == 2 {
		return "provider", id
	}
	if len(parts) == 3 {
		switch parts[2] {
		case "http_headers":
			return "headers", id
		case "query_params":
			return "query", id
		}
	}
	return "ignore", ""
}

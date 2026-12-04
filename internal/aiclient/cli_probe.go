package aiclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

var cliHelpFlag = regexp.MustCompile(`--[A-Za-z][A-Za-z0-9-]*`)

func supportsCLIFlags(data []byte, flags ...string) bool {
	found := make(map[string]bool)
	for _, flag := range cliHelpFlag.FindAll(data, -1) {
		found[string(flag)] = true
	}
	for _, flag := range flags {
		if !found[flag] {
			return false
		}
	}
	return true
}

func (run *cliRun) probe(ctx context.Context) error {
	if err := run.probeCapabilities(ctx); ctx.Err() != nil {
		return ctx.Err()
	} else {
		return err
	}
}

func (run *cliRun) probeCapabilities(ctx context.Context) error {
	switch run.cfg.Provider {
	case "claude-code-cli", "qoder-cli":
		args := run.settingsArgs()
		data, err := run.capture(ctx, append(args, "--help"))
		if err != nil && run.cfg.Provider == "qoder-cli" && unsupportedQoderScope(data) {
			run.qoderScope = "user"
			data, err = run.capture(ctx, append(run.settingsArgs(), "--help"))
		}
		flags := []string{"--setting-sources", "--settings", "--print", "--output-format", "--permission-mode", "--no-session-persistence", "--strict-mcp-config", "--mcp-config", "--tools"}
		if run.cfg.Provider == "claude-code-cli" {
			flags = append(flags, "--verbose", "--include-partial-messages", "--disable-slash-commands")
		}
		if err != nil || !supportsCLIFlags(data, flags...) {
			return errCLIIncompatible
		}
	case "codex-cli":
		if err := run.probeCodexInventory(ctx); err != nil {
			return err
		}
		data, err := run.capture(ctx, withCodexControls([]string{"features", "list"}))
		if err != nil || !validateCodexFeatures(data) {
			return errCLIIncompatible
		}
		data, err = run.capture(ctx, withCodexControls([]string{"exec", "--help"}, run.codexMCP))
		if err != nil || !supportsCLIFlags(data, "--ephemeral", "--json", "--sandbox", "--skip-git-repo-check") {
			return errCLIIncompatible
		}
	case "opencode-cli":
		return run.probeOpenCode(ctx)
	case "pi-cli":
		data, err := run.capture(ctx, append(slices.Clone(piIsolationFlags), "--help"))
		flags := append(slices.Clone(piIsolationFlags), "--print", "--mode")
		if err != nil || !supportsCLIFlags(data, flags...) {
			return errCLIIncompatible
		}
	default:
		return errCLIIncompatible
	}
	return nil
}

func (run *cliRun) probeCodexInventory(ctx context.Context) error {
	data, err := run.capture(ctx, withCodexControls([]string{"mcp", "list", "--json"}))
	if err != nil {
		return errCLIIncompatible
	}
	var ok bool
	run.codexMCP, ok = codexMCPOverride(data)
	if !ok {
		return errCLIIncompatible
	}
	data, err = run.capture(ctx, withCodexControls([]string{"mcp", "list", "--json"}, run.codexMCP))
	if err != nil || !codexMCPDisabled(data) {
		return errCLIIncompatible
	}
	return nil
}

func unsupportedQoderScope(data []byte) bool {
	message := strings.ToLower(string(data))
	return strings.Contains(message, "setting-sources") && (strings.Contains(message, "invalid") || strings.Contains(message, "empty") || strings.Contains(message, "argument"))
}

func validateCodexFeatures(data []byte) bool {
	controlled := make(map[string]bool)
	for _, setting := range codexControls {
		if name, ok := strings.CutPrefix(setting, "features."); ok {
			controlled[strings.TrimSuffix(name, "=false")] = true
		}
	}
	seen := make(map[string]bool)
	for line := range strings.SplitSeq(string(data), "\n") {
		columns := strings.Fields(line)
		if len(columns) == 0 || strings.EqualFold(columns[0], "feature") || strings.EqualFold(columns[0], "name") {
			continue
		}
		name, enabled := columns[0], columns[len(columns)-1]
		if len(columns) < 3 || seen[name] || (enabled != "true" && enabled != "false") || controlled[name] && enabled != "false" {
			return false
		}
		seen[name] = true
	}
	return seen["shell_tool"] && seen["hooks"] && seen["plugins"]
}

type codexMCPEntry struct {
	Name    string `json:"name"`
	Enabled *bool  `json:"enabled"`
}

func codexMCPEntries(data []byte) ([]codexMCPEntry, bool) {
	var entries []codexMCPEntry
	if json.Unmarshal(data, &entries) != nil || entries == nil || len(entries) > 512 {
		return nil, false
	}
	return entries, true
}

func codexMCPOverride(data []byte) (string, bool) {
	entries, ok := codexMCPEntries(data)
	if !ok {
		return "", false
	}
	names := make(map[string]bool, len(entries))
	var terms []string
	for _, entry := range entries {
		if entry.Name == "" || len(entry.Name) > 128 || names[entry.Name] ||
			strings.ContainsFunc(entry.Name, unicode.IsControl) || strings.ContainsAny(entry.Name, `\"{},=`) {
			return "", false
		}
		names[entry.Name] = true
		quoted := strconv.Quote(entry.Name)
		if strings.Contains(quoted, `\x`) {
			return "", false
		}
		terms = append(terms, quoted+"={enabled=false}")
	}
	slices.Sort(terms)
	return "mcp_servers={" + strings.Join(terms, ",") + "}", true
}

func codexMCPDisabled(data []byte) bool {
	entries, ok := codexMCPEntries(data)
	for _, entry := range entries {
		if entry.Enabled == nil || *entry.Enabled {
			return false
		}
	}
	return ok
}

func (run *cliRun) setOpenCodeConfig(v2 bool) {
	run.openV2 = v2
	config := `{"permission":"deny","mcp":{},"plugin":[],"agent":{"markstack":{"description":"Markdown editing assistant","mode":"primary","permission":"deny"}}}`
	if v2 {
		const rules = `[{"action":"*","resource":"*","effect":"deny"}]`
		config = `{"permissions":` + rules + `,"mcp":{"servers":{}},"agents":{"markstack":{"description":"Markdown editing assistant","mode":"primary","permissions":` + rules + `}}}`
	}
	for key, value := range map[string]string{"OPENCODE_CONFIG_CONTENT": config, "OPENCODE_DISABLE_PROJECT_CONFIG": "1",
		"OPENCODE_DISABLE_EXTERNAL_SKILLS": "1", "OPENCODE_DISABLE_CLAUDE_CODE": "1", "OPENCODE_DISABLE_AUTOUPDATE": "1",
		"OPENCODE_DISABLE_LSP_DOWNLOAD": "1", "OPENCODE_DISABLE_DEFAULT_PLUGINS": "1"} {
		run.isolation[key] = value
	}
}

func (run *cliRun) probeOpenCode(ctx context.Context) error {
	run.setOpenCodeConfig(false)
	data, err := run.capture(ctx, []string{"--help"})
	if err != nil {
		return err
	}
	if supportsCLIFlags(data, "--pure") {
		data, err := run.capture(ctx, []string{"debug", "config", "--pure"})
		if err != nil || !openCodeV1Denied(data) {
			return errCLIIncompatible
		}
		return nil
	}
	if !supportsCLIFlags(data, "--standalone") {
		return errCLIIncompatible
	}
	run.setOpenCodeConfig(true)
	data, err = run.capture(ctx, []string{"--standalone", "debug", "config"})
	if err != nil || !openCodeV2SourcesClean(data) {
		return errCLIIncompatible
	}
	data, err = run.capture(ctx, []string{"--standalone", "debug", "agents"})
	if err != nil || !openCodeV2Denied(data) {
		return errCLIIncompatible
	}
	return nil
}

func openCodeV2SourcesClean(data []byte) bool {
	var sources []struct {
		Info struct {
			MCP     map[string]json.RawMessage
			Plugin  []json.RawMessage
			Plugins []json.RawMessage
		}
	}
	if json.Unmarshal(data, &sources) != nil || len(sources) == 0 {
		return false
	}
	for _, source := range sources {
		if len(source.Info.Plugin) != 0 || len(source.Info.Plugins) != 0 {
			return false
		}
		for name, raw := range source.Info.MCP {
			if name != "servers" || !bytes.Equal(bytes.TrimSpace(raw), []byte("{}")) && !emptyJSONObject(raw) {
				return false
			}
		}
	}
	return true
}

func emptyJSONObject(data []byte) bool {
	var value map[string]json.RawMessage
	return json.Unmarshal(data, &value) == nil && value != nil && len(value) == 0
}

func openCodeV1Denied(data []byte) bool {
	var config struct {
		Permission json.RawMessage
		MCP        map[string]struct{ Enabled *bool }
		Plugin     []json.RawMessage
		Agent      map[string]struct{ Permission json.RawMessage }
	}
	if json.Unmarshal(data, &config) != nil || !onlyDeny(config.Permission) || len(config.Plugin) != 0 || !onlyDeny(config.Agent["markstack"].Permission) {
		return false
	}
	for _, server := range config.MCP {
		if server.Enabled == nil || *server.Enabled {
			return false
		}
	}
	return true
}

func onlyDeny(raw json.RawMessage) bool {
	if bytes.Equal(bytes.TrimSpace(raw), []byte(`"deny"`)) {
		return true
	}
	var rules map[string]json.RawMessage
	if json.Unmarshal(raw, &rules) != nil || !bytes.Equal(bytes.TrimSpace(rules["*"]), []byte(`"deny"`)) {
		return false
	}
	for _, rule := range rules {
		if !bytes.Equal(bytes.TrimSpace(rule), []byte(`"deny"`)) {
			return false
		}
	}
	return true
}

func openCodeV2Denied(data []byte) bool {
	var agents []struct {
		ID          string
		Permissions []struct{ Action, Resource, Effect string }
	}
	if json.Unmarshal(data, &agents) != nil {
		return false
	}
	for _, agent := range agents {
		if agent.ID != "markstack" {
			continue
		}
		hasWildcard := false
		allDeny := len(agent.Permissions) > 0
		for _, rule := range agent.Permissions {
			if rule.Effect != "deny" {
				allDeny = false
				break
			}
			if rule.Action == "*" && rule.Resource == "*" {
				hasWildcard = true
			}
		}
		if allDeny && hasWildcard {
			return true
		}
	}
	return false
}

func (run *cliRun) checkLogin(ctx context.Context) error {
	var args []string
	switch run.cfg.Provider {
	case "claude-code-cli":
		args = append(run.settingsArgs(), "auth", "status", "--json")
	case "qoder-cli":
		args = append(run.settingsArgs(), "status", "-o", "json")
	case "codex-cli":
		args = withCodexControls([]string{"login", "status"}, run.codexMCP)
	default:
		return nil
	}
	data, err := run.capture(ctx, args)
	if err != nil {
		return err
	}
	if run.cfg.Provider == "codex-cli" {
		return nil
	}
	var status struct {
		LoggedIn      bool `json:"loggedIn"`
		LoggedInSnake bool `json:"logged_in"`
		Authenticated bool `json:"authenticated"`
		Status        string
	}
	if json.Unmarshal(data, &status) != nil {
		return fmt.Errorf("%w: invalid login status", errCLIIncompatible)
	}
	if status.LoggedIn || status.LoggedInSnake || status.Authenticated || strings.EqualFold(status.Status, "logged_in") {
		return nil
	}
	return errCLILogin
}

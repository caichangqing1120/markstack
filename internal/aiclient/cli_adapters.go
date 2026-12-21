package aiclient

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

var piIsolationFlags = []string{"--no-extensions", "--no-builtin-tools", "--no-skills", "--no-prompt-templates", "--no-context-files", "--no-approve", "--no-session"}

var codexControls = []string{
	"features.goals=false", "features.view_image=false", "tools.experimental_request_user_input.enabled=false",
	"features.shell_tool=false", "features.apply_patch_freeform=false", "features.js_repl=false",
	"features.multi_agent=false", "features.collab=false", "features.multi_agent_v2=false",
	"features.apps=false", "features.connectors=false", "features.plugins=false", "features.plugin_hooks=false",
	"features.hooks=false", "features.codex_hooks=false", "features.browser_use=false", "features.computer_use=false",
	"features.memory_tool=false", "features.imagegenext=false", "features.request_permissions=false",
	"features.code_mode=false", `web_search="disabled"`, "notify=[]", "hooks={}", `approval_policy="never"`,
	"features.shell_snapshot=false", "features.daemon_auto_start=false",
	"features.skill_mcp_dependency_install=false", "features.remote_plugin=false", "features.browser_use_external=false",
}

func (run *cliRun) prepare(ctx context.Context) error {
	home, _ := os.UserHomeDir()
	if os.Getenv("VIVA_HEADLESS") == "1" {
		home = ""
	}
	private, err := run.privateDir("home")
	if err != nil {
		return err
	}
	run.isolation = map[string]string{
		"HOME": private, "USERPROFILE": private, "XDG_CONFIG_HOME": filepath.Join(private, ".config"),
		"XDG_DATA_HOME": filepath.Join(private, ".local", "share"), "XDG_CACHE_HOME": filepath.Join(private, ".cache"),
		"XDG_STATE_HOME": filepath.Join(private, ".local", "state"), "XDG_CONFIG_DIRS": filepath.Join(private, ".config"),
		"XDG_RUNTIME_DIR": private,
		"XDG_DATA_DIRS":   filepath.Join(private, ".local", "share"), "APPDATA": private, "LOCALAPPDATA": private,
		"TMPDIR": private, "TEMP": private, "TMP": private,
	}
	var source string
	switch run.cfg.Provider {
	case "claude-code-cli", "qoder-cli":
		isClaude := run.cfg.Provider == "claude-code-cli"
		name, variable := ".qoder", "QODER_CONFIG_DIR"
		if isClaude {
			if !claudeManagedConfigAbsent(home) {
				return errCLIManagedSettings
			}
			name, variable = ".claude", "CLAUDE_CONFIG_DIR"
		}
		dir, err := run.privateDir(name)
		if err != nil {
			return err
		}
		run.isolation[variable] = dir
		if home != "" {
			source = filepath.Join(home, name)
		}
		if isClaude {
			if err := run.copyClaudeCredentials(ctx, source, dir); err != nil {
				return err
			}
		} else {
			if err := copyCLIData(source, dir, ".credentials.json", "credentials.json", "auth.json", "oauth.json"); err != nil {
				return err
			}
		}
		run.settings, err = writeCLIJSON(dir, "settings.json", run.filteredSettings(source, isClaude))
		if err != nil {
			return err
		}
		run.mcp, err = writeCLIJSON(run.root, "mcp.json", map[string]any{"mcpServers": map[string]any{}})
		for key, value := range map[string]string{"CLAUDE_CODE_ENABLE_EXPERIMENTAL_ADVISOR_TOOL": "0", "ENABLE_TOOL_SEARCH": "false",
			"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1", "DISABLE_AUTOUPDATER": "1", "DISABLE_TELEMETRY": "1"} {
			run.isolation[key] = value
		}
		return err
	case "codex-cli":
		dir, err := run.privateDir("codex")
		if err != nil {
			return err
		}
		run.isolation["CODEX_HOME"] = dir
		if home != "" {
			source = filepath.Join(home, ".codex")
		}
		rawConfig, err := readCLIData(source, "config.toml", 128<<10)
		if err != nil {
			return err
		}
		if err := run.writeSanitizedCodexConfig(rawConfig, dir, home != ""); err != nil {
			return err
		}
		return copyCLIData(source, dir, "auth.json")
	case "opencode-cli":
		dataDir := filepath.Join(run.isolation["XDG_DATA_HOME"], "opencode")
		if err := os.MkdirAll(dataDir, 0700); err != nil {
			return errCLIIncompatible
		}
		if home != "" {
			source = os.Getenv("XDG_DATA_HOME")
			if !filepath.IsAbs(source) {
				source = filepath.Join(home, ".local", "share")
			}
			source = filepath.Join(source, "opencode")
		}
		return copyCLIData(source, dataDir, "auth.json", "opencode.db", "opencode.db-wal")
	case "pi-cli":
		dir, err := run.privateDir("pi-agent")
		if err != nil {
			return err
		}
		run.isolation["PI_CODING_AGENT_DIR"] = dir
		run.isolation["PI_SKIP_VERSION_CHECK"] = "1"
		run.isolation["PI_TELEMETRY"] = "0"
		if home != "" {
			source = filepath.Join(home, ".pi", "agent")
		}
		if err := run.copyPiCredentials(source, dir); err != nil {
			return err
		}
		settings := map[string]string{}
		if values := readCLISettings(source); values != nil {
			for _, key := range []string{"defaultProvider", "defaultModel", "defaultThinkingLevel"} {
				if value, ok := values[key].(string); ok {
					settings[key] = value
				}
			}
		}
		_, err = writeCLIJSON(dir, "settings.json", settings)
		return err
	}
	return errCLIIncompatible
}

func splitTOMLHeaderParts(header string) []string {
	var parts []string
	var cur strings.Builder
	inQuote := byte(0)
	escaped := false
	flush := func() {
		part := strings.TrimSpace(cur.String())
		cur.Reset()
		if unquoted, err := parseTOMLString(part); err == nil {
			part = unquoted
		}
		parts = append(parts, part)
	}
	for i := 0; i < len(header); i++ {
		ch := header[i]
		if inQuote != 0 {
			cur.WriteByte(ch)
			if inQuote == '"' && escaped {
				escaped = false
			} else if inQuote == '"' && ch == '\\' {
				escaped = true
			} else if ch == inQuote {
				inQuote = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			inQuote = ch
			cur.WriteByte(ch)
			continue
		}
		if ch == '.' {
			flush()
			continue
		}
		cur.WriteByte(ch)
	}
	flush()
	return parts
}

func stripTOMLComment(line string) string {
	inQuote := byte(0)
	escaped := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if inQuote != 0 {
			if inQuote == '"' && escaped {
				escaped = false
			} else if inQuote == '"' && ch == '\\' {
				escaped = true
			} else if ch == inQuote {
				inQuote = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			inQuote = ch
		} else if ch == '#' {
			return line[:i]
		}
	}
	return line
}

func parseTOMLString(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
		return strconv.Unquote(raw)
	}
	if len(raw) >= 2 && raw[0] == '\'' && raw[len(raw)-1] == '\'' && !strings.Contains(raw[1:len(raw)-1], "'") {
		return raw[1 : len(raw)-1], nil
	}
	return "", errCLIIncompatible
}

func safeTOMLString(value string) bool {
	return len(value) <= 2048 && !strings.ContainsFunc(value, unicode.IsControl)
}

func parseTOMLInlineStringTable(raw string) [][2]string {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "{") || !strings.HasSuffix(raw, "}") {
		return nil
	}
	inner := strings.TrimSpace(raw[1 : len(raw)-1])
	if inner == "" {
		return nil
	}
	var pairs [][2]string
	var item strings.Builder
	inQuote := byte(0)
	escaped := false
	addPair := func(chunk string) {
		k, v, ok := strings.Cut(strings.TrimSpace(chunk), "=")
		if !ok {
			return
		}
		k = strings.TrimSpace(k)
		if unq, err := parseTOMLString(k); err == nil {
			k = unq
		}
		vStr, err := parseTOMLString(v)
		if err != nil || k == "" || !safeTOMLString(k) || !safeTOMLString(vStr) {
			return
		}
		pairs = append(pairs, [2]string{k, vStr})
	}
	for i := 0; i < len(inner); i++ {
		ch := inner[i]
		if inQuote != 0 {
			item.WriteByte(ch)
			if inQuote == '"' && escaped {
				escaped = false
			} else if inQuote == '"' && ch == '\\' {
				escaped = true
			} else if ch == inQuote {
				inQuote = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			inQuote = ch
			item.WriteByte(ch)
		} else if ch == ',' {
			addPair(item.String())
			item.Reset()
		} else {
			item.WriteByte(ch)
		}
	}
	if item.Len() > 0 {
		addPair(item.String())
	}
	return pairs
}

func safeCodexForwardedEnvKey(key string) bool {
	if len(key) == 0 || len(key) > 64 || !envName.MatchString(key) {
		return false
	}
	upper := strings.ToUpper(key)
	if proxyOrCA(upper) {
		return false
	}
	switch upper {
	case "PATH", "HOME", "USER", "LOGNAME", "USERPROFILE", "APPDATA", "LOCALAPPDATA",
		"SYSTEMROOT", "WINDIR", "COMSPEC", "PATHEXT", "TMP", "TEMP", "TMPDIR",
		"NODE_OPTIONS", "NODE_PATH", "PYTHONPATH", "RUBYOPT", "PERL5OPT", "BASH_ENV", "ENV", "SHELLOPTS":
		return false
	}
	for _, prefix := range []string{"LD_", "DYLD_", "CODEX_", "CLAUDE_", "OPENCODE_", "PI_", "QODER_", "MARKSTACK_", "XDG_", "GIT_", "SSH_", "SSL_"} {
		if strings.HasPrefix(upper, prefix) {
			return false
		}
	}
	return true
}

func piDataOnly(value any) bool {
	switch typed := value.(type) {
	case string:
		return !strings.HasPrefix(strings.TrimSpace(typed), "!") && !strings.ContainsRune(typed, 0)
	case map[string]any:
		for key, child := range typed {
			switch key {
			case "__proto__", "prototype", "constructor":
				return false
			}
			if !piDataOnly(child) {
				return false
			}
		}
	case []any:
		for _, child := range typed {
			if !piDataOnly(child) {
				return false
			}
		}
	}
	return true
}

func (run *cliRun) privateDir(name string) (string, error) {
	dir := filepath.Join(run.root, name)
	if err := os.Mkdir(dir, 0700); err != nil {
		return "", errCLIIncompatible
	}
	return dir, nil
}

func writeCLIJSON(dir, name string, value any) (string, error) {
	data, err := json.Marshal(value)
	path := filepath.Join(dir, name)
	if err != nil || os.WriteFile(path, data, 0600) != nil {
		return "", errCLIIncompatible
	}
	return path, nil
}

func readCLIData(dir, name string, limit int64) ([]byte, error) {
	if dir == "" {
		return nil, nil
	}
	path := filepath.Join(dir, name)
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errCLIIncompatible
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, errCLIIncompatible
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, errCLIIncompatible
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, errCLIIncompatible
	}
	return data, nil
}

func copyCLIData(source, destination string, names ...string) error {
	for _, name := range names {
		limit := int64(1 << 20)
		if strings.Contains(name, ".db") {
			limit = 64 << 20
		}
		data, err := readCLIData(source, name, limit)
		if err != nil || (data != nil && os.WriteFile(filepath.Join(destination, name), data, 0600) != nil) {
			return errCLIIncompatible
		}
	}
	return nil
}

func readCLISettings(source string) map[string]any {
	data, err := readCLIData(source, "settings.json", 128<<10)
	var values map[string]any
	if err != nil || json.Unmarshal(data, &values) != nil {
		return nil
	}
	return values
}

func (run *cliRun) filteredSettings(source string, claude bool) map[string]any {
	values := readCLISettings(source)
	settings := map[string]any{"disableAllHooks": true, "enabledPlugins": map[string]bool{}}
	if claude {
		settings["disableClaudeAiConnectors"] = true
	}
	if model, ok := values["model"].(string); ok {
		settings["model"] = model
	}
	env := make(map[string]string)
	if sourceEnv, ok := values["env"].(map[string]any); ok {
		for name, raw := range sourceEnv {
			upper := strings.ToUpper(name)
			switch upper {
			case "ANTHROPIC_CONFIG_DIR", "ANTHROPIC_PROFILE":
				continue
			}
			if !proxyOrCA(upper) && !strings.HasPrefix(upper, "ANTHROPIC_") && !strings.HasPrefix(upper, "CLAUDE_CODE_USE_") && !(strings.HasPrefix(upper, "QODER_") && !claude && (upper == "QODER_API_KEY" || upper == "QODER_BASE_URL")) {
				continue
			}
			if value, ok := raw.(string); ok && envName.MatchString(name) && !strings.ContainsAny(value, "\r\n\x00") {
				env[upper] = value
				run.secrets = append(run.secrets, value)
			}
		}
	}
	for name, value := range run.cfg.CLIEnv {
		env[strings.ToUpper(name)] = value
	}
	if claude {
		env["CLAUDE_CODE_ENABLE_EXPERIMENTAL_ADVISOR_TOOL"] = "0"
		settings["CLAUDE_CODE_ENABLE_EXPERIMENTAL_ADVISOR_TOOL"] = "0"
	}
	settings["env"] = env
	return settings
}

func (run *cliRun) settingsArgs() []string {
	return []string{"--setting-sources", run.qoderScope, "--settings", run.settings}
}

func withCodexControls(args []string, extra ...string) []string {
	for _, group := range [][]string{extra, codexControls} {
		for _, setting := range group {
			if setting != "" {
				args = append(args, "-c", setting)
			}
		}
	}
	return args
}

func (run *cliRun) chatCommand(req ChatRequest) ([]string, string) {
	instructions := strings.TrimSpace(run.cfg.SystemPrompt + "\n\n" + req.SystemPrompt)
	var body strings.Builder
	if len(req.Messages) > 0 {
		body.WriteString("Instructions:\n")
		body.WriteString(instructions)
		body.WriteString("\n\nConversation:\n")
		for _, msg := range req.Messages {
			if strings.TrimSpace(msg.Content) == "" {
				continue
			}
			label := "User"
			if msg.Role == "assistant" {
				label = "Assistant"
			}
			body.WriteString(label)
			body.WriteString(":\n")
			body.WriteString(msg.Content)
			body.WriteString("\n\n")
		}
		if req.Prompt != "" {
			body.WriteString("User:\n")
			body.WriteString(req.Prompt)
			body.WriteString("\n")
		}
	} else {
		body.WriteString("Instructions:\n")
		body.WriteString(instructions)
		body.WriteString("\n\nUser request:\n")
		body.WriteString(req.Prompt)
	}
	prompt := body.String()
	var args []string
	model := run.cfg.Model
	withModel := func() {
		if model != "" && model != "default" {
			args = append(args, "--model="+model)
		}
	}
	switch run.cfg.Provider {
	case "claude-code-cli", "qoder-cli":
		permission := "dontAsk"
		args = append(run.settingsArgs(), "--print", "--output-format", "stream-json")
		if run.cfg.Provider == "claude-code-cli" {
			args = append(args, "--verbose", "--include-partial-messages", "--disable-slash-commands")
		} else {
			permission = "dont_ask"
		}
		args = append(args, "--no-session-persistence", "--strict-mcp-config", "--mcp-config", run.mcp, "--tools", "", "--permission-mode", permission)
		withModel()
		return args, prompt
	case "codex-cli":
		args = withCodexControls([]string{"exec", "--json", "--ephemeral", "--skip-git-repo-check", "--sandbox", "read-only"}, run.codexMCP)
		withModel()
		return append(args, "-"), prompt
	case "opencode-cli":
		if run.openV2 {
			args = []string{"--standalone", "run", "--format", "json", "--agent", "markstack", "--title", "MarkStack"}
		} else {
			args = []string{"run", "--pure", "--format", "json", "--agent", "markstack"}
		}
		withModel()
		return args, prompt
	case "pi-cli":
		args = append([]string{"--print", "--mode", "json"}, piIsolationFlags...)
		withModel()
		return args, prompt
	}
	return nil, ""
}

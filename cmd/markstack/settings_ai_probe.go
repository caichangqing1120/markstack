package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/vivaui/viva/gfx"
	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/aiclient"
	"markstack/internal/mcpbridge"
	"markstack/internal/mcpclient"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

func (ctrl aiController) testAIProvider() {
	form := ctrl.state.ai.form
	if form == nil || form.composing() {
		return
	}
	var cfg aiclient.Config
	if form.subview == aiSubviewProvider {
		var err error
		_, cfg, err = ctrl.aiProviderEditorDraft()
		if err != nil {
			ctrl.aiMCPFeedback(err.Error())
			return
		}
		if !aiclient.IsCLIProvider(cfg.Provider) && cfg.Model == "" {
			// When testing an unsaved API provider before selecting a model, verify endpoint & credentials via DiscoverModels.
			ctrl.runAIMCPCheck(ctrl.state.local("正在测试连接…", "Testing connection…"), func(ctx context.Context) (string, error) {
				catalog, err := aiclient.DiscoverModels(ctx, cfg)
				if err != nil {
					return "", err
				}
				return strconv.Itoa(len(catalog.Models)), nil
			}, func(count string) string {
				return fmt.Sprintf(ctrl.state.local("连接成功 · 探测到 %s 个模型", "Connection successful · %s models discovered"), count)
			}, cfg.Secrets()...)
			return
		}
	} else {
		if !ctrl.state.ai.aiEnabled() {
			return
		}
		cfg = ctrl.state.ai.config
	}
	ctrl.testAIMCPConnection(func(ctx context.Context) (string, error) {
		return "", aiclient.TestConnection(ctx, cfg)
	}, cfg.Secrets()...)
}

func (ctrl aiController) testExternalMCPSource(index int) {
	if ctrl.state.ai.form == nil || index < 0 || index >= len(ctrl.state.ai.config.MCPServers) {
		return
	}
	cfg := ctrl.state.ai.config.MCPServers[index]
	if ctrl.state.mcp.runtime.ClientManager == nil {
		ctrl.state.mcp.runtime.ClientManager = new(mcpclient.Manager)
	}
	manager := ctrl.state.mcp.runtime.ClientManager
	ctrl.testAIMCPConnection(func(ctx context.Context) (string, error) {
		count, err := manager.TestServer(ctx, cfg)
		return strconv.Itoa(count), err
	}, ctrl.state.ai.config.Secrets()...)
}

func (ctrl aiController) testAIMCPConnection(test func(context.Context) (string, error), secrets ...string) {
	ctrl.runAIMCPCheck(ctrl.state.local("正在测试连接…", "Testing connection…"), test, func(count string) string {
		message := ctrl.state.local("连接成功", "Connection successful")
		if count != "" {
			message = fmt.Sprintf(ctrl.state.local("连接成功 · 可用资源 %s", "Connection successful · %s resources available"), count)
		}
		return message
	}, secrets...)
}

func (ctrl aiController) runAIMCPCheck(pending string, test func(context.Context) (string, error), success func(string) string, secrets ...string) {
	form := ctrl.state.ai.form
	if form.cancelTest != nil {
		form.cancelTest()
	}
	form.testSequence++
	form.lastLatencyMs = 0
	sequence := form.testSequence
	ctx, cancel := context.WithCancel(context.Background())
	form.cancelTest = cancel
	ctrl.aiMCPFeedback(pending)
	started := time.Now()
	if !ctrl.startAIMCPWork(func(lifetime context.Context) {
		stop := context.AfterFunc(lifetime, cancel)
		defer stop()
		defer cancel()
		count, err := test(ctx)
		elapsed := max(int64(1), time.Since(started).Milliseconds())
		_ = ctrl.state.dispatchUI(ctx, func() {
			if ctrl.state.ai.form != form || form.testSequence != sequence {
				return
			}
			form.cancelTest = nil
			if err != nil {
				form.lastLatencyMs = 0
				ctrl.aiMCPFeedback(boundedProposalLabel(aiclient.RedactError(err, secrets...)))
			} else {
				form.lastLatencyMs = elapsed
				ctrl.aiMCPFeedback(success(count))
			}
		})
	}) {
		cancel()
		form.cancelTest = nil
		if form.feedback == pending {
			ctrl.aiMCPFeedback("")
		}
	}
}

func (ctrl aiController) detectCLI() {
	form := ctrl.state.ai.form
	if form == nil {
		return
	}
	provider, customPath := form.provider, form.value(aiCLIPathID)
	form.detectSequence++
	sequence := form.detectSequence
	form.lastDetectedCLI = provider + "\x00" + customPath
	pending := ctrl.state.local("正在查找程序…", "Looking for the executable…")
	form.cliDetection = pending
	if !ctrl.startAIMCPWork(func(ctx context.Context) {
		path, err := aiclient.CLIExecutablePath(provider, customPath)
		_ = ctrl.state.dispatchUI(ctx, func() {
			if ctrl.state.ai.form != form || form.detectSequence != sequence || provider != form.provider || customPath != form.value(aiCLIPathID) {
				return
			}
			if err != nil {
				form.cliDetection = ctrl.state.local("未找到程序，请手动填写路径", "Executable not found. Enter its path.")
				ctrl.state.invalidator.Invalidate()
				return
			}
			form.cliDetection = fmt.Sprintf(ctrl.state.local("已找到：%s", "Found: %s"), path)
			ctrl.state.invalidator.Invalidate()
		})
	}) {
		if form.cliDetection == pending {
			form.cliDetection = ""
		}
	}
}

func (ctrl aiController) autoFetchCLIModelsForActive() {
	form := ctrl.state.ai.form
	cfg := ctrl.state.ai.config
	if form == nil || !aiclient.IsCLIProvider(cfg.Provider) || form.modelFetching || len(form.models) > 0 {
		return
	}
	if os.Getenv("VIVA_HEADLESS") == "1" && os.Getenv("MARKSTACK_AI_CONFIG_PATH") == "" && os.Getenv("MARKSTACK_MCP_RUNTIME_PATH") == "" {
		return
	}
	form.detectSequence++
	sequence := form.detectSequence
	provider, customPath := cfg.Provider, cfg.CLIPath
	ctrl.startAIMCPWork(func(ctx context.Context) {
		_, err := aiclient.CLIExecutablePath(provider, customPath)
		if err != nil {
			return
		}
		_ = ctrl.state.dispatchUI(ctx, func() {
			if ctrl.state.ai.form != form || form.detectSequence != sequence || ctrl.state.ai.config.Provider != provider || ctrl.state.ai.config.CLIPath != customPath {
				return
			}
			ctrl.fetchAIModels(true)
		})
	})
}

func (ctrl aiController) fetchAIModels(auto bool) {
	form := ctrl.state.ai.form
	if form == nil {
		return
	}
	if !auto && form.modelFetching && form.cancelModelFetch != nil {
		form.cancelModelFetch()
		form.cancelModelFetch = nil
		form.modelFetching = false
		form.modelSequence++
		form.modelFetchErr = false
		form.modelFetchStatus = ctrl.state.local("已取消模型探测", "Model discovery cancelled")
		ctrl.aiMCPFeedback(form.modelFetchStatus)
		return
	}
	if !ctrl.state.ai.aiEnabled() {
		return
	}
	cfg := ctrl.state.ai.config
	if form.cancelModelFetch != nil {
		form.cancelModelFetch()
	}
	form.modelSequence++
	sequence := form.modelSequence
	ctx, cancel := context.WithCancel(context.Background())
	form.cancelModelFetch = cancel
	form.modelFetching = true
	form.modelFetchErr = false
	pending := ctrl.state.local("正在探测模型…", "Discovering models…")
	form.modelFetchStatus = pending
	if !auto {
		ctrl.aiMCPFeedback(pending)
	} else {
		ctrl.state.invalidator.Invalidate()
	}
	secrets := cfg.Secrets()
	isCLI := aiclient.IsCLIProvider(cfg.Provider)
	if !ctrl.startAIMCPWork(func(lifetime context.Context) {
		stop := context.AfterFunc(lifetime, cancel)
		defer stop()
		defer cancel()
		catalog, err := aiclient.DiscoverModels(ctx, cfg)
		_ = ctrl.state.dispatchUI(ctx, func() {
			if ctrl.state.ai.form != form || form.modelSequence != sequence {
				return
			}
			form.cancelModelFetch = nil
			form.modelFetching = false
			if err != nil {
				if errors.Is(err, context.Canceled) {
					if form.modelFetchStatus == pending {
						form.modelFetchStatus = ""
					}
					ctrl.state.invalidator.Invalidate()
					return
				}
				form.modelFetchErr = true
				form.modelFetchStatus = boundedProposalLabel(aiclient.RedactError(err, secrets...))
				if !auto {
					ctrl.aiMCPFeedback(form.modelFetchStatus)
				} else {
					ctrl.state.invalidator.Invalidate()
				}
				return
			}
			form.models = catalog.Models
			ctrl.state.ai.cacheAIModels(cfg, catalog.Models)
			form.modelPage = 0
			form.modelSearchLast = ""
			form.setField(aiModelSearchID, "")
			form.modelFetchErr = false
			switch {
			case catalog.Unsupported:
				form.modelFetchStatus = ctrl.state.local("当前 CLI 版本不支持列出模型，可使用 default 或手动输入", "This CLI version cannot list models; use default or enter an ID")
			case isCLI:
				extra := len(catalog.Models)
				for _, item := range catalog.Models {
					if item.ID == "default" {
						extra--
						break
					}
				}
				if extra > 0 {
					form.modelFetchStatus = fmt.Sprintf(ctrl.state.local("已探测 %d 个模型", "Discovered %d models"), extra)
				} else {
					form.modelFetchStatus = ctrl.state.local("使用默认模型", "Using CLI default")
				}
			default:
				form.modelFetchStatus = fmt.Sprintf(ctrl.state.local("已探测 %d 个模型", "Discovered %d models"), len(catalog.Models))
			}
			if !auto {
				ctrl.aiMCPFeedback(form.modelFetchStatus)
			} else {
				ctrl.state.invalidator.Invalidate()
			}
		})
	}) {
		cancel()
		form.cancelModelFetch = nil
		form.modelFetching = false
		if form.modelFetchStatus == pending {
			form.modelFetchStatus = ""
		}
		if !auto && form.feedback == pending {
			ctrl.aiMCPFeedback("")
		}
	}
}

func (ctrl aiController) resetAITestOnly() {
	form := ctrl.state.ai.form
	if form == nil {
		return
	}
	if form.cancelTest != nil {
		form.cancelTest()
		form.cancelTest = nil
	}
	form.testSequence++
	form.detectSequence++
	form.lastLatencyMs = 0
	if form.cliDetection == ctrl.state.local("正在查找程序…", "Looking for the executable…") {
		form.cliDetection = ""
	}
	if form.feedback == ctrl.state.local("正在测试连接…", "Testing connection…") {
		form.feedback = ""
	}
}

func (ctrl aiController) resetAIProbe() {
	form := ctrl.state.ai.form
	if form == nil {
		return
	}
	ctrl.resetAITestOnly()
	if form.cancelModelFetch != nil {
		form.cancelModelFetch()
		form.cancelModelFetch = nil
	}
	form.modelSequence++
	form.models, form.modelPage, form.modelSearchLast = nil, 0, ""
	form.modelFetchStatus, form.modelFetchErr, form.modelFetching = "", false, false
	form.setField(aiModelSearchID, "")
	if form.feedback == ctrl.state.local("正在探测模型…", "Discovering models…") {
		form.feedback = ""
	}
}

func (ctrl aiController) useAIProfile(id string) {
	cfg := ctrl.state.ai.config
	index := slices.IndexFunc(cfg.Providers, func(profile aiclient.AIProviderProfile) bool {
		return profile.ID == id
	})
	if index < 0 {
		return
	}
	target := cfg.Providers[index]
	cfg = cfg.WithProfile(target)
	cfg.ActiveProviderID = target.ID
	if ctrl.saveAIConfig(cfg) {
		ctrl.resetAIProbe()
		if ctrl.state.ai.form != nil {
			ctrl.state.ai.form.setField(aiModelID, ctrl.state.ai.config.Model)
			ctrl.state.ai.form.setField(aiFastModelID, ctrl.state.ai.config.FastModel)
		}
		if aiclient.IsCLIProvider(ctrl.state.ai.config.Provider) {
			ctrl.autoFetchCLIModelsForActive()
		}
	}
}

func (ctrl aiController) deleteAIProfile(index int) {
	cfg := ctrl.state.ai.config
	if index < 0 || index >= len(cfg.Providers) {
		return
	}
	active := cfg.Providers[index].ID == cfg.ActiveProviderID
	cfg.Providers = slices.Delete(slices.Clone(cfg.Providers), index, index+1)
	if active {
		cfg.ActiveProviderID = ""
		cfg = cfg.WithProfile(aiclient.AIProviderProfile{Provider: "disabled"})
	}
	if ctrl.saveAIConfig(cfg) && active {
		ctrl.resetAIProbe()
		if ctrl.state.ai.form != nil {
			ctrl.state.ai.form.setField(aiModelID, "")
			ctrl.state.ai.form.setField(aiFastModelID, "")
		}
	}
}

func (ctrl aiController) addExternalMCPSource() {
	form := ctrl.state.ai.form
	source := aiclient.MCPServerConfig{ID: mcpbridge.NewRequestID(), Name: form.value(mcpExternalNameID), Transport: form.transport, Enabled: true, TimeoutSeconds: 15}
	var overridesErr error
	if source.Transport == "http" {
		source.URL, source.BearerToken = form.value(mcpExternalTargetID), form.value(mcpExternalTokenID)
		source.Headers, overridesErr = parseAIMCPFields(form.value(mcpExternalHeadersID), ":")
	} else {
		source.Command = form.value(mcpExternalTargetID)
		source.Env, overridesErr = parseAIMCPFields(form.value(mcpExternalEnvID), "=")
		if raw := form.value(mcpExternalArgsID); raw != "" && (!strings.HasPrefix(raw, "[") || json.Unmarshal([]byte(raw), &source.Args) != nil) {
			ctrl.aiMCPFeedback(ctrl.state.local("参数需要填写 JSON 字符串数组", "Arguments must be a JSON array of strings"))
			return
		}
	}
	if overridesErr != nil {
		ctrl.aiMCPFeedback(overridesErr.Error())
		return
	}
	cfg := ctrl.state.ai.config
	cfg.MCPServers = append(slices.Clone(cfg.MCPServers), source)
	if ctrl.saveAIConfig(cfg) {
		form.subview = aiSubviewNone
		form.extShowAdvanced = false
		ctrl.state.settings.scroll = 0
		for _, id := range []gfx.ID{mcpExternalNameID, mcpExternalTargetID, mcpExternalArgsID, mcpExternalTokenID, mcpExternalEnvID, mcpExternalHeadersID} {
			form.setField(id, "")
		}
	}
}

func (ctrl aiController) changeExternalMCPSource(index int, remove bool) {
	cfg := ctrl.state.ai.config
	if index < 0 || index >= len(cfg.MCPServers) {
		return
	}
	cfg.MCPServers = slices.Clone(cfg.MCPServers)
	if remove {
		cfg.MCPServers = slices.Delete(cfg.MCPServers, index, index+1)
	} else {
		cfg.MCPServers[index].Enabled = !cfg.MCPServers[index].Enabled
	}
	ctrl.saveAIConfig(cfg)
}

func (ctrl aiController) copyMCPStdioConfig() {
	data, err := mcpStdioConfig(ctrl.state.ai.form.clientTarget)
	if err == nil {
		err = vivaapp.SetClipboardText(data)
	}
	if err != nil {
		ctrl.aiMCPFeedback(ctrl.state.local("无法复制 MCP 配置", "Could not copy MCP configuration"))
		return
	}
	ctrl.aiMCPFeedback(fmt.Sprintf(ctrl.state.local("已复制 %s 配置", "Copied %s configuration"), mcpClientLabel(ctrl.state.ai.form.clientTarget)))
}

func mcpStdioConfig(target string) (string, error) {
	command, err := os.Executable()
	if err != nil {
		return "", err
	}
	entry := mcpObject{"command": command, "args": []string{"--mcp-stdio"}}
	var runtimeEnv map[string]string
	if path := os.Getenv("MARKSTACK_MCP_RUNTIME_PATH"); path != "" {
		absolute, err := filepath.Abs(path)
		if err != nil {
			return "", err
		}
		runtimeEnv = map[string]string{"MARKSTACK_MCP_RUNTIME_PATH": absolute}
		entry["env"] = runtimeEnv
	}
	root := "mcpServers"
	switch target {
	case "codex":
		result := "[mcp_servers.markstack]\ncommand = " + strconv.Quote(command) + "\nargs = [\"--mcp-stdio\"]\n"
		if path := runtimeEnv["MARKSTACK_MCP_RUNTIME_PATH"]; path != "" {
			result += "[mcp_servers.markstack.env]\nMARKSTACK_MCP_RUNTIME_PATH = " + strconv.Quote(path) + "\n"
		}
		return result, nil
	case "opencode":
		root = "mcp"
		entry = mcpObject{"type": "local", "command": []string{command, "--mcp-stdio"}, "enabled": true}
		if runtimeEnv != nil {
			entry["environment"] = runtimeEnv
		}
	case "vscode":
		root = "servers"
		entry["type"] = "stdio"
	case "", "claude-desktop", "cursor", "claude-code", "windsurf", "antigravity":
	default:
		return "", errors.New("unknown MCP client template")
	}
	config, err := json.MarshalIndent(mcpObject{root: mcpObject{"markstack": entry}}, "", "  ")
	return string(config), err
}

func (ctrl aiController) copyMCPHTTPAddress() {
	address := "http://127.0.0.1:" + strconv.Itoa(ctrl.state.ai.config.ServerPort) + "/mcp"
	if ctrl.state.mcp.runtime.Server != nil {
		address = ctrl.state.mcp.runtime.Server.URL()
	}
	if err := vivaapp.SetClipboardText(address); err != nil {
		ctrl.aiMCPFeedback(ctrl.state.local("无法复制 HTTP 地址", "Could not copy HTTP address"))
		return
	}
	ctrl.aiMCPFeedback(ctrl.state.local("已复制 HTTP 地址", "HTTP address copied"))
}

func (ctrl aiController) resetMCPToken() {
	if ctrl.state.mcp.runtime.Server == nil {
		return
	}
	if err := ctrl.state.mcp.runtime.Server.ResetToken(); err != nil {
		ctrl.aiMCPFeedback(aiclient.RedactError(err))
		return
	}
	ctrl.aiMCPFeedback(ctrl.state.local("临时 Token 已重置", "Temporary token reset"))
}

var mcpTemplateTargets = []struct{ value, label string }{
	{"claude-desktop", "Claude Desktop"}, {"cursor", "Cursor"}, {"claude-code", "Claude Code"}, {"codex", "Codex"},
	{"opencode", "OpenCode"}, {"vscode", "VS Code"}, {"windsurf", "Windsurf"}, {"antigravity", "Antigravity"},
}

func mcpClientLabel(value string) string {
	for _, item := range mcpTemplateTargets {
		if item.value == value {
			return item.label
		}
	}
	return "Claude Desktop"
}

var apiPresets = []struct{ id, label, provider, baseURL string }{
	{"openai", "OpenAI", "openai", "https://api.openai.com/v1"},
	{"anthropic", "Claude", "anthropic", ""},
	{"deepseek", "DeepSeek", "custom", "https://api.deepseek.com/v1"},
	{"openrouter", "OpenRouter", "custom", "https://openrouter.ai/api/v1"},
	{"gemini-native", "Gemini", "custom", "https://generativelanguage.googleapis.com/v1beta"},
	{"gemini", "Gemini (OpenAI)", "custom", "https://generativelanguage.googleapis.com/v1beta/openai"},
	{"kimi", "Kimi", "custom", "https://api.moonshot.cn/v1"},
	{"qwen", "Qwen", "custom", "https://dashscope.aliyuncs.com/compatible-mode/v1"},
	{"zhipu", "Zhipu", "custom", "https://open.bigmodel.cn/api/paas/v4"},
	{"minimax", "MiniMax", "custom", "https://api.minimaxi.com/v1"},
	{"ollama", "Ollama", "ollama", "http://127.0.0.1:11434"},
	{"custom", "Custom", "custom", ""},
}

var cliChoices = []struct{ value, label, detail string }{
	{"claude-code-cli", "Claude Code", "Claude Code (claude)"},
	{"codex-cli", "Codex", "Codex (codex)"},
	{"opencode-cli", "OpenCode", "OpenCode (opencode)"},
	{"pi-cli", "Pi", "Pi (pi)"},
	{"qoder-cli", "Qoder", "Qoder (qoder)"},
}

func (ctrl aiController) pickAPIPreset(value string) {
	form := ctrl.state.ai.form
	for _, preset := range apiPresets {
		if preset.id != value {
			continue
		}
		ctrl.resetAITestOnly()
		form.provider, form.preset, form.protocol, form.auth = preset.provider, value, "", ""
		if value == "gemini-native" {
			form.protocol, form.auth = "gemini-generate", "x-goog-api-key"
		}
		name := preset.label
		if value == "custom" {
			name = ""
		}
		form.setField(aiProviderNameID, name)
		form.setField(aiBaseURLID, preset.baseURL)
		if value == "custom" {
			form.showAdvanced = true
		}
		return
	}
}

func (ctrl aiController) pickCLI(value string) {
	form := ctrl.state.ai.form
	if form.provider != value {
		ctrl.resetAITestOnly()
		form.provider = value
		for _, item := range cliChoices {
			if item.value == value {
				form.setField(aiProviderNameID, item.label)
				break
			}
		}
		form.setField(aiCLIPathID, "")
		form.setField(aiCLIEnvID, "")
	}
	ctrl.detectCLI()
}

func (form *aiMCPForm) editorMode() string {
	if aiclient.IsCLIProvider(form.provider) {
		return "cli"
	}
	return "api"
}

func (form *aiMCPForm) filteredModels() []aiclient.ModelInfo {
	if len(form.models) == 0 {
		form.modelPage = 0
		return nil
	}
	if len(form.models) <= aiModelPageSize {
		form.modelPage = 0
		return form.models
	}
	query := strings.ToLower(form.value(aiModelSearchID))
	if query != form.modelSearchLast {
		form.modelSearchLast = query
		form.modelPage = 0
	}
	var filtered []aiclient.ModelInfo
	if query == "" {
		filtered = form.models
	} else {
		tokens := strings.Fields(query)
		for _, item := range form.models {
			if aiModelMatchesTokens(item, tokens) {
				filtered = append(filtered, item)
			}
		}
	}
	if len(filtered) == 0 {
		form.modelPage = 0
		return filtered
	}
	maxPage := (len(filtered) - 1) / aiModelPageSize
	form.modelPage = max(0, min(form.modelPage, maxPage))
	return filtered
}

func aiModelMatchesTokens(item aiclient.ModelInfo, tokens []string) bool {
	lowerID := strings.ToLower(item.ID)
	lowerDisplay := strings.ToLower(item.DisplayName)
	for _, token := range tokens {
		if strings.Contains(lowerID, token) || (lowerDisplay != "" && strings.Contains(lowerDisplay, token)) {
			continue
		}
		if item.ID == "default" && (strings.Contains("默认模型", token) || strings.Contains("cli default", token)) {
			continue
		}
		return false
	}
	return true
}

func aiModelTitleSubtitle(local func(string, string) string, item aiclient.ModelInfo, isCLI bool) (string, string) {
	if isCLI && item.ID == "default" {
		return local("CLI 默认模型", "CLI default model"), "default"
	}
	if item.DisplayName != "" && item.DisplayName != item.ID {
		return item.DisplayName, item.ID
	}
	return item.ID, ""
}

func aiProviderSubtitle(local func(string, string) string, profile aiclient.AIProviderProfile) string {
	if aiclient.IsCLIProvider(profile.Provider) {
		name := profile.Provider
		for _, item := range cliChoices {
			if item.value == profile.Provider {
				name = item.label
				break
			}
		}
		path := profile.CLIPath
		if path == "" {
			path = local("自动查找", "Auto-detect")
		}
		return local("本地 CLI", "Local CLI") + " · " + name + " · " + path
	}
	cfg := aiclient.Config{Provider: profile.Provider, APIProtocol: profile.APIProtocol}
	proto := aiProtocolShortLabel(cfg.EffectiveAPIProtocol())
	host := local("官方地址", "Official endpoint")
	if profile.BaseURL != "" {
		if parsed, err := url.Parse(profile.BaseURL); err == nil && parsed.Host != "" {
			host = parsed.Host
		} else {
			host = profile.BaseURL
		}
	}
	keyState := local("无密钥", "No key")
	if profile.APIKey != "" {
		keyState = local("已配置密钥", "Key saved")
	}
	return proto + " · " + host + " · " + keyState
}

func aiProtocolShortLabel(protocol string) string {
	switch protocol {
	case "openai-responses":
		return "Responses"
	case "anthropic-messages":
		return "Anthropic"
	case "gemini-generate":
		return "Gemini"
	case "ollama-chat":
		return "Ollama"
	default:
		return "OpenAI Chat"
	}
}

func (ctrl aiController) aiDisplayProviders() []aiclient.AIProviderProfile {
	profiles := ctrl.state.ai.config.Providers
	if ctrl.state.ai.config.ActiveProviderID == "" && ctrl.state.ai.config.Provider != "" && ctrl.state.ai.config.Provider != "disabled" {
		legacy := ctrl.state.ai.config.Profile(aiLegacyProfile)
		if legacy.Name == "" {
			legacy.Name = defaultProfileDisplayName(ctrl.state.local, legacy)
		}
		out := make([]aiclient.AIProviderProfile, 0, len(profiles)+1)
		out = append(out, legacy)
		out = append(out, profiles...)
		return out
	}
	return profiles
}

func (ctrl aiController) activeAIProviderTitle() string {
	if name := strings.TrimSpace(ctrl.state.ai.config.ProviderName); name != "" {
		return name
	}
	return defaultProfileDisplayName(ctrl.state.local, ctrl.state.ai.config.Profile(""))
}

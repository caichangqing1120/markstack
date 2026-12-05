package main

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/aiclient"
	"markstack/internal/editproposal"
	"markstack/internal/icons"
	"markstack/internal/mcpclient"
	"markstack/internal/mcpserver"
)

var (
	mcpServerEnabledID   = controlTree.ID(page, "mcp-server-enabled")
	mcpAllowWriteID      = controlTree.ID(page, "mcp-allow-write")
	mcpServerPortID      = controlTree.ID(page, "mcp-server-port")
	mcpSaveID            = controlTree.ID(page, "mcp-save")
	mcpCopyID            = controlTree.ID(page, "mcp-copy-stdio")
	mcpCopyHTTPID        = controlTree.ID(page, "mcp-copy-http")
	mcpClientSelectID    = controlTree.ID(page, "mcp-client-select")
	mcpResetTokenID      = controlTree.ID(page, "mcp-reset-token")
	aiDisableID          = controlTree.ID(page, "ai-disable")
	aiProviderSelectID   = controlTree.ID(page, "ai-provider-select")
	aiProtocolSelectID   = controlTree.ID(page, "ai-protocol-select")
	aiAdvancedToggleID   = controlTree.ID(page, "ai-advanced-toggle")
	aiSelectScrollbarID  = controlTree.ID(page, "ai-select-scrollbar")
	aiProviderNameID     = controlTree.ID(page, "ai-provider-name")
	aiBaseURLID          = controlTree.ID(page, "ai-base-url")
	aiModelID            = controlTree.ID(page, "ai-model")
	aiModelApplyID       = controlTree.ID(page, "ai-model-apply")
	aiAPIKeyID           = controlTree.ID(page, "ai-api-key")
	aiCLIPathID          = controlTree.ID(page, "ai-cli-path")
	aiCLIEnvID           = controlTree.ID(page, "ai-cli-env")
	aiHeadersID          = controlTree.ID(page, "ai-headers")
	aiSaveID             = controlTree.ID(page, "ai-save")
	aiTestID             = controlTree.ID(page, "ai-test")
	aiSubviewBackID      = controlTree.ID(page, "ai-subview-back")
	aiFormCancelID       = controlTree.ID(page, "ai-form-cancel")
	aiModelFetchID       = controlTree.ID(page, "ai-model-fetch")
	aiModelSearchID      = controlTree.ID(page, "ai-model-search")
	aiModelPrevID        = controlTree.ID(page, "ai-model-prev")
	aiModelNextID        = controlTree.ID(page, "ai-model-next")
	aiProfileAddID       = controlTree.ID(page, "ai-profile-add")
	aiProfileUseIDs      = controlTree.Sub(page, controlTree.Name("ai-profile-use"))
	aiProfileEditIDs     = controlTree.Sub(page, controlTree.Name("ai-profile-edit"))
	aiProfileDeleteIDs   = controlTree.Sub(page, controlTree.Name("ai-profile-delete"))
	aiModelRowIDs        = controlTree.Sub(page, controlTree.Name("ai-model-choice"))
	aiAuthIDs            = controlTree.Sub(page, controlTree.Name("ai-auth"))
	aiSelectBackdropID   = controlTree.ID(page, "ai-select-backdrop")
	aiSelectOptionIDs    = controlTree.Sub(page, controlTree.Name("ai-select-option"))
	mcpExternalOpenAddID = controlTree.ID(page, "mcp-external-open-add")
	mcpExternalAdvID     = controlTree.ID(page, "mcp-external-advanced")
	mcpExternalStdioID   = controlTree.ID(page, "mcp-external-stdio")
	mcpExternalHTTPID    = controlTree.ID(page, "mcp-external-http")
	mcpExternalNameID    = controlTree.ID(page, "mcp-external-name")
	mcpExternalTargetID  = controlTree.ID(page, "mcp-external-target")
	mcpExternalArgsID    = controlTree.ID(page, "mcp-external-args")
	mcpExternalTokenID   = controlTree.ID(page, "mcp-external-token")
	mcpExternalEnvID     = controlTree.ID(page, "mcp-external-env")
	mcpExternalHeadersID = controlTree.ID(page, "mcp-external-headers")
	mcpExternalAddID     = controlTree.ID(page, "mcp-external-add")
	mcpExternalSwitch    = controlTree.Sub(page, controlTree.Name("mcp-external-switch"))
	mcpExternalDelete    = controlTree.Sub(page, controlTree.Name("mcp-external-delete"))
	mcpExternalTest      = controlTree.Sub(page, controlTree.Name("mcp-external-test"))
)

const (
	aiModelPageSize = 5
	aiLegacyProfile = "__legacy__"
)

type aiMCPSubview uint8

const (
	aiSubviewNone aiMCPSubview = iota
	aiSubviewProvider
	aiSubviewExternalMCP
)

type aiSelectOption struct {
	value  string
	label  string
	header bool
}

type aiMCPForm struct {
	subview          aiMCPSubview
	editingProfileID string // "" when creating new profile, profile.ID or aiLegacyProfile when editing
	showAdvanced     bool
	extShowAdvanced  bool

	// Active dropdown popover state
	openSelect      string
	selectAnchor    ui.Rect
	selectMenuRect  ui.Rect
	selectScroll    float32
	selectMaxScroll float32
	selectCurrent   string
	selectOptions   []aiSelectOption
	selectApply     func(string)

	// MCP local state
	serverEnabled bool
	allowWrite    bool
	clientTarget  string

	// Provider editor draft state
	provider        string
	preset          string
	protocol        string
	auth            string
	cliDetection    string
	lastDetectedCLI string
	detectSequence  int

	// Model discovery state (for the active provider on the AI Assistant main page)
	models           []aiclient.ModelInfo
	modelPage        int
	modelSearchLast  string
	modelFetchStatus string
	modelFetchErr    bool
	modelFetching    bool
	modelSequence    int
	cancelModelFetch context.CancelFunc

	// External MCP draft state
	transport string

	// Shared text inputs & async check state
	fields        map[gfx.ID]*app.TextInput
	feedback      string
	lastLatencyMs int64
	testSequence  int
	cancelTest    context.CancelFunc
}

func (state *model) initAIMCPForm() {
	cfg := state.aiConfig
	clientTarget := cfg.MCPClientTarget
	if clientTarget == "" {
		clientTarget = "claude-desktop"
	}
	form := &aiMCPForm{
		serverEnabled: cfg.ServerEnabled,
		allowWrite:    cfg.ServerAllowWrite,
		clientTarget:  clientTarget,
		transport:     "stdio",
		fields:        make(map[gfx.ID]*app.TextInput),
	}
	for id, value := range map[gfx.ID]string{
		mcpServerPortID:      strconv.Itoa(cfg.ServerPort),
		mcpExternalNameID:    "",
		mcpExternalTargetID:  "",
		mcpExternalArgsID:    "",
		mcpExternalTokenID:   "",
		mcpExternalEnvID:     "",
		mcpExternalHeadersID: "",
		aiModelSearchID:      "",
		aiModelID:            cfg.Model,
		aiProviderNameID:     "",
		aiBaseURLID:          "",
		aiAPIKeyID:           "",
		aiCLIPathID:          "",
		aiHeadersID:          "",
		aiCLIEnvID:           "",
	} {
		form.setField(id, value)
	}
	if state.aiLoadErr != nil {
		form.feedback = aiclient.RedactError(state.aiLoadErr)
	}
	state.aiForm = form
	if state.settings.section == settingsAI && aiclient.IsCLIProvider(cfg.Provider) {
		state.autoFetchCLIModelsForActive()
	}
}

func (state *model) closeAIMCPForm() {
	if form := state.aiForm; form != nil {
		if form.cancelTest != nil {
			form.cancelTest()
		}
		if form.cancelModelFetch != nil {
			form.cancelModelFetch()
		}
	}
	state.aiForm = nil
}

func (state *model) closeAIMCPSubview() {
	form := state.aiForm
	if form == nil {
		return
	}
	form.subview = aiSubviewNone
	form.openSelect = ""
	form.editingProfileID = ""
	form.showAdvanced = false
	form.extShowAdvanced = false
	state.settings.scroll = 0
	state.resetAITestOnly()
	form.setField(aiModelID, state.aiConfig.Model)
	state.invalidator.Invalidate()
}

func (form *aiMCPForm) setField(id gfx.ID, value string) {
	form.fields[id] = &app.TextInput{Editor: text.NewEditor(value)}
}

func (form *aiMCPForm) value(id gfx.ID) string {
	input := form.fields[id]
	if input == nil {
		return ""
	}
	return strings.TrimSpace(input.Editor.CommittedString())
}

func (form *aiMCPForm) loadProviderEditor(profile aiclient.AIProviderProfile, editID string) {
	form.editingProfileID = editID
	form.openSelect = ""
	form.provider = profile.Provider
	if form.provider == "" || form.provider == "disabled" {
		form.provider = "openai"
	}
	form.protocol = profile.APIProtocol
	form.auth = profile.AuthStyle
	form.preset = inferAPIPreset(profile)
	form.cliDetection = ""
	form.lastDetectedCLI = ""
	form.showAdvanced = profile.APIProtocol != "" || profile.AuthStyle != "" || len(profile.CustomHeaders) > 0 || len(profile.CLIEnv) > 0
	for id, value := range map[gfx.ID]string{
		aiProviderNameID: profile.Name,
		aiBaseURLID:      profile.BaseURL,
		aiAPIKeyID:       profile.APIKey,
		aiCLIPathID:      profile.CLIPath,
		aiHeadersID:      formatAIMCPFields(profile.CustomHeaders, ": "),
		aiCLIEnvID:       formatAIMCPFields(profile.CLIEnv, "="),
	} {
		form.setField(id, value)
	}
}

func inferAPIPreset(profile aiclient.AIProviderProfile) string {
	if aiclient.IsCLIProvider(profile.Provider) {
		return "custom"
	}
	if profile.Provider == "openai" || profile.Provider == "anthropic" || profile.Provider == "ollama" {
		return profile.Provider
	}
	base := strings.TrimRight(strings.TrimSpace(profile.BaseURL), "/")
	for _, preset := range apiPresets {
		if preset.baseURL != "" && strings.EqualFold(strings.TrimRight(preset.baseURL, "/"), base) {
			return preset.id
		}
	}
	return "custom"
}

func (state *model) openAIProviderForm(profileID string) {
	form := state.aiForm
	if form == nil {
		return
	}
	state.resetAITestOnly()
	var profile aiclient.AIProviderProfile
	switch profileID {
	case "":
		profile = aiclient.AIProviderProfile{
			Provider: "openai",
			Name:     "OpenAI",
			BaseURL:  "https://api.openai.com/v1",
		}
	case aiLegacyProfile:
		profile = state.aiConfig.Profile("")
	default:
		index := slices.IndexFunc(state.aiConfig.Providers, func(item aiclient.AIProviderProfile) bool {
			return item.ID == profileID
		})
		if index < 0 {
			return
		}
		profile = state.aiConfig.Providers[index]
	}
	form.subview = aiSubviewProvider
	form.loadProviderEditor(profile, profileID)
	state.settings.scroll = 0
	if aiclient.IsCLIProvider(form.provider) {
		state.detectCLI()
	}
	state.invalidator.Invalidate()
}

func (state *model) openExternalMCPForm() {
	form := state.aiForm
	if form == nil {
		return
	}
	form.subview = aiSubviewExternalMCP
	form.openSelect = ""
	form.transport = "stdio"
	form.extShowAdvanced = false
	for _, id := range []gfx.ID{mcpExternalNameID, mcpExternalTargetID, mcpExternalArgsID, mcpExternalTokenID, mcpExternalEnvID, mcpExternalHeadersID} {
		form.setField(id, "")
	}
	state.settings.scroll = 0
	state.invalidator.Invalidate()
}

func parseAIMCPFields(input, separator string) (map[string]string, error) {
	var result map[string]string
	seen := make(map[string]bool)
	for line := range strings.SplitSeq(input, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		key, value, ok := strings.Cut(line, separator)
		key = strings.TrimSpace(key)
		folded := strings.ToUpper(key)
		if !ok || key == "" || seen[folded] {
			return nil, errors.New("invalid or duplicate configuration entry")
		}
		seen[folded] = true
		if result == nil {
			result = make(map[string]string)
		}
		result[key] = strings.TrimSpace(value)
	}
	return result, nil
}

func formatAIMCPFields(values map[string]string, separator string) string {
	var lines []string
	for _, key := range slices.Sorted(maps.Keys(values)) {
		lines = append(lines, key+separator+values[key])
	}
	return strings.Join(lines, "\n")
}

func (form *aiMCPForm) composing() bool {
	for _, input := range form.fields {
		if input != nil {
			if _, composing := input.Editor.Composition(); composing {
				return true
			}
		}
	}
	return false
}

func (state *model) aiMCPFeedback(message string) {
	if state.aiForm != nil {
		state.aiForm.feedback = message
	}
	state.invalidator.Invalidate()
}

func (state *model) saveAIConfig(cfg aiclient.Config) bool {
	if state.aiForm != nil && state.aiForm.composing() {
		state.aiMCPFeedback(state.local("请先完成输入法组合", "Finish composing text first"))
		return false
	}
	if state.aiStore == nil {
		state.aiMCPFeedback(state.local("AI 配置存储不可用", "AI configuration storage is unavailable"))
		return false
	}
	cfg = cfg.Normalize()
	if err := state.aiStore.Save(cfg); err != nil {
		state.aiMCPFeedback(aiclient.RedactError(err, aiSecrets(cfg)...))
		return false
	}
	state.aiConfig, state.aiLoadErr = cfg, nil
	state.syncMCPResources()
	if !state.aiEnabled() {
		state.aiBar, state.aiSelectionMenu = nil, false
		for id := range state.aiReplay {
			if state.proposals.queue.Status(id) == editproposal.StatusStreaming {
				state.finishEditProposal(editproposal.Proposal{ID: id}, editproposal.StatusCancelled)
			}
		}
	}
	if state.mcpPicker != nil && (!state.mcpResourcesEnabled() || state.mcpPicker.bar != nil && !state.aiEnabled()) {
		state.closeMCPPicker()
	}
	state.aiMCPFeedback(state.local("配置已保存", "Configuration saved"))
	return true
}

func (state *model) saveLocalMCP() {
	form := state.aiForm
	port, err := strconv.Atoi(form.value(mcpServerPortID))
	if err != nil || port < 1024 || port > 65535 {
		state.aiMCPFeedback(state.local("端口必须是 1024 到 65535 之间的整数", "Port must be an integer from 1024 to 65535"))
		return
	}
	cfg := state.aiConfig
	previousPort := cfg.ServerPort
	preferred := !cfg.ServerEnabled && port == previousPort
	cfg.ServerEnabled, cfg.ServerAllowWrite, cfg.ServerPort = form.serverEnabled, form.allowWrite, port
	cfg.MCPClientTarget = form.clientTarget
	if state.saveAIConfig(cfg) {
		state.applyMCPServer(previousPort, preferred)
		if state.mcpServerErr != "" {
			state.aiMCPFeedback(state.mcpServerErr)
		} else if state.mcpPortNotice != "" {
			state.aiMCPFeedback(state.mcpPortNotice)
		}
	}
}

func (state *model) setMCPClientTarget(target string) {
	form := state.aiForm
	if form == nil {
		return
	}
	form.clientTarget = target
	cfg := state.aiConfig
	cfg.MCPClientTarget = target
	if state.aiStore != nil {
		cfg = cfg.Normalize()
		if err := state.aiStore.Save(cfg); err == nil {
			state.aiConfig = cfg
		}
	}
	state.invalidator.Invalidate()
}

// aiProviderEditorDraft builds a Config representing the provider currently being edited in aiSubviewProvider.
func (state *model) aiProviderEditorDraft() (aiclient.AIProviderProfile, aiclient.Config, error) {
	form, cfg := state.aiForm, state.aiConfig
	var existingModel string
	switch form.editingProfileID {
	case "":
		existingModel = ""
	case aiLegacyProfile:
		existingModel = cfg.Model
	default:
		for _, saved := range cfg.Providers {
			if saved.ID == form.editingProfileID {
				existingModel = saved.Model
				break
			}
		}
	}
	profile := aiclient.AIProviderProfile{
		ID:       form.editingProfileID,
		Provider: form.provider,
		Name:     form.value(aiProviderNameID),
		Model:    existingModel,
	}
	if profile.ID == "" || profile.ID == aiLegacyProfile {
		profile.ID = newMCPRequestID()
	}
	var err error
	if aiclient.IsCLIProvider(form.provider) {
		profile.CLIPath = form.value(aiCLIPathID)
		profile.CLIEnv, err = parseAIMCPFields(form.value(aiCLIEnvID), "=")
	} else {
		profile.APIProtocol, profile.AuthStyle = form.protocol, form.auth
		profile.BaseURL, profile.APIKey = form.value(aiBaseURLID), form.value(aiAPIKeyID)
		profile.CustomHeaders, err = parseAIMCPFields(form.value(aiHeadersID), ":")
	}
	if err != nil {
		return profile, cfg, err
	}
	if profile.Name == "" {
		profile.Name = defaultProfileDisplayName(state.local, profile)
	}
	testCfg := cfg.WithProfile(profile)
	testCfg.ActiveProviderID = ""
	testCfg.Providers = nil
	return profile, testCfg.Normalize(), nil
}

func defaultProfileDisplayName(local func(string, string) string, profile aiclient.AIProviderProfile) string {
	for _, item := range cliChoices {
		if item.value == profile.Provider {
			return item.label
		}
	}
	for _, preset := range apiPresets {
		if preset.id == inferAPIPreset(profile) && preset.id != "custom" {
			return preset.label
		}
	}
	return local("自定义服务商", "Custom Provider")
}

func (state *model) saveProviderForm() {
	form := state.aiForm
	if form == nil {
		return
	}
	if form.editingProfileID == "" && len(state.aiConfig.Providers) >= 24 {
		state.aiMCPFeedback(state.local("最多保存 24 个服务商", "At most 24 providers can be saved"))
		return
	}
	profile, _, err := state.aiProviderEditorDraft()
	if err != nil {
		state.aiMCPFeedback(err.Error())
		return
	}
	cfg := state.aiConfig
	cfg.Providers = slices.Clone(cfg.Providers)
	updated := false
	for index, saved := range cfg.Providers {
		if saved.ID == form.editingProfileID {
			profile.ID = saved.ID
			cfg.Providers[index] = profile
			updated = true
			break
		}
	}
	if !updated {
		cfg.Providers = append(cfg.Providers, profile)
	}
	cfg = cfg.WithProfile(profile)
	cfg.ActiveProviderID = profile.ID
	if state.saveAIConfig(cfg) {
		state.resetAIProbe()
		form.subview = aiSubviewNone
		form.editingProfileID = ""
		form.showAdvanced = false
		form.openSelect = ""
		state.settings.scroll = 0
		form.setField(aiModelID, state.aiConfig.Model)
		if aiclient.IsCLIProvider(state.aiConfig.Provider) {
			state.autoFetchCLIModelsForActive()
		}
	}
}

func (state *model) applyActiveModel(modelID string) {
	modelID = strings.TrimSpace(modelID)
	if !state.aiEnabled() {
		return
	}
	cfg := state.aiConfig
	cfg.Model = modelID
	cfg.Providers = slices.Clone(cfg.Providers)
	for index, saved := range cfg.Providers {
		if saved.ID == cfg.ActiveProviderID {
			cfg.Providers[index].Model = modelID
			break
		}
	}
	if state.saveAIConfig(cfg) {
		if state.aiForm != nil {
			state.aiForm.setField(aiModelID, state.aiConfig.Model)
		}
		if modelID == "" {
			state.aiMCPFeedback(state.local("已切换为默认模型", "Switched to default model"))
		} else {
			state.aiMCPFeedback(state.local("已切换模型：", "Active model: ") + modelID)
		}
	}
}

func (state *model) disableAIProvider() {
	cfg := state.aiConfig
	cfg.ActiveProviderID = ""
	cfg = cfg.WithProfile(aiclient.AIProviderProfile{Provider: "disabled"})
	if state.saveAIConfig(cfg) {
		state.resetAIProbe()
		if state.aiForm != nil {
			state.aiForm.setField(aiModelID, "")
		}
		state.aiMCPFeedback(state.local("AI 助手已停用", "AI Assistant disabled"))
	}
}

func (state *model) testAIProvider() {
	form := state.aiForm
	if form == nil || form.composing() {
		return
	}
	var cfg aiclient.Config
	if form.subview == aiSubviewProvider {
		var err error
		_, cfg, err = state.aiProviderEditorDraft()
		if err != nil {
			state.aiMCPFeedback(err.Error())
			return
		}
		if !aiclient.IsCLIProvider(cfg.Provider) && cfg.Model == "" {
			// When testing an unsaved API provider before selecting a model, verify endpoint & credentials via DiscoverModels.
			state.runAIMCPCheck(state.local("正在测试连接…", "Testing connection…"), func(ctx context.Context) (string, error) {
				catalog, err := aiclient.DiscoverModels(ctx, cfg)
				if err != nil {
					return "", err
				}
				return strconv.Itoa(len(catalog.Models)), nil
			}, func(count string) string {
				return state.local("连接成功 · 探测到 ", "Connection successful · ") + count + state.local(" 个模型", " models")
			}, cfg.Secrets()...)
			return
		}
	} else {
		if !state.aiEnabled() {
			return
		}
		cfg = state.aiConfig
	}
	state.testAIMCPConnection(func(ctx context.Context) (string, error) {
		return "", aiclient.TestConnection(ctx, cfg)
	}, cfg.Secrets()...)
}

func (state *model) testExternalMCPSource(index int) {
	if state.aiForm == nil || index < 0 || index >= len(state.aiConfig.MCPServers) {
		return
	}
	cfg := state.aiConfig.MCPServers[index]
	if state.mcpClientManager == nil {
		state.mcpClientManager = new(mcpclient.Manager)
	}
	manager := state.mcpClientManager
	state.testAIMCPConnection(func(ctx context.Context) (string, error) {
		count, err := manager.TestServer(ctx, cfg)
		return strconv.Itoa(count), err
	}, state.aiConfig.Secrets()...)
}

func (state *model) testAIMCPConnection(test func(context.Context) (string, error), secrets ...string) {
	state.runAIMCPCheck(state.local("正在测试连接…", "Testing connection…"), test, func(count string) string {
		message := state.local("连接成功", "Connection successful")
		if count != "" {
			message += state.local(" · 可用资源 ", " · Available resources: ") + count
		}
		return message
	}, secrets...)
}

func (state *model) runAIMCPCheck(pending string, test func(context.Context) (string, error), success func(string) string, secrets ...string) {
	form := state.aiForm
	if form.cancelTest != nil {
		form.cancelTest()
	}
	form.testSequence++
	form.lastLatencyMs = 0
	sequence := form.testSequence
	ctx, cancel := context.WithCancel(context.Background())
	form.cancelTest = cancel
	state.aiMCPFeedback(pending)
	started := time.Now()
	if !state.startAIMCPWork(func(lifetime context.Context) {
		stop := context.AfterFunc(lifetime, cancel)
		defer stop()
		defer cancel()
		count, err := test(ctx)
		elapsed := max(int64(1), time.Since(started).Milliseconds())
		_ = state.dispatchUI(ctx, func() {
			if state.aiForm != form || form.testSequence != sequence {
				return
			}
			form.cancelTest = nil
			if err != nil {
				form.lastLatencyMs = 0
				state.aiMCPFeedback(boundedProposalLabel(aiclient.RedactError(err, secrets...)))
			} else {
				form.lastLatencyMs = elapsed
				state.aiMCPFeedback(success(count))
			}
		})
	}) {
		cancel()
		form.cancelTest = nil
		if form.feedback == pending {
			state.aiMCPFeedback("")
		}
	}
}

func (state *model) detectCLI() {
	form := state.aiForm
	if form == nil {
		return
	}
	provider, customPath := form.provider, form.value(aiCLIPathID)
	form.detectSequence++
	sequence := form.detectSequence
	form.lastDetectedCLI = provider + "\x00" + customPath
	pending := state.local("正在查找程序…", "Looking for the executable…")
	form.cliDetection = pending
	if !state.startAIMCPWork(func(ctx context.Context) {
		path, err := aiclient.CLIExecutablePath(provider, customPath)
		_ = state.dispatchUI(ctx, func() {
			if state.aiForm != form || form.detectSequence != sequence || provider != form.provider || customPath != form.value(aiCLIPathID) {
				return
			}
			if err != nil {
				form.cliDetection = state.local("未找到程序，请手动填写路径", "Executable not found. Enter its path.")
				state.invalidator.Invalidate()
				return
			}
			form.cliDetection = state.local("已找到：", "Found: ") + path
			state.invalidator.Invalidate()
		})
	}) {
		if form.cliDetection == pending {
			form.cliDetection = ""
		}
	}
}

func (state *model) autoFetchCLIModelsForActive() {
	form := state.aiForm
	cfg := state.aiConfig
	if form == nil || !aiclient.IsCLIProvider(cfg.Provider) || form.modelFetching || len(form.models) > 0 {
		return
	}
	if os.Getenv("VIVA_HEADLESS") == "1" && os.Getenv("MARKSTACK_AI_CONFIG_PATH") == "" && os.Getenv("MARKSTACK_MCP_RUNTIME_PATH") == "" {
		return
	}
	form.detectSequence++
	sequence := form.detectSequence
	provider, customPath := cfg.Provider, cfg.CLIPath
	state.startAIMCPWork(func(ctx context.Context) {
		_, err := aiclient.CLIExecutablePath(provider, customPath)
		if err != nil {
			return
		}
		_ = state.dispatchUI(ctx, func() {
			if state.aiForm != form || form.detectSequence != sequence || state.aiConfig.Provider != provider || state.aiConfig.CLIPath != customPath {
				return
			}
			state.fetchAIModels(true)
		})
	})
}

func (state *model) fetchAIModels(auto bool) {
	form := state.aiForm
	if form == nil {
		return
	}
	if !auto && form.modelFetching && form.cancelModelFetch != nil {
		form.cancelModelFetch()
		form.cancelModelFetch = nil
		form.modelFetching = false
		form.modelSequence++
		form.modelFetchErr = false
		form.modelFetchStatus = state.local("已取消模型探测", "Model discovery cancelled")
		state.aiMCPFeedback(form.modelFetchStatus)
		return
	}
	if !state.aiEnabled() {
		return
	}
	cfg := state.aiConfig
	if form.cancelModelFetch != nil {
		form.cancelModelFetch()
	}
	form.modelSequence++
	sequence := form.modelSequence
	ctx, cancel := context.WithCancel(context.Background())
	form.cancelModelFetch = cancel
	form.modelFetching = true
	form.modelFetchErr = false
	pending := state.local("正在探测模型…", "Discovering models…")
	form.modelFetchStatus = pending
	if !auto {
		state.aiMCPFeedback(pending)
	} else {
		state.invalidator.Invalidate()
	}
	secrets := cfg.Secrets()
	isCLI := aiclient.IsCLIProvider(cfg.Provider)
	if !state.startAIMCPWork(func(lifetime context.Context) {
		stop := context.AfterFunc(lifetime, cancel)
		defer stop()
		defer cancel()
		catalog, err := aiclient.DiscoverModels(ctx, cfg)
		_ = state.dispatchUI(ctx, func() {
			if state.aiForm != form || form.modelSequence != sequence {
				return
			}
			form.cancelModelFetch = nil
			form.modelFetching = false
			if err != nil {
				if errors.Is(err, context.Canceled) {
					if form.modelFetchStatus == pending {
						form.modelFetchStatus = ""
					}
					state.invalidator.Invalidate()
					return
				}
				form.modelFetchErr = true
				form.modelFetchStatus = boundedProposalLabel(aiclient.RedactError(err, secrets...))
				if !auto {
					state.aiMCPFeedback(form.modelFetchStatus)
				} else {
					state.invalidator.Invalidate()
				}
				return
			}
			form.models = catalog.Models
			state.cacheAIModels(cfg, catalog.Models)
			form.modelPage = 0
			form.modelSearchLast = ""
			form.setField(aiModelSearchID, "")
			form.modelFetchErr = false
			switch {
			case catalog.Unsupported:
				form.modelFetchStatus = state.local("当前 CLI 版本不支持列出模型，可使用 default 或手动输入", "This CLI version cannot list models; use default or enter an ID")
			case isCLI:
				extra := len(catalog.Models)
				for _, item := range catalog.Models {
					if item.ID == "default" {
						extra--
						break
					}
				}
				if extra > 0 {
					form.modelFetchStatus = state.local("已探测 ", "Discovered ") + strconv.Itoa(extra) + state.local(" 个模型", " models")
				} else {
					form.modelFetchStatus = state.local("使用默认模型", "Using CLI default")
				}
			default:
				form.modelFetchStatus = state.local("已探测 ", "Discovered ") + strconv.Itoa(len(catalog.Models)) + state.local(" 个模型", " models")
			}
			if !auto {
				state.aiMCPFeedback(form.modelFetchStatus)
			} else {
				state.invalidator.Invalidate()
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
			state.aiMCPFeedback("")
		}
	}
}

func (state *model) resetAITestOnly() {
	form := state.aiForm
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
	if form.cliDetection == state.local("正在查找程序…", "Looking for the executable…") {
		form.cliDetection = ""
	}
	if form.feedback == state.local("正在测试连接…", "Testing connection…") {
		form.feedback = ""
	}
}

func (state *model) resetAIProbe() {
	form := state.aiForm
	if form == nil {
		return
	}
	state.resetAITestOnly()
	if form.cancelModelFetch != nil {
		form.cancelModelFetch()
		form.cancelModelFetch = nil
	}
	form.modelSequence++
	form.models, form.modelPage, form.modelSearchLast = nil, 0, ""
	form.modelFetchStatus, form.modelFetchErr, form.modelFetching = "", false, false
	form.setField(aiModelSearchID, "")
	if form.feedback == state.local("正在探测模型…", "Discovering models…") {
		form.feedback = ""
	}
}

func (state *model) useAIProfile(id string) {
	cfg := state.aiConfig
	index := slices.IndexFunc(cfg.Providers, func(profile aiclient.AIProviderProfile) bool {
		return profile.ID == id
	})
	if index < 0 {
		return
	}
	target := cfg.Providers[index]
	cfg = cfg.WithProfile(target)
	cfg.ActiveProviderID = target.ID
	if state.saveAIConfig(cfg) {
		state.resetAIProbe()
		if state.aiForm != nil {
			state.aiForm.setField(aiModelID, state.aiConfig.Model)
		}
		if aiclient.IsCLIProvider(state.aiConfig.Provider) {
			state.autoFetchCLIModelsForActive()
		}
	}
}

func (state *model) deleteAIProfile(index int) {
	cfg := state.aiConfig
	if index < 0 || index >= len(cfg.Providers) {
		return
	}
	active := cfg.Providers[index].ID == cfg.ActiveProviderID
	cfg.Providers = slices.Delete(slices.Clone(cfg.Providers), index, index+1)
	if active {
		cfg.ActiveProviderID = ""
		cfg = cfg.WithProfile(aiclient.AIProviderProfile{Provider: "disabled"})
	}
	if state.saveAIConfig(cfg) && active {
		state.resetAIProbe()
		if state.aiForm != nil {
			state.aiForm.setField(aiModelID, "")
		}
	}
}

func (state *model) addExternalMCPSource() {
	form := state.aiForm
	source := aiclient.MCPServerConfig{ID: newMCPRequestID(), Name: form.value(mcpExternalNameID), Transport: form.transport, Enabled: true, TimeoutSeconds: 15}
	var overridesErr error
	if source.Transport == "http" {
		source.URL, source.BearerToken = form.value(mcpExternalTargetID), form.value(mcpExternalTokenID)
		source.Headers, overridesErr = parseAIMCPFields(form.value(mcpExternalHeadersID), ":")
	} else {
		source.Command = form.value(mcpExternalTargetID)
		source.Env, overridesErr = parseAIMCPFields(form.value(mcpExternalEnvID), "=")
		if raw := form.value(mcpExternalArgsID); raw != "" && (!strings.HasPrefix(raw, "[") || json.Unmarshal([]byte(raw), &source.Args) != nil) {
			state.aiMCPFeedback(state.local("参数需要填写 JSON 字符串数组", "Arguments must be a JSON array of strings"))
			return
		}
	}
	if overridesErr != nil {
		state.aiMCPFeedback(overridesErr.Error())
		return
	}
	cfg := state.aiConfig
	cfg.MCPServers = append(slices.Clone(cfg.MCPServers), source)
	if state.saveAIConfig(cfg) {
		form.subview = aiSubviewNone
		form.extShowAdvanced = false
		state.settings.scroll = 0
		for _, id := range []gfx.ID{mcpExternalNameID, mcpExternalTargetID, mcpExternalArgsID, mcpExternalTokenID, mcpExternalEnvID, mcpExternalHeadersID} {
			form.setField(id, "")
		}
	}
}

func (state *model) changeExternalMCPSource(index int, remove bool) {
	cfg := state.aiConfig
	if index < 0 || index >= len(cfg.MCPServers) {
		return
	}
	cfg.MCPServers = slices.Clone(cfg.MCPServers)
	if remove {
		cfg.MCPServers = slices.Delete(cfg.MCPServers, index, index+1)
	} else {
		cfg.MCPServers[index].Enabled = !cfg.MCPServers[index].Enabled
	}
	state.saveAIConfig(cfg)
}

func (state *model) copyMCPStdioConfig() {
	data, err := mcpStdioConfig(state.aiForm.clientTarget)
	if err == nil {
		err = app.SetClipboardText(data)
	}
	if err != nil {
		state.aiMCPFeedback(state.local("无法复制 MCP 配置", "Could not copy MCP configuration"))
		return
	}
	state.aiMCPFeedback(state.local("已复制 ", "Copied ") + mcpClientLabel(state.aiForm.clientTarget) + state.local(" 配置", " config"))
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

func (state *model) copyMCPHTTPAddress() {
	address := "http://127.0.0.1:" + strconv.Itoa(state.aiConfig.ServerPort) + "/mcp"
	if state.mcpServer != nil {
		address = state.mcpServer.URL()
	}
	if err := app.SetClipboardText(address); err != nil {
		state.aiMCPFeedback(state.local("无法复制 HTTP 地址", "Could not copy HTTP address"))
		return
	}
	state.aiMCPFeedback(state.local("已复制 HTTP 地址", "HTTP address copied"))
}

func (state *model) resetMCPToken() {
	if state.mcpServer == nil {
		return
	}
	if err := state.mcpServer.ResetToken(); err != nil {
		state.aiMCPFeedback(aiclient.RedactError(err))
		return
	}
	state.aiMCPFeedback(state.local("临时 Token 已重置", "Temporary token reset"))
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
	{"gemini", "Gemini", "custom", "https://generativelanguage.googleapis.com/v1beta/openai"},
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

func (state *model) pickAPIPreset(value string) {
	form := state.aiForm
	for _, preset := range apiPresets {
		if preset.id != value {
			continue
		}
		state.resetAITestOnly()
		form.provider, form.preset, form.protocol, form.auth = preset.provider, value, "", ""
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

func (state *model) pickCLI(value string) {
	form := state.aiForm
	if form.provider != value {
		state.resetAITestOnly()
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
	state.detectCLI()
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
	case "ollama-chat":
		return "Ollama"
	default:
		return "OpenAI Chat"
	}
}

func (state *model) aiDisplayProviders() []aiclient.AIProviderProfile {
	profiles := state.aiConfig.Providers
	if state.aiConfig.ActiveProviderID == "" && state.aiConfig.Provider != "" && state.aiConfig.Provider != "disabled" {
		legacy := state.aiConfig.Profile(aiLegacyProfile)
		if legacy.Name == "" {
			legacy.Name = defaultProfileDisplayName(state.local, legacy)
		}
		out := make([]aiclient.AIProviderProfile, 0, len(profiles)+1)
		out = append(out, legacy)
		out = append(out, profiles...)
		return out
	}
	return profiles
}

func (state *model) activeAIProviderTitle() string {
	if name := strings.TrimSpace(state.aiConfig.ProviderName); name != "" {
		return name
	}
	return defaultProfileDisplayName(state.local, state.aiConfig.Profile(""))
}

// =============================================================================
// Height Calculations (kept strictly synchronized with Paint functions)
// =============================================================================

func (view settingsView) aiSubviewHeaderH() float32 { return view.palette.scaled(42) }
func (view settingsView) aiActionBarH() float32     { return view.palette.scaled(44) }
func (view settingsView) aiNoteH() float32          { return view.palette.scaled(26) }
func (view settingsView) aiModelRowH() float32      { return view.palette.scaled(48) }

func (view settingsView) aiSectionContentHeight() float32 {
	form := view.state.aiForm
	if form != nil && form.subview == aiSubviewProvider {
		return view.aiProviderFormHeight()
	}
	providers := view.state.aiDisplayProviders()
	var listH float32
	if len(providers) == 0 {
		listH = view.rowH()
	} else {
		listH = float32(len(providers)) * view.subRowH()
	}
	// Providers card: list + footer row
	height := view.headingH() + listH + view.rowH()
	if view.state.aiEnabled() {
		height += view.groupGap() + view.aiModelsCardHeight()
	}
	return height
}

func (view settingsView) aiModelsCardHeight() float32 {
	form := view.state.aiForm
	// Header subRow + manual model row
	body := view.subRowH() + view.rowH()
	if form != nil && len(form.models) > 0 {
		if len(form.models) > aiModelPageSize {
			body += view.rowH() // search bar
		}
		filtered := form.filteredModels()
		if len(filtered) == 0 {
			body += view.rowH()
		} else {
			isCLI := aiclient.IsCLIProvider(view.state.aiConfig.Provider)
			start := form.modelPage * aiModelPageSize
			end := min(start+aiModelPageSize, len(filtered))
			for _, item := range filtered[start:end] {
				if _, sub := aiModelTitleSubtitle(view.state.local, item, isCLI); sub != "" {
					body += view.aiModelRowH()
				} else {
					body += view.rowH()
				}
			}
			if len(filtered) > aiModelPageSize {
				body += view.rowH() // pager
			}
		}
	}
	return view.headingH() + body
}

func (view settingsView) aiProviderFormHeight() float32 {
	form := view.state.aiForm
	height := view.aiSubviewHeaderH() + view.palette.scaled(22)
	var body float32
	if form.editorMode() == "cli" {
		// provider dropdown + name + CLI path (subRow) + advanced toggle
		body = 3*view.rowH() + view.subRowH()
		if form.showAdvanced {
			body += 2 * view.rowH() // CLI env textarea
		}
		height += view.headingH() + body + view.aiNoteH()
	} else {
		// provider dropdown + name + baseURL + apiKey + advanced toggle
		body = 5 * view.rowH()
		if form.showAdvanced {
			body += 4 * view.rowH() // protocol + auth + 2-row headers
		}
		height += view.headingH() + body
	}
	return height + view.aiActionBarH()
}

func (view settingsView) mcpSectionContentHeight() float32 {
	form := view.state.aiForm
	if form != nil && form.subview == aiSubviewExternalMCP {
		return view.mcpExternalFormHeight()
	}
	// Local MCP card: 5 subRows + masked preview box
	localH := view.headingH() + 5*view.subRowH() + view.palette.scaled(86)
	// External MCP card: items (subRows or 1 empty row) + footer row
	count := len(view.state.aiConfig.MCPServers)
	var listH float32
	if count == 0 {
		listH = view.rowH()
	} else {
		listH = float32(count) * view.subRowH()
	}
	extH := view.headingH() + listH + view.rowH()
	return localH + view.groupGap() + extH
}

func (view settingsView) mcpExternalFormHeight() float32 {
	form := view.state.aiForm
	// transport + name + target + args/token + advanced toggle
	body := 5 * view.rowH()
	if form != nil && form.extShowAdvanced {
		body += 2 * view.rowH() // env or headers textarea
	}
	return view.aiSubviewHeaderH() + view.headingH() + body + view.aiActionBarH()
}

// =============================================================================
// Shared UI Helpers (Fields, Dropdowns, Collapsible Rows, Sub-view Header)
// =============================================================================

func (view settingsView) paintInputAt(area ui.Rect, id gfx.ID, label, placeholder string, secure bool, multiline bool) {
	input := view.state.aiForm.fields[id]
	if input == nil {
		return
	}
	focused := view.canvas.Focused() == id
	value := input.Editor.String()
	if secure {
		value = input.Editor.CommittedString()
	}
	inputTheme := view.theme
	inputTheme.Metrics.FontSizeM = view.state.uiSize(12)
	inputTheme.Input = view.palette.borderControl
	if multiline {
		components.PaintTextarea(view.canvas, inputTheme, area, components.TextareaSnapshot{
			ID: id, Label: label, Placeholder: placeholder, Value: value, Focused: focused,
			NativeEditing: focused && value != "",
		})
		return
	}
	components.PaintInput(view.canvas, inputTheme, area, components.InputSnapshot{
		ID: id, Label: label, Placeholder: placeholder, Value: value, Secure: secure,
		Focused: focused, PlatformEditing: focused && value != "", ShowCaret: focused && value == "",
	})
}

func (view settingsView) paintFieldRowAt(card ui.Rect, y, height float32, divider bool, id gfx.ID, label, subtitle, placeholder string, secure bool, multiline bool) {
	controlW := min(float32(310), card.Width*0.58)
	area := view.rowAt(card, y, height, divider, label, subtitle, controlW)
	if multiline {
		area = ui.Rect{X: area.X, Y: y + 6, Width: area.Width, Height: height - 12}
	}
	view.paintInputAt(area, id, label, placeholder, secure, multiline)
}

func (view settingsView) paintSubviewHeader(bounds ui.Rect, title string) float32 {
	state := view.state
	local := state.local
	headerH := view.aiSubviewHeaderH()
	backRect := ui.Rect{X: bounds.X, Y: bounds.Y + (headerH-view.btnH())/2 - 2, Width: 76, Height: view.btnH()}
	view.buttonVariant(aiSubviewBackID, local("返回", "Back"), icons.ArrowLeft, backRect, btnGhost, true, state.closeAIMCPSubview)
	titleRect := ui.Rect{X: backRect.X + backRect.Width + 8, Y: bounds.Y, Width: max(0, bounds.Width-backRect.Width-8), Height: headerH - 4}
	view.label(title, titleRect, 14, gfx.WeightSemibold, view.palette.ink)
	return bounds.Y + headerH
}

func (view settingsView) paintCollapsibleRow(card ui.Rect, y float32, divider bool, id gfx.ID, label string, expanded bool, toggle func()) {
	row := view.cardRowAt(card, y, view.rowH(), divider)
	icon := icons.ChevronRight
	if expanded {
		icon = icons.ChevronDown
	}
	color := view.palette.inkSecondary
	if view.canvas.Hovered() == id {
		color = view.palette.ink
	}
	const iconSize = float32(14)
	view.canvas.DrawIcon(icon, ui.Rect{X: row.X, Y: row.Y + (row.Height-iconSize)/2, Width: iconSize, Height: iconSize}, color)
	view.label(label, ui.Rect{X: row.X + 20, Y: row.Y, Width: max(0, row.Width-20), Height: row.Height}, 12, gfx.WeightMedium, color)
	view.control(id, label, row, radiusSM, expanded, true, toggle)
}

func (view settingsView) paintDropdown(key string, id gfx.ID, bounds ui.Rect, current string, options []aiSelectOption, apply func(string)) {
	form := view.state.aiForm
	caption := current
	for _, opt := range options {
		if !opt.header && opt.value == current {
			caption = opt.label
			break
		}
	}
	open := form.openSelect == key
	hovered := view.canvas.Hovered() == id
	fill, border := view.palette.elevated, view.palette.borderControl
	if open {
		border = view.palette.accent
	} else if hovered {
		fill = view.palette.elevated.Mix(view.palette.ink, 0.04)
	}
	view.canvas.RoundedBorder(bounds, radiusMD, 1, border, fill)
	const iconSize = float32(13)
	textRect := ui.Rect{X: bounds.X + 10, Y: bounds.Y, Width: max(0, bounds.Width-30), Height: bounds.Height}
	view.label(caption, textRect, 12, gfx.WeightMedium, view.palette.ink)
	view.canvas.DrawIcon(icons.ChevronDown, ui.Rect{
		X: bounds.X + bounds.Width - 20, Y: bounds.Y + (bounds.Height-iconSize)/2,
		Width: iconSize, Height: iconSize,
	}, view.palette.muted)
	if view.canvas.FocusVisible() == id {
		view.canvas.RoundedBorder(bounds, radiusMD, 1.5, view.palette.accent, ui.Color{})
	}
	view.canvas.HitWithOptions(id, bounds, caption, gfx.HitOptions{Role: gfx.RoleButton, Hint: caption, Selected: open})
	if view.canvas.Clicked(id) {
		if open {
			form.openSelect = ""
		} else {
			form.openSelect = key
			form.selectScroll = 0
			open = true
		}
	}
	if open {
		form.selectAnchor = bounds
		form.selectCurrent = current
		form.selectOptions = options
		form.selectApply = apply
	}
}

func (view settingsView) paintAIMCPPopover(viewport ui.Rect) {
	form := view.state.aiForm
	if form == nil || form.openSelect == "" || len(form.selectOptions) == 0 || form.selectAnchor.Width <= 0 {
		return
	}
	canvas := view.canvas
	canvas.PushLayer(12)
	defer canvas.PopLayer()

	// Dismiss when clicking outside the dropdown menu
	canvas.HitWithOptions(aiSelectBackdropID, viewport, view.state.local("关闭菜单", "Close menu"), gfx.HitOptions{Role: gfx.RoleButton, Backdrop: true, SkipFocus: true})
	if canvas.Clicked(aiSelectBackdropID) {
		form.openSelect = ""
		return
	}

	itemH := view.palette.scaled(28)
	headerH := view.palette.scaled(24)
	const pad = float32(4)
	var contentH float32
	for _, opt := range form.selectOptions {
		if opt.header {
			contentH += headerH
		} else {
			contentH += itemH
		}
	}
	menuW := max(form.selectAnchor.Width, float32(180))
	maxH := min(float32(360), max(itemH*4, viewport.Height-24))
	menuH := min(contentH+2*pad, maxH)

	x := form.selectAnchor.X
	if x+menuW > viewport.X+viewport.Width-8 {
		x = viewport.X + viewport.Width - 8 - menuW
	}
	x = max(viewport.X+8, x)

	y := form.selectAnchor.Y + form.selectAnchor.Height + 4
	if y+menuH > viewport.Y+viewport.Height-8 {
		above := form.selectAnchor.Y - 4 - menuH
		if above >= viewport.Y+8 {
			y = above
		} else {
			y = max(viewport.Y+8, viewport.Y+viewport.Height-8-menuH)
		}
	}
	menuRect := ui.Rect{X: x, Y: y, Width: menuW, Height: menuH}
	form.selectMenuRect = menuRect
	paintPopoverSurface(canvas, view.palette, menuRect)

	inner := ui.Rect{X: menuRect.X + pad, Y: menuRect.Y + pad, Width: menuRect.Width - 2*pad, Height: menuRect.Height - 2*pad}
	scrollable := contentH > inner.Height+0.5
	var offsetY float32
	var listW float32 = inner.Width
	var area components.ScrollArea
	if scrollable {
		const gutter = float32(5)
		listW = inner.Width - gutter - 4
		scrollTheme := view.theme
		scrollTheme.Border = view.palette.scrollbar
		area = components.BeginScrollArea(canvas, scrollTheme, inner, ui.Size{Width: listW, Height: contentH}).
			Offset(0, form.selectScroll).ScrollbarSize(gutter).ReserveScrollbars().
			VerticalScrollbar(aiSelectScrollbarID, view.state.local("滚动菜单", "Scroll menu"), "")
		geom := area.BeginContent()
		form.selectScroll = geom.OffsetY
		form.selectMaxScroll = geom.MaxOffsetY
		offsetY = geom.OffsetY
	} else {
		form.selectScroll = 0
		form.selectMaxScroll = 0
	}

	curY := inner.Y - offsetY
	optionIndex := 0
	for index, opt := range form.selectOptions {
		if opt.header {
			if index > 0 {
				canvas.Fill(ui.Rect{X: inner.X + 8, Y: curY + 2, Width: listW - 16, Height: 1}, view.palette.border)
			}
			headRect := ui.Rect{X: inner.X + 10, Y: curY + 3, Width: listW - 16, Height: headerH - 3}
			view.label(opt.label, headRect, 11, gfx.WeightSemibold, view.palette.muted)
			curY += headerH
			continue
		}
		itemRect := ui.Rect{X: inner.X, Y: curY, Width: listW, Height: itemH}
		id := aiSelectOptionIDs.At(optionIndex)
		optionIndex++
		selected := opt.value == form.selectCurrent
		color, weight := view.palette.ink, float32(gfx.WeightRegular)
		if selected {
			canvas.Rounded(itemRect, radiusSM, view.palette.selected)
			color, weight = view.palette.accent, gfx.WeightSemibold
		} else if canvas.Hovered() == id {
			canvas.Rounded(itemRect, radiusSM, view.palette.hover)
		}
		if selected {
			canvas.DrawIcon(icons.Check, ui.Rect{X: itemRect.X + 8, Y: itemRect.Y + (itemRect.Height-13)/2, Width: 13, Height: 13}, view.palette.accent)
		}
		view.label(opt.label, itemRect.Inset(gfx.Insets{Left: 26, Right: 8}), 12, weight, color)
		value := opt.value
		view.control(id, opt.label, itemRect, radiusSM, selected, true, func() {
			apply := form.selectApply
			form.openSelect = ""
			if apply != nil {
				apply(value)
			}
		})
		curY += itemH
	}
	if scrollable {
		area.EndContent()
	}
}

func (view settingsView) paintActiveBadge(id gfx.ID, caption string, bounds ui.Rect) {
	view.canvas.Rounded(bounds, radiusMD, view.palette.selected)
	view.center(caption, bounds, 12, gfx.WeightSemibold, view.palette.accent)
	view.canvas.HitWithOptions(id, bounds, caption, gfx.HitOptions{Role: gfx.RoleButton, Hint: caption, Disabled: true, Selected: true})
}

func aiButtonPart(area ui.Rect, index, count int) ui.Rect {
	width := (area.Width - float32(count-1)*8) / float32(count)
	return ui.Rect{X: area.X + float32(index)*(width+8), Y: area.Y, Width: width, Height: area.Height}
}

// =============================================================================
// Section 1: AI 助手 (AI Assistant)
// =============================================================================

func (view settingsView) paintAISection(bounds ui.Rect) {
	form := view.state.aiForm
	if form == nil {
		return
	}
	if form.subview == aiSubviewProvider {
		view.paintAIProviderForm(bounds)
		return
	}
	view.paintAIProvidersCard(bounds)
	providers := view.state.aiDisplayProviders()
	var listH float32
	if len(providers) == 0 {
		listH = view.rowH()
	} else {
		listH = float32(len(providers)) * view.subRowH()
	}
	bounds.Y += view.headingH() + listH + view.rowH() + view.groupGap()
	if view.state.aiEnabled() {
		view.paintAIModelsCard(bounds)
	}
}

func (view settingsView) paintAIProvidersCard(bounds ui.Rect) {
	state := view.state
	local := state.local
	providers := state.aiDisplayProviders()
	var listH float32
	if len(providers) == 0 {
		listH = view.rowH()
	} else {
		listH = float32(len(providers)) * view.subRowH()
	}
	card := view.groupSized(bounds, local("服务商", "Providers"), listH+view.rowH())
	y := card.Y

	if len(providers) == 0 {
		row := view.cardRowAt(card, y, view.rowH(), false)
		view.label(local("尚未添加服务商，点击下方按钮添加 API 或本地 CLI", "No providers yet. Add an API or local CLI provider below."), row, 12, gfx.WeightRegular, view.palette.muted)
		y += view.rowH()
	} else {
		for index, profile := range providers {
			isLegacy := profile.ID == aiLegacyProfile
			active := (isLegacy && state.aiConfig.ActiveProviderID == "" && state.aiEnabled()) || (!isLegacy && profile.ID == state.aiConfig.ActiveProviderID)
			name := profile.Name
			if name == "" {
				name = defaultProfileDisplayName(local, profile)
			}
			subtitle := aiProviderSubtitle(local, profile)
			controls := view.rowAt(card, y, view.subRowH(), index > 0, name, subtitle, 174)
			useRect := ui.Rect{X: controls.X, Y: controls.Y, Width: 64, Height: controls.Height}
			editRect := ui.Rect{X: controls.X + 70, Y: controls.Y, Width: 60, Height: controls.Height}
			delRect := ui.Rect{X: controls.X + 136, Y: controls.Y, Width: 34, Height: controls.Height}

			profileID := profile.ID
			savedIdx := index
			if !isLegacy && state.aiConfig.ActiveProviderID == "" && state.aiEnabled() {
				savedIdx = index - 1
			}
			if active {
				view.paintActiveBadge(aiProfileUseIDs.At(index), local("使用中", "Active"), useRect)
			} else {
				view.button(aiProfileUseIDs.At(index), local("启用", "Use"), useRect, false, true, func() {
					state.useAIProfile(profileID)
				})
			}
			view.button(aiProfileEditIDs.At(index), local("编辑", "Edit"), editRect, false, true, func() {
				state.openAIProviderForm(profileID)
			})
			view.buttonVariant(aiProfileDeleteIDs.At(index), "", icons.Trash2, delRect, btnDangerSubtle, true, func() {
				if isLegacy {
					state.disableAIProvider()
				} else {
					state.deleteAIProfile(savedIdx)
				}
			})
			y += view.subRowH()
		}
	}

	footer := view.cardRowAt(card, y, view.rowH(), true)
	btnY := footer.Y + (footer.Height-view.btnH())/2
	if state.aiEnabled() {
		view.button(aiDisableID, local("停用 AI", "Disable AI"), ui.Rect{X: footer.X, Y: btnY, Width: 84, Height: view.btnH()}, false, true, state.disableAIProvider)
	}
	addW := float32(120)
	view.buttonVariant(aiProfileAddID, local("添加服务商", "Add provider"), icons.Plus, ui.Rect{
		X: footer.X + footer.Width - addW, Y: btnY, Width: addW, Height: view.btnH(),
	}, btnPrimary, len(state.aiConfig.Providers) < 24, func() {
		state.openAIProviderForm("")
	})
}

func (view settingsView) paintAIModelsCard(bounds ui.Rect) {
	state := view.state
	local, form := state.local, state.aiForm
	isCLI := aiclient.IsCLIProvider(state.aiConfig.Provider)
	bodyH := view.aiModelsCardHeight() - view.headingH()
	card := view.groupSized(bounds, local("模型", "Models"), bodyH)
	y := card.Y

	// Header row: active provider + current model/status + Test & Discover buttons
	currentModel := state.aiConfig.Model
	if currentModel == "" && isCLI {
		currentModel = "default"
	}
	subtitle := local("当前：", "Current: ") + currentModel
	if currentModel == "" {
		subtitle = local("尚未选择模型", "No model selected")
	}
	if form.modelFetchStatus != "" {
		subtitle += " · " + form.modelFetchStatus
	}
	titleStr := state.activeAIProviderTitle()
	controls := view.rowAt(card, y, view.subRowH(), false, titleStr, subtitle, 212)
	if form.lastLatencyMs > 0 {
		latText := "✓ " + strconv.FormatInt(form.lastLatencyMs, 10) + "ms"
		latStyle := gfx.TextStyle{Size: state.uiSize(10.5), Weight: gfx.WeightSemibold, Color: view.palette.success, Mono: true}
		latW := view.canvas.TextWidthStyle(latText, latStyle) + 14
		titleW := view.canvas.TextWidthWeight(titleStr, state.uiSize(13), gfx.WeightMedium)
		latX := card.X + settingsInset + titleW + 10
		if latX+latW <= controls.X-8 {
			top := y + (view.subRowH()-view.palette.scaled(36))/2
			latRect := ui.Rect{X: latX, Y: top + view.palette.scaled(1), Width: latW, Height: view.palette.scaled(18)}
			view.canvas.RoundedBorder(latRect, radiusPill, 1, view.palette.elevated.Mix(view.palette.success, 0.35), view.palette.elevated.Mix(view.palette.success, 0.10))
			view.canvas.LabelCenter(latText, latRect, latStyle)
		}
	}
	testLabel := local("测试连接", "Test")
	if isCLI {
		testLabel = local("检测状态", "Check")
	}
	fetchLabel := local("探测模型", "Discover")
	if form.modelFetching {
		fetchLabel = local("取消探测", "Cancel")
	} else if len(form.models) > 0 {
		fetchLabel = local("刷新模型", "Refresh")
	}
	view.button(aiTestID, testLabel, ui.Rect{X: controls.X, Y: controls.Y, Width: 94, Height: controls.Height}, false, true, state.testAIProvider)
	view.buttonVariant(aiModelFetchID, fetchLabel, icons.RefreshCw, ui.Rect{X: controls.X + 102, Y: controls.Y, Width: 110, Height: controls.Height}, btnSecondary, true, func() {
		state.fetchAIModels(false)
	})
	y += view.subRowH()

	// Search & selectable model list
	if len(form.models) > 0 {
		if len(form.models) > aiModelPageSize {
			searchRow := view.cardRowAt(card, y, view.rowH(), true)
			inputArea := ui.Rect{X: searchRow.X, Y: searchRow.Y + (searchRow.Height-view.btnH())/2, Width: searchRow.Width, Height: view.btnH()}
			searchVal := ""
			if input := form.fields[aiModelSearchID]; input != nil && input.Editor != nil {
				searchVal = input.Editor.String()
			}
			view.paintSearchInput(inputArea, aiModelSearchID, local("筛选模型", "Filter models"), local("按名称或 ID 筛选模型…", "Filter by name or model ID…"), searchVal)
			y += view.rowH()
		}
		filtered := form.filteredModels()
		if len(filtered) == 0 {
			emptyRow := view.cardRowAt(card, y, view.rowH(), true)
			view.label(local("没有匹配的模型", "No matching models"), emptyRow, 12, gfx.WeightRegular, view.palette.muted)
			y += view.rowH()
		} else {
			start := form.modelPage * aiModelPageSize
			end := min(start+aiModelPageSize, len(filtered))
			for index, item := range filtered[start:end] {
				title, sub := aiModelTitleSubtitle(local, item, isCLI)
				h := view.rowH()
				if sub != "" {
					h = view.aiModelRowH()
				}
				selected := currentModel == item.ID || (isCLI && item.ID == "default" && state.aiConfig.Model == "")
				actionRect := view.rowAt(card, y, h, true, title, sub, 76)
				modelID := item.ID
				if selected {
					view.paintActiveBadge(aiModelRowIDs.At(index), local("使用中", "Active"), actionRect)
				} else {
					view.button(aiModelRowIDs.At(index), local("使用", "Use"), actionRect, false, true, func() {
						state.applyActiveModel(modelID)
					})
				}
				y += h
			}
			if len(filtered) > aiModelPageSize {
				pagerText := strconv.Itoa(start+1) + "–" + strconv.Itoa(end) + " / " + strconv.Itoa(len(filtered))
				pagerRow := view.cardRowAt(card, y, view.rowH(), true)
				view.label(pagerText, ui.Rect{X: pagerRow.X, Y: pagerRow.Y, Width: max(0, pagerRow.Width-160), Height: pagerRow.Height}, 12, gfx.WeightRegular, view.palette.muted)
				pagerBtns := ui.Rect{X: pagerRow.X + pagerRow.Width - 152, Y: pagerRow.Y + (pagerRow.Height-view.btnH())/2, Width: 152, Height: view.btnH()}
				view.button(aiModelPrevID, local("上一页", "Prev"), aiButtonPart(pagerBtns, 0, 2), false, form.modelPage > 0, func() { form.modelPage-- })
				view.button(aiModelNextID, local("下一页", "Next"), aiButtonPart(pagerBtns, 1, 2), false, end < len(filtered), func() { form.modelPage++ })
				y += view.rowH()
			}
		}
	}

	// Bottom manual model override row
	placeholder := local("例如 gpt-5.4 或 claude-sonnet-4-6", "e.g. gpt-5.4 or claude-sonnet-4-6")
	if isCLI {
		placeholder = "default"
	}
	manualArea := view.rowAt(card, y, view.rowH(), true, local("手动指定", "Custom ID"), "", min(float32(340), card.Width*0.68))
	applyW := float32(68)
	inputRect := ui.Rect{X: manualArea.X, Y: manualArea.Y, Width: max(40, manualArea.Width-applyW-8), Height: manualArea.Height}
	applyRect := ui.Rect{X: manualArea.X + manualArea.Width - applyW, Y: manualArea.Y, Width: applyW, Height: manualArea.Height}
	view.paintInputAt(inputRect, aiModelID, local("模型", "Model"), placeholder, false, false)
	view.button(aiModelApplyID, local("应用", "Apply"), applyRect, false, true, func() {
		state.applyActiveModel(form.value(aiModelID))
	})
}

func (view settingsView) paintAIProviderForm(bounds ui.Rect) {
	state := view.state
	local, form := state.local, state.aiForm
	title := local("添加服务商", "Add provider")
	if form.editingProfileID != "" {
		title = local("编辑服务商", "Edit provider")
	}
	y := view.paintSubviewHeader(bounds, title)

	isCLI := form.editorMode() == "cli"
	var bodyH float32
	if isCLI {
		bodyH = 3*view.rowH() + view.subRowH()
		if form.showAdvanced {
			bodyH += 2 * view.rowH()
		}
	} else {
		bodyH = 5 * view.rowH()
		if form.showAdvanced {
			bodyH += 4 * view.rowH()
		}
	}
	cardBounds := ui.Rect{X: bounds.X, Y: y, Width: bounds.Width}
	noteH := view.palette.scaled(18)
	view.label(local("密钥与凭证仅保存在本机私密配置文件中，绝不会写入工作区文档。", "API keys and credentials stay private on this device and are never written to notes."), ui.Rect{X: bounds.X + 4, Y: y, Width: bounds.Width - 8, Height: noteH}, 11, gfx.WeightRegular, view.palette.muted)
	cardBounds.Y += noteH + 4
	card := view.groupSized(cardBounds, local("连接配置", "Connection"), bodyH)
	cy := card.Y

	// Row 0: Unified Provider dropdown (Local CLI + API Presets in one grouped select)
	providerOpts := make([]aiSelectOption, 0, len(cliChoices)+len(apiPresets)+2)
	providerOpts = append(providerOpts, aiSelectOption{label: local("本地 CLI", "Local CLI"), header: true})
	for _, item := range cliChoices {
		providerOpts = append(providerOpts, aiSelectOption{value: "cli:" + item.value, label: item.label + " (CLI)"})
	}
	providerOpts = append(providerOpts, aiSelectOption{label: local("API 服务商", "API Providers"), header: true})
	for _, item := range apiPresets {
		label := item.label
		if item.id == "custom" {
			label = local("自定义服务商", "Custom")
		}
		providerOpts = append(providerOpts, aiSelectOption{value: "api:" + item.id, label: label})
	}
	currentSelection := "api:" + form.preset
	if isCLI {
		currentSelection = "cli:" + form.provider
	}
	dropRect := view.rowAt(card, cy, view.rowH(), false, local("服务商", "Provider"), "", min(float32(310), card.Width*0.58))
	view.paintDropdown("provider-unified", aiProviderSelectID, dropRect, currentSelection, providerOpts, func(value string) {
		if cliKind, ok := strings.CutPrefix(value, "cli:"); ok {
			state.pickCLI(cliKind)
		} else if presetID, ok := strings.CutPrefix(value, "api:"); ok {
			state.pickAPIPreset(presetID)
		}
	})
	cy += view.rowH()

	if isCLI {
		view.paintFieldRowAt(card, cy, view.rowH(), true, aiProviderNameID, local("名称", "Name"), "", local("显示名称", "Display name"), false, false)
		cy += view.rowH()

		detection := form.cliDetection
		if detection == "" {
			detection = local("留空将自动从 PATH 与常见目录查找", "Leave empty to auto-detect from PATH")
		}
		view.paintFieldRowAt(card, cy, view.subRowH(), true, aiCLIPathID, local("CLI 路径", "CLI path"), detection, local("自动查找", "Auto-detect"), false, false)
		cy += view.subRowH()

		view.paintCollapsibleRow(card, cy, true, aiAdvancedToggleID, local("高级选项（代理 / CA 环境变量）", "Advanced (Proxy / CA variables)"), form.showAdvanced, func() {
			form.showAdvanced = !form.showAdvanced
		})
		cy += view.rowH()
		if form.showAdvanced {
			view.paintFieldRowAt(card, cy, 2*view.rowH(), true, aiCLIEnvID, local("代理 / CA 变量", "Proxy / CA env"), "", "HTTPS_PROXY=http://...", false, true)
			cy += 2 * view.rowH()
		}
	} else {
		view.paintFieldRowAt(card, cy, view.rowH(), true, aiProviderNameID, local("名称", "Name"), "", local("显示名称", "Display name"), false, false)
		cy += view.rowH()

		view.paintFieldRowAt(card, cy, view.rowH(), true, aiBaseURLID, local("服务地址", "Base URL"), "", "https://api.openai.com/v1", false, false)
		cy += view.rowH()

		view.paintFieldRowAt(card, cy, view.rowH(), true, aiAPIKeyID, "API Key", "", local("本地加密/隔离存储", "Stored locally"), true, false)
		cy += view.rowH()

		view.paintCollapsibleRow(card, cy, true, aiAdvancedToggleID, local("高级选项（协议、认证方式、请求头）", "Advanced (Protocol, Auth, Headers)"), form.showAdvanced, func() {
			form.showAdvanced = !form.showAdvanced
		})
		cy += view.rowH()
		if form.showAdvanced {
			protoOpts := []aiSelectOption{
				{value: "", label: local("自动", "Auto")},
				{value: "openai-chat", label: "OpenAI Chat"},
				{value: "openai-responses", label: "OpenAI Responses"},
				{value: "anthropic-messages", label: "Anthropic Messages"},
				{value: "ollama-chat", label: "Ollama Chat"},
			}
			protoRect := view.rowAt(card, cy, view.rowH(), true, local("API 协议", "Protocol"), "", min(float32(310), card.Width*0.58))
			view.paintDropdown("api-protocol", aiProtocolSelectID, protoRect, form.protocol, protoOpts, func(value string) { form.protocol = value })
			cy += view.rowH()

			view.segments(view.rowAt(card, cy, view.rowH(), true, local("认证方式", "Auth style"), "", min(float32(270), card.Width*0.58)), form.auth, []settingOption{
				{aiAuthIDs.At(0), "", local("自动", "Auto"), ""},
				{aiAuthIDs.At(1), "bearer", "Bearer", ""},
				{aiAuthIDs.At(2), "x-api-key", "x-api-key", ""},
			}, true, func(value string) { form.auth = value })
			cy += view.rowH()

			view.paintFieldRowAt(card, cy, 2*view.rowH(), true, aiHeadersID, local("自定义请求头", "Custom headers"), "", "Key: Value", false, true)
			cy += 2 * view.rowH()
		}
	}

	nextY := card.Y + card.Height
	if isCLI {
		noteRect := ui.Rect{X: bounds.X + 4, Y: nextY + 6, Width: bounds.Width - 8, Height: view.aiNoteH() - 6}
		view.label(local("本地 CLI 仅用于文本生成，自动禁用本地工具、外部 MCP 与 hooks，结果经画布审阅卡确认。", "Local CLI is text-only: native tools, external MCP, and hooks are disabled; edits require review."), noteRect, 11, gfx.WeightRegular, view.palette.muted)
		nextY += view.aiNoteH()
	}

	// Bottom action bar
	barY := nextY + (view.aiActionBarH()-view.btnH())/2
	testLabel := local("测试连接", "Test connection")
	if isCLI {
		testLabel = local("检测状态", "Check status")
	}
	view.button(aiTestID, testLabel, ui.Rect{X: bounds.X, Y: barY, Width: 104, Height: view.btnH()}, false, true, state.testAIProvider)
	saveW, cancelW := float32(88), float32(76)
	view.button(aiFormCancelID, local("取消", "Cancel"), ui.Rect{X: bounds.X + bounds.Width - saveW - cancelW - 8, Y: barY, Width: cancelW, Height: view.btnH()}, false, true, state.closeAIMCPSubview)
	view.button(aiSaveID, local("保存", "Save"), ui.Rect{X: bounds.X + bounds.Width - saveW, Y: barY, Width: saveW, Height: view.btnH()}, true, true, state.saveProviderForm)
}

// =============================================================================
// Section 2: MCP
// =============================================================================

func (view settingsView) paintMCPSection(bounds ui.Rect) {
	form := view.state.aiForm
	if form == nil {
		return
	}
	if form.subview == aiSubviewExternalMCP {
		view.paintMCPExternalForm(bounds)
		return
	}
	view.paintMCPLocalCard(bounds)
	bounds.Y += view.headingH() + 5*view.subRowH() + view.palette.scaled(86) + view.groupGap()
	view.paintMCPExternalCard(bounds)
}

func (view settingsView) paintMCPLocalCard(bounds ui.Rect) {
	state := view.state
	local, form := state.local, state.aiForm
	subRowH := view.subRowH()
	previewH := view.palette.scaled(86)
	card := view.groupSized(bounds, local("本地 MCP 服务", "Local MCP server"), 5*subRowH+previewH)
	y := card.Y

	// Row 1: Enable local server (live status in subtitle)
	status := local("服务已关闭", "Server is off")
	switch {
	case state.mcpServerErr == mcpserver.ErrServerAlreadyRunning.Error():
		status = local("另一个 MarkStack 实例正在运行 MCP 服务", "Another MarkStack instance is running the MCP server")
	case state.mcpServerErr == mcpserver.ErrListen.Error():
		status = local("端口 ", "Port ") + strconv.Itoa(state.aiConfig.ServerPort) + local(" 被占用，无法启动", " is already in use")
	case state.mcpServerErr != "":
		status = state.mcpServerErr
	case state.mcpServer != nil:
		status = local("运行中 · ", "Running · ") + state.mcpServer.URL()
	case state.aiConfig.ServerEnabled:
		status = local("服务尚未启动", "Server has not started")
	}
	enableLabel := local("启用本地服务", "Enable local server")
	if view.switchControl(mcpServerEnabledID, view.rowAt(card, y, subRowH, false, enableLabel, status, 48), enableLabel, form.serverEnabled, true) {
		form.serverEnabled = !form.serverEnabled
		state.saveLocalMCP()
	}
	y += subRowH

	// Row 2: Allow write proposals & export
	writeLabel := local("允许写入提案与导出", "Allow edit proposals and exports")
	writeSub := local("外部修改和导出请求仍须在画布审阅卡确认", "External edits and exports still require review")
	if view.switchControl(mcpAllowWriteID, view.rowAt(card, y, subRowH, true, writeLabel, writeSub, 48), writeLabel, form.allowWrite, true) {
		form.allowWrite = !form.allowWrite
		state.saveLocalMCP()
	}
	y += subRowH

	// Row 3: Loopback port + Apply
	portSub := state.mcpPortNotice
	if portSub == "" {
		portSub = local("默认固定 27182；若被占用会自动顺延并记住", "Fixed default 27182; auto-avoids conflicts and remembers")
	}
	portControls := view.rowAt(card, y, subRowH, true, local("回环端口", "Loopback port"), portSub, 170)
	portInput := ui.Rect{X: portControls.X, Y: portControls.Y, Width: 94, Height: portControls.Height}
	portApply := ui.Rect{X: portControls.X + 102, Y: portControls.Y, Width: 68, Height: portControls.Height}
	view.paintInputAt(portInput, mcpServerPortID, local("回环端口", "Loopback port"), "27182", false, false)
	view.button(mcpSaveID, local("应用", "Apply"), portApply, true, true, state.saveLocalMCP)
	y += subRowH

	// Row 4: Target client dropdown + Copy Config + Copy HTTP
	target := form.clientTarget
	if target == "" {
		target = "claude-desktop"
	}
	clientOpts := make([]aiSelectOption, 0, len(mcpTemplateTargets))
	for _, item := range mcpTemplateTargets {
		clientOpts = append(clientOpts, aiSelectOption{value: item.value, label: item.label})
	}
	copyArea := view.rowAt(card, y, subRowH, true, local("接入客户端", "Connect client"), local("复制零密钥配置或 HTTP 地址", "Copy stdio config or HTTP URL"), min(float32(314), card.Width*0.62))
	httpW := float32(70)
	copyW := float32(82)
	dropW := max(110, copyArea.Width-httpW-copyW-14)
	dropRect := ui.Rect{X: copyArea.X, Y: copyArea.Y, Width: dropW, Height: copyArea.Height}
	copyRect := ui.Rect{X: dropRect.X + dropRect.Width + 7, Y: copyArea.Y, Width: copyW, Height: copyArea.Height}
	httpRect := ui.Rect{X: copyRect.X + copyRect.Width + 7, Y: copyArea.Y, Width: httpW, Height: copyArea.Height}
	view.paintDropdown("mcp-client", mcpClientSelectID, dropRect, target, clientOpts, state.setMCPClientTarget)
	view.button(mcpCopyID, local("复制配置", "Copy config"), copyRect, false, true, state.copyMCPStdioConfig)
	view.buttonVariant(mcpCopyHTTPID, "HTTP", icons.Copy, httpRect, btnSecondary, true, state.copyMCPHTTPAddress)
	y += subRowH

	// Row 5: Temporary token reset
	tokenSub := local("关闭 MarkStack 后立即失效，不写入任何配置文件", "Expires when MarkStack closes; never written to configs")
	view.button(mcpResetTokenID, local("重置 Token", "Reset token"), view.rowAt(card, y, subRowH, true, local("临时会话 Token", "Session token"), tokenSub, 102), false, state.mcpServer != nil, state.resetMCPToken)
	y += subRowH

	// Masked client config preview card (code-sheet style)
	previewRow := view.cardRowAt(card, y, previewH, true)
	boxRect := ui.Rect{X: previewRow.X, Y: previewRow.Y + 8, Width: previewRow.Width, Height: previewRow.Height - 16}
	view.canvas.RoundedBorder(boxRect, radiusMD, 1, view.palette.border, view.palette.bar)
	formatTag := "JSON"
	if target == "codex" {
		formatTag = "TOML"
	}
	view.label(formatTag+" · "+mcpClientLabel(target), ui.Rect{X: boxRect.X + 12, Y: boxRect.Y + 4, Width: boxRect.Width - 24, Height: 16}, 10.5, gfx.WeightSemibold, view.palette.accent)
	view.canvas.Fill(ui.Rect{X: boxRect.X + 1, Y: boxRect.Y + 23, Width: boxRect.Width - 2, Height: 1}, view.palette.border)
	line1 := `"markstack": { "command": "markstack", "args": ["--mcp-stdio"] }`
	if target == "codex" {
		line1 = `[mcp_servers.markstack] command = "markstack"`
	}
	line2 := `HTTP: http://127.0.0.1:` + strconv.Itoa(state.aiConfig.ServerPort) + `/mcp · Authorization = "Bearer ********"`
	view.canvas.Label(ellipsize(view.canvas, line1, boxRect.Width-24, state.uiSize(11)), ui.Rect{X: boxRect.X + 12, Y: boxRect.Y + 28, Width: boxRect.Width - 24, Height: 16}, gfx.TextStyle{
		Size: state.uiSize(11), Weight: gfx.WeightRegular, Color: view.palette.ink, Mono: true,
	})
	view.canvas.Label(ellipsize(view.canvas, line2, boxRect.Width-24, state.uiSize(11)), ui.Rect{X: boxRect.X + 12, Y: boxRect.Y + 46, Width: boxRect.Width - 24, Height: 16}, gfx.TextStyle{
		Size: state.uiSize(11), Weight: gfx.WeightRegular, Color: view.palette.muted, Mono: true,
	})
}

func (view settingsView) paintMCPExternalCard(bounds ui.Rect) {
	state := view.state
	local := state.local
	servers := state.aiConfig.MCPServers
	var listH float32
	if len(servers) == 0 {
		listH = view.rowH()
	} else {
		listH = float32(len(servers)) * view.subRowH()
	}
	card := view.groupSized(bounds, local("外部只读 MCP 资源", "External read-only MCP sources"), listH+view.rowH())
	y := card.Y

	if len(servers) == 0 {
		row := view.cardRowAt(card, y, view.rowH(), false)
		view.label(local("尚未添加外部资源源，添加后可在 AI 助手中用 @ 引用只读资料", "No external sources yet. Add one to reference via @ in AI Assistant."), row, 12, gfx.WeightRegular, view.palette.muted)
		y += view.rowH()
	} else {
		for index, source := range servers {
			sub := "stdio · " + source.Command
			if source.Transport == "http" {
				sub = "HTTP · " + source.URL
			}
			controls := view.rowAt(card, y, view.subRowH(), index > 0, source.Name, sub, 166)
			toggle := ui.Rect{X: controls.X, Y: controls.Y, Width: 48, Height: controls.Height}
			if view.switchControl(mcpExternalSwitch.At(index), toggle, local("启停 ", "Toggle ")+source.Name, source.Enabled, true) {
				state.changeExternalMCPSource(index, false)
			}
			testRect := ui.Rect{X: controls.X + 56, Y: controls.Y, Width: 68, Height: controls.Height}
			delRect := ui.Rect{X: controls.X + 132, Y: controls.Y, Width: 34, Height: controls.Height}
			idx := index
			view.button(mcpExternalTest.At(index), local("测试", "Test"), testRect, false, true, func() { state.testExternalMCPSource(idx) })
			view.buttonVariant(mcpExternalDelete.At(index), "", icons.Trash2, delRect, btnDangerSubtle, true, func() { state.changeExternalMCPSource(idx, true) })
			y += view.subRowH()
		}
	}

	footer := view.cardRowAt(card, y, view.rowH(), true)
	addW := float32(124)
	view.buttonVariant(mcpExternalOpenAddID, local("添加外部源", "Add source"), icons.Plus, ui.Rect{
		X: footer.X + footer.Width - addW, Y: footer.Y + (footer.Height-view.btnH())/2, Width: addW, Height: view.btnH(),
	}, btnPrimary, true, state.openExternalMCPForm)
}

func (view settingsView) paintMCPExternalForm(bounds ui.Rect) {
	state := view.state
	local, form := state.local, state.aiForm
	y := view.paintSubviewHeader(bounds, local("添加外部只读 MCP 资源源", "Add external read-only MCP source"))

	bodyH := 5 * view.rowH()
	if form.extShowAdvanced {
		bodyH += 2 * view.rowH()
	}
	card := view.groupSized(ui.Rect{X: bounds.X, Y: y, Width: bounds.Width}, local("连接配置", "Connection"), bodyH)
	cy := card.Y

	view.segments(view.rowAt(card, cy, view.rowH(), false, local("传输方式", "Transport"), "", 180), form.transport, []settingOption{
		{mcpExternalStdioID, "stdio", "stdio", ""},
		{mcpExternalHTTPID, "http", "HTTP", ""},
	}, true, func(value string) {
		if form.transport != value {
			form.transport = value
			form.setField(mcpExternalTargetID, "")
		}
	})
	cy += view.rowH()

	view.paintFieldRowAt(card, cy, view.rowH(), true, mcpExternalNameID, local("名称", "Name"), "", local("例如 公司文档库", "e.g. Company Docs"), false, false)
	cy += view.rowH()

	if form.transport == "http" {
		view.paintFieldRowAt(card, cy, view.rowH(), true, mcpExternalTargetID, "URL", "", "https://", false, false)
		cy += view.rowH()
		view.paintFieldRowAt(card, cy, view.rowH(), true, mcpExternalTokenID, "Bearer Token", "", local("可选", "Optional"), true, false)
		cy += view.rowH()
		view.paintCollapsibleRow(card, cy, true, mcpExternalAdvID, local("高级选项（自定义请求头）", "Advanced (Custom headers)"), form.extShowAdvanced, func() {
			form.extShowAdvanced = !form.extShowAdvanced
		})
		cy += view.rowH()
		if form.extShowAdvanced {
			view.paintFieldRowAt(card, cy, 2*view.rowH(), true, mcpExternalHeadersID, local("自定义请求头", "Custom headers"), "", "Key: Value", false, true)
		}
	} else {
		view.paintFieldRowAt(card, cy, view.rowH(), true, mcpExternalTargetID, local("命令", "Command"), "", local("可执行文件路径或命令名", "Executable path or command"), false, false)
		cy += view.rowH()
		view.paintFieldRowAt(card, cy, view.rowH(), true, mcpExternalArgsID, local("参数 JSON", "Arguments JSON"), "", `["--flag"]`, false, false)
		cy += view.rowH()
		view.paintCollapsibleRow(card, cy, true, mcpExternalAdvID, local("高级选项（环境变量）", "Advanced (Environment variables)"), form.extShowAdvanced, func() {
			form.extShowAdvanced = !form.extShowAdvanced
		})
		cy += view.rowH()
		if form.extShowAdvanced {
			view.paintFieldRowAt(card, cy, 2*view.rowH(), true, mcpExternalEnvID, local("环境变量", "Environment"), "", "KEY=VALUE", false, true)
		}
	}

	barY := card.Y + card.Height + (view.aiActionBarH()-view.btnH())/2
	saveW, cancelW := float32(104), float32(76)
	view.button(aiFormCancelID, local("取消", "Cancel"), ui.Rect{X: bounds.X + bounds.Width - saveW - cancelW - 8, Y: barY, Width: cancelW, Height: view.btnH()}, false, true, state.closeAIMCPSubview)
	view.button(mcpExternalAddID, local("添加并保存", "Add & save"), ui.Rect{X: bounds.X + bounds.Width - saveW, Y: barY, Width: saveW, Height: view.btnH()}, true, true, state.addExternalMCPSource)
}

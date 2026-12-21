package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"maps"
	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/aiclient"
	"markstack/internal/editproposal"
	"markstack/internal/mcpbridge"
	"markstack/internal/secrets"
	"slices"
	"strconv"
	"strings"
)

var (
	mcpServerEnabledID      = controlTree.ID(page, "mcp-server-enabled")
	mcpAllowWriteID         = controlTree.ID(page, "mcp-allow-write")
	mcpServerPortID         = controlTree.ID(page, "mcp-server-port")
	mcpSaveID               = controlTree.ID(page, "mcp-save")
	mcpCopyID               = controlTree.ID(page, "mcp-copy-stdio")
	mcpCopyHTTPID           = controlTree.ID(page, "mcp-copy-http")
	mcpClientSelectID       = controlTree.ID(page, "mcp-client-select")
	mcpResetTokenID         = controlTree.ID(page, "mcp-reset-token")
	aiDisableID             = controlTree.ID(page, "ai-disable")
	aiProviderSelectID      = controlTree.ID(page, "ai-provider-select")
	aiProtocolSelectID      = controlTree.ID(page, "ai-protocol-select")
	aiAdvancedToggleID      = controlTree.ID(page, "ai-advanced-toggle")
	aiSelectScrollbarID     = controlTree.ID(page, "ai-select-scrollbar")
	aiProviderNameID        = controlTree.ID(page, "ai-provider-name")
	aiBaseURLID             = controlTree.ID(page, "ai-base-url")
	aiModelID               = controlTree.ID(page, "ai-model")
	aiModelApplyID          = controlTree.ID(page, "ai-model-apply")
	aiFastModelID           = controlTree.ID(page, "ai-fast-model")
	aiFastModelApplyID      = controlTree.ID(page, "ai-fast-model-apply")
	aiSystemPromptID        = controlTree.ID(page, "ai-system-prompt")
	aiGenerationSaveID      = controlTree.ID(page, "ai-generation-save")
	aiGenerationCancelID    = controlTree.ID(page, "ai-generation-cancel")
	aiGenerationDefaultsID  = controlTree.ID(page, "ai-generation-defaults")
	aiTemperaturePreciseID  = controlTree.ID(page, "ai-temperature-precise")
	aiTemperatureBalancedID = controlTree.ID(page, "ai-temperature-balanced")
	aiTemperatureCreativeID = controlTree.ID(page, "ai-temperature-creative")
	aiSendEnterID           = controlTree.ID(page, "ai-send-enter")
	aiSendPrimaryEnterID    = controlTree.ID(page, "ai-send-primary-enter")
	aiAPIKeyID              = controlTree.ID(page, "ai-api-key")
	aiCLIPathID             = controlTree.ID(page, "ai-cli-path")
	aiCLIEnvID              = controlTree.ID(page, "ai-cli-env")
	aiHeadersID             = controlTree.ID(page, "ai-headers")
	aiSaveID                = controlTree.ID(page, "ai-save")
	aiTestID                = controlTree.ID(page, "ai-test")
	aiSubviewBackID         = controlTree.ID(page, "ai-subview-back")
	aiFormCancelID          = controlTree.ID(page, "ai-form-cancel")
	aiModelFetchID          = controlTree.ID(page, "ai-model-fetch")
	aiModelSearchID         = controlTree.ID(page, "ai-model-search")
	aiModelPrevID           = controlTree.ID(page, "ai-model-prev")
	aiModelNextID           = controlTree.ID(page, "ai-model-next")
	aiProfileAddID          = controlTree.ID(page, "ai-profile-add")
	aiProfileUseIDs         = controlTree.Sub(page, controlTree.Name("ai-profile-use"))
	aiProfileEditIDs        = controlTree.Sub(page, controlTree.Name("ai-profile-edit"))
	aiProfileDeleteIDs      = controlTree.Sub(page, controlTree.Name("ai-profile-delete"))
	aiModelRowIDs           = controlTree.Sub(page, controlTree.Name("ai-model-choice"))
	aiAuthIDs               = controlTree.Sub(page, controlTree.Name("ai-auth"))
	aiSelectBackdropID      = controlTree.ID(page, "ai-select-backdrop")
	aiSelectOptionIDs       = controlTree.Sub(page, controlTree.Name("ai-select-option"))
	mcpExternalOpenAddID    = controlTree.ID(page, "mcp-external-open-add")
	mcpExternalAdvID        = controlTree.ID(page, "mcp-external-advanced")
	mcpExternalStdioID      = controlTree.ID(page, "mcp-external-stdio")
	mcpExternalHTTPID       = controlTree.ID(page, "mcp-external-http")
	mcpExternalNameID       = controlTree.ID(page, "mcp-external-name")
	mcpExternalTargetID     = controlTree.ID(page, "mcp-external-target")
	mcpExternalArgsID       = controlTree.ID(page, "mcp-external-args")
	mcpExternalTokenID      = controlTree.ID(page, "mcp-external-token")
	mcpExternalEnvID        = controlTree.ID(page, "mcp-external-env")
	mcpExternalHeadersID    = controlTree.ID(page, "mcp-external-headers")
	mcpExternalAddID        = controlTree.ID(page, "mcp-external-add")
	mcpExternalSwitch       = controlTree.Sub(page, controlTree.Name("mcp-external-switch"))
	mcpExternalDelete       = controlTree.Sub(page, controlTree.Name("mcp-external-delete"))
	mcpExternalTest         = controlTree.Sub(page, controlTree.Name("mcp-external-test"))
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
	temperature     float64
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
	fields        map[gfx.ID]*vivaapp.TextInput
	feedback      string
	lastLatencyMs int64
	testSequence  int
	cancelTest    context.CancelFunc
}

func (ctrl aiController) initAIMCPForm() {
	ctrl.state.runtime.desktop.ensureCredentialsReady(ctrl.state)
	cfg := ctrl.state.ai.config
	clientTarget := cfg.MCPClientTarget
	if clientTarget == "" {
		clientTarget = "claude-desktop"
	}
	form := &aiMCPForm{
		serverEnabled: cfg.ServerEnabled,
		allowWrite:    cfg.ServerAllowWrite,
		clientTarget:  clientTarget,
		temperature:   cfg.Temperature,
		transport:     "stdio",
		fields:        make(map[gfx.ID]*vivaapp.TextInput),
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
		aiFastModelID:        cfg.FastModel,
		aiSystemPromptID:     cfg.SystemPrompt,
		aiProviderNameID:     "",
		aiBaseURLID:          "",
		aiAPIKeyID:           "",
		aiCLIPathID:          "",
		aiHeadersID:          "",
		aiCLIEnvID:           "",
	} {
		form.setField(id, value)
	}
	if ctrl.state.ai.loadErr != nil {
		form.feedback = credentialFailureText(ctrl.state.local, ctrl.state.ai.loadErr)
		if form.feedback == "" {
			form.feedback = aiclient.RedactError(ctrl.state.ai.loadErr)
		}
	}
	ctrl.state.ai.form = form
	if ctrl.state.settings.section == settingsAI && aiclient.IsCLIProvider(cfg.Provider) {
		ctrl.autoFetchCLIModelsForActive()
	}
}

func (state *aiWorkspaceState) closeAIMCPForm() {
	if form := state.form; form != nil {
		if form.cancelTest != nil {
			form.cancelTest()
		}
		if form.cancelModelFetch != nil {
			form.cancelModelFetch()
		}
	}
	state.form = nil
}

func (ctrl aiController) closeAIMCPSubview() {
	form := ctrl.state.ai.form
	if form == nil {
		return
	}
	form.subview = aiSubviewNone
	form.openSelect = ""
	form.editingProfileID = ""
	form.showAdvanced = false
	form.extShowAdvanced = false
	ctrl.state.settings.scroll = 0
	ctrl.resetAITestOnly()
	form.setField(aiModelID, ctrl.state.ai.config.Model)
	form.setField(aiFastModelID, ctrl.state.ai.config.FastModel)
	ctrl.state.invalidator.Invalidate()
}

func (form *aiMCPForm) setField(id gfx.ID, value string) {
	form.fields[id] = &vivaapp.TextInput{Editor: text.NewEditor(value)}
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

func (ctrl aiController) openAIProviderForm(profileID string) {
	form := ctrl.state.ai.form
	if form == nil {
		return
	}
	ctrl.resetAITestOnly()
	var profile aiclient.AIProviderProfile
	switch profileID {
	case "":
		profile = aiclient.AIProviderProfile{
			Provider: "openai",
			Name:     "OpenAI",
			BaseURL:  "https://api.openai.com/v1",
		}
	case aiLegacyProfile:
		profile = ctrl.state.ai.config.Profile("")
	default:
		index := slices.IndexFunc(ctrl.state.ai.config.Providers, func(item aiclient.AIProviderProfile) bool {
			return item.ID == profileID
		})
		if index < 0 {
			return
		}
		profile = ctrl.state.ai.config.Providers[index]
	}
	form.subview = aiSubviewProvider
	form.loadProviderEditor(profile, profileID)
	ctrl.state.settings.scroll = 0
	if aiclient.IsCLIProvider(form.provider) {
		ctrl.detectCLI()
	}
	ctrl.state.invalidator.Invalidate()
}

func (ctrl aiController) openExternalMCPForm() {
	form := ctrl.state.ai.form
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
	ctrl.state.settings.scroll = 0
	ctrl.state.invalidator.Invalidate()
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

func (ctrl aiController) aiMCPFeedback(message string) {
	if ctrl.state.ai.form != nil {
		if errors.Is(ctrl.state.ai.loadErr, secrets.ErrCleanup) {
			message += " · " + ctrl.state.local("配置已保存，但旧凭据清理失败", "Configuration saved; obsolete credential cleanup failed")
		}
		ctrl.state.ai.form.feedback = message
	}
	ctrl.state.invalidator.Invalidate()
}

func (ctrl aiController) saveAIConfig(cfg aiclient.Config) bool {
	if ctrl.state.ai.form != nil && ctrl.state.ai.form.composing() {
		ctrl.aiMCPFeedback(ctrl.state.local("请先完成输入法组合", "Finish composing text first"))
		return false
	}
	if ctrl.state.ai.store == nil {
		ctrl.aiMCPFeedback(ctrl.state.local("AI 配置存储不可用", "AI configuration storage is unavailable"))
		return false
	}
	cfg = cfg.Normalize()
	saveErr := ctrl.state.ai.store.Save(cfg)
	if saveErr != nil && !errors.Is(saveErr, secrets.ErrCleanup) {
		message := credentialFailureText(ctrl.state.local, saveErr)
		if message == "" {
			message = aiclient.RedactError(saveErr, aiSecrets(cfg)...)
		}
		ctrl.aiMCPFeedback(message)
		return false
	}
	if cfg.CredentialMode == secrets.ModeSession {
		cfg.CredentialRefs = nil
	} else {
		committed, err := ctrl.state.ai.store.Load()
		if err != nil {
			ctrl.aiMCPFeedback(aiclient.RedactError(err, aiSecrets(cfg)...))
			return false
		}
		cfg = committed
	}
	ctrl.state.ai.config, ctrl.state.ai.loadErr = cfg, saveErr
	ctrl.state.mcpCoord().syncResources()
	if !ctrl.state.ai.aiEnabled() {
		ctrl.state.ai.bar, ctrl.state.ai.selectionMenu = nil, false
		for id := range ctrl.state.ai.replay {
			if ctrl.state.proposals.queue.Status(id) == editproposal.StatusStreaming {
				ctrl.finishEditProposal(editproposal.Proposal{ID: id}, editproposal.StatusCancelled)
			}
		}
	}
	if ctrl.state.mcp.picker != nil && (!ctrl.state.mcpCoord().resourcesEnabled() || ctrl.state.mcp.picker.bar != nil && !ctrl.state.ai.aiEnabled()) {
		ctrl.state.mcpCoord().closePicker()
	}
	ctrl.aiMCPFeedback(ctrl.state.local("配置已保存", "Configuration saved"))
	return true
}

func (ctrl aiController) saveLocalMCP() {
	form := ctrl.state.ai.form
	port, err := strconv.Atoi(form.value(mcpServerPortID))
	if err != nil || port < 1024 || port > 65535 {
		ctrl.aiMCPFeedback(ctrl.state.local("端口必须是 1024 到 65535 之间的整数", "Port must be an integer from 1024 to 65535"))
		return
	}
	cfg := ctrl.state.ai.config
	previousPort := cfg.ServerPort
	preferred := !cfg.ServerEnabled && port == previousPort
	cfg.ServerEnabled, cfg.ServerAllowWrite, cfg.ServerPort = form.serverEnabled, form.allowWrite, port
	cfg.MCPClientTarget = form.clientTarget
	if ctrl.saveAIConfig(cfg) {
		ctrl.state.mcpCoord().applyServer(previousPort, preferred)
		if ctrl.state.mcp.runtime.ServerErr != "" {
			ctrl.aiMCPFeedback(ctrl.state.mcp.runtime.ServerErr)
		} else if ctrl.state.mcp.runtime.PortNotice != "" {
			ctrl.aiMCPFeedback(ctrl.state.mcp.runtime.PortNotice)
		}
	}
}

func (ctrl aiController) setMCPClientTarget(target string) {
	form := ctrl.state.ai.form
	if form == nil {
		return
	}
	form.clientTarget = target
	cfg := ctrl.state.ai.config
	cfg.MCPClientTarget = target
	if ctrl.state.ai.store != nil {
		cfg = cfg.Normalize()
		if err := ctrl.state.ai.store.Save(cfg); err == nil {
			ctrl.state.ai.config = cfg
		}
	}
	ctrl.state.invalidator.Invalidate()
}

// aiProviderEditorDraft builds a Config representing the provider currently being edited in aiSubviewProvider.
func (ctrl aiController) aiProviderEditorDraft() (aiclient.AIProviderProfile, aiclient.Config, error) {
	form, cfg := ctrl.state.ai.form, ctrl.state.ai.config
	var existingModel, existingFastModel string
	switch form.editingProfileID {
	case "":
		existingModel = ""
	case aiLegacyProfile:
		existingModel = cfg.Model
		existingFastModel = cfg.FastModel
	default:
		for _, saved := range cfg.Providers {
			if saved.ID == form.editingProfileID {
				existingModel = saved.Model
				existingFastModel = saved.FastModel
				break
			}
		}
	}
	profile := aiclient.AIProviderProfile{
		ID:        form.editingProfileID,
		Provider:  form.provider,
		Name:      form.value(aiProviderNameID),
		Model:     existingModel,
		FastModel: existingFastModel,
	}
	if profile.ID == "" || profile.ID == aiLegacyProfile {
		profile.ID = mcpbridge.NewRequestID()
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
		profile.Name = defaultProfileDisplayName(ctrl.state.local, profile)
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

func (ctrl aiController) saveProviderForm() {
	form := ctrl.state.ai.form
	if form == nil {
		return
	}
	if form.editingProfileID == "" && len(ctrl.state.ai.config.Providers) >= 24 {
		ctrl.aiMCPFeedback(ctrl.state.local("最多保存 24 个服务商", "At most 24 providers can be saved"))
		return
	}
	profile, _, err := ctrl.aiProviderEditorDraft()
	if err != nil {
		ctrl.aiMCPFeedback(err.Error())
		return
	}
	cfg := ctrl.state.ai.config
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
	if ctrl.saveAIConfig(cfg) {
		ctrl.resetAIProbe()
		form.subview = aiSubviewNone
		form.editingProfileID = ""
		form.showAdvanced = false
		form.openSelect = ""
		ctrl.state.settings.scroll = 0
		form.setField(aiModelID, ctrl.state.ai.config.Model)
		form.setField(aiFastModelID, ctrl.state.ai.config.FastModel)
		if aiclient.IsCLIProvider(ctrl.state.ai.config.Provider) {
			ctrl.autoFetchCLIModelsForActive()
		}
	}
}

func (ctrl aiController) applyActiveModel(modelID string) {
	modelID = strings.TrimSpace(modelID)
	if !ctrl.state.ai.aiEnabled() {
		return
	}
	cfg := ctrl.state.ai.config
	cfg.Model = modelID
	cfg.Providers = slices.Clone(cfg.Providers)
	for index, saved := range cfg.Providers {
		if saved.ID == cfg.ActiveProviderID {
			cfg.Providers[index].Model = modelID
			break
		}
	}
	if ctrl.saveAIConfig(cfg) {
		if ctrl.state.ai.form != nil {
			ctrl.state.ai.form.setField(aiModelID, ctrl.state.ai.config.Model)
		}
		if modelID == "" {
			ctrl.aiMCPFeedback(ctrl.state.local("已切换为默认模型", "Switched to default model"))
		} else {
			ctrl.aiMCPFeedback(fmt.Sprintf(ctrl.state.local("已切换模型：%s", "Active model: %s"), modelID))
		}
	}
}

func (ctrl aiController) applyActiveFastModel(modelID string) {
	if !ctrl.state.ai.aiEnabled() {
		return
	}
	cfg := ctrl.state.ai.config
	cfg.FastModel = strings.TrimSpace(modelID)
	cfg.Providers = slices.Clone(cfg.Providers)
	for index, saved := range cfg.Providers {
		if saved.ID == cfg.ActiveProviderID {
			cfg.Providers[index].FastModel = cfg.FastModel
			break
		}
	}
	if ctrl.saveAIConfig(cfg) {
		ctrl.state.aiCtrl().clearAIGhost()
		if ctrl.state.ai.form != nil {
			ctrl.state.ai.form.setField(aiFastModelID, ctrl.state.ai.config.FastModel)
		}
		ctrl.aiMCPFeedback(ctrl.state.local("快速模型已更新，留空时跟随主模型", "Fast model saved; an empty value follows the main model"))
	}
}

func (ctrl aiController) saveAIGenerationPreferences() {
	form := ctrl.state.ai.form
	cfg := ctrl.state.ai.config
	cfg.Temperature, cfg.SystemPrompt = form.temperature, form.value(aiSystemPromptID)
	ctrl.saveAIConfig(cfg)
}

func (ctrl aiController) resetAIGenerationDraft(defaults bool) {
	form := ctrl.state.ai.form
	if form.composing() {
		ctrl.aiMCPFeedback(ctrl.state.local("请先完成输入法组合", "Finish composing text first"))
		return
	}
	cfg := ctrl.state.ai.config
	if defaults {
		cfg = aiclient.DefaultConfig()
	}
	form.temperature = cfg.Temperature
	form.setField(aiSystemPromptID, cfg.SystemPrompt)
}

func (ctrl aiController) disableAIProvider() {
	cfg := ctrl.state.ai.config
	cfg.ActiveProviderID = ""
	cfg = cfg.WithProfile(aiclient.AIProviderProfile{Provider: "disabled"})
	if ctrl.saveAIConfig(cfg) {
		ctrl.resetAIProbe()
		if ctrl.state.ai.form != nil {
			ctrl.state.ai.form.setField(aiModelID, "")
		}
		ctrl.aiMCPFeedback(ctrl.state.local("AI 助手已停用", "AI Assistant disabled"))
	}
}

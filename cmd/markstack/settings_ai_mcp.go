package main

import (
	"context"
	"errors"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"maps"
	"markstack/internal/aiclient"
	"markstack/internal/editproposal"
	"slices"
	"strconv"
	"strings"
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

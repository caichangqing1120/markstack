package main

import (
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/aiclient"
	"markstack/internal/icons"
	"markstack/internal/mcpserver"
)

// =============================================================================
// Section 1: AI 助手 (AI Assistant)
// =============================================================================

func (view settingsView) paintAISection(bounds ui.Rect) {
	form := view.state.ai.form
	if form == nil {
		return
	}
	if form.subview == aiSubviewProvider {
		view.paintAIProviderForm(bounds)
		return
	}
	state := view.state
	view.paintCredentialStorage(bounds, aiCredentialIDs, state.ai.config.CredentialMode, len(state.ai.config.CredentialRefs) != 0, state.ai.loadErr, true, aiclient.IsCLIProvider(state.ai.config.Provider), func(mode string) {
		cfg := state.ai.config
		cfg.CredentialMode = mode
		state.aiCtrl().saveAIConfig(cfg)
	})
	bounds.Y += view.credentialStorageHeight() + view.groupGap()
	view.paintAIProvidersCard(bounds)
	providers := view.state.aiCtrl().aiDisplayProviders()
	var listH float32
	if len(providers) == 0 {
		listH = view.rowH()
	} else {
		listH = float32(len(providers)) * view.subRowH()
	}
	bounds.Y += view.headingH() + listH + view.rowH() + view.groupGap()
	if view.state.ai.aiEnabled() {
		view.paintAIModelsCard(bounds)
		bounds.Y += view.aiModelsCardHeight() + view.groupGap()
		view.paintAIGenerationPreferences(bounds)
	}
}

func (view settingsView) paintAIGenerationPreferences(bounds ui.Rect) {
	state := view.state
	local, form := state.local, state.ai.form
	card := view.groupSized(bounds, local("生成偏好", "Generation preferences"), 5*view.rowH())
	y := card.Y
	view.segments(view.rowAt(card, y, view.rowH(), false, local("生成风格", "Writing style"), "", min(float32(310), card.Width*0.58)), strconv.FormatFloat(form.temperature, 'f', -1, 64), []settingOption{
		{aiTemperaturePreciseID, "0.3", local("严谨", "Precise"), "Temperature 0.3"},
		{aiTemperatureBalancedID, "0.7", local("均衡", "Balanced"), "Temperature 0.7"},
		{aiTemperatureCreativeID, "1", local("创意", "Creative"), "Temperature 1.0"},
	}, true, func(value string) { form.temperature, _ = strconv.ParseFloat(value, 64) })
	y += view.rowH()
	sendKey := state.preferences.AISendKey
	if sendKey == "" {
		sendKey = "enter"
	}
	view.segments(view.rowAt(card, y, view.rowH(), true, local("聊天发送按键", "Chat send key"), local("Shift+Enter 始终换行", "Shift+Enter always inserts a newline"), min(float32(310), card.Width*.58)), sendKey, []settingOption{
		{aiSendEnterID, "enter", "Enter", local("Enter 发送", "Enter sends")},
		{aiSendPrimaryEnterID, "primary-enter", shortcutLabel("Enter"), local("Cmd/Ctrl+Enter 发送", "Cmd/Ctrl+Enter sends")},
	}, true, func(value string) { next := state.preferences; next.AISendKey = value; state.changeSettings(next) })
	y += view.rowH()
	view.paintFieldRowAt(card, y, 2*view.rowH(), true, aiSystemPromptID, local("系统提示词", "System prompt"), "", local("例如：保留作者语气，回答简洁。", "e.g. Preserve the author's voice; be concise."), false, true)
	y += 2 * view.rowH()
	row := view.cardRowAt(card, y, view.rowH(), true)
	buttonY := row.Y + (row.Height-view.btnH())/2
	view.button(aiGenerationDefaultsID, local("恢复默认", "Defaults"), ui.Rect{X: row.X, Y: buttonY, Width: 92, Height: view.btnH()}, false, true, func() { state.aiCtrl().resetAIGenerationDraft(true) })
	view.button(aiGenerationCancelID, local("取消修改", "Cancel"), ui.Rect{X: row.X + row.Width - 172, Y: buttonY, Width: 80, Height: view.btnH()}, false, true, func() { state.aiCtrl().resetAIGenerationDraft(false) })
	view.button(aiGenerationSaveID, local("保存偏好", "Save"), ui.Rect{X: row.X + row.Width - 84, Y: buttonY, Width: 84, Height: view.btnH()}, true, true, state.aiCtrl().saveAIGenerationPreferences)
}

func (view settingsView) paintAIProvidersCard(bounds ui.Rect) {
	state := view.state
	local := state.local
	providers := state.aiCtrl().aiDisplayProviders()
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
			active := (isLegacy && state.ai.config.ActiveProviderID == "" && state.ai.aiEnabled()) || (!isLegacy && profile.ID == state.ai.config.ActiveProviderID)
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
			if !isLegacy && state.ai.config.ActiveProviderID == "" && state.ai.aiEnabled() {
				savedIdx = index - 1
			}
			if active {
				view.paintActiveBadge(aiProfileUseIDs.At(index), local("使用中", "Active"), useRect)
			} else {
				view.button(aiProfileUseIDs.At(index), local("启用", "Use"), useRect, false, true, func() {
					state.aiCtrl().useAIProfile(profileID)
				})
			}
			view.button(aiProfileEditIDs.At(index), local("编辑", "Edit"), editRect, false, true, func() {
				state.aiCtrl().openAIProviderForm(profileID)
			})
			view.buttonVariant(aiProfileDeleteIDs.At(index), "", icons.Trash2, delRect, btnDangerSubtle, true, func() {
				if isLegacy {
					state.aiCtrl().disableAIProvider()
				} else {
					state.aiCtrl().deleteAIProfile(savedIdx)
				}
			})
			y += view.subRowH()
		}
	}

	footer := view.cardRowAt(card, y, view.rowH(), true)
	btnY := footer.Y + (footer.Height-view.btnH())/2
	if state.ai.aiEnabled() {
		view.button(aiDisableID, local("停用 AI", "Disable AI"), ui.Rect{X: footer.X, Y: btnY, Width: 84, Height: view.btnH()}, false, true, state.aiCtrl().disableAIProvider)
	}
	addW := float32(120)
	view.buttonVariant(aiProfileAddID, local("添加服务商", "Add provider"), icons.Plus, ui.Rect{
		X: footer.X + footer.Width - addW, Y: btnY, Width: addW, Height: view.btnH(),
	}, btnPrimary, len(state.ai.config.Providers) < 24, func() {
		state.aiCtrl().openAIProviderForm("")
	})
}

func (view settingsView) paintAIModelsCard(bounds ui.Rect) {
	state := view.state
	local, form := state.local, state.ai.form
	isCLI := aiclient.IsCLIProvider(state.ai.config.Provider)
	bodyH := view.aiModelsCardHeight() - view.headingH()
	card := view.groupSized(bounds, local("模型", "Models"), bodyH)
	y := card.Y

	// Header row: active provider + current model/status + Test & Discover buttons
	currentModel := state.ai.config.Model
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
	titleStr := state.aiCtrl().activeAIProviderTitle()
	controls := view.rowAt(card, y, view.subRowH(), false, titleStr, subtitle, 212)
	if form.lastLatencyMs > 0 {
		latText := "✓ " + strconv.FormatInt(form.lastLatencyMs, 10) + "ms"
		latStyle := gfx.TextStyle{Size: state.preferences.UISize(10.5), Weight: gfx.WeightSemibold, Color: view.palette.success, Mono: true}
		latW := view.canvas.TextWidthStyle(latText, latStyle) + 14
		titleW := view.canvas.TextWidthWeight(titleStr, state.preferences.UISize(13), gfx.WeightMedium)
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
	view.button(aiTestID, testLabel, ui.Rect{X: controls.X, Y: controls.Y, Width: 94, Height: controls.Height}, false, true, state.aiCtrl().testAIProvider)
	view.buttonVariant(aiModelFetchID, fetchLabel, icons.RefreshCw, ui.Rect{X: controls.X + 102, Y: controls.Y, Width: 110, Height: controls.Height}, btnSecondary, true, func() {
		state.aiCtrl().fetchAIModels(false)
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
				title, sub := aiclient.ModelTitleSubtitle(local, item, isCLI)
				h := view.rowH()
				if sub != "" {
					h = view.aiModelRowH()
				}
				selected := currentModel == item.ID || (isCLI && item.ID == "default" && state.ai.config.Model == "")
				actionRect := view.rowAt(card, y, h, true, title, sub, 76)
				modelID := item.ID
				if selected {
					view.paintActiveBadge(aiModelRowIDs.At(index), local("使用中", "Active"), actionRect)
				} else {
					view.button(aiModelRowIDs.At(index), local("使用", "Use"), actionRect, false, true, func() {
						state.aiCtrl().applyActiveModel(modelID)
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
		state.aiCtrl().applyActiveModel(form.value(aiModelID))
	})
	y += view.rowH()
	fastArea := view.rowAt(card, y, view.subRowH(), true, local("快速模型", "Fast model"), local("行内续写使用；留空跟随主模型", "Inline completion; empty follows main"), min(float32(340), card.Width*0.68))
	fastInput := ui.Rect{X: fastArea.X, Y: fastArea.Y, Width: max(40, fastArea.Width-applyW-8), Height: fastArea.Height}
	fastApply := ui.Rect{X: fastArea.X + fastArea.Width - applyW, Y: fastArea.Y, Width: applyW, Height: fastArea.Height}
	view.paintInputAt(fastInput, aiFastModelID, local("快速模型", "Fast model"), local("跟随主模型", "Follow main model"), false, false)
	view.button(aiFastModelApplyID, local("应用", "Apply"), fastApply, false, true, func() {
		state.aiCtrl().applyActiveFastModel(form.value(aiFastModelID))
	})
}

func (view settingsView) paintAIProviderForm(bounds ui.Rect) {
	state := view.state
	local, form := state.local, state.ai.form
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
	note := local("API 密钥按所选凭据保存方式保存在本机，不写入工作区文档。", "API keys use the selected credential storage and are never written to notes.")
	if isCLI {
		note = local("登录与授权由本地 CLI 自行管理，无需在此填写 API Key。", "Login is managed by the local CLI; no API key is needed here.")
	}
	view.label(note, ui.Rect{X: bounds.X + 4, Y: y, Width: bounds.Width - 8, Height: noteH}, 11, gfx.WeightRegular, view.palette.muted)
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
			state.aiCtrl().pickCLI(cliKind)
		} else if presetID, ok := strings.CutPrefix(value, "api:"); ok {
			state.aiCtrl().pickAPIPreset(presetID)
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
				{value: "gemini-generate", label: "Gemini Generate"},
				{value: "ollama-chat", label: "Ollama Chat"},
			}
			protoRect := view.rowAt(card, cy, view.rowH(), true, local("API 协议", "Protocol"), "", min(float32(310), card.Width*0.58))
			view.paintDropdown("api-protocol", aiProtocolSelectID, protoRect, form.protocol, protoOpts, func(value string) { form.protocol = value })
			cy += view.rowH()

			view.segments(view.rowAt(card, cy, view.rowH(), true, local("认证方式", "Auth style"), "", min(float32(270), card.Width*0.58)), form.auth, []settingOption{
				{aiAuthIDs.At(0), "", local("自动", "Auto"), ""},
				{aiAuthIDs.At(1), "bearer", "Bearer", ""},
				{aiAuthIDs.At(2), "x-api-key", "x-api-key", ""},
				{aiAuthIDs.At(3), "x-goog-api-key", "Google", "x-goog-api-key"},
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
	view.button(aiTestID, testLabel, ui.Rect{X: bounds.X, Y: barY, Width: 104, Height: view.btnH()}, false, true, state.aiCtrl().testAIProvider)
	saveW, cancelW := float32(88), float32(76)
	view.button(aiFormCancelID, local("取消", "Cancel"), ui.Rect{X: bounds.X + bounds.Width - saveW - cancelW - 8, Y: barY, Width: cancelW, Height: view.btnH()}, false, true, state.aiCtrl().closeAIMCPSubview)
	view.button(aiSaveID, local("保存", "Save"), ui.Rect{X: bounds.X + bounds.Width - saveW, Y: barY, Width: saveW, Height: view.btnH()}, true, true, state.aiCtrl().saveProviderForm)
}

// =============================================================================
// Section 2: MCP
// =============================================================================

func (view settingsView) paintMCPSection(bounds ui.Rect) {
	form := view.state.ai.form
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
	local, form := state.local, state.ai.form
	subRowH := view.subRowH()
	previewH := view.palette.scaled(86)
	card := view.groupSized(bounds, local("本地 MCP 服务", "Local MCP server"), 5*subRowH+previewH)
	y := card.Y

	// Row 1: Enable local server (live status in subtitle)
	status := local("服务已关闭", "Server is off")
	switch {
	case state.mcp.runtime.ServerErr == mcpserver.ErrServerAlreadyRunning.Error():
		status = local("另一个 MarkStack 实例正在运行 MCP 服务", "Another MarkStack instance is running the MCP server")
	case state.mcp.runtime.ServerErr == mcpserver.ErrListen.Error():
		status = local("端口 ", "Port ") + strconv.Itoa(state.ai.config.ServerPort) + local(" 被占用，无法启动", " is already in use")
	case state.mcp.runtime.ServerErr != "":
		status = state.mcp.runtime.ServerErr
	case state.mcp.runtime.Server != nil:
		status = local("运行中 · ", "Running · ") + state.mcp.runtime.Server.URL()
	case state.ai.config.ServerEnabled:
		status = local("服务尚未启动", "Server has not started")
	}
	enableLabel := local("启用本地服务", "Enable local server")
	if view.switchControl(mcpServerEnabledID, view.rowAt(card, y, subRowH, false, enableLabel, status, 48), enableLabel, form.serverEnabled, true) {
		form.serverEnabled = !form.serverEnabled
		state.aiCtrl().saveLocalMCP()
	}
	y += subRowH

	// Row 2: Allow write proposals & export
	writeLabel := local("允许写入提案与导出", "Allow edit proposals and exports")
	writeSub := local("外部修改和导出请求仍须在画布审阅卡确认", "External edits and exports still require review")
	if view.switchControl(mcpAllowWriteID, view.rowAt(card, y, subRowH, true, writeLabel, writeSub, 48), writeLabel, form.allowWrite, true) {
		form.allowWrite = !form.allowWrite
		state.aiCtrl().saveLocalMCP()
	}
	y += subRowH

	// Row 3: Loopback port + Apply
	portSub := state.mcp.runtime.PortNotice
	if portSub == "" {
		portSub = local("默认固定 27182；若被占用会自动顺延并记住", "Fixed default 27182; auto-avoids conflicts and remembers")
	}
	portControls := view.rowAt(card, y, subRowH, true, local("回环端口", "Loopback port"), portSub, 170)
	portInput := ui.Rect{X: portControls.X, Y: portControls.Y, Width: 94, Height: portControls.Height}
	portApply := ui.Rect{X: portControls.X + 102, Y: portControls.Y, Width: 68, Height: portControls.Height}
	view.paintInputAt(portInput, mcpServerPortID, local("回环端口", "Loopback port"), "27182", false, false)
	view.button(mcpSaveID, local("应用", "Apply"), portApply, true, true, state.aiCtrl().saveLocalMCP)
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
	view.paintDropdown("mcp-client", mcpClientSelectID, dropRect, target, clientOpts, state.aiCtrl().setMCPClientTarget)
	view.button(mcpCopyID, local("复制配置", "Copy config"), copyRect, false, true, state.aiCtrl().copyMCPStdioConfig)
	view.buttonVariant(mcpCopyHTTPID, "HTTP", icons.Copy, httpRect, btnSecondary, true, state.aiCtrl().copyMCPHTTPAddress)
	y += subRowH

	// Row 5: Temporary token reset
	tokenSub := local("关闭 MarkStack 后立即失效，不写入任何配置文件", "Expires when MarkStack closes; never written to configs")
	view.button(mcpResetTokenID, local("重置 Token", "Reset token"), view.rowAt(card, y, subRowH, true, local("临时会话 Token", "Session token"), tokenSub, 102), false, state.mcp.runtime.Server != nil, state.aiCtrl().resetMCPToken)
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
	line2 := `HTTP: http://127.0.0.1:` + strconv.Itoa(state.ai.config.ServerPort) + `/mcp · Authorization = "Bearer ********"`
	view.canvas.Label(ellipsize(view.canvas, line1, boxRect.Width-24, state.preferences.UISize(11)), ui.Rect{X: boxRect.X + 12, Y: boxRect.Y + 28, Width: boxRect.Width - 24, Height: 16}, gfx.TextStyle{
		Size: state.preferences.UISize(11), Weight: gfx.WeightRegular, Color: view.palette.ink, Mono: true,
	})
	view.canvas.Label(ellipsize(view.canvas, line2, boxRect.Width-24, state.preferences.UISize(11)), ui.Rect{X: boxRect.X + 12, Y: boxRect.Y + 46, Width: boxRect.Width - 24, Height: 16}, gfx.TextStyle{
		Size: state.preferences.UISize(11), Weight: gfx.WeightRegular, Color: view.palette.muted, Mono: true,
	})
}

func (view settingsView) paintMCPExternalCard(bounds ui.Rect) {
	state := view.state
	local := state.local
	servers := state.ai.config.MCPServers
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
				state.aiCtrl().changeExternalMCPSource(index, false)
			}
			testRect := ui.Rect{X: controls.X + 56, Y: controls.Y, Width: 68, Height: controls.Height}
			delRect := ui.Rect{X: controls.X + 132, Y: controls.Y, Width: 34, Height: controls.Height}
			idx := index
			view.button(mcpExternalTest.At(index), local("测试", "Test"), testRect, false, true, func() { state.aiCtrl().testExternalMCPSource(idx) })
			view.buttonVariant(mcpExternalDelete.At(index), "", icons.Trash2, delRect, btnDangerSubtle, true, func() { state.aiCtrl().changeExternalMCPSource(idx, true) })
			y += view.subRowH()
		}
	}

	footer := view.cardRowAt(card, y, view.rowH(), true)
	addW := float32(124)
	view.buttonVariant(mcpExternalOpenAddID, local("添加外部源", "Add source"), icons.Plus, ui.Rect{
		X: footer.X + footer.Width - addW, Y: footer.Y + (footer.Height-view.btnH())/2, Width: addW, Height: view.btnH(),
	}, btnPrimary, true, state.aiCtrl().openExternalMCPForm)
}

func (view settingsView) paintMCPExternalForm(bounds ui.Rect) {
	state := view.state
	local, form := state.local, state.ai.form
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
	view.button(aiFormCancelID, local("取消", "Cancel"), ui.Rect{X: bounds.X + bounds.Width - saveW - cancelW - 8, Y: barY, Width: cancelW, Height: view.btnH()}, false, true, state.aiCtrl().closeAIMCPSubview)
	view.button(mcpExternalAddID, local("添加并保存", "Add & save"), ui.Rect{X: bounds.X + bounds.Width - saveW, Y: barY, Width: saveW, Height: view.btnH()}, true, true, state.aiCtrl().addExternalMCPSource)
}

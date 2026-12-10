package main

import (
	"errors"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"markstack/internal/aiclient"
	"markstack/internal/icons"
)

var aiErrorRecoveryID = controlTree.ID(page, "ai-error-recovery")

type aiErrorRecovery struct {
	kind     aiclient.ErrorKind
	detail   string
	feedback string
}

func aiRecoveryForError(err error, secrets ...string) aiErrorRecovery {
	recovery := aiErrorRecovery{detail: boundedProposalLabel(aiclient.RedactError(err, secrets...))}
	var providerError *aiclient.HTTPError
	if errors.As(err, &providerError) {
		recovery.kind = providerError.Kind
	}
	return recovery
}

func aiRecoveryLabels(recovery aiErrorRecovery, local func(string, string) string) (title, action, hint string) {
	switch recovery.kind {
	case aiclient.ErrorAuthentication:
		return local("AI 密钥无效或已失效", "AI credentials were rejected"), local("检查密钥", "Check credentials"), local("在 AI 设置中检查当前服务商的密钥", "Check the current provider's credentials in AI settings")
	case aiclient.ErrorPermission:
		return local("AI 账户无权使用此模型", "This AI account cannot use the model"), local("检查权限", "Check access"), local("检查账户权限，或选择已授权的模型", "Check account permissions or choose an authorized model")
	case aiclient.ErrorEndpointOrModel:
		return local("AI 地址或模型不存在", "AI endpoint or model was not found"), local("检查模型", "Check model"), local("在 AI 设置中检查 API 地址和模型名称", "Check the API URL and model name in AI settings")
	case aiclient.ErrorQuota:
		return local("AI 账户额度不足", "AI account quota is exhausted"), local("切换服务商", "Change provider"), local("检查账户额度，或选择其他服务商", "Check account quota or choose another provider")
	case aiclient.ErrorRateLimit:
		return local("AI 请求过于频繁", "AI request rate limit reached"), local("模型与服务商", "Models and providers"), local("稍后手动重试，或切换模型与服务商", "Retry manually later or choose another model or provider")
	case aiclient.ErrorUnavailable:
		return local("AI 服务暂时不可用", "AI service is temporarily unavailable"), local("切换服务商", "Change provider"), local("稍后手动重试，或选择可用的服务商", "Retry manually later or choose an available provider")
	case aiclient.ErrorInvalidRequest:
		return local("AI 服务拒绝了请求参数", "AI service rejected the request parameters"), local("检查设置", "Check settings"), local("检查模型、协议和请求设置后重试", "Check the model, protocol, and request settings before retrying")
	default:
		return local("AI 服务返回错误", "AI provider returned an error"), local("AI 设置", "AI settings"), local("查看错误详情并检查 AI 设置", "Review the error details and AI settings")
	}
}

func showAIErrorFeedback(state *model, err error) {
	recovery := aiRecoveryForError(err, aiSecrets(state.ai.config)...)
	message := recovery.detail
	if recovery.kind != "" {
		title, _, _ := aiRecoveryLabels(recovery, state.local)
		message = title + " · " + message
	}
	recovery.feedback = message
	state.ai.recovery = recovery
	showFeedback(state, feedbackError, message, message)
}

func clearAIErrorRecovery(state *model) {
	if state.ai.recovery.feedback != "" && state.message == state.ai.recovery.feedback {
		state.message = ""
	}
	state.ai.recovery = aiErrorRecovery{}
}

func openAIErrorRecovery(state *model, recovery aiErrorRecovery) {
	if recovery.kind != "" {
		openSettingsClean(state, settingsAI)
	}
}

func paintAIRecoveryAction(canvas *gfx.Canvas, palette colors, state *model, recovery aiErrorRecovery, id gfx.ID, bounds ui.Rect) {
	if recovery.kind == "" {
		return
	}
	_, action, hint := aiRecoveryLabels(recovery, state.local)
	paintStyledButton(canvas, id, action, hint, icons.Settings2, bounds, btnGhost, false, false, palette, func() { openAIErrorRecovery(state, recovery) })
}

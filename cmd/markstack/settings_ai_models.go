package main

import (
	"net/url"
	"strings"

	"markstack/internal/aiclient"
)

func (form *aiMCPForm) editorMode() string {
	if aiclient.IsCLIProvider(form.provider) {
		return "cli"
	}
	return "api"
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
	proto := aiclient.ProtocolShortLabel(cfg.EffectiveAPIProtocol())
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
	filtered := aiclient.FilterModels(form.models, query)
	if len(filtered) == 0 {
		form.modelPage = 0
		return filtered
	}
	maxPage := (len(filtered) - 1) / aiModelPageSize
	form.modelPage = max(0, min(form.modelPage, maxPage))
	return filtered
}

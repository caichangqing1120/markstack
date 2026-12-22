package aiclient

import (
	"strings"
)

func modelMatchesTokens(item ModelInfo, tokens []string) bool {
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

func ModelTitleSubtitle(local func(string, string) string, item ModelInfo, isCLI bool) (string, string) {
	if isCLI && item.ID == "default" {
		return local("CLI 默认模型", "CLI default model"), "default"
	}
	if item.DisplayName != "" && item.DisplayName != item.ID {
		return item.DisplayName, item.ID
	}
	return item.ID, ""
}

func ProtocolShortLabel(protocol string) string {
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

func FilterModels(models []ModelInfo, query string) []ModelInfo {
	var filtered []ModelInfo
	if query == "" {
		filtered = models
	} else {
		tokens := strings.Fields(query)
		for _, item := range models {
			if modelMatchesTokens(item, tokens) {
				filtered = append(filtered, item)
			}
		}
	}
	return filtered
}

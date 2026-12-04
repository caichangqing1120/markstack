package aiclient

import (
	"strings"
	"testing"
)

func TestProviderProfileReplacesStaleFields(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Provider = "openai"
	cfg.APIKey = "obsolete-secret"
	cfg.CustomHeaders = map[string]string{"X-Obsolete": "obsolete-header"}
	cfg.ActiveProviderID = "current"
	if cfg.Validate() == nil {
		t.Fatal("accepted missing active profile")
	}
	cfg.Providers = []AIProviderProfile{{ID: "current", Name: "Gateway", Provider: "custom", APIProtocol: "openai-responses", BaseURL: "https://example.invalid/proxy/v1/chat/completions/", Model: "gpt-5"}}
	cfg = cfg.Normalize()
	if err := cfg.Validate(); err != nil || cfg.ProviderName != "Gateway" || cfg.APIKey != "" || cfg.CustomHeaders != nil {
		t.Fatalf("profile did not replace stale fields: %v", err)
	}
	endpoint, err := chatEndpoint(cfg)
	if err != nil || endpoint != "https://example.invalid/proxy/v1/responses" {
		t.Fatalf("endpoint = %q, %v", endpoint, err)
	}

	disabled := DefaultConfig()
	disabled.Provider = "disabled"
	disabled.ActiveProviderID = "current"
	disabled.Providers = cfg.Providers
	disabled = disabled.Normalize()
	if err := disabled.Validate(); err != nil || disabled.Provider != "disabled" || disabled.ActiveProviderID != "" {
		t.Fatalf("disabled config was silently re-enabled: provider=%q active=%q err=%v", disabled.Provider, disabled.ActiveProviderID, err)
	}
}

func TestProviderCLIEnvRejectsAndRedacts(t *testing.T) {
	for _, key := range []string{"OPENCODE_CONFIG_CONTENT", "CODEX_HOME", "NODE_OPTIONS"} {
		cfg := DefaultConfig()
		cfg.Provider = "codex-cli"
		cfg.CLIEnv = map[string]string{key: "test-injection-secret"}
		if err := cfg.Validate(); err == nil || strings.Contains(RedactError(err, cfg.Secrets()...), "test-injection-secret") {
			t.Fatalf("unsafe validation for %s", key)
		}
	}
}

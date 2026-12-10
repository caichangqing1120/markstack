package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"markstack/internal/aiclient"
)

func TestAIGenerationPreferencesSaveCancelAndRequest(t *testing.T) {
	var payload map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"done\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	t.Setenv("MARKSTACK_AI_CONFIG_PATH", filepath.Join(t.TempDir(), "private", "ai.json"))
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.mcpCoord().loadAIConfig()
	state.openSettingsSection(settingsAI)
	state.aiCtrl().openAIProviderForm("")
	state.aiCtrl().pickAPIPreset("custom")
	state.ai.form.setField(aiBaseURLID, server.URL)
	state.aiCtrl().saveProviderForm()
	state.aiCtrl().applyActiveModel("writer")
	if err := driver.Resize(1200, 1200); err != nil {
		t.Fatal(err)
	}
	promptID := controlTree.ID(page, "ai-system-prompt")
	saveID := controlTree.ID(page, "ai-generation-save")
	cancelID := controlTree.ID(page, "ai-generation-cancel")
	defaultsID := controlTree.ID(page, "ai-generation-defaults")
	creativeID := controlTree.ID(page, "ai-temperature-creative")
	if !m3HasHit(driver, promptID) || !m3HasHit(driver, saveID) {
		t.Fatal("generation preferences have no reachable settings controls")
	}
	state.ai.form.setField(promptID, "保留作者语气，使用中文。")
	clickID(t, driver, creativeID)
	if state.ai.config.SystemPrompt != "" || state.ai.config.Temperature != 0.3 {
		t.Fatal("generation draft was persisted before Save")
	}
	clickID(t, driver, saveID)
	saved, err := state.ai.store.Load()
	if err != nil || saved.Temperature != 1 || saved.SystemPrompt != "保留作者语气，使用中文。" {
		t.Fatalf("generation preferences did not persist: temp=%v prompt=%q err=%v", saved.Temperature, saved.SystemPrompt, err)
	}
	clickID(t, driver, defaultsID)
	if state.ai.config.Temperature != 1 || state.ai.config.SystemPrompt != saved.SystemPrompt {
		t.Fatal("resetting draft preferences saved without confirmation")
	}
	clickID(t, driver, cancelID)
	if state.ai.form.value(promptID) != saved.SystemPrompt {
		t.Fatal("Cancel did not restore the saved prompt")
	}
	if err := aiclient.StreamChat(context.Background(), saved, aiclient.ChatRequest{Prompt: "Rewrite", SystemPrompt: "Keep punctuation."}, nil); err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(payload)
	if payload["temperature"] != float64(1) || !strings.Contains(string(encoded), saved.SystemPrompt) || !strings.Contains(string(encoded), "Keep punctuation.") {
		t.Fatalf("saved generation preferences did not reach the request: %s", encoded)
	}
}

func TestNativeGeminiPresetKeepsCompatibleProfiles(t *testing.T) {
	t.Setenv("MARKSTACK_AI_CONFIG_PATH", filepath.Join(t.TempDir(), "private", "ai.json"))
	state, _ := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.mcpCoord().loadAIConfig()
	state.openSettingsSection(settingsAI)
	state.aiCtrl().openAIProviderForm("")
	state.aiCtrl().pickAPIPreset("gemini-native")
	form := state.ai.form
	form.setField(aiAPIKeyID, "gemini-fixture-key")
	_, cfg, err := state.aiCtrl().aiProviderEditorDraft()
	if err != nil || cfg.EffectiveAPIProtocol() != "gemini-generate" || cfg.EffectiveAuthStyle() != "x-goog-api-key" || cfg.BaseURL != "https://generativelanguage.googleapis.com/v1beta" {
		t.Fatalf("native Gemini preset: %+v, %v", cfg.Profile(""), err)
	}
	legacy := aiclient.AIProviderProfile{Provider: "custom", BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai"}
	form.loadProviderEditor(legacy, "legacy")
	if form.protocol != "" || form.auth != "" || inferAPIPreset(legacy) != "gemini" {
		t.Fatal("editing a compatible Gemini profile reinterpreted its protocol")
	}
}

func TestAIProviderEditKeepsFastModel(t *testing.T) {
	t.Setenv("MARKSTACK_AI_CONFIG_PATH", filepath.Join(t.TempDir(), "private", "ai.json"))
	state, _ := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.mcpCoord().loadAIConfig()
	profile := aiclient.AIProviderProfile{ID: "writing", Name: "Writing", Provider: "custom", BaseURL: "https://api.example.com/v1", Model: "writer", FastModel: "instant"}
	cfg := state.ai.config.WithProfile(profile)
	cfg.ActiveProviderID, cfg.Providers = profile.ID, []aiclient.AIProviderProfile{profile}
	state.ai.config = cfg
	state.openSettingsSection(settingsAI)
	state.aiCtrl().openAIProviderForm(profile.ID)
	state.ai.form.setField(aiProviderNameID, "Renamed")
	state.aiCtrl().saveProviderForm()
	saved, err := state.ai.store.Load()
	if err != nil || saved.FastModel != "instant" || saved.Providers[0].FastModel != "instant" || saved.Model != "writer" {
		t.Fatalf("editing provider dropped model choices: main=%q fast=%q, %v", saved.Model, saved.FastModel, err)
	}
}

func TestAIFastModelSettingsPersistAndFollowMain(t *testing.T) {
	t.Setenv("MARKSTACK_AI_CONFIG_PATH", filepath.Join(t.TempDir(), "private", "ai.json"))
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.mcpCoord().loadAIConfig()
	state.openSettingsSection(settingsAI)
	state.aiCtrl().openAIProviderForm("")
	state.aiCtrl().pickAPIPreset("custom")
	state.ai.form.setField(aiBaseURLID, "https://api.example.com/v1")
	state.aiCtrl().saveProviderForm()
	state.aiCtrl().applyActiveModel("writer")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	field := controlTree.ID(page, "ai-fast-model")
	apply := controlTree.ID(page, "ai-fast-model-apply")
	if !m3HasHit(driver, field) || !m3HasHit(driver, apply) {
		t.Fatal("fast model has no reachable settings controls")
	}
	state.ai.form.setField(field, "instant")
	clickID(t, driver, apply)
	saved, err := state.ai.store.Load()
	if err != nil || saved.EffectiveModel(true) != "instant" || saved.EffectiveModel(false) != "writer" || saved.Providers[0].FastModel != "instant" {
		t.Fatalf("fast model settings were not persisted separately: main=%q fast=%q, %v", saved.Model, saved.FastModel, err)
	}
	state.ai.form.setField(field, "")
	clickID(t, driver, apply)
	saved, err = state.ai.store.Load()
	if err != nil || saved.EffectiveModel(true) != "writer" {
		t.Fatal("clearing fast model did not restore main model fallback")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
}

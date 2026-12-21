package main

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"markstack/internal/aiclient"
	"markstack/internal/editproposal"
	"markstack/internal/mcpserver"
)

func TestAIMCPPortPersistenceAndSecretFreeClipboard(t *testing.T) {
	occupied, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	preferred := occupied.Addr().(*net.TCPAddr).Port
	dir := filepath.Join(t.TempDir(), "private")
	path, runtimePath := filepath.Join(dir, "ai.json"), filepath.Join(dir, "mcp-runtime.json")
	t.Setenv("VIVA_HEADLESS", "1")
	t.Setenv("MARKSTACK_AI_CONFIG_PATH", path)
	t.Setenv("MARKSTACK_MCP_RUNTIME_PATH", runtimePath)
	store := aiclient.Store{Path: path, Secrets: applicationSecretStore()}
	cfg := aiclient.DefaultConfig()
	cfg.ServerEnabled, cfg.ServerPort, cfg.APIKey = true, preferred, "clipboard-api-key-fixture"
	cfg.CustomHeaders = map[string]string{"X-Private": "clipboard-header-fixture"}
	cfg.CLIEnv = map[string]string{"HTTPS_PROXY": "clipboard-proxy-fixture"}
	cfg.MCPServers = []aiclient.MCPServerConfig{{ID: "test", Name: "test", Transport: "http", URL: "https://example.invalid", BearerToken: "clipboard-bearer-fixture"}}
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.preferences.Labs.MCPServer = true
	state.mcpCoord().loadAIConfig()
	state.mcpCoord().startConfiguredServer()
	stored, err := store.Load()
	if err != nil || stored.ServerPort == preferred || stored.ServerPort != state.ai.config.ServerPort || state.mcp.runtime.Server == nil || state.mcp.runtime.PortNotice == "" {
		t.Fatalf("did not persist port avoidance: port=%d err=%v status=%s", stored.ServerPort, err, state.mcp.runtime.ServerErr)
	}
	var record struct{ Token string }
	data, err := os.ReadFile(runtimePath)
	if err != nil || json.Unmarshal(data, &record) != nil || record.Token == "" {
		t.Fatal("missing runtime token")
	}
	secrets := append(cfg.Secrets(), record.Token)
	check := func() {
		t.Helper()
		for _, secret := range secrets {
			if secret != "" && strings.Contains(driver.Clipboard(), secret) {
				t.Fatal("copied configuration included a secret")
			}
		}
	}
	state.openSettingsSection(settingsMCP)
	pumpProposal(t, driver)
	for index, target := range mcpTemplateTargets {
		clickID(t, driver, mcpClientSelectID)
		clickID(t, driver, aiSelectOptionIDs.At(index))
		clickID(t, driver, mcpCopyID)
		check()
		if !strings.Contains(driver.Clipboard(), "--mcp-stdio") || state.ai.form.clientTarget != target.value {
			t.Fatalf("missing %s client template", target.value)
		}
	}
	clickID(t, driver, mcpCopyHTTPID)
	check()
	if driver.Clipboard() != state.mcp.runtime.Server.URL() {
		t.Fatal("HTTP clipboard content was not the exact loopback URL")
	}
	state.ai.form.setField(mcpServerPortID, strconv.Itoa(preferred))
	state.aiCtrl().saveLocalMCP()
	stored, err = store.Load()
	if err != nil || stored.ServerPort != preferred || stored.MCPClientTarget != "antigravity" || state.mcp.runtime.ServerErr != mcpserver.ErrListen.Error() || state.mcp.runtime.Server != nil {
		t.Fatalf("manual conflict silently changed the port: %v, %s", err, state.mcp.runtime.ServerErr)
	}
	state.aiCtrl().saveLocalMCP()
	stored, err = store.Load()
	if err != nil || stored.ServerPort != preferred || state.mcp.runtime.ServerErr != mcpserver.ErrListen.Error() || state.mcp.runtime.Server != nil {
		t.Fatalf("retry of a manually selected port silently avoided a conflict: %v, %s", err, state.mcp.runtime.ServerErr)
	}
}

func TestAICustomResponsesProfileSavedAndUsed(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/proxy/v1/responses" || request.Header.Get("X-Api-Key") != "api-fixture-key" || request.Header.Get("Authorization") != "" || request.Header.Get("X-Fixture") != "custom-fixture" {
			t.Error("saved endpoint and headers did not reach the Responses request")
		}
		var payload map[string]any
		if json.NewDecoder(request.Body).Decode(&payload) != nil || payload["store"] != false {
			t.Error("missing Responses request settings")
		}
		io.WriteString(writer, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"Custom result\"}\n\ndata: {\"type\":\"response.completed\"}\n\n")
	}))
	defer server.Close()
	t.Setenv("MARKSTACK_AI_CONFIG_PATH", filepath.Join(t.TempDir(), "private", "ai.json"))
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.mcpCoord().loadAIConfig()
	state.openSettingsSection(settingsAI)
	state.aiCtrl().openAIProviderForm("")
	state.aiCtrl().pickAPIPreset("custom")
	form := state.ai.form
	form.protocol, form.auth = "openai-responses", "x-api-key"
	form.setField(aiProviderNameID, "My gateway")
	form.setField(aiBaseURLID, server.URL+"/proxy/v1")
	form.setField(aiAPIKeyID, "api-fixture-key")
	form.setField(aiHeadersID, "X-Fixture: custom-fixture")
	state.aiCtrl().saveProviderForm()
	state.aiCtrl().applyActiveModel("fixture-model")
	cfg, err := state.ai.store.Load()
	if err != nil || cfg.ProviderName != "My gateway" || cfg.ActiveProviderID == "" || cfg.EffectiveAPIProtocol() != "openai-responses" || cfg.Model != "fixture-model" {
		t.Fatalf("incorrect saved profile: %v", err)
	}
	state.aiCtrl().testAIProvider()
	pumpAIUntil(t, driver, func() bool {
		return strings.Contains(form.feedback, "Connection successful") || strings.Contains(form.feedback, "连接成功")
	})
}

func TestAILocalCLIStreamReviewAndUndo(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture is a POSIX executable script")
	}
	t.Setenv("VIVA_HEADLESS", "1")
	t.Setenv("MARKSTACK_AI_CONFIG_PATH", filepath.Join(t.TempDir(), "ai.json"))
	path := filepath.Join(t.TempDir(), "fake-claude")
	const script = `#!/bin/sh
case "$*" in
  *--help*) echo '--setting-sources --settings --print --output-format --permission-mode --no-session-persistence --strict-mcp-config --mcp-config --tools --verbose --include-partial-messages --disable-slash-commands'; exit 0 ;;
esac
test "$CLAUDE_CODE_ENABLE_EXPERIMENTAL_ADVISOR_TOOL" = 0 || exit 3
printf '%s\n' '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"CLI replacement"}}}'
printf '%s\n' '{"type":"result","subtype":"success"}'
`
	if err := os.WriteFile(path, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	state, driver, _, _ := renderedSourceCollisionFixture(t, "Original text", false, 1200)
	t.Cleanup(state.shutdownBackground)
	state.ai.config = aiclient.DefaultConfig()
	state.ai.config.Provider, state.ai.config.CLIPath = "claude-code-cli", path
	doc := state.session.Current()
	selection := text.Range{Start: 0, End: 8}
	doc.Editor.SetSelection(selection)
	state.aiCtrl().runAISelectionAction(sourceID, 0)
	pumpAIUntil(t, driver, func() bool {
		proposal, _ := state.aiCtrl().currentProposal()
		return proposal.Status == editproposal.StatusPending && proposal.ProposedText == "CLI replacement"
	})
	_, review := state.aiCtrl().currentProposal()
	if doc.Text() != "Original text" {
		t.Fatal("CLI bypassed the review card")
	}
	clickID(t, driver, review.buttonID(proposalReplace))
	if doc.Text() != "CLI replacement text" {
		t.Fatalf("review apply = %q", doc.Text())
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || doc.Text() != "Original text" || doc.Editor.Selection() != selection {
		t.Fatalf("single undo = %q, %v", doc.Text(), err)
	}
}

func TestAIMCPModelDiscoverySelectionSearchAndProfileSwitch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method == http.MethodGet && request.URL.Path == "/v1/models" {
			io.WriteString(writer, `{"data":[
				{"id":"alpha-1","display_name":"Alpha One"},
				{"id":"beta-2","display_name":"Beta Two"},
				{"id":"gamma-3"},
				{"id":"delta-4"},
				{"id":"epsilon-5"},
				{"id":"zeta-6","display_name":"Zeta Six"}
			]}`)
			return
		}
		http.Error(writer, "unexpected", http.StatusBadRequest)
	}))
	defer server.Close()

	t.Setenv("VIVA_HEADLESS", "1")
	t.Setenv("MARKSTACK_AI_CONFIG_PATH", filepath.Join(t.TempDir(), "private", "ai.json"))
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.mcpCoord().loadAIConfig()
	state.openSettingsSection(settingsAI)
	state.aiCtrl().openAIProviderForm("")
	state.aiCtrl().pickAPIPreset("custom")
	form := state.ai.form
	form.setField(aiProviderNameID, "Catalog API")
	form.setField(aiBaseURLID, server.URL+"/v1")
	form.setField(aiAPIKeyID, "fixture-key")
	state.aiCtrl().saveProviderForm()

	state.aiCtrl().fetchAIModels(false)
	pumpAIUntil(t, driver, func() bool {
		return !form.modelFetching && len(form.models) == 6
	})
	if len(form.filteredModels()) != 6 {
		t.Fatalf("filtered models = %d", len(form.filteredModels()))
	}
	// Filter narrows results and resets pagination cleanly.
	form.modelPage = 1
	form.setField(aiModelSearchID, "zeta")
	filtered := form.filteredModels()
	if len(filtered) != 1 || filtered[0].ID != "zeta-6" || form.modelPage != 0 {
		t.Fatalf("search filter failed: %+v page=%d", filtered, form.modelPage)
	}
	// Clicking a model immediately persists it while keeping discovered models visible.
	state.aiCtrl().applyActiveModel(filtered[0].ID)
	saved, err := state.ai.store.Load()
	if err != nil || saved.Model != "zeta-6" || saved.ActiveProviderID == "" || len(form.models) != 6 {
		t.Fatalf("saved selected model = %+v, %v", saved, err)
	}
	profileID := saved.ActiveProviderID

	// Disable AI, save, then re-enable via useAIProfile.
	state.aiCtrl().disableAIProvider()
	disabled, err := state.ai.store.Load()
	if err != nil || disabled.Provider != "disabled" || disabled.ActiveProviderID != "" {
		t.Fatalf("disabled save = %+v, %v", disabled, err)
	}
	state.aiCtrl().useAIProfile(profileID)
	restored, err := state.ai.store.Load()
	if err != nil || restored.Provider != "custom" || restored.ActiveProviderID != profileID || restored.Model != "zeta-6" {
		t.Fatalf("useAIProfile failed: %+v, %v", restored, err)
	}

	if runtime.GOOS == "windows" {
		return
	}
	scriptPath := filepath.Join(t.TempDir(), "fake-claude-models")
	const cliScript = `#!/bin/sh
case "$*" in
  *--help*)
    echo '--setting-sources --settings --print --output-format --input-format --permission-mode --no-session-persistence --strict-mcp-config --mcp-config --tools --verbose --include-partial-messages --disable-slash-commands'
    exit 0 ;;
esac
while IFS= read -r line; do
  case "$line" in
    *'"subtype":"initialize"'*)
      printf '{"type":"control_response","response":{"request_id":"markstack-models","subtype":"success","response":{"models":[{"value":"claude-sonnet-4-6","displayName":"Claude Sonnet 4.6"},{"value":"claude-opus-4-6","displayName":"Claude Opus 4.6"}]}}}\n'
      exit 0 ;;
  esac
done
exit 2
`
	if err := os.WriteFile(scriptPath, []byte(cliScript), 0700); err != nil {
		t.Fatal(err)
	}
	state.aiCtrl().openAIProviderForm("")
	state.aiCtrl().pickCLI("claude-code-cli")
	form.setField(aiCLIPathID, scriptPath)
	state.aiCtrl().saveProviderForm()
	pumpAIUntil(t, driver, func() bool {
		return !form.modelFetching && len(form.models) == 3
	})
	if form.models[0].ID != "default" || form.models[1].ID != "claude-sonnet-4-6" {
		t.Fatalf("CLI discovered models = %+v", form.models)
	}
	// Short catalog (<= page size) ignores hidden search text and keeps all rows visible.
	form.setField(aiModelSearchID, "nonexistent")
	if len(form.filteredModels()) != 3 {
		t.Fatalf("short catalog should ignore hidden search filter: %+v", form.filteredModels())
	}
	// Render with discovered models expanded to ensure row height arithmetic has no panics.
	pumpProposal(t, driver)
}

func TestSettingsAIAndMCPLayoutAndVisuals(t *testing.T) {
	t.Setenv("VIVA_HEADLESS", "1")
	t.Setenv("MARKSTACK_AI_CONFIG_PATH", filepath.Join(t.TempDir(), "private", "ai.json"))
	t.Setenv("MARKSTACK_MCP_RUNTIME_PATH", "")
	shotDir := os.Getenv("MARKSTACK_SCREENSHOT_DIR")

	state := newModel()
	t.Cleanup(state.shutdownBackground)
	state.preferences.Language = "zh-CN"
	state.mcpCoord().loadAIConfig()
	state.ai.config.Providers = []aiclient.AIProviderProfile{
		{ID: "p-codex", Name: "Codex", Provider: "codex-cli", Model: "gpt-6.2-sol"},
		{ID: "p-openai", Name: "OpenAI", Provider: "openai", BaseURL: "https://api.openai.com/v1", APIKey: "sk-fixture", Model: "gpt-5.4"},
	}
	state.ai.config = state.ai.config.WithProfile(state.ai.config.Providers[0])
	state.ai.config.ActiveProviderID = "p-codex"
	state.ai.config = state.ai.config.Normalize()
	state.ai.config.MCPServers = []aiclient.MCPServerConfig{
		{ID: "ext-docs", Name: "研发知识库", Transport: "stdio", Command: "npx", Args: []string{"-y", "docs-mcp"}, Enabled: true, TimeoutSeconds: 15},
	}

	var canvas gfx.Canvas
	session, err := headless.Open(newConfig(state), &canvas, headless.Options{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if err := session.Resize(960, 680); err != nil {
		t.Fatal(err)
	}

	captureAndCheck := func(name string) {
		t.Helper()
		pumpProposal(t, session.Driver())
		if err := session.Rest(); err != nil {
			t.Fatal(err)
		}
		for _, problem := range headless.CheckLayout(session.Snapshot()) {
			if problem.Kind == headless.LayoutOverlap || problem.Kind == headless.LayoutSpill {
				t.Fatalf("%s layout problem: %+v", name, problem)
			}
		}
		if shotDir != "" {
			if err := session.Screenshot(filepath.Join(shotDir, name+".png")); err != nil {
				t.Fatal(err)
			}
		}
	}

	// 1. AI Assistant main page with discovered models
	state.openSettingsSection(settingsAI)
	state.ai.form.models = []aiclient.ModelInfo{
		{ID: "default"},
		{ID: "gpt-6.2-sol", DisplayName: "GPT-6.2-Sol"},
		{ID: "gpt-6.2-astra", DisplayName: "GPT-6.2-Astra"},
		{ID: "custom/gpt-6-astra", DisplayName: "GPT-6 Astra · custom"},
		{ID: "token-longshine/deepseek-v4.1-flash", DisplayName: "DeepSeek V4.1 Flash"},
		{ID: "kiro/grok-4.7", DisplayName: "grok-4.7 · Kiro"},
	}
	state.ai.form.modelFetchStatus = "已探测到 5 个可用模型（含默认项）"
	captureAndCheck("01-ai-main")

	// 2. AI Assistant -> Add/Edit Provider sub-view (unified CLI + API dropdown open)
	state.aiCtrl().openAIProviderForm("p-openai")
	pumpProposal(t, session.Driver())
	clickID(t, session.Driver(), aiProviderSelectID)
	captureAndCheck("02-ai-edit-api-dropdown")

	// 3. AI Assistant -> Edit CLI provider sub-view
	state.aiCtrl().openAIProviderForm("p-codex")
	state.ai.form.cliDetection = "已找到：/Users/ccq/.local/bin/codex"
	captureAndCheck("03-ai-edit-cli")

	// 4. MCP main page
	state.preferences.Labs.MCPServer = true
	state.openSettingsSection(settingsMCP)
	captureAndCheck("04-mcp-main")

	// 5. MCP main page with client dropdown open
	clickID(t, session.Driver(), mcpClientSelectID)
	captureAndCheck("05-mcp-client-dropdown")

	// 6. MCP -> Add external source sub-view
	state.aiCtrl().openExternalMCPForm()
	captureAndCheck("06-mcp-add-external")
}

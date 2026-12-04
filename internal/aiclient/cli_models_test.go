package aiclient

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func writeFakeCLIScript(t *testing.T, name, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture")
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDiscoverCLIModelsAllProviders(t *testing.T) {
	t.Setenv("VIVA_HEADLESS", "1")
	t.Setenv("MARKSTACK_AI_CONFIG_PATH", filepath.Join(t.TempDir(), "ai.json"))

	t.Run("codex-paginated-and-display-names", func(t *testing.T) {
		script := writeFakeCLIScript(t, "fake-codex", `
case "$*" in
  *"features list"*)
    printf 'feature stage enabled\nshell_tool stable false\nhooks stable false\nplugins stable false\n'
    exit 0 ;;
  *"mcp list --json"*)
    printf '[]\n'
    exit 0 ;;
  *"exec --help"*)
    printf 'Usage: codex exec --ephemeral --json --sandbox --skip-git-repo-check\n'
    exit 0 ;;
  *--help*)
    printf 'Commands:\n  exec\n  app-server\n'
    exit 0 ;;
  *"app-server"*)
    while IFS= read -r line; do
      case "$line" in
        *'"method":"initialize"'*)
          printf '{"id":1,"result":{"serverInfo":{"name":"codex"}}}\n' ;;
        *'"cursor":"p2"'*)
          printf '{"id":3,"result":{"data":[{"model":"gpt-5.4-mini","displayName":"GPT-5.4 Mini","hidden":false},{"model":"secret-hidden","displayName":"Hidden","hidden":true}],"nextCursor":""}}\n'
          exit 0 ;;
        *'"method":"model/list"'*)
          printf '{"id":2,"result":{"data":[{"model":"gpt-5.4","displayName":"GPT-5.4","hidden":false}],"nextCursor":"p2"}}\n' ;;
      esac
    done
    exit 0 ;;
esac
exit 2
`)
		cfg := DefaultConfig()
		cfg.Provider, cfg.CLIPath = "codex-cli", script
		catalog, err := DiscoverModels(t.Context(), cfg)
		if err != nil || catalog.Unsupported {
			t.Fatalf("codex discovery failed: catalog=%+v err=%v", catalog, err)
		}
		want := []ModelInfo{
			{ID: "default"},
			{ID: "gpt-5.4", DisplayName: "GPT-5.4"},
			{ID: "gpt-5.4-mini", DisplayName: "GPT-5.4 Mini"},
		}
		if !slices.Equal(catalog.Models, want) {
			t.Fatalf("codex models = %+v, want %+v", catalog.Models, want)
		}
	})

	t.Run("codex-unsupported-method", func(t *testing.T) {
		script := writeFakeCLIScript(t, "fake-codex-old", `
case "$*" in
  *"features list"*) printf 'shell_tool stable false\nhooks stable false\nplugins stable false\n'; exit 0 ;;
  *"mcp list --json"*) printf '[]\n'; exit 0 ;;
  *"exec --help"*) printf ' --ephemeral --json --sandbox --skip-git-repo-check\n'; exit 0 ;;
  *--help*) printf 'Commands:\n  exec\n  app-server\n'; exit 0 ;;
  *"app-server"*)
    while IFS= read -r line; do
      case "$line" in
        *'"method":"initialize"'*) printf '{"id":1,"result":{}}\n' ;;
        *'"method":"model/list"'*) printf '{"id":2,"error":{"code":-32601,"message":"method not found"}}\n'; exit 0 ;;
      esac
    done
    exit 0 ;;
esac
exit 2
`)
		cfg := DefaultConfig()
		cfg.Provider, cfg.CLIPath = "codex-cli", script
		catalog, err := DiscoverModels(t.Context(), cfg)
		if err != nil || !catalog.Unsupported || !slices.Equal(catalog.Models, []ModelInfo{{ID: "default"}}) {
			t.Fatalf("codex unsupported = %+v, %v", catalog, err)
		}
	})

	t.Run("codex-repeated-cursor-rejected", func(t *testing.T) {
		script := writeFakeCLIScript(t, "fake-codex-loop", `
case "$*" in
  *"features list"*) printf 'shell_tool stable false\nhooks stable false\nplugins stable false\n'; exit 0 ;;
  *"mcp list --json"*) printf '[]\n'; exit 0 ;;
  *"exec --help"*) printf ' --ephemeral --json --sandbox --skip-git-repo-check\n'; exit 0 ;;
  *--help*) printf 'Commands:\n  exec\n  app-server\n'; exit 0 ;;
  *"app-server"*)
    while IFS= read -r line; do
      case "$line" in
        *'"method":"initialize"'*) printf '{"id":1,"result":{}}\n' ;;
        *'"method":"model/list"'*)
          id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
          printf '{"id":%s,"result":{"data":[{"model":"m-%s"}],"nextCursor":"same"}}\n' "$id" "$id" ;;
      esac
    done
    exit 0 ;;
esac
exit 2
`)
		cfg := DefaultConfig()
		cfg.Provider, cfg.CLIPath = "codex-cli", script
		if _, err := DiscoverModels(t.Context(), cfg); err == nil {
			t.Fatal("accepted repeating pagination cursor")
		}
	})

	t.Run("claude-stream-json-initialize", func(t *testing.T) {
		script := writeFakeCLIScript(t, "fake-claude", `
case "$*" in
  *--help*)
    echo '--setting-sources --settings --print --output-format --input-format --permission-mode --no-session-persistence --strict-mcp-config --mcp-config --tools --verbose --include-partial-messages --disable-slash-commands'
    exit 0 ;;
esac
while IFS= read -r line; do
  case "$line" in
    *'"subtype":"initialize"'*)
      printf '{"type":"control_response","response":{"request_id":"markstack-models","subtype":"success","response":{"models":[{"value":"claude-sonnet-4-6","displayName":"Claude Sonnet 4.6"},{"value":"claude-opus-4-6","displayName":"Claude Opus 4.6"},{"value":"bad model id"}]}}}\n'
      exit 0 ;;
  esac
done
exit 2
`)
		cfg := DefaultConfig()
		cfg.Provider, cfg.CLIPath = "claude-code-cli", script
		catalog, err := DiscoverModels(t.Context(), cfg)
		if err != nil || catalog.Unsupported {
			t.Fatalf("claude discovery = %+v, %v", catalog, err)
		}
		want := []ModelInfo{
			{ID: "default"},
			{ID: "claude-sonnet-4-6", DisplayName: "Claude Sonnet 4.6"},
			{ID: "claude-opus-4-6", DisplayName: "Claude Opus 4.6"},
		}
		if !slices.Equal(catalog.Models, want) {
			t.Fatalf("claude models = %+v, want %+v", catalog.Models, want)
		}
	})

	t.Run("claude-missing-input-format-unsupported", func(t *testing.T) {
		script := writeFakeCLIScript(t, "fake-claude-old", `
echo '--setting-sources --settings --print --output-format --permission-mode --no-session-persistence --strict-mcp-config --mcp-config --tools --verbose --include-partial-messages --disable-slash-commands'
`)
		cfg := DefaultConfig()
		cfg.Provider, cfg.CLIPath = "claude-code-cli", script
		catalog, err := DiscoverModels(t.Context(), cfg)
		if err != nil || !catalog.Unsupported || !slices.Equal(catalog.Models, []ModelInfo{{ID: "default"}}) {
			t.Fatalf("claude unsupported = %+v, %v", catalog, err)
		}
	})

	t.Run("opencode-v1-and-v2-models", func(t *testing.T) {
		v1 := writeFakeCLIScript(t, "fake-opencode-v1", `
case "$*" in
  "debug config --pure")
    printf '{"permission":"deny","mcp":{},"plugin":[],"agent":{"markstack":{"permission":"deny"}}}\n'
    exit 0 ;;
  "--pure models --help")
    printf 'Usage: opencode models\n'
    exit 0 ;;
  "--pure models")
    printf 'anthropic/claude-sonnet-4\nopenai/gpt-5\n'
    exit 0 ;;
  *--help*)
    printf 'Flags: --pure\nCommands:\n  run\n  models\n'
    exit 0 ;;
esac
exit 2
`)
		cfg := DefaultConfig()
		cfg.Provider, cfg.CLIPath = "opencode-cli", v1
		catalog, err := DiscoverModels(t.Context(), cfg)
		if err != nil || catalog.Unsupported {
			t.Fatalf("opencode v1 = %+v, %v", catalog, err)
		}
		if names, _ := ListModels(t.Context(), cfg); !slices.Equal(names, []string{"default", "anthropic/claude-sonnet-4", "openai/gpt-5"}) {
			t.Fatalf("opencode v1 names = %v", names)
		}

		v2 := writeFakeCLIScript(t, "fake-opencode-v2", `
case "$*" in
  "--standalone debug config")
    printf '[{"info":{"mcp":{"servers":{}},"plugins":[]}}]\n'
    exit 0 ;;
  "--standalone debug agents")
    printf '[{"id":"markstack","permissions":[{"action":"*","resource":"*","effect":"deny"}]}]\n'
    exit 0 ;;
  "--standalone models --help")
    printf 'Usage: opencode models\n'
    exit 0 ;;
  "--standalone models")
    printf 'deepseek/deepseek-reasoner\n'
    exit 0 ;;
  *--help*)
    printf 'Flags: --standalone\nCommands:\n  run\n  models\n'
    exit 0 ;;
esac
exit 2
`)
		cfg.CLIPath = v2
		catalog, err = DiscoverModels(t.Context(), cfg)
		if err != nil || !slices.Equal(catalog.Models, []ModelInfo{{ID: "default"}, {ID: "deepseek/deepseek-reasoner"}}) {
			t.Fatalf("opencode v2 = %+v, %v", catalog, err)
		}
	})

	t.Run("pi-rpc-models-and-unsupported", func(t *testing.T) {
		script := writeFakeCLIScript(t, "fake-pi", `
case "$*" in
  *--help*)
    echo '--no-extensions --no-builtin-tools --no-skills --no-prompt-templates --no-context-files --no-approve --no-session --print --mode'
    exit 0 ;;
esac
test "$PI_OFFLINE" = 1 || exit 4
while IFS= read -r line; do
  case "$line" in
    *'"type":"get_available_models"'*)
      printf '{"type":"response","id":"markstack-models","success":true,"data":{"models":[{"provider":"openai","id":"gpt-5.4","name":"GPT-5.4"},{"provider":"anthropic","id":"claude-sonnet-4","name":""}]}}\n'
      exit 0 ;;
  esac
done
exit 2
`)
		cfg := DefaultConfig()
		cfg.Provider, cfg.CLIPath = "pi-cli", script
		catalog, err := DiscoverModels(t.Context(), cfg)
		if err != nil || catalog.Unsupported {
			t.Fatalf("pi discovery = %+v, %v", catalog, err)
		}
		want := []ModelInfo{
			{ID: "default"},
			{ID: "openai/gpt-5.4", DisplayName: "GPT-5.4"},
			{ID: "anthropic/claude-sonnet-4"},
		}
		if !slices.Equal(catalog.Models, want) {
			t.Fatalf("pi models = %+v, want %+v", catalog.Models, want)
		}

		unsupported := writeFakeCLIScript(t, "fake-pi-old", `
case "$*" in
  *--help*) echo '--no-extensions --no-builtin-tools --no-skills --no-prompt-templates --no-context-files --no-approve --no-session --print --mode'; exit 0 ;;
esac
while IFS= read -r line; do
  printf '{"type":"response","id":"markstack-models","success":false,"error":"Unknown command: get_available_models"}\n'
  exit 0
done
`)
		cfg.CLIPath = unsupported
		catalog, err = DiscoverModels(t.Context(), cfg)
		if err != nil || !catalog.Unsupported || !slices.Equal(catalog.Models, []ModelInfo{{ID: "default"}}) {
			t.Fatalf("pi unsupported = %+v, %v", catalog, err)
		}
	})

	t.Run("qoder-table-json-and-truncated-rejection", func(t *testing.T) {
		script := writeFakeCLIScript(t, "fake-qoder", `
case "$*" in
  *--help*)
    echo '--setting-sources --settings --print --output-format --permission-mode --no-session-persistence --strict-mcp-config --mcp-config --tools --list-models'
    exit 0 ;;
  *--list-models*)
    printf 'MODEL\nauto\nCustom DeepSeek (deepseek/deepseek-chat)\n'
    exit 0 ;;
esac
exit 2
`)
		cfg := DefaultConfig()
		cfg.Provider, cfg.CLIPath = "qoder-cli", script
		catalog, err := DiscoverModels(t.Context(), cfg)
		if err != nil || catalog.Unsupported {
			t.Fatalf("qoder table = %+v, %v", catalog, err)
		}
		want := []ModelInfo{
			{ID: "default"},
			{ID: "auto"},
			{ID: "deepseek/deepseek-chat", DisplayName: "Custom DeepSeek"},
		}
		if !slices.Equal(catalog.Models, want) {
			t.Fatalf("qoder models = %+v, want %+v", catalog.Models, want)
		}

		if _, err := parseQoderModels([]byte("MODEL\nLong Custom (provider/very-long-model-name…)\n")); err == nil {
			t.Fatal("accepted abbreviated Qoder model selector")
		}
		parsedJSON, err := parseQoderModels([]byte(`[{"id":"qoder-pro","name":"Qoder Pro"}]`))
		if err != nil || !slices.Equal(parsedJSON, []ModelInfo{{ID: "qoder-pro", DisplayName: "Qoder Pro"}}) {
			t.Fatalf("qoder JSON = %+v, %v", parsedJSON, err)
		}
	})

	t.Run("cancellation-terminates-hung-discovery", func(t *testing.T) {
		script := writeFakeCLIScript(t, "fake-claude-hang", `
case "$*" in
  *--help*)
    echo '--setting-sources --settings --print --output-format --input-format --permission-mode --no-session-persistence --strict-mcp-config --mcp-config --tools --verbose --include-partial-messages --disable-slash-commands'
    exit 0 ;;
esac
sleep 30
`)
		cfg := DefaultConfig()
		cfg.Provider, cfg.CLIPath = "claude-code-cli", script
		ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
		defer cancel()
		start := time.Now()
		_, err := DiscoverModels(ctx, cfg)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected deadline exceeded, got %v", err)
		}
		if time.Since(start) > 5*time.Second {
			t.Fatalf("discovery hang did not cancel promptly: %v", time.Since(start))
		}
	})
}

func TestInstalledCLIModelDiscoverySmoke(t *testing.T) {
	provider, path := os.Getenv("MARKSTACK_TEST_CLI_PROVIDER"), os.Getenv("MARKSTACK_TEST_CLI_EXECUTABLE")
	if provider == "" || path == "" {
		t.Skip("set MARKSTACK_TEST_CLI_PROVIDER and MARKSTACK_TEST_CLI_EXECUTABLE to smoke-test live model discovery")
	}
	t.Setenv("MARKSTACK_AI_CONFIG_PATH", filepath.Join(t.TempDir(), "private", "ai.json"))
	cfg := DefaultConfig()
	cfg.Provider, cfg.CLIPath = provider, path
	catalog, err := DiscoverModels(t.Context(), cfg)
	if err != nil {
		t.Fatalf("live %s model discovery failed: %v", provider, err)
	}
	if len(catalog.Models) == 0 || catalog.Models[0].ID != "default" {
		t.Fatalf("missing default entry in %+v", catalog)
	}
	encoded, _ := json.Marshal(catalog)
	t.Logf("live %s catalog (%d models, unsupported=%v): %s", provider, len(catalog.Models), catalog.Unsupported, strings.TrimSpace(string(encoded)))
}

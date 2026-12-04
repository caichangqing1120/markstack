package aiclient

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHelperProcess(t *testing.T) {
	if len(os.Args) < 2 || os.Args[len(os.Args)-1] != "markstack-env-helper" {
		return
	}
	json.NewEncoder(os.Stdout).Encode(os.Environ())
	os.Exit(0)
}

func TestCLIEnvironmentLock(t *testing.T) {
	dangerous := strings.Fields("LD_PRELOAD LD_LIBRARY_PATH DYLD_INSERT_LIBRARIES NODE_OPTIONS NODE_PATH PYTHONPATH RUBYOPT PERL5OPT BASH_ENV ENV SHELLOPTS OPENCODE_CONFIG OPENCODE_CONFIG_DIR CLAUDE_CODE_ENABLE_EXPERIMENTAL_ADVISOR_TOOL PI_CODING_AGENT_DIR OPENAI_API_KEY ANTHROPIC_API_KEY")
	for _, key := range dangerous {
		t.Setenv(key, "injected-test-value")
	}
	t.Setenv("VIVA_HEADLESS", "1")
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, provider := range []string{"claude-code-cli", "pi-cli"} {
		t.Run(provider, func(t *testing.T) {
			root := t.TempDir()
			cfg := DefaultConfig()
			cfg.Provider = provider
			run := cliRun{cfg: cfg, executable: cliExecutable{path: executable}, root: root, work: root}
			if err := run.prepare(t.Context()); err != nil {
				t.Fatal(err)
			}
			data, err := run.capture(context.Background(), []string{"-test.run=^TestHelperProcess$", "markstack-env-helper"})
			if err != nil || strings.Contains(string(data), "injected-test-value") {
				t.Fatalf("environment lock failed: %v", err)
			}
			var entries []string
			if err := json.Unmarshal(data, &entries); err != nil {
				t.Fatal(err)
			}
			want := "CLAUDE_CODE_ENABLE_EXPERIMENTAL_ADVISOR_TOOL=0"
			if provider == "pi-cli" {
				want = "PI_CODING_AGENT_DIR=" + filepath.Join(root, "pi-agent")
			}
			if !strings.Contains(strings.Join(entries, "\n"), want) {
				t.Fatalf("missing wrapper override %q", want)
			}
		})
	}
}

func TestCodexProbeRejectsEnabledFeature(t *testing.T) {
	if validateCodexFeatures([]byte("shell_tool stable true\nhooks stable false\n")) {
		t.Fatal("accepted enabled shell tool")
	}
	if validateCodexFeatures([]byte("unrelated stable false\n")) {
		t.Fatal("accepted a feature table without tool and hook controls")
	}
	if !validateCodexFeatures([]byte("shell_tool stable false\nhooks stable false\nplugins stable false\n")) {
		t.Fatal("rejected effective disabled features")
	}
}

func TestPiConfigurationRejectsExecutableCredentialFields(t *testing.T) {
	for _, data := range []string{
		`{"provider":{"type":"api_key","key":"!fixture-denied"}}`,
		`{"providers":{"provider":{"headers":{"X-Fixture":"\u0021fixture-denied"}}}}`,
	} {
		if destination := t.TempDir(); copyPiConfigFixture(t, data, destination) == nil {
			t.Fatal("copied a command-backed Pi credential")
		}
	}
	if err := copyPiConfigFixture(t, `{"provider":{"type":"api_key","key":"literal-key"}}`, t.TempDir()); err != nil {
		t.Fatal(err)
	}
}

func copyPiConfigFixture(t *testing.T, data, destination string) error {
	t.Helper()
	source := t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "auth.json"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return copyPiCredentials(source, destination)
}

func TestInstalledCLICapabilitySmoke(t *testing.T) {
	provider, path := os.Getenv("MARKSTACK_TEST_CLI_PROVIDER"), os.Getenv("MARKSTACK_TEST_CLI_EXECUTABLE")
	if provider == "" || path == "" {
		t.Skip("set MARKSTACK_TEST_CLI_PROVIDER and MARKSTACK_TEST_CLI_EXECUTABLE to check an installed CLI")
	}
	t.Setenv("VIVA_HEADLESS", "1")
	t.Setenv("MARKSTACK_AI_CONFIG_PATH", filepath.Join(t.TempDir(), "private", "ai.json"))
	cfg := DefaultConfig()
	cfg.Provider, cfg.CLIPath = provider, path
	executable, err := resolveCLI(provider, path)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	run := cliRun{cfg: cfg, root: root, work: root, executable: executable}
	if err := run.prepare(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := run.probe(t.Context()); err != nil {
		if provider == "codex-cli" {
			data, captureErr := run.capture(t.Context(), withCodexControls([]string{"features", "list"}))
			for line := range strings.SplitSeq(string(data), "\n") {
				columns := strings.Fields(line)
				if len(columns) >= 3 && columns[len(columns)-1] == "true" && strings.Contains(strings.Join(codexControls, " "), "features."+columns[0]+"=false") {
					t.Logf("required control still enabled: %s", columns[0])
				}
			}
			if captureErr != nil {
				t.Logf("features list failed: %v", captureErr)
			}
		}
		t.Fatalf("installed capability probe failed: %v", err)
	}
}

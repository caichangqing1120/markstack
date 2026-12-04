//go:build !windows

package aiclient

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestCLICancelReapsProcessGroup(t *testing.T) {
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	t.Setenv("VIVA_HEADLESS", "1")
	t.Setenv("MARKSTACK_AI_CONFIG_PATH", filepath.Join(t.TempDir(), "ai.json"))
	if _, err := os.Stat("/usr/bin/nc"); err != nil {
		t.Skip("test fixture requires netcat")
	}
	script := `#!/bin/sh
case "$*" in
  *--help*) echo '--setting-sources --settings --print --output-format --permission-mode --no-session-persistence --strict-mcp-config --mcp-config --tools --verbose --include-partial-messages --disable-slash-commands'; exit 0 ;;
esac
/usr/bin/nc 127.0.0.1 ` + strconv.Itoa(listener.Addr().(*net.TCPAddr).Port) + ` < /dev/zero > /dev/null &
wait
`
	path := filepath.Join(t.TempDir(), "test-cli")
	if err := os.WriteFile(path, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.Provider, cfg.CLIPath = "claude-code-cli", path
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- StreamChat(ctx, cfg, ChatRequest{Prompt: "hello"}, nil) }()
	listener.SetDeadline(time.Now().Add(5 * time.Second))
	connection, err := listener.AcceptTCP()
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("stream error = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancel did not reap the CLI")
	}
	connection.SetReadDeadline(time.Now().Add(2 * time.Second))
	buffer := make([]byte, 32768)
	for {
		if _, err := connection.Read(buffer); err != nil {
			if networkError, ok := err.(net.Error); ok && networkError.Timeout() {
				t.Fatal("CLI descendant remained alive after cancellation")
			}
			break
		}
	}
}

func TestCLIOversizeStopsRunningProcess(t *testing.T) {
	t.Setenv("VIVA_HEADLESS", "1")
	root := t.TempDir()
	path := filepath.Join(root, "test-cli")
	script := `#!/bin/sh
printf '%s' '{"type":"item.completed","item":{"type":"agent_message","text":"'
head -c 262145 /dev/zero | tr '\000' x
printf '%s\n' '"}}'
sleep 30
`
	if err := os.WriteFile(path, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	run := cliRun{cfg: Config{Provider: "codex-cli"}, executable: cliExecutable{path: path}, root: root, work: root, codexMCP: "mcp_servers={}"}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := run.stream(ctx, ChatRequest{Prompt: "test"}, nil); !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("oversize process error = %v", err)
	}
}

func TestCodexRuntimeProbeRefusesEnabledFeatureBeforeGeneration(t *testing.T) {
	t.Setenv("VIVA_HEADLESS", "1")
	t.Setenv("MARKSTACK_AI_CONFIG_PATH", filepath.Join(t.TempDir(), "ai.json"))
	path := filepath.Join(t.TempDir(), "test-codex")
	script := `#!/bin/sh
case "$1 $2" in
  'features list') echo 'shell_tool stable true'; exit 0 ;;
esac
echo 'unexpected generation'
exit 4
`
	if err := os.WriteFile(path, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.Provider, cfg.CLIPath = "codex-cli", path
	var called bool
	err := StreamChat(t.Context(), cfg, ChatRequest{Prompt: "hello"}, func(string) { called = true })
	if err == nil || !strings.Contains(err.Error(), "cli: incompatible") || called {
		t.Fatalf("Codex did not fail closed: %v", err)
	}
}

func TestCodexLoginStatusUsesExitCode(t *testing.T) {
	t.Setenv("VIVA_HEADLESS", "1")
	root := t.TempDir()
	path := filepath.Join(root, "test-codex")
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho 'Logged in using ChatGPT' >&2\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	run := cliRun{cfg: Config{Provider: "codex-cli"}, root: root, work: root, executable: cliExecutable{path: path}, codexMCP: "mcp_servers={}"}
	if err := run.checkLogin(t.Context()); err != nil {
		t.Fatalf("login status failed: %v", err)
	}
}

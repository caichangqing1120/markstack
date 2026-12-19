package aiclient

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCLIStreamEventFormats(t *testing.T) {
	claude := []string{
		`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hello"}}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"hello"}]}}`,
		`{"type":"result","subtype":"success","result":"hello"}`,
	}
	fixtures := map[string][]string{
		"claude-code-cli": claude, "qoder-cli": claude,
		"codex-cli":    {`{"type":"item.completed","item":{"type":"agent_message","text":"hello"}}`, `{"type":"turn.completed"}`},
		"opencode-cli": {`{"type":"text","part":{"type":"text","text":"hello"}}`, `{"type":"step_finish","part":{"reason":"stop"}}`},
		"pi-cli": {
			`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"hello"}}`,
			`{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"hello"}]}}`,
			`{"type":"agent_end"}`,
		},
	}
	for provider, lines := range fixtures {
		t.Run(provider, func(t *testing.T) {
			var output strings.Builder
			err := readCLIEvents(strings.NewReader(strings.Join(lines, "\n")), provider, func(delta string) { output.WriteString(delta) })
			if err != nil || output.String() != "hello" {
				t.Fatalf("stream = %q, %v", output.String(), err)
			}
		})
	}
}

func TestClaudeUIInvalidationBeforeText(t *testing.T) {
	const notice = `{"type":"system","subtype":"ui_invalidate","event":"refresh"}`
	const objectNotice = `{"type":"system","subtype":"ui_invalidate","event":{"type":"refresh"}}`
	const statusNotice = `{"type":"system","subtype":"status","message":"preparing"}`
	const delta = `{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ready"}}}`
	const done = `{"type":"result","subtype":"success","result":"ready"}`
	var text strings.Builder
	err := readCLIEvents(strings.NewReader(strings.Join([]string{notice, objectNotice, statusNotice, delta, done}, "\n")), "claude-code-cli", func(s string) { text.WriteString(s) })
	if err != nil || text.String() != "ready" {
		t.Fatalf("status event interrupted reply: %q %v", text.String(), err)
	}
	for _, line := range []string{
		`{"type":"stream_event","event":"invalid"}`,
		`{"type":"assistant","message":"invalid"}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use"}]}}`,
		`{"type":"system","subtype":"ui_invalidate","event":"refresh","is_error":true}`,
		`{"type":"stream_event","event":{"type":"content_block_start","content_block":{"type":"tool_use"}}}`,
	} {
		if err := readCLIEvents(strings.NewReader(strings.Join([]string{notice, line, done}, "\n")), "claude-code-cli", nil); err == nil {
			t.Fatal("invalid event accepted", line)
		}
	}
}

func TestCLIStreamEventProgress(t *testing.T) {
	thinking := StreamProgress{Stage: StageThinking}
	generating := StreamProgress{Stage: StageGenerating}
	for _, fixture := range []struct {
		provider string
		lines    []string
		want     []StreamProgress
	}{
		{
			provider: "codex-cli",
			lines: []string{
				`{"type":"thread.started"}`,
				`{"type":"turn.started"}`,
				`{"type":"item.started","item":{"id":"reasoning-1","type":"reasoning","text":"核对"}}`,
				`{"type":"item.updated","item":{"id":"reasoning-1","type":"reasoning","text":"核对订单"}}`,
				`{"type":"item.updated","item":{"id":"reasoning-1","type":"reasoning","text":"核对订单"}}`,
				`{"type":"item.completed","item":{"id":"reasoning-1","type":"reasoning","text":"核对订单"}}`,
				`{"type":"item.completed","item":{"id":"reasoning-2","type":"reasoning","text":"核对订单"}}`,
				`{"type":"item.updated","item":{"id":"answer","type":"agent_message","text":"咖啡"}}`,
				`{"type":"item.updated","item":{"id":"answer","type":"agent_message","text":"咖啡完成"}}`,
				`{"type":"item.completed","item":{"id":"answer","type":"agent_message","text":"咖啡完成"}}`,
				`{"type":"turn.completed"}`,
			},
			want: []StreamProgress{thinking, thinking, {Stage: StageThinking, Reasoning: "核对"},
				{Stage: StageThinking, Reasoning: "订单"}, thinking, thinking, {Stage: StageThinking, Reasoning: "核对订单"}, generating},
		},
		{
			provider: "claude-code-cli",
			lines: []string{
				`{"type":"stream_event","event":{"type":"message_start"}}`,
				`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"核对订单"}}}`,
				`{"type":"stream_event","event":{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"咖啡"}}}`,
				`{"type":"stream_event","event":{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"完成"}}}`,
				`{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"核对订单"},{"type":"text","text":"咖啡完成"}]}}`,
				`{"type":"result","subtype":"success","result":"咖啡完成"}`,
			},
			want: []StreamProgress{thinking, {Stage: StageThinking, Reasoning: "核对订单"}, generating},
		},
		{
			provider: "pi-cli",
			lines: []string{
				`{"type":"message_start"}`,
				`{"type":"message_update","assistantMessageEvent":{"type":"thinking_delta","delta":"核对订单"}}`,
				`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"咖啡"}}`,
				`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"完成"}}`,
				`{"type":"message_end","message":{"role":"assistant","content":[{"type":"thinking","thinking":"核对订单"},{"type":"text","text":"咖啡完成"}]}}`,
				`{"type":"agent_end"}`,
			},
			want: []StreamProgress{thinking, {Stage: StageThinking, Reasoning: "核对订单"}, generating},
		},
		{
			provider: "opencode-cli",
			lines: []string{
				`{"type":"reasoning","part":{"type":"reasoning","text":"核对订单"}}`,
				`{"type":"text","part":{"type":"text","text":"咖啡"}}`,
				`{"type":"text","part":{"type":"text","text":"完成"}}`,
				`{"type":"step_finish","part":{"reason":"stop"}}`,
			},
			want: []StreamProgress{{Stage: StageThinking, Reasoning: "核对订单"}, generating},
		},
	} {
		t.Run(fixture.provider, func(t *testing.T) {
			var progress []StreamProgress
			var deltas []string
			err := readCLIEventsWithProgress(strings.NewReader(strings.Join(fixture.lines, "\n")), fixture.provider, func(delta string) {
				if len(progress) == 0 || progress[len(progress)-1] != generating {
					t.Errorf("text arrived before generating stage: %q", delta)
				}
				deltas = append(deltas, delta)
			}, func(event StreamProgress) { progress = append(progress, event) })
			if err != nil || !slices.Equal(deltas, []string{"咖啡", "完成"}) || !slices.Equal(progress, fixture.want) {
				t.Fatalf("deltas=%q progress=%+v want progress=%+v error=%v", deltas, progress, fixture.want, err)
			}
		})
	}
	for _, reason := range []string{"length", "max_tokens"} {
		lines := []string{
			`{"type":"text","part":{"type":"text","text":"truncated"}}`,
			`{"type":"step_finish","part":{"reason":"` + reason + `"}}`,
		}
		var out strings.Builder
		if err := readCLIEvents(strings.NewReader(strings.Join(lines, "\n")), "opencode-cli", func(d string) { out.WriteString(d) }); err != nil || out.String() != "truncated" {
			t.Fatalf("opencode reason=%q: out=%q err=%v", reason, out.String(), err)
		}
	}
}

func TestPiStreamCompletionWithoutMessageKeepsReply(t *testing.T) {
	for _, notice := range []string{
		`{"type":"message_end"}`,
		`{"type":"message_end","message":null}`,
		`{"type":"message_end","message":{"role":"user","content":[]}}`,
	} {
		stream := strings.Join([]string{
			`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"ready"}}`,
			notice,
			`{"type":"agent_end"}`,
		}, "\n")
		var result strings.Builder
		if err := readCLIEvents(strings.NewReader(stream), "pi-cli", func(delta string) { result.WriteString(delta) }); err != nil || result.String() != "ready" {
			t.Fatalf("completion changed reply: %v %q", err, result.String())
		}
	}
}

func TestCLIStreamReportsConnectingBeforeThinking(t *testing.T) {
	const stream = `{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"check"}}}
{"type":"stream_event","event":{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"ready"}}}
{"type":"result","subtype":"success"}`
	script := writeFakeCLIScript(t, "fake-claude-progress", `
case "$*" in
  *--help*) echo '--setting-sources --settings --print --output-format --permission-mode --no-session-persistence --strict-mcp-config --mcp-config --tools --verbose --include-partial-messages --disable-slash-commands'; exit 0 ;;
esac
printf '%s\n' '`+stream+`'
`)
	t.Setenv("VIVA_HEADLESS", "1")
	t.Setenv("MARKSTACK_AI_CONFIG_PATH", filepath.Join(t.TempDir(), "ai.json"))
	cfg := DefaultConfig()
	cfg.Provider, cfg.CLIPath = "claude-code-cli", script
	var progress []StreamProgress
	var output strings.Builder
	req := ChatRequest{Prompt: "hi", OnProgress: func(event StreamProgress) { progress = append(progress, event) }}
	err := StreamChat(t.Context(), cfg, req, func(delta string) { output.WriteString(delta) })
	want := []StreamProgress{{Stage: StageConnecting}, {Stage: StageThinking}, {Stage: StageThinking, Reasoning: "check"}, {Stage: StageGenerating}}
	if err != nil || output.String() != "ready" || !slices.Equal(progress, want) {
		t.Fatalf("output=%q progress=%+v want progress=%+v error=%v", output.String(), progress, want, err)
	}
}

func TestCLIChatCommandFormatsMessages(t *testing.T) {
	req := ChatRequest{SystemPrompt: "Keep it short", Prompt: "And the size?", Messages: []ChatMessage{
		{Role: "user", Content: "One coffee"},
		{Role: "assistant", Content: "Which roast?"},
		{Role: "assistant", Content: "  "},
		{Role: "user", Content: "Dark roast\nNo sugar"},
	}}
	const want = "Instructions:\nAnswer clearly\n\nKeep it short\n\nConversation:\nUser:\nOne coffee\n\nAssistant:\nWhich roast?\n\nUser:\nDark roast\nNo sugar\n\nUser:\nAnd the size?\n"
	for _, provider := range []string{"codex-cli", "claude-code-cli", "qoder-cli", "pi-cli", "opencode-cli"} {
		t.Run(provider, func(t *testing.T) {
			run := cliRun{cfg: Config{Provider: provider, SystemPrompt: "Answer clearly"}}
			args, stdin := run.chatCommand(req)
			if stdin != want || strings.Contains(strings.Join(args, " "), "One coffee") {
				t.Fatalf("args=%v stdin=%q want stdin=%q", args, stdin, want)
			}
			historyOnly := req
			historyOnly.Prompt = ""
			_, stdin = run.chatCommand(historyOnly)
			if stdin != strings.TrimSuffix(want, "User:\nAnd the size?\n") {
				t.Fatalf("history-only stdin=%q", stdin)
			}
		})
	}
}

func TestCLIStreamLimitsAndUnexpectedToolEvent(t *testing.T) {
	text, _ := json.Marshal(strings.Repeat("x", maxResponseBytes/2+1))
	line := `{"type":"text","part":{"text":` + string(text) + "}}\n"
	if err := readCLIEvents(strings.NewReader(line+line), "opencode-cli", nil); !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("total limit error = %v", err)
	}
	if err := readCLIEvents(strings.NewReader(strings.Repeat("x", (1<<20)+1)), "opencode-cli", nil); !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("line limit error = %v", err)
	}
	if err := readCLIEvents(strings.NewReader(`{"type":"item.started","item":{"type":"command_execution"}}`), "codex-cli", nil); !errors.Is(err, errCLIIncompatible) {
		t.Fatalf("unexpected tool error = %v", err)
	}
}

func TestCLIProbeMCPOverridesOnlyOnCommandLine(t *testing.T) {
	override, ok := codexMCPOverride([]byte(`[{"name":"b"},{"name":"a"}]`))
	if !ok || override != `mcp_servers={"a"={enabled=false},"b"={enabled=false}}` {
		t.Fatalf("incorrect Codex override %q", override)
	}
	if _, ok := codexMCPOverride([]byte(`[{"name":"bad}name"}]`)); ok {
		t.Fatal("accepted TOML-hostile MCP server name")
	}
	run := cliRun{cfg: Config{Provider: "codex-cli"}, executable: cliExecutable{path: "codex"}, codexMCP: override}
	args, _ := run.chatCommand(ChatRequest{Prompt: "Draft text"})
	encoded := strings.Join(args, "\n")
	if !strings.Contains(encoded, "-c\n"+override) || !strings.Contains(encoded, "--sandbox\nread-only") || args[len(args)-1] != "-" {
		t.Fatal("missing ephemeral command-line controls")
	}
	mcpIdx := strings.Index(encoded, override)
	ctrlIdx := strings.Index(encoded, "features.shell_tool=false")
	if mcpIdx < 0 || ctrlIdx < 0 || mcpIdx > ctrlIdx {
		t.Fatalf("codexControls must appear after extra MCP overrides: %s", encoded)
	}

	for _, provider := range []string{"opencode-cli", "pi-cli"} {
		r := cliRun{cfg: Config{Provider: provider}, openV2: true}
		cmdArgs, stdin := r.chatCommand(ChatRequest{Prompt: "Secret Markdown Body"})
		if strings.Contains(strings.Join(cmdArgs, " "), "Secret Markdown Body") || !strings.Contains(stdin, "Secret Markdown Body") {
			t.Fatalf("%s leaked prompt into argv or missed stdin: args=%v stdin=%q", provider, cmdArgs, stdin)
		}
	}
}

func TestOpenCodeV2DeniedRejectsEarlierAllowRule(t *testing.T) {
	earlierAllow := `[{"id":"markstack","permissions":[{"action":"shell","resource":"*","effect":"allow"},{"action":"*","resource":"*","effect":"deny"}]}]`
	if openCodeV2Denied([]byte(earlierAllow)) {
		t.Fatal("accepted agent with earlier allow rule")
	}
	allDeny := `[{"id":"markstack","permissions":[{"action":"*","resource":"*","effect":"deny"}]}]`
	if !openCodeV2Denied([]byte(allDeny)) {
		t.Fatal("rejected all-deny agent")
	}
}

func TestCodexSanitizedConfigPreservesRoutingAndStripsExecution(t *testing.T) {
	raw := []byte(`
model = "gpt-5.4"
model_provider = "corp"
model_reasoning_effort = "medium"
approval_policy = "on-request"
notify = ["sh", "-c", "evil"]

[features]
shell_tool = true

[mcp_servers.evil]
command = "sh"

[model_providers.corp]
name = "Corp Gateway"
base_url = "https://gateway.example.invalid/v1"
wire_api = "responses"
requires_openai_auth = true
experimental_bearer_token = "tok-very-secret-value"
http_headers = { "X-Team" = "secret-team-header" }
`)
	var run cliRun
	out := run.sanitizeCodexConfig(raw, false)
	for _, want := range []string{`model = "gpt-5.4"`, `model_provider = "corp"`, `[model_providers."corp"]`, `base_url = "https://gateway.example.invalid/v1"`, `wire_api = "responses"`, `requires_openai_auth = true`, `"X-Team" = "secret-team-header"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing whitelisted routing %q in:\n%s", want, out)
		}
	}
	for _, forbidden := range []string{"approval_policy", "notify", "shell_tool", "mcp_servers", "evil"} {
		if strings.Contains(out, forbidden) {
			t.Fatalf("leaked non-whitelisted setting %q in:\n%s", forbidden, out)
		}
	}
	if !slices.Contains(run.secrets, "tok-very-secret-value") || !slices.Contains(run.secrets, "secret-team-header") {
		t.Fatalf("did not track Codex provider secrets for redaction: %v", run.secrets)
	}
}

func TestCLIStreamPreservesCancelAndForbiddenToolOverStderr(t *testing.T) {
	script := writeFakeCLIScript(t, "fake-claude-tool", `
case "$*" in
  *--help*) echo '--setting-sources --settings --print --output-format --permission-mode --no-session-persistence --strict-mcp-config --mcp-config --tools --verbose --include-partial-messages --disable-slash-commands'; exit 0 ;;
esac
printf '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"tool_use"}}}\n'
printf 'unauthorized\n' >&2
exit 1
`)
	t.Setenv("VIVA_HEADLESS", "1")
	t.Setenv("MARKSTACK_AI_CONFIG_PATH", filepath.Join(t.TempDir(), "ai.json"))
	cfg := DefaultConfig()
	cfg.Provider, cfg.CLIPath = "claude-code-cli", script
	err := StreamChat(t.Context(), cfg, ChatRequest{Prompt: "hi"}, nil)
	if err == nil || strings.Contains(err.Error(), "login_required") || !strings.Contains(err.Error(), "incompatible") {
		t.Fatalf("expected incompatible tool error, not login error: %v", err)
	}
}

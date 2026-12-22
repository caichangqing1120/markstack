package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/internal/aiclient"
	"markstack/internal/editproposal"
	mdcommand "markstack/internal/markdownedit/command"
)

func pumpAIUntil(t *testing.T, driver *app.Driver, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ready() && time.Now().Before(deadline) {
		pumpProposal(t, driver)
		time.Sleep(time.Millisecond)
	}
	if !ready() {
		t.Fatal("timed out waiting for the AI/MCP UI")
	}
}

func TestAIVirtualSlashAndDisabledPalette(t *testing.T) {
	state, driver, _, _ := renderedSourceCollisionFixture(t, "", false, 1200)
	t.Cleanup(state.shutdownBackground)
	state.ai.config = aiclient.DefaultConfig()
	if err := driver.Type("/"); err != nil {
		t.Fatal(err)
	}
	disabledCommands := state.paletteCtrl().commands()
	basePalette := len(disabledCommands)
	if len(state.slashMatches()) != mdcommand.SlashCount || basePalette == 0 {
		t.Fatalf("disabled AI/MCP changed command lists: slash=%d matches=%d palette=%d", mdcommand.SlashCount, len(state.slashMatches()), basePalette)
	}
	for _, cmd := range disabledCommands {
		if strings.Contains(cmd.zh, "AI ") || strings.HasPrefix(cmd.en, "AI:") || strings.Contains(cmd.zh, "知识图谱") || strings.Contains(cmd.zh, "MCP") {
			t.Fatalf("disabled AI/Labs command leaked into palette: %+v", cmd)
		}
	}
	for _, label := range []string{"New Document", "Save", "Open Settings"} {
		found := false
		for _, cmd := range disabledCommands {
			if cmd.en == label {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("disabled AI removed core command %q", label)
		}
	}
	state.ai.config.Provider = "openai"
	if err := driver.Type("ai"); err != nil {
		t.Fatal(err)
	}
	if got := state.slashMatches(); len(got) == 0 || got[len(got)-1] != slashCommandAI || got[state.slash.selected] != slashCommandAI {
		t.Fatalf("virtual slash match: %v", got)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if state.aiCtrl().visibleAIBar() == nil || state.session.Current().Text() != "" || len(aiTemplates) != 6 || len(state.paletteCtrl().commands()) != basePalette+6 {
		t.Fatalf("AI slash bar or commands are missing: palette=%d want=%d", len(state.paletteCtrl().commands()), basePalette+6)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil || state.aiCtrl().visibleAIBar() != nil {
		t.Fatalf("Escape did not close AI bar: %v", err)
	}
}

func TestAISelectionFlowsThroughProposal(t *testing.T) {
	const testKey = "fake-test-key"
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if body, _ := io.ReadAll(request.Body); !strings.Contains(string(body), "old") || request.Header.Get("Authorization") != "Bearer "+testKey {
			t.Error("expected selected text and authentication")
		}
		io.WriteString(writer, "data: {\"choices\":[{\"delta\":{\"content\":\"new\"}}]}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)
	state.ai.config = aiclient.Config{Provider: "openai", BaseURL: server.URL, Model: "mock", APIKey: testKey}
	if err := driver.Type("old"); err != nil {
		t.Fatal(err)
	}
	document := state.session.Current()
	document.Editor.SetSelection(text.Range{Start: 0, End: 3})
	state.aiCtrl().runAISelectionAction(sourceID, 0)
	pumpAIUntil(t, driver, func() bool {
		proposal, _ := state.aiCtrl().currentProposal()
		return proposal.Status == editproposal.StatusPending && proposal.ProposedText == "new"
	})
	proposal, review := state.aiCtrl().currentProposal()
	if document.Text() != "old" || state.ai.replay[proposal.ID].Instruction == "" {
		t.Fatal("stream changed source or did not retain replay parameters")
	}
	pumpProposal(t, driver)
	clickID(t, driver, review.buttonID(proposalReplace))
	if document.Text() != "new" || len(state.ai.replay) != 0 {
		t.Fatal("proposal did not apply or replay was retained")
	}
}

func TestAIEscapeOrdersBarPickerReviewAndMenu(t *testing.T) {
	state, driver := testDriver(t)
	defer state.shutdownBackground()
	state.preferences.Labs.MCPServer = true
	state.ai.config.Provider = "openai"
	state.ai.config.MCPServers = []aiclient.MCPServerConfig{{ID: "external", Enabled: true}}
	proposal := testEditProposal(t, state, "escape", 0, 0, "test")
	_, review := state.aiCtrl().currentProposal()
	target, _, err := state.aiCtrl().prepareAITarget()
	if err != nil {
		t.Fatal(err)
	}
	state.aiCtrl().openAIBar(target, sourceID)
	state.mcpCoord().openReferencePicker(state.ai.bar)
	pumpProposal(t, driver)
	focus := review.buttonID(proposalReject)
	press := func() { state.onKey(gfx.KeyEvent{Key: gfx.KeyEscape, Target: focus}) }
	press()
	if state.mcp.picker != nil || state.ai.bar == nil || state.aiCtrl().proposalStatus(proposal.ID) != editproposal.StatusPending {
		t.Fatal("first Escape must only close the topmost resource picker")
	}
	press()
	if state.ai.bar != nil || state.aiCtrl().proposalStatus(proposal.ID) != editproposal.StatusPending {
		t.Fatal("second Escape must only close the AI bar")
	}
	state.renderedContext.open = true
	press()
	if state.aiCtrl().proposalStatus(proposal.ID) != editproposal.StatusRejected || !state.renderedContext.open {
		t.Fatal("third Escape must dismiss only the focused review")
	}
	press()
	if state.renderedContext.open {
		t.Fatal("fourth Escape must dismiss the context menu")
	}
}

func TestAIStreamStopRegenerateAndUndoCRLFBOM(t *testing.T) {
	for _, provider := range []string{"openai", "anthropic", "ollama"} {
		t.Run(provider, func(t *testing.T) {
			var requests atomic.Int32
			closed := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				if requests.Add(1) == 1 {
					writeAIFixture(writer, provider, "片段", false)
					writer.(http.Flusher).Flush()
					<-request.Context().Done()
					close(closed)
					return
				}
				writeAIFixture(writer, provider, "新🙂\n下一行", true)
			}))
			defer server.Close()
			state, driver := testDriver(t)
			defer state.shutdownBackground()
			const original = "甲🙂\r\n旧值\r\n尾\r\n"
			path := filepath.Join(t.TempDir(), "note.md")
			if err := os.WriteFile(path, []byte("\ufeff"+original), 0600); err != nil || !state.openFile(path) {
				t.Fatalf("open fixture: %v, %s", err, state.message)
			}
			state.ai.config = aiclient.Config{Provider: provider, BaseURL: server.URL, Model: "mock", APIKey: "fake-ai-credential"}
			doc := state.session.Current()
			selection := text.Range{Start: 4, End: 6}
			doc.Editor.SetSelection(selection)
			state.aiCtrl().runAISelectionAction(sourceID, 0)
			pumpAIUntil(t, driver, func() bool {
				proposal, _ := state.aiCtrl().currentProposal()
				return proposal.Status == editproposal.StatusStreaming && proposal.ProposedText == "片段" && hasText(driver, "片段")
			})
			initial, review := state.aiCtrl().currentProposal()
			clickID(t, driver, review.buttonID(proposalStop))
			partial, _ := state.aiCtrl().currentProposal()
			if partial.Status != editproposal.StatusPending || partial.ProposedText != "片段" || doc.Text() != original {
				t.Fatalf("stop = %s, %q", partial.Status, partial.ProposedText)
			}
			select {
			case <-closed:
			case <-time.After(time.Second):
				t.Fatal("stop did not cancel the request")
			}
			if strings.Contains(fmt.Sprint(state.ai.replay), state.ai.config.APIKey) {
				t.Fatal("replay contained credentials")
			}
			clickID(t, driver, review.buttonID(proposalRegenerate))
			pumpAIUntil(t, driver, func() bool {
				current, _ := state.aiCtrl().currentProposal()
				return current.ID != initial.ID && current.Status == editproposal.StatusPending
			})
			_, review = state.aiCtrl().currentProposal()
			want := "甲🙂\r\n新🙂\r\n下一行\r\n尾\r\n"
			action := proposalReplace
			if provider == "ollama" {
				action, want = proposalInsert, "甲🙂\r\n旧值\r\n新🙂\r\n下一行\r\n尾\r\n"
			}
			clickID(t, driver, review.buttonID(action))
			if doc.Text() != want || requests.Load() != 2 || len(state.ai.replay) != 0 {
				t.Fatalf("applied = %q, requests = %d", doc.Text(), requests.Load())
			}
			if err := state.session.Save(state.session.Active, ""); err != nil {
				t.Fatal(err)
			}
			if saved, err := os.ReadFile(path); err != nil || string(saved) != "\ufeff"+want {
				t.Fatalf("saved = %q, %v", saved, err)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || doc.Text() != original || doc.Editor.Selection() != selection {
				t.Fatalf("undo = %q, %+v, %v", doc.Text(), doc.Editor.Selection(), err)
			}
		})
	}
}

func writeAIFixture(writer io.Writer, provider, value string, done bool) {
	encoded, _ := json.Marshal(value)
	switch provider {
	case "anthropic":
		fmt.Fprintf(writer, "data: {\"type\":\"content_block_delta\",\"delta\":{\"text\":%s}}\n\n", encoded)
		if done {
			io.WriteString(writer, "data: {\"type\":\"message_stop\"}\n\n")
		}
	case "ollama":
		fmt.Fprintf(writer, "{\"message\":{\"content\":%s},\"done\":%t}\n", encoded, done)
	default:
		fmt.Fprintf(writer, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", encoded)
		if done {
			io.WriteString(writer, "data: [DONE]\n\n")
		}
	}
}

func runPaletteFixture(t *testing.T, state *model, driver *app.Driver, label string) {
	t.Helper()
	state.paletteCtrl().open(false, sourceID)
	for index, entry := range state.palette.entries {
		if entry.en == label {
			state.palette.results = []int{index}
			state.paletteCtrl().finish(0)
			pumpProposal(t, driver)
			return
		}
	}
	t.Fatalf("palette entry %q is unavailable", label)
}

func TestAIDocumentCommandsAndDisabledMenus(t *testing.T) {
	state, driver, _, _ := renderedSourceCollisionFixture(t, "Alpha beta", false, 1200)
	defer state.shutdownBackground()
	document := state.session.Current()
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(0, 5); err != nil {
		t.Fatal(err)
	}
	pumpProposal(t, driver)
	menuIDs := func(scope func(gfx.ID) (int, bool)) []int {
		var ids []int
		for _, hit := range driver.Snapshot().Hits {
			if index, ok := scope(hit.ID); ok {
				ids = append(ids, index)
			}
		}
		return ids
	}
	selectionIDs := func(id gfx.ID) (int, bool) { return id.In(selectionFormatButtons) }
	wantSelection := []int{0, 1, 2, 3, 4, 5, 6, 7}
	if ids := menuIDs(selectionIDs); !slices.Equal(ids, wantSelection) {
		t.Fatalf("disabled selection actions = %v", ids)
	}
	if !state.rich.active {
		t.Fatal("expected focused rendered input")
	}
	openRenderedContextForTest(t, state, driver, richInputID)
	contextIDs := func(id gfx.ID) (int, bool) { return id.In(renderedContextItems) }
	disabledIDs := menuIDs(contextIDs)
	if len(disabledIDs) == 0 || slices.Contains(disabledIDs, renderedContextAI) {
		t.Fatalf("disabled context items = %v", disabledIDs)
	}
	state.ai.config.Provider = "openai"
	state.invalidator.Invalidate()
	pumpProposal(t, driver)
	if ids := menuIDs(contextIDs); !slices.Equal(ids, append(slices.Clone(disabledIDs), renderedContextAI)) {
		start, end, selected := state.aiCtrl().aiSelectionRange(state.renderedContext.target)
		t.Fatalf("enabled context items = %v, disabled = %v, range = %d:%d (%t), rich source=%q, block=%q, owner=%q", ids, disabledIDs, start, end, selected, state.rich.source, state.rich.block.Visible, state.rich.input.CommittedString())
	}
	state.closeRenderedContextMenu()
	state.invalidator.Invalidate()
	pumpProposal(t, driver)
	if ids := menuIDs(selectionIDs); !slices.Equal(ids, append(wantSelection, len(selectionFormatOptions))) {
		t.Fatalf("enabled selection actions = %v", ids)
	}
	clickID(t, driver, selectionFormatButtons.At(len(selectionFormatOptions)))
	customAction := slices.IndexFunc(aiSelectionActions[:], func(action aiAction) bool { return action.en == "Custom instruction" })
	if customAction < 0 {
		t.Fatal("custom instruction action is unavailable")
	}
	clickID(t, driver, aiSelectionActionIDs.At(customAction))
	bar := state.aiCtrl().visibleAIBar()
	if bar == nil {
		t.Fatal("selection custom action did not open the instruction bar")
	}
	if bar.target.documentID != document.ID || bar.target.start != 0 || bar.target.end != len("Alpha") {
		t.Fatal("custom instruction bar lost the selected source range")
	}
	state.aiCtrl().closeAIBar()
	document.Replace("Alpha beta\r\n\r\nSecond line")
	pumpProposal(t, driver)
	prompts := make(chan string, len(aiDocumentActions))
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		prompts <- string(body)
		writeAIFixture(writer, "openai", "suggestion", true)
	}))
	defer server.Close()
	state.ai.config.BaseURL, state.ai.config.Model = server.URL, "mock"
	for index, action := range aiDocumentActions {
		runPaletteFixture(t, state, driver, action.en)
		pumpAIUntil(t, driver, func() bool {
			proposal, _ := state.aiCtrl().currentProposal()
			return proposal.Status == editproposal.StatusPending
		})
		proposal, review := state.aiCtrl().currentProposal()
		if prompt := <-prompts; !strings.Contains(prompt, action.instruction) || !strings.Contains(prompt, "Second line") {
			t.Fatalf("document action did not send the whole document: %s", action.en)
		}
		if index == 2 && proposal.OriginalText != document.Text() || index != 2 && (proposal.Mode != editproposal.ModeInsertAfter || proposal.End != len(document.Text())) {
			t.Fatalf("document action target: %+v", proposal)
		}
		clickID(t, driver, review.buttonID(proposalReject))
	}
}

type fixtureMCPRequest struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params struct {
		URI string `json:"uri"`
	} `json:"params"`
}

func externalFixtureResult(rpc fixtureMCPRequest, server string) any {
	switch rpc.Method {
	case "initialize":
		return map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"resources": struct{}{}}}
	case "resources/list":
		var resources []map[string]string
		for _, suffix := range []string{"one", "two"} {
			name := server + "-" + suffix
			resources = append(resources, map[string]string{"uri": "memo://" + name, "name": name})
		}
		return map[string]any{"resources": resources}
	case "resources/read":
		return map[string]any{"contents": []map[string]string{{"uri": rpc.Params.URI, "mimeType": "text/plain", "text": "Reference " + rpc.Params.URI}}}
	default:
		return nil
	}
}

func TestMCPExternalStdioFixtureProcess(t *testing.T) {
	args := os.Args
	if len(args) < 2 || args[len(args)-2] != "--" {
		return
	}
	cwd, err := os.Getwd()
	if err != nil || os.WriteFile(args[len(args)-1], []byte(cwd), 0600) != nil {
		os.Exit(2)
	}
	reader := bufio.NewScanner(os.Stdin)
	for reader.Scan() {
		var rpc fixtureMCPRequest
		if json.Unmarshal(reader.Bytes(), &rpc) != nil {
			os.Exit(3)
		}
		if result := externalFixtureResult(rpc, "stdio"); result != nil {
			json.NewEncoder(os.Stdout).Encode(map[string]any{"jsonrpc": "2.0", "id": rpc.ID, "result": result})
		} else if rpc.Method != "notifications/initialized" {
			os.Exit(4)
		}
	}
	os.Exit(0)
}

func TestAIMCPReferencesInsertionSettingsAndShutdown(t *testing.T) {
	const bearer = "fake-external-token"
	var reads atomic.Int32
	mcp := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var rpc fixtureMCPRequest
		if json.NewDecoder(request.Body).Decode(&rpc) != nil || request.Header.Get("Authorization") != "Bearer "+bearer {
			t.Error("invalid MCP request")
		}
		if rpc.Method == "notifications/initialized" {
			writer.WriteHeader(http.StatusAccepted)
			return
		}
		if rpc.Method == "resources/read" {
			reads.Add(1)
		}
		result := externalFixtureResult(rpc, "http")
		if result == nil {
			t.Errorf("unexpected external MCP method %q", rpc.Method)
		}
		json.NewEncoder(writer).Encode(map[string]any{"jsonrpc": "2.0", "id": rpc.ID, "result": result})
	}))
	defer mcp.Close()
	prompts := make(chan string, 4)
	streamClosed := make(chan struct{})
	ai := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		prompts <- string(body)
		if strings.Contains(string(body), "wait for shutdown") {
			writeAIFixture(writer, "openai", "in flight", false)
			writer.(http.Flusher).Flush()
			<-request.Context().Done()
			close(streamClosed)
			return
		}
		writeAIFixture(writer, "openai", "generated", true)
	}))
	defer ai.Close()
	state, driver := testDriver(t)
	defer state.shutdownBackground()
	state.preferences.Labs.MCPServer = true
	command, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "child-cwd")
	state.ai.config = aiclient.Config{Provider: "openai", BaseURL: ai.URL, Model: "mock", MCPServers: []aiclient.MCPServerConfig{
		{ID: "http", Name: "HTTP fixture", Transport: "http", URL: mcp.URL, BearerToken: bearer, Enabled: true},
		{ID: "stdio", Name: "Stdio fixture", Transport: "stdio", Command: command, Args: []string{"-test.run=^TestMCPExternalStdioFixtureProcess$", "--", marker}, Enabled: true},
	}}
	state.mcpCoord().syncResources()
	dir := filepath.Join(t.TempDir(), "private")
	runtimePath := filepath.Join(dir, "mcp-runtime.json")
	if err := state.mcpCoord().startServerForTest(0, runtimePath); err != nil {
		t.Fatal(err)
	}
	state.openSettingsSection(settingsAI)
	state.aiCtrl().testAIProvider()
	pumpAIUntil(t, driver, func() bool {
		return strings.Contains(state.ai.form.feedback, "连接成功") || strings.Contains(state.ai.form.feedback, "Connection successful")
	})
	<-prompts
	state.aiCtrl().testExternalMCPSource(0)
	pumpAIUntil(t, driver, func() bool { return strings.Contains(state.ai.form.feedback, "2") })
	state.dismissSettings()
	doc := state.session.Current()
	target, _, err := state.aiCtrl().prepareAITarget()
	if err != nil {
		t.Fatal(err)
	}
	state.aiCtrl().openAIBar(target, sourceID)
	pumpProposal(t, driver)
	if err := driver.Type("@"); err != nil {
		t.Fatal(err)
	}
	if state.mcp.picker == nil {
		t.Fatalf("@ did not open picker: focus=%v wanted=%v source=%q input=%q", driver.Snapshot().Focused, aiInputID, doc.Text(), state.ai.bar.editor.CommittedString())
	}
	pumpAIUntil(t, driver, func() bool {
		return state.mcp.picker != nil && !state.mcp.picker.loading && len(state.mcp.picker.items) == 4
	})
	clickID(t, driver, mcpResourceRows.At(0))
	clickID(t, driver, mcpResourceRows.At(1))
	clickID(t, driver, mcpResourceRows.At(2))
	clickID(t, driver, mcpResourceRows.At(3))
	if len(state.ai.bar.resources) != 3 {
		t.Fatalf("reference chips: %+v", state.ai.bar.resources)
	}
	clickID(t, driver, mcpResourceDoneID)
	clickID(t, driver, aiReferenceChipIDs.At(1))
	clickID(t, driver, aiReferencesID)
	pumpAIUntil(t, driver, func() bool { return state.mcp.picker != nil && !state.mcp.picker.loading })
	clickID(t, driver, mcpResourceRows.At(1))
	clickID(t, driver, mcpResourceDoneID)
	clickID(t, driver, aiTemplateIDs.At(0))
	clickID(t, driver, aiSendID)
	pumpAIUntil(t, driver, func() bool {
		proposal, _ := state.aiCtrl().currentProposal()
		return proposal.Status == editproposal.StatusPending
	})
	var sent struct {
		Messages []struct{ Role, Content string }
	}
	if err := json.Unmarshal([]byte(<-prompts), &sent); err != nil {
		t.Fatal(err)
	}
	var prompt string
	for _, message := range sent.Messages {
		if message.Role == "user" {
			prompt = message.Content
		}
	}
	markers := regexp.MustCompile(`<<<MS_REF_[0-9a-f]{32}>>>>`).FindAllString(prompt, -1)
	if len(markers) != 6 || !slices.Equal(markers, slices.Repeat(markers[:1], 6)) || strings.Contains(prompt, bearer) || strings.Contains(prompt, "stdio-two") || !strings.Contains(prompt, "stdio-one") || reads.Load() != 2 {
		t.Fatalf("reference prompt bounds or separation failed, reads=%d, markers=%d", reads.Load(), len(markers))
	}
	_, review := state.aiCtrl().currentProposal()
	clickID(t, driver, review.buttonID(proposalReject))
	runPaletteFixture(t, state, driver, "MCP: Insert external resource…")
	pumpAIUntil(t, driver, func() bool { return state.mcp.picker != nil && !state.mcp.picker.loading })
	clickID(t, driver, mcpResourceRows.At(2))
	pumpAIUntil(t, driver, func() bool {
		proposal, _ := state.aiCtrl().currentProposal()
		return proposal.Source == editproposal.SourceMCPResource
	})
	proposal, review := state.aiCtrl().currentProposal()
	if doc.Text() != "" || proposal.Mode != editproposal.ModeInsertAfter || proposal.Status != editproposal.StatusPending {
		t.Fatal("external resource bypassed insertion review")
	}
	clickID(t, driver, review.buttonID(proposalInsert))
	if doc.Text() != "Reference memo://stdio-one" {
		t.Fatalf("external insertion: %q", doc.Text())
	}
	target, _, err = state.aiCtrl().prepareAITarget()
	if err != nil || !state.aiCtrl().runAI(aiRunParams{Target: target, Instruction: "wait for shutdown"}) {
		t.Fatalf("could not start final stream: %v", err)
	}
	pumpAIUntil(t, driver, func() bool {
		proposal, _ := state.aiCtrl().currentProposal()
		return proposal.ProposedText == "in flight"
	})
	childDir, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	localURL := state.mcp.runtime.Server.URL()
	state.shutdownBackground()
	for _, path := range []string{runtimePath, filepath.Join(dir, "mcp-server.lock"), string(childDir)} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("shutdown left %s: %v", filepath.Base(path), err)
		}
	}
	if state.mcp.runtime.Server != nil || len(state.ai.replay) != 0 || !strings.HasPrefix(localURL, "http://127.0.0.1:") {
		t.Fatal("shutdown did not release local server or replay state")
	}
	select {
	case <-streamClosed:
	case <-time.After(time.Second):
		t.Fatal("stream survived shutdown")
	}
}

func TestMCPInsertPickerCloseWithOpenAIBarDoesNotPanic(t *testing.T) {
	state, driver := testDriver(t)
	defer state.shutdownBackground()
	state.preferences.Labs.MCPServer = true
	state.ai.config.Provider = "openai"
	state.ai.config.MCPServers = []aiclient.MCPServerConfig{{ID: "external", Name: "Ext", Transport: "http", URL: "http://127.0.0.1:1/mcp", Enabled: true}}
	target, _, err := state.aiCtrl().prepareAITarget()
	if err != nil {
		t.Fatal(err)
	}
	state.aiCtrl().openAIBar(target, sourceID)
	if state.focusRequest != aiInputID {
		t.Fatalf("expected aiInputID focus request, got %v", state.focusRequest)
	}
	state.mcpCoord().openInsertPicker()
	pumpProposal(t, driver)
	if state.mcp.picker == nil || state.mcp.picker.bar != nil {
		t.Fatal("expected standalone insert picker with nil bar")
	}
	// Must not panic even when aiBar is still open and focusRequest was aiInputID.
	state.mcpCoord().closePicker()
	if state.mcp.picker != nil {
		t.Fatal("picker did not close")
	}
}

func TestSlashMenuPrefixMatchesAIOnlyWhenEnabled(t *testing.T) {
	state, driver, _, _ := renderedSourceCollisionFixture(t, "Alpha", false, 1200)
	defer state.shutdownBackground()
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(0, 5); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("/"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("a"); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(state.slashMatches(), slashCommandAI) {
		t.Fatal("disabled AI must not appear in slash matches")
	}
	state.ai.config.Provider = "openai"
	if !slices.Contains(state.slashMatches(), slashCommandAI) {
		t.Fatal("enabled AI should match /a prefix")
	}
}

package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"markstack/internal/aiclient"
	"markstack/internal/editproposal"
	"markstack/internal/mcpserver"
	"markstack/internal/workspace"
)

func TestMCPReadAndProposeWorkspaceEditAcrossInactiveNotes(t *testing.T) {
	state, driver, root := mcpFixture(t)
	state.ai.config.ServerAllowWrite = true

	bgFile := filepath.Join(root, "spec-v2.md")
	if err := os.WriteFile(bgFile, []byte("# Spec v2\n\nDraft paragraph.\n"), 0644); err != nil {
		t.Fatal(err)
	}
	state.refresh()

	readResp := mcpCall(t, state, "tools/call", map[string]any{
		"name":      "read_workspace_file",
		"arguments": map[string]any{"path": "spec-v2.md"},
	})
	if readResp.Error != nil {
		t.Fatalf("read_workspace_file error: %+v", readResp.Error)
	}
	toolRes := readResp.Result.(mcpserver.ToolResult)
	if toolRes.IsError {
		t.Fatalf("read_workspace_file failed: %s", toolRes.Content[0].Text)
	}
	var readPayload struct {
		Path     string `json:"path"`
		Text     string `json:"text"`
		BaseHash string `json:"baseHash"`
	}
	if err := json.Unmarshal([]byte(toolRes.Content[0].Text), &readPayload); err != nil {
		t.Fatal(err)
	}
	if readPayload.Path != "spec-v2.md" || !strings.Contains(readPayload.Text, "Draft paragraph.") {
		t.Fatalf("unexpected read payload: %+v", readPayload)
	}

	startIdx := strings.Index(readPayload.Text, "Draft paragraph.")
	endIdx := startIdx + len("Draft paragraph.")
	propResp := mcpCall(t, state, "tools/call", map[string]any{
		"name": "propose_workspace_edit",
		"arguments": map[string]any{
			"path":         "spec-v2.md",
			"start":        startIdx,
			"end":          endIdx,
			"baseHash":     readPayload.BaseHash,
			"originalText": "Draft paragraph.",
			"proposedText": "Reviewed production paragraph.",
		},
	})
	propTool := propResp.Result.(mcpserver.ToolResult)
	if propTool.IsError {
		t.Fatalf("propose_workspace_edit failed: %s", propTool.Content[0].Text)
	}
	pumpProposal(t, driver)
	proposal, review := state.aiCtrl().currentProposal()
	if proposal.Status != editproposal.StatusPending {
		t.Fatalf("expected pending proposal on spec-v2.md, got %+v", proposal)
	}
	clickID(t, driver, review.buttonID(proposalReplace))
	if !strings.Contains(state.session.Current().Text(), "Reviewed production paragraph.") {
		t.Fatalf("proposal acceptance did not update spec-v2.md: %q", state.session.Current().Text())
	}
}

func TestWorkspaceTreeWatcherAutoRefreshesAndAIChatCitesVaultNotes(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	if err := driver.Resize(1280, 820); err != nil {
		t.Fatal(err)
	}
	root := workspace.CleanResolvedPath(t.TempDir())
	if err := os.WriteFile(filepath.Join(root, "encryption-guide.md"), []byte("# 端到端加密规范\n\n使用 AES-256-GCM 与 PBKDF2 保护离线密文。\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := state.session.RequestWorkspace(root); err != nil {
		t.Fatal(err)
	}

	state.syncDiskWatch()
	state.persistence.diskWatch.due = time.Now().Add(-time.Millisecond)
	state.drainDiskWatch()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && !state.persistence.diskWatch.treeSeeded {
		_ = driver.Pump()
		state.drainDiskWatch()
		time.Sleep(10 * time.Millisecond)
	}
	if !state.persistence.diskWatch.treeSeeded {
		t.Fatal("workspace tree watcher did not seed baseline")
	}

	extFile := filepath.Join(root, "external-agent-note.md")
	if err := os.WriteFile(extFile, []byte("# Created by External CLI\n"), 0644); err != nil {
		t.Fatal(err)
	}
	state.persistence.diskWatch.due = time.Now().Add(-time.Millisecond)
	state.drainDiskWatch()
	deadline = time.Now().Add(2 * time.Second)
	foundExt := false
	for time.Now().Before(deadline) {
		_ = driver.Pump()
		state.drainDiskWatch()
		for _, n := range state.session.Nodes {
			if n.Name == "external-agent-note.md" {
				foundExt = true
				break
			}
		}
		if foundExt {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !foundExt {
		t.Fatal("workspace tree watcher did not auto-discover external-agent-note.md")
	}

	var receivedBody string
	aiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		receivedBody = string(b)
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"根据知识库规范，采用 AES-256-GCM 加密。\n\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer aiSrv.Close()

	state.ai.config = aiclient.Config{Provider: "openai", BaseURL: aiSrv.URL, Model: "mock-gpt", APIKey: "sk-test"}
	state.panes.Outline = true
	state.aiCtrl().selectRightPane("ai")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	prompt := "请问离线密文使用什么 AES-256-GCM 方案？"
	if state.aiCtrl().sendAIChat(prompt) || receivedBody != "" {
		t.Fatal("automatic recall was sent before displaying the reference review")
	}
	pumpAIUntil(t, driver, func() bool {
		return state.aiChat.context != nil && !state.aiChat.context.loading && state.aiChat.context.presented
	})
	if !state.aiCtrl().sendAIChat(prompt) {
		t.Fatal("reviewed reference snapshot was not sent")
	}
	pumpAIUntil(t, driver, func() bool { return state.aiChat.cancel == nil })

	if !strings.Contains(receivedBody, "encryption-guide.md") {
		t.Fatalf("AI request did not include retrieved vault note context; body=%q", receivedBody)
	}
	if len(state.aiChat.messages) < 2 || len(state.aiChat.messages[1].citations) == 0 {
		t.Fatalf("assistant message missing citations: %+v", state.aiChat.messages)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, aiChatCitationIDs.At(1*8+0))
	if state.session.Current() == nil || !strings.HasSuffix(state.session.Current().Path, "encryption-guide.md") {
		t.Fatalf("clicking citation chip did not open cited note: %+v", state.session.Current())
	}
}

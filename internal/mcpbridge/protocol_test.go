package mcpbridge

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"markstack/internal/mcpserver"
	"markstack/internal/workspace"
)

type protocolHost struct {
	allowWrite  bool
	active      DocumentSnapshot
	workspace   WorkspaceSnapshot
	tree        TreeSnapshot
	file        FileState
	status      string
	found       bool
	err         error
	writeCalls  int
	lastTool    string
	editRequest ProposeEditRequest
	exportReq   ExportRequest
}

func (h *protocolHost) AllowWrite(context.Context) (bool, error) { return h.allowWrite, h.err }

func (h *protocolHost) ActiveDocument(context.Context) (DocumentSnapshot, error) {
	return h.active, h.err
}

func (h *protocolHost) Workspace(context.Context) (WorkspaceSnapshot, error) {
	return h.workspace, h.err
}

func (h *protocolHost) Tree(context.Context) (TreeSnapshot, error) { return h.tree, h.err }

func (h *protocolHost) FileState(context.Context, string) (FileState, error) {
	return h.file, h.err
}

func (h *protocolHost) ProposalStatus(context.Context, string) (string, bool, error) {
	return h.status, h.found, h.err
}

func (h *protocolHost) ProposeEdit(_ context.Context, request ProposeEditRequest) (any, string, error) {
	h.writeCalls++
	h.lastTool = "propose_edit"
	h.editRequest = request
	return Object{"proposalId": "p1", "status": "pending"}, "", h.err
}

func (h *protocolHost) ProposeWorkspaceEdit(context.Context, ProposeWorkspaceEditRequest) (any, string, error) {
	h.writeCalls++
	h.lastTool = "propose_workspace_edit"
	return Object{"proposalId": "p2"}, "", h.err
}

func (h *protocolHost) ProposeWorkspaceChangeset(context.Context, ChangesetRequest) (any, string, error) {
	h.writeCalls++
	h.lastTool = "propose_workspace_changeset"
	return Object{"proposalId": "p3"}, "", h.err
}

func (h *protocolHost) ExportDocument(_ context.Context, request ExportRequest) (any, string, error) {
	h.writeCalls++
	h.lastTool = "export_document"
	h.exportReq = request
	return Object{"requestId": "e1"}, "", h.err
}

func protocolCall(t *testing.T, host Host, method string, params any) (any, *mcpserver.RPCError) {
	t.Helper()
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	return NewBridge(host).Handle(context.Background(), method, raw)
}

func protocolToolText(t *testing.T, host Host, name string, args any) (string, bool) {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	result, rpcErr := protocolCall(t, host, "tools/call", map[string]any{"name": name, "arguments": json.RawMessage(raw)})
	if rpcErr != nil {
		t.Fatalf("%s rpc error: %+v", name, rpcErr)
	}
	tool, ok := result.(mcpserver.ToolResult)
	if !ok || len(tool.Content) != 1 {
		t.Fatalf("%s result = %+v", name, result)
	}
	return tool.Content[0].Text, tool.IsError
}

func TestBridgeProtocolDispatchAndValidation(t *testing.T) {
	host := &protocolHost{
		active: DocumentSnapshot{Exists: true, Title: "Note", Path: "/w/note.md", Committed: "# 标题\n正文", SelectionStart: 1, SelectionEnd: 2, Kind: workspace.MarkdownKind},
	}
	list, rpcErr := protocolCall(t, host, "tools/list", map[string]any{})
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	raw, _ := json.Marshal(list)
	if !strings.Contains(string(raw), "get_active_document") || strings.Contains(string(raw), "propose_edit") {
		t.Fatalf("read-only tools list = %s", raw)
	}
	host.allowWrite = true
	list, _ = protocolCall(t, host, "tools/list", map[string]any{})
	raw, _ = json.Marshal(list)
	if !strings.Contains(string(raw), "propose_edit") {
		t.Fatalf("write tools list = %s", raw)
	}

	text, isError := protocolToolText(t, host, "get_active_document", map[string]any{})
	if isError || !strings.Contains(text, `"title":"Note"`) || !strings.Contains(text, `"selectionStart":1`) {
		t.Fatalf("active document = %q error=%v", text, isError)
	}
	host.active.Composing = true
	if text, isError = protocolToolText(t, host, "get_active_document", map[string]any{}); !isError || text != "document_composing" {
		t.Fatalf("composing active = %q error=%v", text, isError)
	}
	host.active.Composing = false

	resource, rpcErr := protocolCall(t, host, "resources/read", map[string]any{"uri": ActiveURI})
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	resourceRaw, _ := json.Marshal(resource)
	if !strings.Contains(string(resourceRaw), `"mimeType":"text/plain"`) {
		t.Fatalf("active resource = %s", resourceRaw)
	}
	if _, rpcErr = protocolCall(t, host, "resources/read", map[string]any{"uri": "markstack://unknown"}); rpcErr == nil || rpcErr.Code != mcpserver.CodeInvalidParams {
		t.Fatalf("unknown resource error = %+v", rpcErr)
	}

	host.allowWrite = false
	if text, isError = protocolToolText(t, host, "propose_edit", map[string]any{}); !isError || text != "write_disabled" || host.writeCalls != 0 {
		t.Fatalf("write gate = %q error=%v calls=%d", text, isError, host.writeCalls)
	}
	host.allowWrite = true
	if text, isError = protocolToolText(t, host, "propose_edit", map[string]any{"start": 1}); !isError || text != "invalid_arguments" || host.writeCalls != 0 {
		t.Fatalf("invalid args = %q error=%v calls=%d", text, isError, host.writeCalls)
	}
	valid := map[string]any{"start": 0, "end": 1, "baseHash": "h", "originalText": "a", "proposedText": "b"}
	if text, isError = protocolToolText(t, host, "propose_edit", valid); isError || host.lastTool != "propose_edit" || host.editRequest.ProposedText != "b" {
		t.Fatalf("propose_edit = %q error=%v host=%+v", text, isError, host)
	}
	if text, isError = protocolToolText(t, host, "propose_workspace_edit", map[string]any{"path": "../x.md", "start": 0, "end": 1, "baseHash": "h", "originalText": "a", "proposedText": "b"}); !isError || text != "markdown_required" {
		t.Fatalf("workspace edit path = %q error=%v", text, isError)
	}
	if text, isError = protocolToolText(t, host, "propose_workspace_changeset", map[string]any{
		"changes": []map[string]any{{"path": "a.md", "proposedText": "x"}, {"path": "A.md", "proposedText": "y"}},
	}); !isError || text != "duplicate_path" {
		t.Fatalf("changeset duplicate = %q error=%v", text, isError)
	}

	if text, isError = protocolToolText(t, host, "export_document", map[string]any{"format": "html", "relativePath": "out.html", "includeTOC": true}); !isError || text != "pdf_options_require_pdf" {
		t.Fatalf("html pdf options = %q error=%v", text, isError)
	}
	if text, isError = protocolToolText(t, host, "export_document", map[string]any{"format": "pdf", "relativePath": "out.pdf", "preset": "invalid"}); !isError || text != "invalid_pdf_options" {
		t.Fatalf("invalid preset = %q error=%v", text, isError)
	}
	if text, isError = protocolToolText(t, host, "export_document", map[string]any{"format": "pdf", "relativePath": "out.pdf", "includeTOC": false, "preset": "compact"}); isError || host.exportReq.IncludeTOC == nil || *host.exportReq.IncludeTOC || host.exportReq.Preset == nil || *host.exportReq.Preset != "compact" {
		t.Fatalf("export request = %q error=%v request=%+v", text, isError, host.exportReq)
	}

	host.workspace = WorkspaceSnapshot{Root: ""}
	if text, isError = protocolToolText(t, host, "search_workspace", map[string]any{"query": "x"}); !isError || text != "no_workspace" {
		t.Fatalf("no workspace = %q error=%v", text, isError)
	}
	host.workspace = WorkspaceSnapshot{Root: t.TempDir()}
	if text, isError = protocolToolText(t, host, "search_workspace", map[string]any{"query": "x", "maxResults": 0}); !isError || text != "invalid_arguments" {
		t.Fatalf("search validation = %q error=%v", text, isError)
	}
}

func TestBridgeUIUnavailableAndHostFailure(t *testing.T) {
	host := &protocolHost{err: errors.New("ui gone")}
	if _, rpcErr := protocolCall(t, host, "tools/list", map[string]any{}); rpcErr == nil || rpcErr.Code != mcpserver.CodeUIUnavailable {
		t.Fatalf("tools/list error = %+v", rpcErr)
	}
	if _, rpcErr := protocolCall(t, host, "tools/call", map[string]any{"name": "get_active_document"}); rpcErr == nil || rpcErr.Code != mcpserver.CodeUIUnavailable {
		t.Fatalf("read error = %+v", rpcErr)
	}
	host.allowWrite = true
	raw, _ := json.Marshal(map[string]any{"name": "propose_edit", "arguments": map[string]any{"start": 0, "end": 1, "baseHash": "h", "originalText": "a", "proposedText": "b"}})
	if _, rpcErr := protocolCall(t, host, "tools/call", json.RawMessage(raw)); rpcErr == nil || rpcErr.Code != mcpserver.CodeUIUnavailable {
		t.Fatalf("write error = %+v", rpcErr)
	}
}

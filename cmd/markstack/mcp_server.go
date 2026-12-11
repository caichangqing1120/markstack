package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"markstack/internal/aiclient"
	"markstack/internal/editproposal"
	"markstack/internal/markdownmedia"
	"markstack/internal/mcpserver"
	"markstack/internal/richedit"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

const (
	mcpDocumentLimit = 512 << 10
	mcpListLimit     = 1000
	mcpActiveURI     = "markstack://document/active"
	mcpOutlineURI    = "markstack://document/outline"
	mcpTreeURI       = "markstack://workspace/tree"
)

func (c mcpCoordinator) loadAIConfig() {
	state := c.state
	state.ai.config = aiclient.DefaultConfig()
	if !aiclient.Enabled() {
		return
	}
	path, err := aiclient.DefaultPath()
	if err != nil {
		state.ai.loadErr = err
		return
	}
	state.ai.store = &aiclient.Store{Path: path, Secrets: applicationSecretStore()}
	state.ai.config, state.ai.loadErr = state.ai.store.Load()
	c.syncResources()
	syncWorkspaceEmbeddingProvider(state.ai.config)
}

func syncWorkspaceEmbeddingProvider(cfg aiclient.Config) {
	embedEndpoint := strings.TrimSpace(os.Getenv("MARKSTACK_EMBEDDING_ENDPOINT"))
	embedModel := strings.TrimSpace(os.Getenv("MARKSTACK_EMBEDDING_MODEL"))
	provider := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if embedEndpoint == "" {
		base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
		switch provider {
		case "ollama":
			if base == "" {
				base = "http://127.0.0.1:11434"
			}
			embedEndpoint = base + "/api/embed"
			if embedModel == "" {
				embedModel = "nomic-embed-text"
			}
		case "openai":
			if embedModel != "" {
				if base == "" {
					base = "https://api.openai.com/v1"
				}
				embedEndpoint = base + "/embeddings"
			}
		case "gemini":
			if embedModel != "" {
				if base == "" {
					base = "https://generativelanguage.googleapis.com/v1beta"
				}
				embedEndpoint = base
			}
		}
	}
	if embedEndpoint == "" || embedModel == "" {
		workspace.SetEmbeddingProvider(nil)
		return
	}
	ecfg := aiclient.EmbeddingConfig{
		Provider: provider,
		Endpoint: embedEndpoint,
		Model:    embedModel,
		APIKey:   cfg.APIKey,
	}
	workspace.SetEmbeddingProvider(func(ctx context.Context, texts []string) (string, [][]float32, error) {
		vecs, err := aiclient.EmbedTexts(ctx, ecfg, texts)
		return ecfg.Provider + ":" + ecfg.Model, vecs, err
	})
}

func (c mcpCoordinator) startConfiguredServer() {
	state := c.state
	defer state.runtime.enterUI()()
	select {
	case <-state.runtime.uiDone:
		return
	default:
	}
	state.mcp.started = true
	c.applyServer(0, true)
}

func (c mcpCoordinator) applyServer(previousPort int, preferred bool) {
	state := c.state
	state.mcp.serverErr = ""
	if !state.labEnabled(labMCPServer) {
		state.mcp.portNotice = ""
		if state.mcp.server != nil {
			state.mcp.stopMCPServer()
		}
		return
	}
	if previousPort != 0 && previousPort != state.ai.config.ServerPort || !state.ai.config.ServerEnabled {
		state.mcp.portNotice = ""
	}
	if state.mcp.server != nil && (!state.ai.config.ServerEnabled || previousPort != state.ai.config.ServerPort) {
		state.mcp.stopMCPServer()
	}
	if !state.mcp.started || !state.ai.config.ServerEnabled || state.mcp.server != nil || !mcpserver.RuntimeEnabled() {
		return
	}
	path, err := mcpserver.DefaultRuntimePath()
	if err == nil {
		if preferred {
			err = c.startPreferredServer(path)
		} else {
			err = c.startServer(state.ai.config.ServerPort, path)
		}
	}
	if err != nil {
		state.mcp.serverErr = aiclient.RedactError(err)
	}
}

func (c mcpCoordinator) startPreferredServer(path string) error {
	state := c.state
	if state.ai.store == nil || sameMCPConfigPath(state.ai.store.Path, path) {
		return errors.New("MCP runtime path must be separate from the AI configuration")
	}
	preferred := state.ai.config.ServerPort
	server, actual, switched, err := mcpserver.StartPreferred(preferred, path, mcpHandler{state: state})
	if err != nil {
		return err
	}
	state.mcp.server, state.mcp.runtimePath = server, path
	if !switched {
		return nil
	}
	cfg := state.ai.config
	cfg.ServerPort = actual
	if err := state.ai.store.Save(cfg); err != nil {
		state.mcp.stopMCPServer()
		return err
	}
	state.ai.config = cfg
	state.mcp.portNotice = fmt.Sprintf(state.local("端口 %d 已被占用，已自动固定为端口 %d", "Port %d is busy. MarkStack now uses port %d."), preferred, actual)
	if state.ai.form != nil {
		state.ai.form.setField(mcpServerPortID, strconv.Itoa(actual))
	}
	return nil
}

func (c mcpCoordinator) startServer(port int, runtimePath string) error {
	state := c.state
	if state.mcp.server != nil {
		return mcpserver.ErrServerAlreadyRunning
	}
	if state.ai.store != nil && sameMCPConfigPath(state.ai.store.Path, runtimePath) {
		return errors.New("MCP runtime path must be separate from the AI configuration")
	}
	server, err := mcpserver.Start(port, runtimePath, mcpHandler{state: state})
	if err == nil {
		state.mcp.server, state.mcp.runtimePath = server, runtimePath
	}
	return err
}

func (c mcpCoordinator) startServerForTest(port int, runtimePath string) error {
	defer c.state.runtime.enterUI()()
	return c.startServer(port, runtimePath)
}

func sameMCPConfigPath(first, second string) bool {
	firstAbs, firstErr := filepath.Abs(first)
	secondAbs, secondErr := filepath.Abs(second)
	if firstErr == nil && secondErr == nil && strings.EqualFold(firstAbs, secondAbs) {
		return true
	}
	firstInfo, firstErr := os.Stat(first)
	secondInfo, secondErr := os.Stat(second)
	return firstErr == nil && secondErr == nil && os.SameFile(firstInfo, secondInfo)
}

func (state *mcpWorkspaceState) stopMCPServer() {
	if state.server == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := state.server.Shutdown(ctx); err != nil {
		state.serverErr = aiclient.RedactError(err)
	}
	state.server = nil
	state.runtimePath = ""
}

type mcpHandler struct{ state *model }

func (handler mcpHandler) coordinator() mcpCoordinator {
	return mcpCoordinator{state: handler.state}
}

type mcpObject = map[string]any
type mcpArguments = map[string]json.RawMessage

type mcpToolDefinition struct {
	Name        string    `json:"name"`
	Description string    `json:"description"`
	InputSchema mcpObject `json:"inputSchema"`
}

var mcpResources = []mcpserver.Resource{
	{URI: mcpActiveURI, Name: "Active document", MimeType: "text/plain"},
	{URI: mcpOutlineURI, Name: "Document outline", MimeType: "application/json"},
	{URI: mcpTreeURI, Name: "Workspace file tree", MimeType: "application/json"},
}

var mcpTools = []mcpToolDefinition{
	{"get_active_document", "Read the committed document, SHA-256 base hash and UTF-8 byte selection", mcpSchema(nil)},
	{"get_outline", "Read the active document's headings", mcpSchema(nil)},
	{"list_workspace_files", "List up to 1000 entries in the open workspace", mcpSchema(nil)},
	{"read_workspace_file", "Read any UTF-8 Markdown, rich text, or code file in the open workspace by relative path along with its SHA-256 baseHash", mcpSchema(mcpObject{"path": mcpType("string")}, "path")},
	{"search_workspace", "Search the open workspace for literal text or tag:/path:/title: operators (up to 100 hits)", mcpSchema(mcpObject{"query": mcpType("string"), "maxResults": mcpType("integer")}, "query")},
	{"get_backlinks", "Find links to a workspace Markdown file, or to the active file if target is omitted", mcpSchema(mcpObject{"target": mcpType("string")})},
	{"scan_orphan_images", "Find unused workspace images without deleting anything", mcpSchema(nil)},
	{"audit_workspace_health", "Audit workspace for broken standard/wiki links, orphan media assets, frontmatter anomalies, rich HTML (.mh) files, and index cache status", mcpSchema(nil)},
	{"get_proposal_status", "Look up a pending or recently finished edit proposal or workspace changeset", mcpSchema(mcpObject{"proposalId": mcpType("string")}, "proposalId")},
	{"propose_edit", "Queue a replacement of a UTF-8 byte range on the active document for manual review", mcpSchema(mcpObject{
		"start": mcpType("integer"), "end": mcpType("integer"), "baseHash": mcpType("string"),
		"originalText": mcpType("string"), "proposedText": mcpType("string"),
	}, "start", "end", "baseHash", "originalText", "proposedText")},
	{"propose_workspace_edit", "Open or create a workspace Markdown file by relative path and queue a UTF-8 byte-range replacement proposal for manual diff review", mcpSchema(mcpObject{
		"path": mcpType("string"), "start": mcpType("integer"), "end": mcpType("integer"), "baseHash": mcpType("string"),
		"originalText": mcpType("string"), "proposedText": mcpType("string"), "createIfMissing": mcpType("boolean"),
	}, "path", "start", "end", "baseHash", "originalText", "proposedText")},
	{"propose_workspace_changeset", "Queue a multi-file Markdown changeset (up to 20 files) for unified visual diff review with automatic local history backup", mcpChangesetSchema()},
	{"export_document", "Request approval to export the active Markdown document to a new workspace file", mcpExportSchema()},
}

func mcpType(kind string) mcpObject { return mcpObject{"type": kind} }

func mcpSchema(properties mcpObject, required ...string) mcpObject {
	if properties == nil {
		properties = mcpObject{}
	}
	schema := mcpObject{"type": "object", "properties": properties, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func (handler mcpHandler) HandleMCP(ctx context.Context, method string, params json.RawMessage) (any, *mcpserver.RPCError) {
	switch method {
	case "tools/list":
		allowWrite, rpcErr := mcpUI(ctx, handler.coordinator(), func() bool {
			return handler.state.ai.config.ServerAllowWrite
		})
		if rpcErr != nil {
			return nil, rpcErr
		}
		tools := mcpTools[:9]
		if allowWrite {
			tools = mcpTools
		}
		return mcpObject{"tools": tools}, nil
	case "resources/list":
		return mcpObject{"resources": mcpResources}, nil
	case "resources/read":
		var input struct {
			URI string `json:"uri"`
		}
		if mcpserver.DecodeObject(params, &input) != nil || input.URI == "" {
			return nil, mcpserver.NewError(mcpserver.CodeInvalidParams)
		}
		return handler.readResource(ctx, input.URI)
	case "tools/call":
		var input struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if mcpserver.DecodeObject(params, &input) != nil || input.Name == "" {
			return nil, mcpserver.NewError(mcpserver.CodeInvalidParams)
		}
		return handler.callTool(ctx, input.Name, input.Arguments)
	default:
		return nil, mcpserver.NewError(mcpserver.CodeMethodNotFound)
	}
}

func mcpUI[Value any](ctx context.Context, coord mcpCoordinator, read func() Value) (Value, *mcpserver.RPCError) {
	var snapshot Value
	if err := coord.state.dispatchUI(ctx, func() { snapshot = read() }); err != nil {
		var zero Value
		return zero, mcpserver.NewError(mcpserver.CodeUIUnavailable)
	}
	return snapshot, nil
}

type mcpSnapshot struct {
	value   any
	failure string
}

func (handler mcpHandler) readResource(ctx context.Context, uri string) (any, *mcpserver.RPCError) {
	var name string
	switch uri {
	case mcpActiveURI:
		name = "get_active_document"
	case mcpOutlineURI:
		name = "get_outline"
	case mcpTreeURI:
		name = "list_workspace_files"
	default:
		return nil, mcpserver.NewError(mcpserver.CodeInvalidParams)
	}
	snapshot, rpcErr := handler.readSnapshot(ctx, name)
	if rpcErr != nil {
		return nil, rpcErr
	}
	if snapshot.failure != "" {
		return nil, &mcpserver.RPCError{Code: mcpserver.CodeInvalidParams, Message: snapshot.failure}
	}
	contents := mcpserver.ResourceContents{URI: uri, MimeType: "application/json"}
	if active, ok := snapshot.value.(mcpActiveDocument); ok {
		contents.MimeType, contents.Text, contents.Truncated = "text/plain", active.Text, active.Truncated
	} else {
		data, err := json.Marshal(snapshot.value)
		if err != nil {
			return nil, mcpserver.NewError(mcpserver.CodeInternalError)
		}
		contents.Text = string(data)
	}
	return mcpObject{"contents": []mcpserver.ResourceContents{contents}}, nil
}

func (handler mcpHandler) callTool(ctx context.Context, name string, raw json.RawMessage) (any, *mcpserver.RPCError) {
	var args mcpArguments
	validArgs := len(raw) == 0 || mcpserver.DecodeObject(raw, &args) == nil
	var snapshot mcpSnapshot
	var rpcErr *mcpserver.RPCError
	coord := handler.coordinator()
	switch name {
	case "propose_edit", "propose_workspace_edit", "propose_workspace_changeset", "export_document":
		snapshot, rpcErr = mcpUI(ctx, coord, func() mcpSnapshot {
			if !coord.state.ai.config.ServerAllowWrite {
				return mcpSnapshot{failure: "write_disabled"}
			}
			if !validArgs {
				return mcpSnapshot{failure: "invalid_arguments"}
			}
			switch name {
			case "propose_edit":
				return coord.proposeEdit(args)
			case "propose_workspace_edit":
				return coord.proposeWorkspaceEdit(args)
			case "propose_workspace_changeset":
				return coord.proposeWorkspaceChangeset(args)
			default:
				return coord.queueExport(args)
			}
		})
	case "get_active_document", "get_outline", "list_workspace_files":
		if !validArgs || len(args) != 0 {
			snapshot.failure = "invalid_arguments"
		} else {
			snapshot, rpcErr = handler.readSnapshot(ctx, name)
		}
	case "read_workspace_file":
		if !validArgs {
			snapshot.failure = "invalid_arguments"
		} else {
			snapshot, rpcErr = handler.readWorkspaceFileTool(ctx, args)
		}
	case "get_proposal_status":
		id, ok := mcpString(args, "proposalId")
		if !validArgs || !ok || id == "" || len(args) != 1 {
			snapshot.failure = "invalid_arguments"
		} else {
			snapshot, rpcErr = mcpUI(ctx, coord, func() mcpSnapshot {
				status := coord.state.aiCtrl().proposalStatus(id)
				if status == editproposal.StatusNotFound {
					if csStatus, csOK := coord.state.panels.changesetStatus(id); csOK {
						return mcpSnapshot{value: mcpObject{"proposalId": id, "status": csStatus}}
					}
					return mcpSnapshot{failure: "not_found"}
				}
				return mcpSnapshot{value: mcpObject{"proposalId": id, "status": status}}
			})
		}
	case "audit_workspace_health":
		if !validArgs {
			snapshot.failure = "invalid_arguments"
		} else {
			snapshot, rpcErr = handler.auditWorkspaceHealthTool(ctx, args)
		}
	case "search_workspace", "get_backlinks", "scan_orphan_images":
		if !validArgs {
			snapshot.failure = "invalid_arguments"
		} else {
			snapshot, rpcErr = handler.queryWorkspace(ctx, name, args)
		}
	default:
		snapshot.failure = "unknown_tool"
	}
	if rpcErr != nil {
		return nil, rpcErr
	}
	if snapshot.failure != "" {
		return mcpserver.TextResult(snapshot.failure, true), nil
	}
	data, err := json.Marshal(snapshot.value)
	if err != nil {
		return nil, mcpserver.NewError(mcpserver.CodeInternalError)
	}
	return mcpserver.TextResult(string(data), false), nil
}

type mcpActiveDocument struct {
	Title          string `json:"title"`
	Path           string `json:"path"`
	Text           string `json:"text"`
	BaseHash       string `json:"baseHash"`
	SelectionStart int    `json:"selectionStart"`
	SelectionEnd   int    `json:"selectionEnd"`
	Truncated      bool   `json:"truncated"`
}

type mcpOutlineSource struct {
	text      string
	kind      workspace.DocumentKind
	truncated bool
}

func (handler mcpHandler) readSnapshot(ctx context.Context, name string) (mcpSnapshot, *mcpserver.RPCError) {
	coord := handler.coordinator()
	state := coord.state
	snapshot, rpcErr := mcpUI(ctx, coord, func() mcpSnapshot {
		if name == "list_workspace_files" {
			return coord.workspaceTree()
		}
		current := state.session.Current()
		if current == nil {
			return mcpSnapshot{failure: "no_active_document"}
		}
		if name == "get_active_document" && coord.documentComposing(current) {
			return mcpSnapshot{failure: "document_composing"}
		}
		committed := current.Editor.CommittedString()
		body, truncated := mcpTextLimit(committed, mcpDocumentLimit)
		if name == "get_outline" {
			return mcpSnapshot{value: mcpOutlineSource{text: body, kind: current.Kind, truncated: truncated}}
		}
		selection := current.Editor.Selection()
		return mcpSnapshot{value: mcpActiveDocument{
			Title: current.Title, Path: current.Path, Text: body, BaseHash: editproposal.ComputeHash(committed),
			SelectionStart: byteOffsetOfRune(committed, selection.Start), SelectionEnd: byteOffsetOfRune(committed, selection.End), Truncated: truncated,
		}}
	})
	if source, ok := snapshot.value.(mcpOutlineSource); ok {
		snapshot.value = mcpOutline(source)
	}
	return snapshot, rpcErr
}

func mcpOutline(source mcpOutlineSource) mcpObject {
	type heading struct {
		Title      string `json:"title"`
		Level      int    `json:"level"`
		ByteOffset int    `json:"byteOffset"`
	}
	headings := []heading{}
	truncated := source.truncated
	add := func(title string, level, offset int) bool {
		if len(headings) >= mcpListLimit {
			truncated = true
			return false
		}
		title, cut := mcpTextLimit(title, 512)
		truncated = truncated || cut
		headings = append(headings, heading{Title: title, Level: level, ByteOffset: offset})
		return true
	}
	switch source.kind {
	case workspace.MarkdownKind:
		for _, entry := range outlineOf(source.text) {
			if !add(entry.Title, entry.Level, entry.start) {
				break
			}
		}
	case workspace.RichHTMLKind:
		for _, block := range richedit.Parse([]byte(source.text)).Blocks {
			if block.Kind == richedit.Heading && !add(strings.TrimSpace(block.Visible), block.Level, block.Start) {
				break
			}
		}
	}
	return mcpObject{"headings": headings, "truncated": truncated}
}

func (c mcpCoordinator) workspaceTree() mcpSnapshot {
	state := c.state
	root := state.session.Root
	if root == "" {
		return mcpSnapshot{failure: "no_workspace"}
	}
	type treeEntry struct {
		Path      string `json:"path"`
		Name      string `json:"name"`
		Depth     int    `json:"depth"`
		Directory bool   `json:"directory"`
	}
	nodes := state.session.Nodes
	entries := make([]treeEntry, 0, min(len(nodes), mcpListLimit))
	truncated, bytesLeft := len(nodes) > mcpListLimit, mcpDocumentLimit
	for _, node := range nodes[:min(len(nodes), mcpListLimit)] {
		relative, err := filepath.Rel(root, node.Path)
		if err == nil && filepath.IsLocal(relative) {
			bytesLeft -= len(relative) + len(node.Name)
			if bytesLeft < 0 {
				truncated = true
				break
			}
			entries = append(entries, treeEntry{Path: filepath.ToSlash(relative), Name: node.Name, Depth: node.Depth, Directory: node.Dir})
		}
	}
	return mcpSnapshot{value: mcpObject{"files": entries, "truncated": truncated}}
}

func (handler mcpHandler) queryWorkspace(ctx context.Context, name string, args mcpArguments) (mcpSnapshot, *mcpserver.RPCError) {
	coord := handler.coordinator()
	state := coord.state
	type location struct{ root, path string }
	where, rpcErr := mcpUI(ctx, coord, func() location {
		result := location{root: state.session.Root}
		if current := state.session.Current(); current != nil {
			result.path = current.Path
		}
		return result
	})
	if rpcErr != nil {
		return mcpSnapshot{}, rpcErr
	}
	if where.root == "" {
		return mcpSnapshot{failure: "no_workspace"}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	switch name {
	case "search_workspace":
		query, ok := mcpString(args, "query")
		limit := 100
		if raw, exists := args["maxResults"]; exists {
			value, err := mcpserver.DecodeInt(raw)
			if err != nil || value <= 0 {
				return mcpSnapshot{failure: "invalid_arguments"}, nil
			}
			limit = min(value, 100)
		}
		if !ok || strings.TrimSpace(query) == "" || len(query) > 4096 || !mcpKeys(args, "query", "maxResults") {
			return mcpSnapshot{failure: "invalid_arguments"}, nil
		}
		hits := make([]workspace.SearchHit, 0, limit)
		summary, err := workspace.Search(ctx, where.root, workspace.SearchOptions{Query: query, Regex: false, MaxResults: limit}, func(hit workspace.SearchHit) bool {
			hits = append(hits, hit)
			return true
		})
		if err != nil {
			return mcpSnapshot{failure: "workspace_search_failed"}, nil
		}
		return mcpSnapshot{value: mcpObject{"hits": hits, "truncated": summary.Truncated}}, nil
	case "get_backlinks":
		if len(args) > 0 {
			target, ok := mcpString(args, "target")
			if !ok || len(args) != 1 || !filepath.IsLocal(filepath.FromSlash(target)) {
				return mcpSnapshot{failure: "invalid_target"}, nil
			}
			where.path = filepath.Join(where.root, filepath.FromSlash(target))
		}
		links, incomplete, err := workspace.Backlinks(ctx, where.root, where.path)
		if err != nil {
			return mcpSnapshot{failure: "backlinks_unavailable"}, nil
		}
		return mcpSnapshot{value: mcpObject{"backlinks": links, "truncated": incomplete}}, nil
	default:
		if len(args) != 0 {
			return mcpSnapshot{failure: "invalid_arguments"}, nil
		}
		audit, err := markdownmedia.Audit(ctx, where.root)
		if err != nil {
			return mcpSnapshot{failure: "orphan_scan_failed"}, nil
		}
		orphans := []markdownmedia.AuditedImage{}
		truncated := audit.Incomplete
		for _, image := range audit.Orphans {
			if image.Trashable() {
				if len(orphans) >= mcpListLimit {
					truncated = true
					break
				}
				orphans = append(orphans, image)
			}
		}
		return mcpSnapshot{value: mcpObject{"orphans": orphans, "truncated": truncated}}, nil
	}
}

func (c mcpCoordinator) documentComposing(current *session.Document) bool {
	state := c.state
	return current.Composing() || state.documentComposing(current) || !state.pendingCompositionFocus().IsZero()
}

func (c mcpCoordinator) proposeEdit(args mcpArguments) mcpSnapshot {
	state := c.state
	if len(args) != 5 {
		return mcpSnapshot{failure: "invalid_arguments"}
	}
	start, startErr := mcpserver.DecodeInt(args["start"])
	end, endErr := mcpserver.DecodeInt(args["end"])
	baseHash, hashOK := mcpString(args, "baseHash")
	original, originalOK := mcpString(args, "originalText")
	proposed, proposedOK := mcpString(args, "proposedText")
	if startErr != nil || endErr != nil || !hashOK || !originalOK || !proposedOK {
		return mcpSnapshot{failure: "invalid_arguments"}
	}
	current := state.session.Current()
	if current == nil {
		return mcpSnapshot{failure: "no_active_document"}
	}
	if c.documentComposing(current) {
		return mcpSnapshot{failure: "document_composing"}
	}
	proposal := editproposal.Proposal{
		ID: newMCPRequestID(), Source: editproposal.SourceMCP, DocumentID: current.ID, Generation: state.documentGeneration(current), Path: current.Path,
		Start: start, End: end, BaseHash: baseHash, OriginalText: original, ProposedText: proposed, Mode: editproposal.ModeReplace,
		Status: editproposal.StatusPending, CreatedAt: time.Now(),
	}
	if err := state.aiCtrl().enqueueEditProposal(proposal, nil); err != nil {
		return mcpSnapshot{failure: mcpProposalError(err)}
	}
	return mcpSnapshot{value: mcpObject{"proposalId": proposal.ID, "status": proposal.Status}}
}

func (handler mcpHandler) readWorkspaceFileTool(ctx context.Context, args mcpArguments) (mcpSnapshot, *mcpserver.RPCError) {
	relPath, ok := mcpString(args, "path")
	if !ok || strings.TrimSpace(relPath) == "" || len(args) != 1 {
		return mcpSnapshot{failure: "invalid_arguments"}, nil
	}
	clean := filepath.Clean(filepath.FromSlash(relPath))
	if !mcpVisiblePath(clean) {
		return mcpSnapshot{failure: "invalid_target"}, nil
	}
	type uiState struct {
		root        string
		openText    string
		hasOpenText bool
		composing   bool
	}
	coord := handler.coordinator()
	st, rpcErr := mcpUI(ctx, coord, func() uiState {
		res := uiState{root: coord.state.session.Root}
		if res.root == "" {
			return res
		}
		targetAbs := filepath.Join(res.root, clean)
		for _, tab := range coord.state.session.Tabs {
			if session.SameDocumentLocation(tab.Path, targetAbs) {
				if coord.documentComposing(tab) {
					res.composing = true
					return res
				}
				res.openText = tab.Editor.CommittedString()
				res.hasOpenText = true
				return res
			}
		}
		return res
	})
	if rpcErr != nil {
		return mcpSnapshot{}, rpcErr
	}
	if st.root == "" {
		return mcpSnapshot{failure: "no_workspace"}, nil
	}
	rootHandle, _, err := openMCPExportRoot(st.root)
	if err != nil {
		return mcpSnapshot{failure: "workspace_unavailable"}, nil
	}
	defer rootHandle.Close()
	err = changesetSafePath(rootHandle, clean)
	if err != nil {
		return mcpSnapshot{failure: "invalid_target"}, nil
	}
	if st.composing {
		return mcpSnapshot{failure: "document_composing"}, nil
	}
	var textBody string
	if st.hasOpenText {
		textBody = st.openText
	} else {
		info, statErr := rootHandle.Lstat(clean)
		if statErr != nil {
			if errors.Is(statErr, os.ErrNotExist) {
				return mcpSnapshot{failure: "not_found"}, nil
			}
			return mcpSnapshot{failure: "read_failed"}, nil
		}
		if !info.Mode().IsRegular() || info.Size() > workspace.MaxDocumentSize {
			return mcpSnapshot{failure: "read_only_document"}, nil
		}
		raw, readErr := readWorkspaceFileVersion(rootHandle, clean, info)
		if readErr != nil || !utf8.Valid(raw) {
			return mcpSnapshot{failure: "read_failed"}, nil
		}
		if len(raw) >= 3 && raw[0] == 0xef && raw[1] == 0xbb && raw[2] == 0xbf {
			raw = raw[3:]
		}
		textBody = string(raw)
	}
	limited, truncated := mcpTextLimit(textBody, mcpDocumentLimit)
	return mcpSnapshot{value: mcpObject{
		"path":      filepath.ToSlash(clean),
		"text":      limited,
		"baseHash":  editproposal.ComputeHash(textBody),
		"truncated": truncated,
	}}, nil
}

func (c mcpCoordinator) proposeWorkspaceEdit(args mcpArguments) mcpSnapshot {
	state := c.state
	if !mcpKeys(args, "path", "start", "end", "baseHash", "originalText", "proposedText", "createIfMissing") {
		return mcpSnapshot{failure: "invalid_arguments"}
	}
	relPath, pathOK := mcpString(args, "path")
	start, startErr := mcpserver.DecodeInt(args["start"])
	end, endErr := mcpserver.DecodeInt(args["end"])
	baseHash, hashOK := mcpString(args, "baseHash")
	original, originalOK := mcpString(args, "originalText")
	proposed, proposedOK := mcpString(args, "proposedText")
	if !pathOK || startErr != nil || endErr != nil || !hashOK || !originalOK || !proposedOK {
		return mcpSnapshot{failure: "invalid_arguments"}
	}
	createIfMissing := false
	if rawCreate, exists := args["createIfMissing"]; exists {
		if json.Unmarshal(rawCreate, &createIfMissing) != nil {
			return mcpSnapshot{failure: "invalid_arguments"}
		}
	}
	if state.session.Root == "" {
		return mcpSnapshot{failure: "no_workspace"}
	}
	clean := filepath.Clean(filepath.FromSlash(relPath))
	if !filepath.IsLocal(clean) || !workspace.IsMarkdown(clean) {
		return mcpSnapshot{failure: "markdown_required"}
	}
	if !mcpVisiblePath(clean) {
		return mcpSnapshot{failure: "invalid_target"}
	}
	targetAbs := filepath.Join(state.session.Root, clean)
	snap, loadErr := workspace.LoadWorkspaceMarkdown(state.session.Root, clean)
	if errors.Is(loadErr, os.ErrNotExist) {
		if !createIfMissing {
			return mcpSnapshot{failure: "not_found"}
		}
		root, _, err := openMCPExportRoot(state.session.Root)
		if err != nil {
			return mcpSnapshot{failure: "workspace_unavailable"}
		}
		err = changesetSafePath(root, clean)
		root.Close()
		if err != nil {
			return mcpSnapshot{failure: "invalid_target"}
		}
		proposal := editproposal.Proposal{Start: start, End: end, BaseHash: baseHash, OriginalText: original, ProposedText: proposed}
		_, _, replacement, err := editproposal.TargetRange("", proposal, editproposal.ModeReplace, "\n")
		if err != nil {
			return mcpSnapshot{failure: mcpProposalError(err)}
		}
		if !utf8.ValidString(replacement) || strings.ContainsRune(replacement, '\x00') || len(replacement) > workspace.MaxDocumentSize {
			return mcpSnapshot{failure: "invalid_proposal"}
		}
		id := newMCPRequestID()
		if err := state.enqueueWorkspaceChangeset(id, "", []changesetFileItem{{RelSlash: filepath.ToSlash(clean), AbsPath: targetAbs, ProposedText: replacement, CreateIfMissing: true}}); err != nil {
			return mcpSnapshot{failure: mcpProposalError(err)}
		}
		return mcpSnapshot{value: mcpObject{"proposalId": id, "status": editproposal.StatusPending, "path": filepath.ToSlash(clean)}}
	}
	if loadErr != nil {
		return mcpSnapshot{failure: "invalid_target"}
	}
	body := snap.Text
	for _, tab := range state.session.Tabs {
		if session.SameDocumentLocation(tab.Path, targetAbs) {
			if c.documentComposing(tab) {
				return mcpSnapshot{failure: "document_composing"}
			}
			body = tab.Editor.CommittedString()
			break
		}
	}
	check := editproposal.Proposal{Start: start, End: end, BaseHash: baseHash, OriginalText: original, ProposedText: proposed}
	if _, _, _, err := editproposal.TargetRange(body, check, editproposal.ModeReplace, snap.Newline); err != nil {
		return mcpSnapshot{failure: mcpProposalError(err)}
	}
	if !state.prepareDocumentNavigation() {
		return mcpSnapshot{failure: "document_composing"}
	}
	current, err := state.session.OpenWorkspaceMarkdown(clean)
	if err != nil {
		return mcpSnapshot{failure: "invalid_target"}
	}
	state.resetDocumentView()
	if c.documentComposing(current) {
		return mcpSnapshot{failure: "document_composing"}
	}
	proposal := editproposal.Proposal{
		ID: newMCPRequestID(), Source: editproposal.SourceMCP, DocumentID: current.ID, Generation: state.documentGeneration(current), Path: current.Path,
		Start: start, End: end, BaseHash: baseHash, OriginalText: original, ProposedText: proposed, Mode: editproposal.ModeReplace,
		Status: editproposal.StatusPending, CreatedAt: time.Now(),
	}
	if err := state.aiCtrl().enqueueEditProposal(proposal, nil); err != nil {
		return mcpSnapshot{failure: mcpProposalError(err)}
	}
	return mcpSnapshot{value: mcpObject{"proposalId": proposal.ID, "status": proposal.Status, "path": filepath.ToSlash(clean)}}
}

func mcpProposalError(err error) string {
	switch {
	case errors.Is(err, editproposal.ErrQueueFull):
		return "proposal_queue_full"
	case errors.Is(err, session.ErrCompositionPending):
		return "document_composing"
	case errors.Is(err, editproposal.ErrStaleDocument):
		return "document_conflict"
	case errors.Is(err, editproposal.ErrInvalidRange), errors.Is(err, editproposal.ErrSplitCRLF):
		return "invalid_range"
	case errors.Is(err, workspace.ErrReadOnlyPreview):
		return "read_only_document"
	case errors.Is(err, errProposalRequiresMarkdown):
		return "markdown_required"
	default:
		return "invalid_proposal"
	}
}

func newMCPRequestID() string {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		panic("crypto/rand unavailable: " + err.Error())
	}
	return hex.EncodeToString(nonce[:])
}

func mcpString(args mcpArguments, key string) (string, bool) {
	raw := args[key]
	var value string
	ok := len(raw) > 0 && raw[0] == '"' && json.Unmarshal(raw, &value) == nil
	return value, ok
}

func mcpKeys(args mcpArguments, keys ...string) bool {
	for name := range args {
		if !containsMCPKey(keys, name) {
			return false
		}
	}
	return true
}

func containsMCPKey(keys []string, name string) bool {
	for _, key := range keys {
		if key == name {
			return true
		}
	}
	return false
}

func mcpTextLimit(value string, limit int) (string, bool) {
	if len(value) <= limit {
		return value, false
	}
	for limit > 0 && !utf8.RuneStart(value[limit]) {
		limit--
	}
	return value[:limit], true
}

func mcpVisiblePath(clean string) bool {
	if !filepath.IsLocal(clean) {
		return false
	}
	for _, part := range strings.Split(filepath.ToSlash(clean), "/") {
		if strings.HasPrefix(part, ".") {
			return false
		}
	}
	return true
}

// readWorkspaceFileVersion keeps the prior stat check attached to the read.
func readWorkspaceFileVersion(root *os.Root, relative string, expected os.FileInfo) ([]byte, error) {
	if !expected.Mode().IsRegular() || expected.Size() > workspace.MaxDocumentSize {
		return nil, workspace.ErrDocumentTooLarge
	}
	file, err := root.Open(relative)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !workspace.SameFileRevision(expected, opened) {
		return nil, workspace.ErrConflict
	}
	raw, err := io.ReadAll(io.LimitReader(file, workspace.MaxDocumentSize+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > workspace.MaxDocumentSize {
		return nil, workspace.ErrDocumentTooLarge
	}
	after, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !workspace.SameFileRevision(expected, after) || int64(len(raw)) != expected.Size() {
		return nil, workspace.ErrConflict
	}
	return raw, nil
}

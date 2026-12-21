package mcpbridge

import (
	"context"
	"encoding/json"
	"errors"

	"markstack/internal/editproposal"
	"markstack/internal/editing"
	"markstack/internal/mcpserver"
	"markstack/internal/workspace"
)

// DocumentLimit bounds document text returned by MCP tools and resources.
const DocumentLimit = 512 << 10

// ListLimit bounds lists returned by MCP tools and resources.
const ListLimit = 1000

// ErrProposalRequiresMarkdown is returned when a proposal targets a non-Markdown document.
var ErrProposalRequiresMarkdown = errors.New("proposals require a Markdown document")

// Host is the narrow shell adapter for the MCP protocol bridge. The shell owns
// UI-thread dispatch, write permission checks, document mutation and export
// approval; the bridge owns protocol dispatch, argument validation, resource
// serialization and pure workspace queries.
type Host interface {
	AllowWrite(ctx context.Context) (bool, error)
	ActiveDocument(ctx context.Context) (DocumentSnapshot, error)
	Workspace(ctx context.Context) (WorkspaceSnapshot, error)
	Tree(ctx context.Context) (TreeSnapshot, error)
	FileState(ctx context.Context, relative string) (FileState, error)
	ProposalStatus(ctx context.Context, id string) (status string, found bool, err error)

	ProposeEdit(ctx context.Context, request ProposeEditRequest) (value any, failure string, err error)
	ProposeWorkspaceEdit(ctx context.Context, request ProposeWorkspaceEditRequest) (value any, failure string, err error)
	ProposeWorkspaceChangeset(ctx context.Context, request ChangesetRequest) (value any, failure string, err error)
	ExportDocument(ctx context.Context, request ExportRequest) (value any, failure string, err error)
}

// DocumentSnapshot is the UI-thread snapshot of the active document.
type DocumentSnapshot struct {
	Exists                       bool
	Title, Path, Committed       string
	SelectionStart, SelectionEnd int
	Composing                    bool
	Kind                         workspace.DocumentKind
}

// WorkspaceSnapshot is the UI-thread snapshot of the workspace and active path.
type WorkspaceSnapshot struct {
	Root       string
	ActivePath string
}

// TreeSnapshot is the UI-thread snapshot of the workspace tree.
type TreeSnapshot struct {
	Root  string
	Nodes []workspace.Node
}

// FileState is the UI-thread snapshot of an open tab for a workspace file.
type FileState struct {
	Root      string
	Open      bool
	Text      string
	Composing bool
}

// ProposeEditRequest is a validated propose_edit tool request.
type ProposeEditRequest struct {
	Start, End                           int
	BaseHash, OriginalText, ProposedText string
}

// ProposeWorkspaceEditRequest is a validated propose_workspace_edit tool request.
type ProposeWorkspaceEditRequest struct {
	Path                                 string
	Start, End                           int
	BaseHash, OriginalText, ProposedText string
	CreateIfMissing                      bool
}

// ChangesetItem is one validated file entry in a workspace changeset.
type ChangesetItem struct {
	Path, OriginalText, ProposedText string
	CreateIfMissing                  bool
}

// ChangesetRequest is a validated propose_workspace_changeset tool request.
type ChangesetRequest struct {
	Title string
	Items []ChangesetItem
}

// ExportRequest is a validated export_document tool request.
type ExportRequest struct {
	Format, RelativePath                      string
	IncludeTOC, ShowHeader, FooterPageNumbers *bool
	Preset                                    *string
}

// Bridge dispatches MCP protocol methods against a Host.
type Bridge struct {
	host Host
}

// NewBridge returns a protocol bridge backed by host.
func NewBridge(host Host) *Bridge { return &Bridge{host: host} }

// Handle dispatches one JSON-RPC method call.
func (b *Bridge) Handle(ctx context.Context, method string, params json.RawMessage) (any, *mcpserver.RPCError) {
	switch method {
	case "tools/list":
		allowWrite, err := b.host.AllowWrite(ctx)
		if err != nil {
			return nil, uiUnavailable()
		}
		return Object{"tools": ToolsFor(allowWrite)}, nil
	case "resources/list":
		return Object{"resources": Resources}, nil
	case "resources/read":
		var input struct {
			URI string `json:"uri"`
		}
		if mcpserver.DecodeObject(params, &input) != nil || input.URI == "" {
			return nil, mcpserver.NewError(mcpserver.CodeInvalidParams)
		}
		return b.readResource(ctx, input.URI)
	case "tools/call":
		var input struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if mcpserver.DecodeObject(params, &input) != nil || input.Name == "" {
			return nil, mcpserver.NewError(mcpserver.CodeInvalidParams)
		}
		return b.callTool(ctx, input.Name, input.Arguments)
	default:
		return nil, mcpserver.NewError(mcpserver.CodeMethodNotFound)
	}
}

func (b *Bridge) readResource(ctx context.Context, uri string) (any, *mcpserver.RPCError) {
	var name string
	switch uri {
	case ActiveURI:
		name = "get_active_document"
	case OutlineURI:
		name = "get_outline"
	case TreeURI:
		name = "list_workspace_files"
	default:
		return nil, mcpserver.NewError(mcpserver.CodeInvalidParams)
	}
	snapshot, rpcErr := b.readSnapshot(ctx, name)
	if rpcErr != nil {
		return nil, rpcErr
	}
	if snapshot.failure != "" {
		return nil, &mcpserver.RPCError{Code: mcpserver.CodeInvalidParams, Message: snapshot.failure}
	}
	contents := mcpserver.ResourceContents{URI: uri, MimeType: "application/json"}
	if active, ok := snapshot.value.(ActiveDocument); ok {
		contents.MimeType, contents.Text, contents.Truncated = "text/plain", active.Text, active.Truncated
	} else {
		data, err := json.Marshal(snapshot.value)
		if err != nil {
			return nil, mcpserver.NewError(mcpserver.CodeInternalError)
		}
		contents.Text = string(data)
	}
	return Object{"contents": []mcpserver.ResourceContents{contents}}, nil
}

type toolSnapshot struct {
	value   any
	failure string
}

func (b *Bridge) callTool(ctx context.Context, name string, raw json.RawMessage) (any, *mcpserver.RPCError) {
	var args map[string]json.RawMessage
	validArgs := len(raw) == 0 || mcpserver.DecodeObject(raw, &args) == nil
	if IsWriteTool(name) {
		allowWrite, err := b.host.AllowWrite(ctx)
		if err != nil {
			return nil, uiUnavailable()
		}
		if !allowWrite {
			return mcpserver.TextResult("write_disabled", true), nil
		}
		if !validArgs {
			return mcpserver.TextResult("invalid_arguments", true), nil
		}
		return b.callWriteTool(ctx, name, args)
	}
	var snapshot toolSnapshot
	var rpcErr *mcpserver.RPCError
	switch name {
	case "get_active_document", "get_outline", "list_workspace_files":
		if !validArgs || len(args) != 0 {
			snapshot.failure = "invalid_arguments"
		} else {
			snapshot, rpcErr = b.readSnapshot(ctx, name)
		}
	case "read_workspace_file":
		if !validArgs {
			snapshot.failure = "invalid_arguments"
		} else {
			snapshot, rpcErr = b.readWorkspaceFileTool(ctx, args)
		}
	case "get_proposal_status":
		if !validArgs {
			snapshot.failure = "invalid_arguments"
		} else {
			snapshot, rpcErr = b.proposalStatusTool(ctx, args)
		}
	case "audit_workspace_health":
		if !validArgs {
			snapshot.failure = "invalid_arguments"
		} else {
			snapshot, rpcErr = b.auditWorkspaceHealth(ctx, args)
		}
	case "search_workspace", "get_backlinks", "scan_orphan_images":
		if !validArgs {
			snapshot.failure = "invalid_arguments"
		} else {
			snapshot, rpcErr = b.queryWorkspace(ctx, name, args)
		}
	default:
		snapshot.failure = "unknown_tool"
	}
	return toolResult(snapshot, rpcErr)
}

func (b *Bridge) callWriteTool(ctx context.Context, name string, args map[string]json.RawMessage) (any, *mcpserver.RPCError) {
	var value any
	var failure string
	var err error
	switch name {
	case "propose_edit":
		request, parseFailure := parseProposeEdit(args)
		if parseFailure != "" {
			return mcpserver.TextResult(parseFailure, true), nil
		}
		value, failure, err = b.host.ProposeEdit(ctx, request)
	case "propose_workspace_edit":
		request, parseFailure := parseProposeWorkspaceEdit(args)
		if parseFailure != "" {
			return mcpserver.TextResult(parseFailure, true), nil
		}
		value, failure, err = b.host.ProposeWorkspaceEdit(ctx, request)
	case "propose_workspace_changeset":
		request, parseFailure := parseChangeset(args)
		if parseFailure != "" {
			return mcpserver.TextResult(parseFailure, true), nil
		}
		value, failure, err = b.host.ProposeWorkspaceChangeset(ctx, request)
	case "export_document":
		request, parseFailure := parseExport(args)
		if parseFailure != "" {
			return mcpserver.TextResult(parseFailure, true), nil
		}
		value, failure, err = b.host.ExportDocument(ctx, request)
	default:
		return mcpserver.TextResult("unknown_tool", true), nil
	}
	if err != nil {
		return nil, uiUnavailable()
	}
	if failure != "" {
		return mcpserver.TextResult(failure, true), nil
	}
	data, marshalErr := json.Marshal(value)
	if marshalErr != nil {
		return nil, mcpserver.NewError(mcpserver.CodeInternalError)
	}
	return mcpserver.TextResult(string(data), false), nil
}

func toolResult(snapshot toolSnapshot, rpcErr *mcpserver.RPCError) (any, *mcpserver.RPCError) {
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

func uiUnavailable() *mcpserver.RPCError {
	return mcpserver.NewError(mcpserver.CodeUIUnavailable)
}

// ProposalFailure maps proposal and workspace errors to stable MCP failure codes.
func ProposalFailure(err error) string {
	switch {
	case errors.Is(err, editproposal.ErrQueueFull):
		return "proposal_queue_full"
	case errors.Is(err, editing.ErrCompositionPending):
		return "document_composing"
	case errors.Is(err, editproposal.ErrStaleDocument):
		return "document_conflict"
	case errors.Is(err, editproposal.ErrInvalidRange), errors.Is(err, editproposal.ErrSplitCRLF):
		return "invalid_range"
	case errors.Is(err, workspace.ErrReadOnlyPreview):
		return "read_only_document"
	case errors.Is(err, ErrProposalRequiresMarkdown):
		return "markdown_required"
	default:
		return "invalid_proposal"
	}
}

func mcpString(args map[string]json.RawMessage, key string) (string, bool) {
	raw := args[key]
	var value string
	ok := len(raw) > 0 && raw[0] == '"' && json.Unmarshal(raw, &value) == nil
	return value, ok
}

func mcpKeys(args map[string]json.RawMessage, keys ...string) bool {
	for name := range args {
		if !containsKey(keys, name) {
			return false
		}
	}
	return true
}

func containsKey(keys []string, name string) bool {
	for _, key := range keys {
		if key == name {
			return true
		}
	}
	return false
}

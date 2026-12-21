package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"

	"markstack/internal/aiclient"
	"markstack/internal/editproposal"
	"markstack/internal/mcpbridge"
	"markstack/internal/mcpserver"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

type mcpObject = map[string]any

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
	mcpbridge.SyncWorkspaceEmbeddingProvider(state.ai.config)
}

func (c mcpCoordinator) startConfiguredServer() {
	state := c.state
	defer state.runtime.enterUI()()
	select {
	case <-state.runtime.uiDone:
		return
	default:
	}
	state.mcp.runtime.Started = true
	c.applyServer(0, true)
}

func (c mcpCoordinator) applyServer(previousPort int, preferred bool) {
	state := c.state
	state.mcp.runtime.ServerErr = ""
	if !state.labEnabled(labMCPServer) {
		state.mcp.runtime.PortNotice = ""
		if state.mcp.runtime.Server != nil {
			state.mcp.stopMCPServer()
		}
		return
	}
	if previousPort != 0 && previousPort != state.ai.config.ServerPort || !state.ai.config.ServerEnabled {
		state.mcp.runtime.PortNotice = ""
	}
	if state.mcp.runtime.Server != nil && (!state.ai.config.ServerEnabled || previousPort != state.ai.config.ServerPort) {
		state.mcp.stopMCPServer()
	}
	if !state.mcp.runtime.Started || !state.ai.config.ServerEnabled || state.mcp.runtime.Server != nil || !mcpserver.RuntimeEnabled() {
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
		state.mcp.runtime.ServerErr = aiclient.RedactError(err)
	}
}

func (c mcpCoordinator) startPreferredServer(path string) error {
	state := c.state
	if state.ai.store == nil || mcpbridge.SameConfigPath(state.ai.store.Path, path) {
		return errors.New("MCP runtime path must be separate from the AI configuration")
	}
	preferred := state.ai.config.ServerPort
	actual, switched, err := state.mcp.runtime.StartPreferred(preferred, path, mcpHandler{state: state}, "")
	if err != nil {
		return err
	}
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
	state.mcp.runtime.PortNotice = fmt.Sprintf(state.local("端口 %d 已被占用，已自动固定为端口 %d", "Port %d is busy. MarkStack now uses port %d."), preferred, actual)
	if state.ai.form != nil {
		state.ai.form.setField(mcpServerPortID, strconv.Itoa(actual))
	}
	return nil
}

func (c mcpCoordinator) startServer(port int, runtimePath string) error {
	state := c.state
	configPath := ""
	if state.ai.store != nil {
		configPath = state.ai.store.Path
	}
	return state.mcp.runtime.StartServer(port, runtimePath, mcpHandler{state: state}, configPath)
}

func (c mcpCoordinator) startServerForTest(port int, runtimePath string) error {
	defer c.state.runtime.enterUI()()
	return c.startServer(port, runtimePath)
}

func (state *mcpWorkspaceState) stopMCPServer() {
	state.runtime.StopServer(func(err error) string { return aiclient.RedactError(err) })
}

type mcpHandler struct{ state *model }

func (handler mcpHandler) HandleMCP(ctx context.Context, method string, params json.RawMessage) (any, *mcpserver.RPCError) {
	return mcpbridge.NewBridge(mcpHost{state: handler.state}).Handle(ctx, method, params)
}

// mcpHost adapts the desktop shell to the MCP protocol bridge. It owns UI
// thread dispatch, write permission checks and document mutation.
type mcpHost struct{ state *model }

func (host mcpHost) coord() mcpCoordinator { return mcpCoordinator{state: host.state} }

func (host mcpHost) AllowWrite(ctx context.Context) (bool, error) {
	var allow bool
	err := host.state.dispatchUI(ctx, func() { allow = host.state.ai.config.ServerAllowWrite })
	return allow, err
}

func (host mcpHost) ActiveDocument(ctx context.Context) (mcpbridge.DocumentSnapshot, error) {
	var snapshot mcpbridge.DocumentSnapshot
	err := host.state.dispatchUI(ctx, func() {
		current := host.state.session.Current()
		if current == nil {
			return
		}
		selection := current.Editor.Selection()
		snapshot = mcpbridge.DocumentSnapshot{
			Exists: true, Title: current.Title, Path: current.Path, Committed: current.Editor.CommittedString(),
			SelectionStart: selection.Start, SelectionEnd: selection.End,
			Composing: host.coord().documentComposing(current), Kind: current.Kind,
		}
	})
	return snapshot, err
}

func (host mcpHost) Workspace(ctx context.Context) (mcpbridge.WorkspaceSnapshot, error) {
	var snapshot mcpbridge.WorkspaceSnapshot
	err := host.state.dispatchUI(ctx, func() {
		snapshot.Root = host.state.session.Root
		if current := host.state.session.Current(); current != nil {
			snapshot.ActivePath = current.Path
		}
	})
	return snapshot, err
}

func (host mcpHost) Tree(ctx context.Context) (mcpbridge.TreeSnapshot, error) {
	var snapshot mcpbridge.TreeSnapshot
	err := host.state.dispatchUI(ctx, func() {
		snapshot.Root = host.state.session.Root
		snapshot.Nodes = append([]workspace.Node(nil), host.state.session.Nodes...)
	})
	return snapshot, err
}

func (host mcpHost) FileState(ctx context.Context, relative string) (mcpbridge.FileState, error) {
	var state mcpbridge.FileState
	err := host.state.dispatchUI(ctx, func() {
		state.Root = host.state.session.Root
		if state.Root == "" {
			return
		}
		targetAbs := filepath.Join(state.Root, filepath.FromSlash(relative))
		for _, tab := range host.state.session.Tabs {
			if session.SameDocumentLocation(tab.Path, targetAbs) {
				if host.coord().documentComposing(tab) {
					state.Composing = true
					return
				}
				state.Open, state.Text = true, tab.Editor.CommittedString()
				return
			}
		}
	})
	return state, err
}

func (host mcpHost) ProposalStatus(ctx context.Context, id string) (string, bool, error) {
	var status string
	var found bool
	err := host.state.dispatchUI(ctx, func() {
		value := host.state.aiCtrl().proposalStatus(id)
		if value == editproposal.StatusNotFound {
			if changesetStatus, ok := host.state.panels.changesetStatus(id); ok {
				status, found = string(changesetStatus), true
				return
			}
			return
		}
		status, found = string(value), true
	})
	return status, found, err
}

func (host mcpHost) ProposeEdit(ctx context.Context, request mcpbridge.ProposeEditRequest) (any, string, error) {
	var value any
	var failure string
	err := host.state.dispatchUI(ctx, func() {
		if !host.state.ai.config.ServerAllowWrite {
			failure = "write_disabled"
			return
		}
		value, failure = host.coord().proposeEdit(request)
	})
	return value, failure, err
}

func (host mcpHost) ProposeWorkspaceEdit(ctx context.Context, request mcpbridge.ProposeWorkspaceEditRequest) (any, string, error) {
	var value any
	var failure string
	err := host.state.dispatchUI(ctx, func() {
		if !host.state.ai.config.ServerAllowWrite {
			failure = "write_disabled"
			return
		}
		value, failure = host.coord().proposeWorkspaceEdit(request)
	})
	return value, failure, err
}

func (host mcpHost) ProposeWorkspaceChangeset(ctx context.Context, request mcpbridge.ChangesetRequest) (any, string, error) {
	var value any
	var failure string
	err := host.state.dispatchUI(ctx, func() {
		if !host.state.ai.config.ServerAllowWrite {
			failure = "write_disabled"
			return
		}
		value, failure = host.coord().proposeWorkspaceChangeset(request)
	})
	return value, failure, err
}

func (host mcpHost) ExportDocument(ctx context.Context, request mcpbridge.ExportRequest) (any, string, error) {
	var value any
	var failure string
	err := host.state.dispatchUI(ctx, func() {
		if !host.state.ai.config.ServerAllowWrite {
			failure = "write_disabled"
			return
		}
		value, failure = host.coord().queueExport(request)
	})
	return value, failure, err
}

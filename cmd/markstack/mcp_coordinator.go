package main

import (
	"path/filepath"

	"markstack/internal/editproposal"
	"markstack/internal/mcpbridge"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

// mcpCoordinator encapsulates local MCP server lifecycle, MCP tool/resource
// execution, workspace export approval, and the external MCP resource picker.
// Host interactions flow through state's subsystem fields (mcp, ai, session,
// preferences, runtime, panels, aiChat, and invalidator).
type mcpCoordinator struct {
	state *model
}

func (state *model) mcpCoord() mcpCoordinator {
	return mcpCoordinator{state: state}
}

func (c mcpCoordinator) documentComposing(current *session.Document) bool {
	return current.Composing() || c.state.documentComposing(current)
}

func (c mcpCoordinator) proposeEdit(request mcpbridge.ProposeEditRequest) (any, string) {
	state := c.state
	current := state.session.Current()
	if current == nil {
		return nil, "no_active_document"
	}
	if c.documentComposing(current) {
		return nil, "document_composing"
	}
	proposal := mcpbridge.BuildProposal(request, current.ID, state.documentGeneration(current), current.Path)
	if err := state.aiCtrl().enqueueEditProposal(proposal, nil); err != nil {
		return nil, mcpbridge.ProposalFailure(err)
	}
	return mcpObject{"proposalId": proposal.ID, "status": proposal.Status}, ""
}

func (c mcpCoordinator) proposeWorkspaceEdit(request mcpbridge.ProposeWorkspaceEditRequest) (any, string) {
	state := c.state
	outcome := mcpbridge.ResolveWorkspaceEdit(state.session.Root, request, c.tabState)
	if outcome.Failure != "" {
		return nil, outcome.Failure
	}
	if outcome.Create {
		id := mcpbridge.NewRequestID()
		items := []changesetFileItem{{RelSlash: outcome.RelSlash, AbsPath: outcome.AbsPath, ProposedText: outcome.Replacement, CreateIfMissing: true}}
		if err := state.enqueueWorkspaceChangeset(id, "", items); err != nil {
			return nil, mcpbridge.ProposalFailure(err)
		}
		return mcpObject{"proposalId": id, "status": editproposal.StatusPending, "path": outcome.RelSlash}, ""
	}
	if !state.prepareDocumentNavigation() {
		return nil, "document_composing"
	}
	current, err := state.session.OpenWorkspaceMarkdown(filepath.FromSlash(outcome.RelSlash))
	if err != nil {
		return nil, "invalid_target"
	}
	state.resetDocumentView()
	if c.documentComposing(current) {
		return nil, "document_composing"
	}
	proposal := mcpbridge.BuildProposal(mcpbridge.ProposeEditRequest{
		Start: request.Start, End: request.End, BaseHash: request.BaseHash, OriginalText: request.OriginalText, ProposedText: request.ProposedText,
	}, current.ID, state.documentGeneration(current), current.Path)
	if err := state.aiCtrl().enqueueEditProposal(proposal, nil); err != nil {
		return nil, mcpbridge.ProposalFailure(err)
	}
	return mcpObject{"proposalId": proposal.ID, "status": proposal.Status, "path": outcome.RelSlash}, ""
}

func (c mcpCoordinator) tabState(targetAbs string) mcpbridge.TabState {
	for _, tab := range c.state.session.Tabs {
		if session.SameDocumentLocation(tab.Path, targetAbs) {
			if c.documentComposing(tab) {
				return mcpbridge.TabState{Open: true, Composing: true}
			}
			return mcpbridge.TabState{Open: true, ReadOnly: tab.ReadOnly(), Body: tab.Editor.CommittedString()}
		}
	}
	return mcpbridge.TabState{}
}

func (c mcpCoordinator) changesetTabState(fullDest string) mcpbridge.TabState {
	for _, tab := range c.state.session.Tabs {
		if tab.Path != "" && workspace.CleanResolvedPath(tab.Path) == workspace.CleanResolvedPath(fullDest) {
			if c.documentComposing(tab) {
				return mcpbridge.TabState{Open: true, Composing: true}
			}
			return mcpbridge.TabState{Open: true, ReadOnly: tab.ReadOnly(), Body: tab.Editor.CommittedString()}
		}
	}
	return mcpbridge.TabState{}
}

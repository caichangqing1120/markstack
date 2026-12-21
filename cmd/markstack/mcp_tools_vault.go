package main

import (
	"markstack/internal/mcpbridge"
)

func (c mcpCoordinator) proposeWorkspaceChangeset(request mcpbridge.ChangesetRequest) (any, string) {
	state := c.state
	items, failure := mcpbridge.ResolveChangeset(state.session.Root, request, c.changesetTabState)
	if failure != "" {
		return nil, failure
	}
	converted := make([]changesetFileItem, 0, len(items))
	for _, item := range items {
		converted = append(converted, changesetFileItem{
			RelSlash: item.RelSlash, AbsPath: item.AbsPath, OriginalText: item.OriginalText,
			ProposedText: item.ProposedText, CreateIfMissing: item.CreateIfMissing, fromOpenTab: item.FromOpenTab,
		})
	}
	id := mcpbridge.NewRequestID()
	if err := state.enqueueWorkspaceChangeset(id, request.Title, converted); err != nil {
		return nil, mcpbridge.ProposalFailure(err)
	}
	return mcpObject{
		"proposalId":  id,
		"changesetId": id,
		"status":      "pending",
		"fileCount":   len(converted),
	}, ""
}

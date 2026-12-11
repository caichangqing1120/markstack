package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"markstack/internal/mcpserver"
	"markstack/internal/workspace"
)

func mcpChangesetSchema() mcpObject {
	itemSchema := mcpObject{
		"type": "object",
		"properties": mcpObject{
			"path":            mcpType("string"),
			"originalText":    mcpType("string"),
			"proposedText":    mcpType("string"),
			"createIfMissing": mcpType("boolean"),
		},
		"required":             []string{"path", "originalText", "proposedText"},
		"additionalProperties": false,
	}
	return mcpSchema(mcpObject{
		"title":   mcpType("string"),
		"changes": mcpObject{"type": "array", "items": itemSchema},
	}, "changes")
}

func (handler mcpHandler) auditWorkspaceHealthTool(ctx context.Context, args mcpArguments) (mcpSnapshot, *mcpserver.RPCError) {
	if len(args) != 0 {
		return mcpSnapshot{failure: "invalid_arguments"}, nil
	}
	root, rpcErr := mcpUI(ctx, handler.coordinator(), func() string {
		return handler.state.session.Root
	})
	if rpcErr != nil {
		return mcpSnapshot{}, rpcErr
	}
	if root == "" {
		return mcpSnapshot{failure: "no_workspace"}, nil
	}
	report, err := workspace.AuditVaultHealth(ctx, root)
	if err != nil {
		return mcpSnapshot{failure: "workspace_unavailable"}, nil
	}
	return mcpSnapshot{value: report}, nil
}

func (c mcpCoordinator) proposeWorkspaceChangeset(args mcpArguments) mcpSnapshot {
	state := c.state
	if !mcpKeys(args, "title", "changes") {
		return mcpSnapshot{failure: "invalid_arguments"}
	}
	title := ""
	if _, hasTitle := args["title"]; hasTitle {
		t, ok := mcpString(args, "title")
		if !ok {
			return mcpSnapshot{failure: "invalid_arguments"}
		}
		title = strings.TrimSpace(t)
	}
	rawChanges, ok := args["changes"]
	if !ok || len(rawChanges) == 0 {
		return mcpSnapshot{failure: "invalid_arguments"}
	}
	type rawItem struct {
		Path            string `json:"path"`
		OriginalText    string `json:"originalText"`
		ProposedText    string `json:"proposedText"`
		CreateIfMissing bool   `json:"createIfMissing"`
	}
	var parsed []rawItem
	dec := json.NewDecoder(strings.NewReader(string(rawChanges)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&parsed); err != nil || len(parsed) == 0 || len(parsed) > 20 {
		return mcpSnapshot{failure: "invalid_arguments"}
	}
	if state.session.Root == "" {
		return mcpSnapshot{failure: "no_workspace"}
	}
	rootHandle, _, err := openMCPExportRoot(state.session.Root)
	if err != nil {
		return mcpSnapshot{failure: "workspace_unavailable"}
	}
	defer rootHandle.Close()

	seenPaths := make(map[string]bool, len(parsed))
	items := make([]changesetFileItem, 0, len(parsed))

	for _, entry := range parsed {
		clean := filepath.Clean(filepath.FromSlash(entry.Path))
		if !mcpVisiblePath(clean) || !workspace.IsMarkdown(clean) {
			return mcpSnapshot{failure: "markdown_required"}
		}
		if err := changesetSafePath(rootHandle, clean); err != nil {
			return mcpSnapshot{failure: "invalid_target"}
		}
		relSlash := filepath.ToSlash(clean)
		if seenPaths[strings.ToLower(relSlash)] {
			return mcpSnapshot{failure: "duplicate_path"}
		}
		seenPaths[strings.ToLower(relSlash)] = true
		if !utf8.ValidString(entry.ProposedText) || strings.ContainsRune(entry.ProposedText, '\x00') || len(entry.ProposedText) > workspace.MaxDocumentSize {
			return mcpSnapshot{failure: "invalid_proposal"}
		}

		fullDest := filepath.Join(state.session.Root, clean)
		var currentBody string
		exists := false
		fromOpenTab := false

		for _, tab := range state.session.Tabs {
			if tab.Path != "" && evalPathClean(tab.Path) == evalPathClean(fullDest) {
				if c.documentComposing(tab) {
					return mcpSnapshot{failure: "document_composing"}
				}
				if tab.ReadOnly() {
					return mcpSnapshot{failure: "read_only_document"}
				}
				currentBody = tab.Editor.CommittedString()
				exists = true
				fromOpenTab = true
				break
			}
		}
		if !exists {
			info, statErr := rootHandle.Lstat(clean)
			if statErr != nil {
				if !errors.Is(statErr, os.ErrNotExist) {
					return mcpSnapshot{failure: "read_failed"}
				}
				if !entry.CreateIfMissing {
					return mcpSnapshot{failure: "not_found"}
				}
			} else {
				if !info.Mode().IsRegular() || info.Size() > workspace.MaxDocumentSize {
					return mcpSnapshot{failure: "read_only_document"}
				}
				raw, readErr := readWorkspaceFileVersion(rootHandle, clean, info)
				if readErr != nil || !utf8.Valid(raw) {
					return mcpSnapshot{failure: "read_failed"}
				}
				if len(raw) >= 3 && raw[0] == 0xef && raw[1] == 0xbb && raw[2] == 0xbf {
					raw = raw[3:]
				}
				currentBody = string(raw)
				exists = true
			}
		}

		if exists {
			if currentBody != entry.OriginalText {
				return mcpSnapshot{failure: "document_conflict"}
			}
		} else if entry.OriginalText != "" {
			return mcpSnapshot{failure: "document_conflict"}
		}

		items = append(items, changesetFileItem{
			RelSlash:        relSlash,
			AbsPath:         fullDest,
			OriginalText:    currentBody,
			ProposedText:    strings.TrimPrefix(entry.ProposedText, "\xef\xbb\xbf"),
			CreateIfMissing: entry.CreateIfMissing,
			fromOpenTab:     fromOpenTab,
		})
	}

	id := newMCPRequestID()
	if err := state.enqueueWorkspaceChangeset(id, title, items); err != nil {
		return mcpSnapshot{failure: mcpProposalError(err)}
	}
	return mcpSnapshot{value: mcpObject{
		"proposalId":  id,
		"changesetId": id,
		"status":      "pending",
		"fileCount":   len(items),
	}}
}

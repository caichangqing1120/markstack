package mcpbridge

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"markstack/internal/editproposal"
	"markstack/internal/mcpserver"
	"markstack/internal/workspace"
)

var (
	exportPresets  = []string{"", "standard", "compact", "academic"}
	reservedName   = regexp.MustCompile(`(?i)^(?:CON|PRN|AUX|NUL|CONIN\$|CONOUT\$|(?:COM|LPT)[0-9¹²³])$`)
	ErrExportPath  = errors.New("invalid_export_path")
	ErrExportExist = errors.New("export_target_exists")
)

// TabState is the shell snapshot of an open tab for a workspace path.
type TabState struct {
	Open      bool
	Composing bool
	ReadOnly  bool
	Body      string
}

// WorkspaceEditOutcome is the resolved plan for propose_workspace_edit.
type WorkspaceEditOutcome struct {
	Failure     string
	Create      bool
	RelSlash    string
	AbsPath     string
	Replacement string
}

// ResolvedChangesetItem is one resolved file in a workspace changeset.
type ResolvedChangesetItem struct {
	RelSlash        string
	AbsPath         string
	OriginalText    string
	ProposedText    string
	CreateIfMissing bool
	FromOpenTab     bool
}

// BuildProposal builds a pending MCP edit proposal.
func BuildProposal(request ProposeEditRequest, documentID int, generation uint64, path string) editproposal.Proposal {
	return editproposal.Proposal{
		ID: NewRequestID(), Source: editproposal.SourceMCP, DocumentID: documentID, Generation: generation, Path: path,
		Start: request.Start, End: request.End, BaseHash: request.BaseHash, OriginalText: request.OriginalText, ProposedText: request.ProposedText,
		Mode: editproposal.ModeReplace, Status: editproposal.StatusPending, CreatedAt: time.Now(),
	}
}

// ResolveWorkspaceEdit validates and resolves a workspace edit on disk or in an open tab.
func ResolveWorkspaceEdit(rootPath string, request ProposeWorkspaceEditRequest, tab func(absPath string) TabState) WorkspaceEditOutcome {
	if rootPath == "" {
		return WorkspaceEditOutcome{Failure: "no_workspace"}
	}
	clean := filepath.FromSlash(request.Path)
	targetAbs := filepath.Join(rootPath, clean)
	snap, loadErr := workspace.LoadWorkspaceMarkdown(rootPath, clean)
	if errors.Is(loadErr, os.ErrNotExist) {
		if !request.CreateIfMissing {
			return WorkspaceEditOutcome{Failure: "not_found"}
		}
		root, _, err := OpenWorkspaceRoot(rootPath)
		if err != nil {
			return WorkspaceEditOutcome{Failure: "workspace_unavailable"}
		}
		err = ChangesetSafePath(root, clean)
		root.Close()
		if err != nil {
			return WorkspaceEditOutcome{Failure: "invalid_target"}
		}
		proposal := editproposal.Proposal{Start: request.Start, End: request.End, BaseHash: request.BaseHash, OriginalText: request.OriginalText, ProposedText: request.ProposedText}
		_, _, replacement, err := editproposal.TargetRange("", proposal, editproposal.ModeReplace, "\n")
		if err != nil {
			return WorkspaceEditOutcome{Failure: ProposalFailure(err)}
		}
		if !utf8.ValidString(replacement) || strings.ContainsRune(replacement, '\x00') || len(replacement) > workspace.MaxDocumentSize {
			return WorkspaceEditOutcome{Failure: "invalid_proposal"}
		}
		return WorkspaceEditOutcome{Create: true, RelSlash: request.Path, AbsPath: targetAbs, Replacement: replacement}
	}
	if loadErr != nil {
		return WorkspaceEditOutcome{Failure: "invalid_target"}
	}
	body := snap.Text
	if tab != nil {
		if state := tab(targetAbs); state.Open {
			if state.Composing {
				return WorkspaceEditOutcome{Failure: "document_composing"}
			}
			body = state.Body
		}
	}
	check := editproposal.Proposal{Start: request.Start, End: request.End, BaseHash: request.BaseHash, OriginalText: request.OriginalText, ProposedText: request.ProposedText}
	if _, _, _, err := editproposal.TargetRange(body, check, editproposal.ModeReplace, snap.Newline); err != nil {
		return WorkspaceEditOutcome{Failure: ProposalFailure(err)}
	}
	return WorkspaceEditOutcome{RelSlash: request.Path, AbsPath: targetAbs}
}

// ResolveChangeset validates and resolves every file of a workspace changeset.
func ResolveChangeset(rootPath string, request ChangesetRequest, tab func(absPath string) TabState) ([]ResolvedChangesetItem, string) {
	if rootPath == "" {
		return nil, "no_workspace"
	}
	rootHandle, _, err := OpenWorkspaceRoot(rootPath)
	if err != nil {
		return nil, "workspace_unavailable"
	}
	defer rootHandle.Close()
	items := make([]ResolvedChangesetItem, 0, len(request.Items))
	for _, entry := range request.Items {
		clean := filepath.FromSlash(entry.Path)
		if err := ChangesetSafePath(rootHandle, clean); err != nil {
			return nil, "invalid_target"
		}
		fullDest := filepath.Join(rootPath, clean)
		var currentBody string
		exists, fromOpenTab := false, false
		if tab != nil {
			if state := tab(fullDest); state.Open {
				if state.Composing {
					return nil, "document_composing"
				}
				if state.ReadOnly {
					return nil, "read_only_document"
				}
				currentBody = state.Body
				exists, fromOpenTab = true, true
			}
		}
		if !exists {
			info, statErr := rootHandle.Lstat(clean)
			if statErr != nil {
				if !errors.Is(statErr, os.ErrNotExist) {
					return nil, "read_failed"
				}
				if !entry.CreateIfMissing {
					return nil, "not_found"
				}
			} else {
				if !info.Mode().IsRegular() || info.Size() > workspace.MaxDocumentSize {
					return nil, "read_only_document"
				}
				raw, readErr := ReadWorkspaceFileVersion(rootHandle, clean, info)
				if readErr != nil || !utf8.Valid(raw) {
					return nil, "read_failed"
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
				return nil, "document_conflict"
			}
		} else if entry.OriginalText != "" {
			return nil, "document_conflict"
		}
		items = append(items, ResolvedChangesetItem{
			RelSlash: entry.Path, AbsPath: fullDest, OriginalText: currentBody,
			ProposedText:    strings.TrimPrefix(entry.ProposedText, "\xef\xbb\xbf"),
			CreateIfMissing: entry.CreateIfMissing, FromOpenTab: fromOpenTab,
		})
	}
	return items, ""
}

// OpenWorkspaceRoot opens a verified os.Root for path, confirming the opened
// directory is the same file as the lstat snapshot to defeat root swaps.
func OpenWorkspaceRoot(path string) (*os.Root, os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		return nil, nil, ErrExportPath
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, nil, ErrExportPath
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		root.Close()
		return nil, nil, ErrExportPath
	}
	return root, opened, nil
}

// ChangesetSafePath rejects symlinks and non-local paths within root.
func ChangesetSafePath(root *os.Root, relative string) error {
	if !filepath.IsLocal(relative) {
		return os.ErrPermission
	}
	path := "."
	for _, component := range strings.Split(filepath.ToSlash(relative), "/") {
		path = filepath.Join(path, component)
		info, err := root.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return os.ErrPermission
		}
	}
	return nil
}

// ExportComponents validates an export relative path and returns its components.
func ExportComponents(relative, format string) []string {
	path := filepath.ToSlash(relative)
	if !filepath.IsLocal(relative) || !fs.ValidPath(path) || filepath.Ext(path) != "."+format {
		return nil
	}
	parts := strings.Split(path, "/")
	for _, part := range parts {
		stem, _, _ := strings.Cut(part, ".")
		if part == "." || strings.TrimRight(part, ". ") != part || strings.ContainsAny(part, `<>:"\|?*`) || strings.ContainsFunc(part, unicode.IsControl) || reservedName.MatchString(strings.TrimRight(stem, " ")) {
			return nil
		}
	}
	return parts
}

// CheckExportDestination verifies intermediate directories and that the
// destination does not already exist.
func CheckExportDestination(root *os.Root, parts []string, create bool) error {
	for depth := 1; depth < len(parts); depth++ {
		prefix := filepath.Join(parts[:depth]...)
		info, err := root.Lstat(prefix)
		if errors.Is(err, os.ErrNotExist) {
			if !create {
				return nil
			}
			if err := root.Mkdir(prefix, 0755); err != nil && !errors.Is(err, os.ErrExist) {
				return ErrExportPath
			}
			info, err = root.Lstat(prefix)
		}
		if err != nil || info.Mode().Type() != os.ModeDir {
			return ErrExportPath
		}
	}
	if _, err := root.Lstat(filepath.Join(parts...)); err == nil {
		return ErrExportExist
	} else if !errors.Is(err, os.ErrNotExist) {
		return ErrExportPath
	}
	return nil
}

// PublishExport atomically creates the approved export destination.
func PublishExport(root *os.Root, parts []string, data []byte) error {
	if err := CheckExportDestination(root, parts, true); err != nil {
		return err
	}
	destination := filepath.Join(parts...)
	file, err := root.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if errors.Is(err, os.ErrExist) {
		return ErrExportExist
	}
	if err != nil {
		return errors.New("export_write_failed")
	}
	_, writeErr := file.Write(data)
	syncErr := file.Sync()
	closeErr := file.Close()
	if writeErr != nil || syncErr != nil || closeErr != nil {
		root.Remove(destination)
		return errors.New("export_write_failed")
	}
	return nil
}

func parseProposeEdit(args map[string]json.RawMessage) (ProposeEditRequest, string) {
	if len(args) != 5 {
		return ProposeEditRequest{}, "invalid_arguments"
	}
	start, startErr := mcpserver.DecodeInt(args["start"])
	end, endErr := mcpserver.DecodeInt(args["end"])
	baseHash, hashOK := mcpString(args, "baseHash")
	original, originalOK := mcpString(args, "originalText")
	proposed, proposedOK := mcpString(args, "proposedText")
	if startErr != nil || endErr != nil || !hashOK || !originalOK || !proposedOK {
		return ProposeEditRequest{}, "invalid_arguments"
	}
	return ProposeEditRequest{Start: start, End: end, BaseHash: baseHash, OriginalText: original, ProposedText: proposed}, ""
}

func parseProposeWorkspaceEdit(args map[string]json.RawMessage) (ProposeWorkspaceEditRequest, string) {
	if !mcpKeys(args, "path", "start", "end", "baseHash", "originalText", "proposedText", "createIfMissing") {
		return ProposeWorkspaceEditRequest{}, "invalid_arguments"
	}
	relPath, pathOK := mcpString(args, "path")
	start, startErr := mcpserver.DecodeInt(args["start"])
	end, endErr := mcpserver.DecodeInt(args["end"])
	baseHash, hashOK := mcpString(args, "baseHash")
	original, originalOK := mcpString(args, "originalText")
	proposed, proposedOK := mcpString(args, "proposedText")
	if !pathOK || startErr != nil || endErr != nil || !hashOK || !originalOK || !proposedOK {
		return ProposeWorkspaceEditRequest{}, "invalid_arguments"
	}
	createIfMissing := false
	if rawCreate, exists := args["createIfMissing"]; exists {
		if json.Unmarshal(rawCreate, &createIfMissing) != nil {
			return ProposeWorkspaceEditRequest{}, "invalid_arguments"
		}
	}
	clean := filepath.Clean(filepath.FromSlash(relPath))
	if !filepath.IsLocal(clean) || !workspace.IsMarkdown(clean) {
		return ProposeWorkspaceEditRequest{}, "markdown_required"
	}
	if !VisiblePath(clean) {
		return ProposeWorkspaceEditRequest{}, "invalid_target"
	}
	return ProposeWorkspaceEditRequest{
		Path: filepath.ToSlash(clean), Start: start, End: end, BaseHash: baseHash,
		OriginalText: original, ProposedText: proposed, CreateIfMissing: createIfMissing,
	}, ""
}

func parseChangeset(args map[string]json.RawMessage) (ChangesetRequest, string) {
	if !mcpKeys(args, "title", "changes") {
		return ChangesetRequest{}, "invalid_arguments"
	}
	title := ""
	if _, hasTitle := args["title"]; hasTitle {
		value, ok := mcpString(args, "title")
		if !ok {
			return ChangesetRequest{}, "invalid_arguments"
		}
		title = strings.TrimSpace(value)
	}
	rawChanges, ok := args["changes"]
	if !ok || len(rawChanges) == 0 {
		return ChangesetRequest{}, "invalid_arguments"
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
		return ChangesetRequest{}, "invalid_arguments"
	}
	items := make([]ChangesetItem, 0, len(parsed))
	seen := make(map[string]bool, len(parsed))
	for _, entry := range parsed {
		clean := filepath.Clean(filepath.FromSlash(entry.Path))
		if !VisiblePath(clean) || !workspace.IsMarkdown(clean) {
			return ChangesetRequest{}, "markdown_required"
		}
		relSlash := filepath.ToSlash(clean)
		if seen[strings.ToLower(relSlash)] {
			return ChangesetRequest{}, "duplicate_path"
		}
		seen[strings.ToLower(relSlash)] = true
		if !utf8.ValidString(entry.ProposedText) || strings.ContainsRune(entry.ProposedText, '\x00') || len(entry.ProposedText) > workspace.MaxDocumentSize {
			return ChangesetRequest{}, "invalid_proposal"
		}
		items = append(items, ChangesetItem{
			Path: relSlash, OriginalText: entry.OriginalText, ProposedText: entry.ProposedText, CreateIfMissing: entry.CreateIfMissing,
		})
	}
	return ChangesetRequest{Title: title, Items: items}, ""
}

func parseExport(args map[string]json.RawMessage) (ExportRequest, string) {
	format, formatOK := mcpString(args, "format")
	path, pathOK := mcpString(args, "relativePath")
	if !formatOK || !pathOK || (format != "pdf" && format != "html" && format != "docx") || !mcpKeys(args, "format", "relativePath", "includeTOC", "showHeader", "footerPageNumbers", "preset") {
		return ExportRequest{}, "invalid_arguments"
	}
	if format != "pdf" && len(args) != 2 {
		return ExportRequest{}, "pdf_options_require_pdf"
	}
	if len(ExportComponents(path, format)) == 0 {
		return ExportRequest{}, ErrExportPath.Error()
	}
	request := ExportRequest{Format: format, RelativePath: path}
	if format == "pdf" {
		for name, target := range map[string]**bool{
			"includeTOC": &request.IncludeTOC, "showHeader": &request.ShowHeader, "footerPageNumbers": &request.FooterPageNumbers,
		} {
			raw, exists := args[name]
			if !exists {
				continue
			}
			if string(raw) != "true" && string(raw) != "false" {
				return ExportRequest{}, "invalid_pdf_options"
			}
			var value bool
			if json.Unmarshal(raw, &value) != nil {
				return ExportRequest{}, "invalid_pdf_options"
			}
			*target = &value
		}
		if _, exists := args["preset"]; exists {
			preset, ok := mcpString(args, "preset")
			if !ok || !slices.Contains(exportPresets, preset) {
				return ExportRequest{}, "invalid_pdf_options"
			}
			request.Preset = &preset
		}
	}
	return request, ""
}

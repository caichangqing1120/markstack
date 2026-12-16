package main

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

	"markstack/internal/editproposal"
	"markstack/internal/exportdocx"
	"markstack/internal/exporthtml"
	"markstack/internal/exportpdf"
	"markstack/internal/workspace"
)

var (
	mcpPDFFields       = []string{"includeTOC", "showHeader", "footerPageNumbers", "preset"}
	mcpPDFPresets      = []string{"", "standard", "compact", "academic"}
	mcpReservedName    = regexp.MustCompile(`(?i)^(?:CON|PRN|AUX|NUL|CONIN\$|CONOUT\$|(?:COM|LPT)[0-9¹²³])$`)
	errMCPExportPath   = errors.New("invalid_export_path")
	errMCPExportExists = errors.New("export_target_exists")
)

func mcpExportSchema() mcpObject {
	properties := mcpObject{
		"format":       mcpObject{"type": "string", "enum": []string{"pdf", "html", "docx"}},
		"relativePath": mcpObject{"type": "string", "minLength": 1},
		"includeTOC":   mcpType("boolean"), "showHeader": mcpType("boolean"), "footerPageNumbers": mcpType("boolean"),
		"preset": mcpObject{"type": "string", "enum": mcpPDFPresets},
	}
	schema := mcpSchema(properties, "format", "relativePath")
	var choices []mcpObject
	for _, format := range []string{"pdf", "html", "docx"} {
		entry := mcpObject{"properties": mcpObject{
			"format": mcpObject{"const": format}, "relativePath": mcpObject{"pattern": `\.` + format + `$`},
		}}
		if format != "pdf" {
			var forbidden []mcpObject
			for _, name := range mcpPDFFields {
				forbidden = append(forbidden, mcpObject{"required": []string{name}})
			}
			entry["not"] = mcpObject{"anyOf": forbidden}
		}
		choices = append(choices, entry)
	}
	schema["oneOf"] = choices
	return schema
}

func (c mcpCoordinator) queueExport(args mcpArguments) mcpSnapshot {
	state := c.state
	format, formatOK := mcpString(args, "format")
	path, pathOK := mcpString(args, "relativePath")
	if !formatOK || !pathOK || (format != "pdf" && format != "html" && format != "docx") || !mcpKeys(args, "format", "relativePath", "includeTOC", "showHeader", "footerPageNumbers", "preset") {
		return mcpSnapshot{failure: "invalid_arguments"}
	}
	if format != "pdf" && len(args) != 2 {
		return mcpSnapshot{failure: "pdf_options_require_pdf"}
	}
	parts := mcpExportComponents(path, format)
	if len(parts) == 0 {
		return mcpSnapshot{failure: errMCPExportPath.Error()}
	}
	request := editproposal.ExportRequest{Format: format, RelativePath: path, Status: editproposal.StatusPending, CreatedAt: time.Now()}
	if format == "pdf" {
		request.IncludeTOC, request.ShowHeader = !state.preferences.HidePDFTOC, state.preferences.PDFHeader
		request.FooterPageNumbers, request.Preset = state.preferences.PDFFooter, state.preferences.PDFPreset
		for name, target := range map[string]*bool{
			"includeTOC": &request.IncludeTOC, "showHeader": &request.ShowHeader, "footerPageNumbers": &request.FooterPageNumbers,
		} {
			if raw, exists := args[name]; exists && ((string(raw) != "true" && string(raw) != "false") || json.Unmarshal(raw, target) != nil) {
				return mcpSnapshot{failure: "invalid_pdf_options"}
			}
		}
		if _, exists := args["preset"]; exists {
			preset, ok := mcpString(args, "preset")
			if !ok || !slices.Contains(mcpPDFPresets, preset) {
				return mcpSnapshot{failure: "invalid_pdf_options"}
			}
			request.Preset = preset
		}
	}
	rootPath := state.session.Root
	if rootPath == "" {
		return mcpSnapshot{failure: "no_workspace"}
	}
	current := state.session.Current()
	if current == nil {
		return mcpSnapshot{failure: "no_active_document"}
	}
	if c.documentComposing(current) {
		return mcpSnapshot{failure: "document_composing"}
	}
	request.ID, request.DocumentID = newMCPRequestID(), current.ID
	request.Generation, request.Path = state.documentGeneration(current), current.Path
	if err := state.aiCtrl().proposalDocumentError(request.DocumentID, request.Generation, request.Path); err != nil {
		return mcpSnapshot{failure: mcpProposalError(err)}
	}
	root, rootInfo, err := openMCPExportRoot(rootPath)
	if err != nil {
		return mcpSnapshot{failure: err.Error()}
	}
	defer root.Close()
	if err := checkMCPExportDestination(root, parts, false); err != nil {
		return mcpSnapshot{failure: err.Error()}
	}
	confirm := func(accepted editproposal.ExportRequest) error {
		return c.confirmExport(rootPath, rootInfo, accepted)
	}
	if err := state.aiCtrl().queueExportRequest(request, confirm, nil); err != nil {
		return mcpSnapshot{failure: mcpProposalError(err)}
	}
	return mcpSnapshot{value: mcpObject{"requestId": request.ID, "status": request.Status}}
}

func (c mcpCoordinator) confirmExport(rootPath string, rootInfo os.FileInfo, request editproposal.ExportRequest) error {
	state := c.state
	if !state.ai.config.ServerAllowWrite {
		return errors.New("write_disabled")
	}
	current := state.session.Current()
	if current == nil || state.session.Root != rootPath || current.ID != request.DocumentID || state.documentGeneration(current) != request.Generation || current.Path != request.Path || current.ReadOnly() {
		return editproposal.ErrStaleDocument
	}
	if c.documentComposing(current) {
		return errors.New("document_composing")
	}
	parts := mcpExportComponents(request.RelativePath, request.Format)
	if len(parts) == 0 {
		return errMCPExportPath
	}
	root, opened, err := openMCPExportRoot(rootPath)
	if err != nil {
		return err
	}
	defer root.Close()
	if !os.SameFile(rootInfo, opened) {
		return errMCPExportPath
	}
	if err := checkMCPExportDestination(root, parts, false); err != nil {
		return err
	}
	if err := checkTemplateOutput(state, filepath.Join(rootPath, request.RelativePath)); err != nil {
		return errMCPExportPath
	}
	loadImage := func(relative string) ([]byte, error) {
		if current.Path == "" {
			return nil, os.ErrNotExist
		}
		return workspace.ReadAsset(rootPath, current.Path, current.SavedLocation(), relative)
	}
	source := state.expandDocumentBytesForExport(current, []byte(current.Editor.CommittedString()))
	bibPreset := state.preferences.PDFPreset
	if request.Format == "pdf" && request.Preset != "" {
		bibPreset = request.Preset
	}
	source = expandWorkspaceBibTeXWithPreset(state, current, source, bibPreset)
	var data []byte
	profile := state.preferences.ExportTemplates.Set(request.Format).Current()
	switch request.Format {
	case "pdf":
		font, fontErr := loadPDFFont()
		if fontErr != nil {
			return errors.New("pdf_font_unavailable")
		}
		options, _ := buildPDFExportOptions(state.preferences, current.Title, request.IncludeTOC, request.ShowHeader, request.FooterPageNumbers, request.Preset)
		options.Template, err = loadPDFTemplate(profile)
		if err != nil {
			return errors.New("export_template_unavailable")
		}
		data, err = exportpdf.RenderMarkdownWithOptions(source, loadImage, font, options)
	case "html":
		tpl, loadErr := loadHTMLTemplate(profile)
		if loadErr != nil {
			return errors.New("export_template_unavailable")
		}
		data, err = exporthtml.RenderMarkdownWithOptions(source, loadImage, exporthtml.Options{
			Template:         tpl,
			BodyFont:         state.preferences.BodyFont,
			CJKVisualSpacing: state.preferences.CJKVisualSpacing,
			PunctCompression: state.preferences.EffectivePunctCompression(),
		})
	case "docx":
		ref, loadErr := loadWordTemplate(profile)
		if loadErr != nil {
			return errors.New("export_template_unavailable")
		}
		data, err = exportdocx.RenderMarkdownWithOptions(source, loadImage, exportdocx.Options{Reference: ref})
	}
	if err != nil {
		return errors.New("export_render_failed")
	}
	if err := publishMCPExport(root, parts, data); err != nil {
		return err
	}
	state.showToast("已确认并导出文档", "Document exported")
	return nil
}

func mcpExportComponents(relative, format string) []string {
	path := filepath.ToSlash(relative)
	if !filepath.IsLocal(relative) || !fs.ValidPath(path) || filepath.Ext(path) != "."+format {
		return nil
	}
	parts := strings.Split(path, "/")
	for _, part := range parts {
		stem, _, _ := strings.Cut(part, ".")
		if part == "." || strings.TrimRight(part, ". ") != part || strings.ContainsAny(part, `<>:"\|?*`) || strings.ContainsFunc(part, unicode.IsControl) || mcpReservedName.MatchString(strings.TrimRight(stem, " ")) {
			return nil
		}
	}
	return parts
}

func openMCPExportRoot(path string) (*os.Root, os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		return nil, nil, errMCPExportPath
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, nil, errMCPExportPath
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		root.Close()
		return nil, nil, errMCPExportPath
	}
	return root, opened, nil
}

func checkMCPExportDestination(root *os.Root, parts []string, create bool) error {
	for depth := 1; depth < len(parts); depth++ {
		prefix := filepath.Join(parts[:depth]...)
		info, err := root.Lstat(prefix)
		if errors.Is(err, os.ErrNotExist) {
			if !create {
				return nil
			}
			if err := root.Mkdir(prefix, 0755); err != nil && !errors.Is(err, os.ErrExist) {
				return errMCPExportPath
			}
			info, err = root.Lstat(prefix)
		}
		if err != nil || info.Mode().Type() != os.ModeDir {
			return errMCPExportPath
		}
	}
	if _, err := root.Lstat(filepath.Join(parts...)); err == nil {
		return errMCPExportExists
	} else if !errors.Is(err, os.ErrNotExist) {
		return errMCPExportPath
	}
	return nil
}

func publishMCPExport(root *os.Root, parts []string, data []byte) error {
	if err := checkMCPExportDestination(root, parts, true); err != nil {
		return err
	}
	destination := filepath.Join(parts...)
	file, err := root.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if errors.Is(err, os.ErrExist) {
		return errMCPExportExists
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

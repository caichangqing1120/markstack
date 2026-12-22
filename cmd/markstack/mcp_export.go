package main

import (
	"errors"
	"os"
	"path/filepath"
	"time"

	"markstack/internal/editproposal"
	"markstack/internal/exportdocx"
	"markstack/internal/exporthtml"
	"markstack/internal/exportpdf"
	"markstack/internal/exporttemplate"
	"markstack/internal/mcpbridge"
	"markstack/internal/publication"
	"markstack/internal/workspace"
)

func openMCPExportRoot(path string) (*os.Root, os.FileInfo, error) {
	return mcpbridge.OpenWorkspaceRoot(path)
}

func (c mcpCoordinator) queueExport(request mcpbridge.ExportRequest) (any, string) {
	state := c.state
	export := editproposal.ExportRequest{Format: request.Format, RelativePath: request.RelativePath, Status: editproposal.StatusPending, CreatedAt: time.Now()}
	if request.Format == "pdf" {
		export.IncludeTOC, export.ShowHeader = !state.preferences.HidePDFTOC, state.preferences.PDFHeader
		export.FooterPageNumbers, export.Preset = state.preferences.PDFFooter, state.preferences.PDFPreset
		if request.IncludeTOC != nil {
			export.IncludeTOC = *request.IncludeTOC
		}
		if request.ShowHeader != nil {
			export.ShowHeader = *request.ShowHeader
		}
		if request.FooterPageNumbers != nil {
			export.FooterPageNumbers = *request.FooterPageNumbers
		}
		if request.Preset != nil {
			export.Preset = *request.Preset
		}
	}
	rootPath := state.session.Root
	if rootPath == "" {
		return nil, "no_workspace"
	}
	current := state.session.Current()
	if current == nil {
		return nil, "no_active_document"
	}
	if c.documentComposing(current) {
		return nil, "document_composing"
	}
	export.ID, export.DocumentID = mcpbridge.NewRequestID(), current.ID
	export.Generation, export.Path = state.documentGeneration(current), current.Path
	if err := state.aiCtrl().proposalDocumentError(export.DocumentID, export.Generation, export.Path); err != nil {
		return nil, mcpbridge.ProposalFailure(err)
	}
	parts := mcpbridge.ExportComponents(export.RelativePath, export.Format)
	root, rootInfo, err := openMCPExportRoot(rootPath)
	if err != nil {
		return nil, err.Error()
	}
	defer root.Close()
	if err := mcpbridge.CheckExportDestination(root, parts, false); err != nil {
		return nil, err.Error()
	}
	confirm := func(accepted editproposal.ExportRequest) error {
		return c.confirmExport(rootPath, rootInfo, accepted)
	}
	if err := state.aiCtrl().queueExportRequest(export, confirm, nil); err != nil {
		return nil, mcpbridge.ProposalFailure(err)
	}
	return mcpObject{"requestId": export.ID, "status": export.Status}, ""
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
	parts := mcpbridge.ExportComponents(request.RelativePath, request.Format)
	if len(parts) == 0 {
		return mcpbridge.ErrExportPath
	}
	root, opened, err := openMCPExportRoot(rootPath)
	if err != nil {
		return err
	}
	defer root.Close()
	if !os.SameFile(rootInfo, opened) {
		return mcpbridge.ErrExportPath
	}
	if err := mcpbridge.CheckExportDestination(root, parts, false); err != nil {
		return err
	}
	if err := publication.ProtectTemplates(state.preferences.ExportTemplates, state.effectiveLocale()).Check(filepath.Join(rootPath, request.RelativePath)); err != nil {
		return mcpbridge.ErrExportPath
	}
	loadImage := func(relative string) ([]byte, error) {
		if current.Path == "" {
			return nil, os.ErrNotExist
		}
		return workspace.ReadAsset(rootPath, current.Path, current.SavedLocation(), relative)
	}
	source := state.session.ExpandDocumentBytesForExport(current, []byte(current.Editor.CommittedString()))
	bibPreset := state.preferences.PDFPreset
	if request.Format == "pdf" && request.Preset != "" {
		bibPreset = request.Preset
	}
	source = publication.ExpandBibliography(state.session.Root, state.effectiveLocale(), current, source, bibPreset)
	var data []byte
	profile := state.preferences.ExportTemplates.Set(request.Format).Current()
	switch request.Format {
	case "pdf":
		font, fontErr := publication.LoadPDFFont()
		if fontErr != nil {
			return errors.New("pdf_font_unavailable")
		}
		options, _ := publication.BuildPDFExportOptions(state.preferences, current.Title, request.IncludeTOC, request.ShowHeader, request.FooterPageNumbers, request.Preset)
		options.Template, err = exporttemplate.LoadPDFTemplate(profile)
		if err != nil {
			return errors.New("export_template_unavailable")
		}
		data, err = exportpdf.RenderMarkdownWithOptions(source, loadImage, font, options)
	case "html":
		tpl, loadErr := exporttemplate.LoadHTMLTemplate(profile)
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
		ref, loadErr := exporttemplate.LoadWordTemplate(profile)
		if loadErr != nil {
			return errors.New("export_template_unavailable")
		}
		data, err = exportdocx.RenderMarkdownWithOptions(source, loadImage, exportdocx.Options{Reference: ref})
	}
	if err != nil {
		return errors.New("export_render_failed")
	}
	if err := mcpbridge.PublishExport(root, parts, data); err != nil {
		return err
	}
	state.showToast("已确认并导出文档", "Document exported")
	return nil
}

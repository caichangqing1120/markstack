package publication

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"markstack/internal/exporthtml"
	"markstack/internal/exporttemplate"
	"markstack/internal/i18n"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

// DirectExport captures the document and output policy at picker confirmation.
// UI job identity and completion hooks stay on the owning window.
type DirectExport struct {
	DocKind    workspace.DocumentKind
	DocTitle   string
	Source     []byte
	Media      ExportMedia
	TargetPath string
	Locale     i18n.Locale
	PDFPreset  string
	Templates  TemplateGuard
}

func (req DirectExport) Local(zh, en string) string {
	return i18n.Legacy(req.Locale, zh, en)
}

type ExportOutcome struct {
	MsgSuffix            string
	RenderErr            error
	WriteRes             workspace.ExportWriteResult
	CanceledBeforeCommit bool
}

func CloneTheme(src *exporthtml.ThemeSnapshot) *exporthtml.ThemeSnapshot {
	if src == nil {
		return nil
	}
	cp := *src
	return &cp
}

// TemplateGuard freezes template and stylesheet paths at preflight, then
// checks for aliases again immediately before writing the final output.
type TemplateGuard struct {
	files  []string
	prefix string
}

func ProtectTemplates(library *session.ExportLibrary, locale i18n.Locale) TemplateGuard {
	if library == nil {
		return TemplateGuard{}
	}
	var files []string
	for _, format := range []string{"docx", "html", "pdf"} {
		for _, profile := range library.Set(format).Items {
			if profile.File != "" {
				files = append(files, profile.File)
			}
			if profile.CSSFile != "" {
				files = append(files, profile.CSSFile)
			}
		}
	}
	return TemplateGuard{files: files, prefix: locale.ExportTemplate("protect")}
}

func (g TemplateGuard) Check(output string) error {
	if len(g.files) == 0 {
		return nil
	}
	info, _ := os.Stat(output)
	cleanOutput := filepath.Clean(output)
	for _, file := range g.files {
		if file == "" {
			continue
		}
		if cleanOutput == filepath.Clean(file) || info != nil && exporttemplate.SameTemplateFile(info, file) {
			return fmt.Errorf("%s: %s", g.prefix, filepath.Base(file))
		}
	}
	return nil
}

// Renderer is bound to a concrete format snapshot before the worker starts.
type Renderer func(ctx context.Context, req DirectExport, source []byte, loadImage func(string) ([]byte, error)) ([]byte, string, error)

type ExportWriter func(context.Context, string, []byte) workspace.ExportWriteResult

func canceledExport(err error) ExportOutcome {
	return ExportOutcome{
		WriteRes:             workspace.ExportWriteResult{State: workspace.ExportUncommitted, Err: err},
		CanceledBeforeCommit: true,
	}
}

func failedRender(err error) ExportOutcome {
	return ExportOutcome{RenderErr: err, WriteRes: workspace.ExportWriteResult{State: workspace.ExportUncommitted, Err: err}}
}

func (g TemplateGuard) commit(ctx context.Context, path string, data []byte, suffix string, write ExportWriter) ExportOutcome {
	if err := ctx.Err(); err != nil {
		return canceledExport(err)
	}
	if err := g.Check(path); err != nil {
		return ExportOutcome{WriteRes: workspace.ExportWriteResult{State: workspace.ExportUncommitted, Err: err}}
	}
	result := write(ctx, path, data)
	return ExportOutcome{MsgSuffix: suffix, WriteRes: result,
		CanceledBeforeCommit: result.State == workspace.ExportUncommitted && errors.Is(result.Err, context.Canceled)}
}

type ExportWorker struct {
	ExpandBibTeX, UseVaultAssets bool
	Render                       Renderer
	Write                        ExportWriter
}

// Execute reads local assets or existing cache entries, renders and checks the
// template target again just before the atomic write. The writer reports
// whether cancellation preceded commitment or the directory sync failed.
func (req DirectExport) Execute(ctx context.Context, worker ExportWorker) ExportOutcome {
	if err := ctx.Err(); err != nil {
		return canceledExport(err)
	}
	source := workspace.ExpandDocumentBytesSnapshot(req.Media.Access.Root, req.Media.Access.Path, req.DocKind, req.Source)
	if worker.ExpandBibTeX {
		source = workspace.ExpandBibTeXSnapshot(req.Media.Access.Root, req.Media.Access.Path, req.DocKind, source, req.PDFPreset, req.Local)
	}
	projected, mediaLoad, err := prepareExportMediaSnapshot(req.Media, source)
	if err != nil {
		return failedRender(err)
	}
	source = projected
	loadImage := mediaLoad
	if !worker.UseVaultAssets {
		loadImage = func(relative string) ([]byte, error) {
			if strings.HasPrefix(relative, "__markstack_media__/") {
				return mediaLoad(relative)
			}
			if req.Media.Access.Path == "" {
				return nil, os.ErrNotExist
			}
			return workspace.ReadAsset(req.Media.Access.Root, req.Media.Access.Path, req.Media.Access.Saved, relative)
		}
	}
	if err := ctx.Err(); err != nil {
		return canceledExport(err)
	}
	data, msgSuffix, renderErr := worker.Render(ctx, req, source, loadImage)
	if err := ctx.Err(); err != nil {
		return canceledExport(err)
	}
	if renderErr != nil {
		return failedRender(renderErr)
	}
	return req.Templates.commit(ctx, req.TargetPath, data, msgSuffix, worker.Write)
}

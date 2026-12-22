package publication

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"markstack/internal/exportdocx"
	"markstack/internal/exporthtml"
	"markstack/internal/exportpdf"
	"markstack/internal/exporttemplate"
	"markstack/internal/i18n"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

type ManuscriptExport struct {
	AsDOCX      bool
	Root        string
	BookTitle   string
	Chapters    []workspace.BinderChapter
	OpenBuffers map[string]string
	Prefs       session.Preferences
	Theme       *exporthtml.ThemeSnapshot
	Template    session.ExportTemplate
	Templates   TemplateGuard
	FontEnvPath string
	TargetPath  string
	Locale      i18n.Locale
	RenderHook  func(ctx context.Context, asDOCX bool, compiled []byte) ([]byte, error)
}

func (snap ManuscriptExport) Local(zh, en string) string {
	return i18n.Legacy(snap.Locale, zh, en)
}

func (snap ManuscriptExport) Execute(ctx context.Context) ExportOutcome {
	if err := ctx.Err(); err != nil {
		return canceledExport(err)
	}
	compiled, err := workspace.CompileManuscriptWithOptions(snap.Root, snap.Chapters, workspace.CompileManuscriptOptions{
		BookTitle:   snap.BookTitle,
		Preset:      snap.Prefs.PDFPreset,
		OpenBuffers: snap.OpenBuffers,
	})
	if err != nil {
		return failedRender(err)
	}
	if err := ctx.Err(); err != nil {
		return canceledExport(err)
	}

	var data []byte
	if snap.RenderHook != nil {
		data, err = snap.RenderHook(ctx, snap.AsDOCX, compiled)
	} else {
		loadAsset := func(relative string) ([]byte, error) {
			return loadWorkspaceRootAssetFromRoot(snap.Root, relative)
		}
		if snap.AsDOCX {
			var ref []byte
			ref, err = exporttemplate.LoadWordTemplate(snap.Template)
			if err == nil {
				data, err = exportdocx.RenderMarkdownWithOptions(compiled, loadAsset, exportdocx.Options{
					Theme:             CloneTheme(snap.Theme),
					Reference:         ref,
					FooterPageNumbers: true,
				})
			}
		} else {
			var font []byte
			font, err = LoadPDFFontFromPath(snap.FontEnvPath)
			if err == nil {
				pdfOpts, _ := BuildPDFExportOptionsWithEnv(
					snap.Prefs,
					snap.BookTitle,
					true,
					snap.Prefs.PDFHeader,
					true,
					snap.Prefs.PDFPreset,
					snap.FontEnvPath,
				)
				pdfOpts.Theme = CloneTheme(snap.Theme)
				pdfOpts.Template, err = exporttemplate.LoadPDFTemplate(snap.Template)
				if err == nil {
					data, err = exportpdf.RenderMarkdownWithOptions(compiled, loadAsset, font, pdfOpts)
					if err != nil {
						err = errors.New(PDFErrorText(snap.Local, snap.Prefs.PDFEmojiFallback, err))
					}
				}
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return canceledExport(err)
	}
	if err != nil {
		return failedRender(err)
	}
	write := workspace.WriteExportPDFContext
	if snap.AsDOCX {
		write = workspace.WriteExportDOCXContext
	}
	return snap.Templates.commit(ctx, snap.TargetPath, data, "", write)
}

func loadWorkspaceRootAssetFromRoot(root, relative string) ([]byte, error) {
	if root == "" {
		return nil, os.ErrNotExist
	}
	anchor := filepath.Join(root, "_binder_anchor.md")
	data, err := workspace.ReadAsset(root, anchor, anchor, relative)
	if err == nil {
		return data, nil
	}
	if resolved, ok := workspace.ResolveWikiLinkTarget(root, "", relative); ok && resolved != "" {
		return workspace.ReadAsset(root, anchor, anchor, resolved)
	}
	return nil, err
}

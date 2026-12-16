package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/app"

	"markstack/internal/session"
	"markstack/internal/workspace"
)

type documentExportSpec struct {
	allowRichHTML  bool
	expandBibTeX   bool
	useVaultAssets bool
	toastRenderErr bool
	unsupportedMsg string
	composingMsg   string
	dialogTitle    string
	defaultExt     string
	nameSuffix     string
	successPrefix  string
	toastZH        string
	toastEN        string
	render         func(current *session.Document, source []byte, loadImage func(string) ([]byte, error)) (data []byte, messageSuffix string, err error)
	write          func(path string, data []byte) error
	onSuccess      func()
}

// runDocumentExport enforces the shared export safety contract across HTML, PDF,
// DOCX, PNG, and share-card exports: kind guard, IME composition guard, pre-render
// and pre-write VerifyDisk checks, asset loading, macro expansion, save picker,
// conflict-aware destination error messages, diagnostics, and status toast.
func runDocumentExport(state *model, pick func(app.SaveFileOptions) (string, error), spec documentExportSpec) {
	current := state.session.Current()
	supported := current != nil && (current.Kind == workspace.MarkdownKind || (spec.allowRichHTML && current.Kind == workspace.RichHTMLKind))
	if !supported {
		state.message = spec.unsupportedMsg
		return
	}
	if state.documentComposing(current) {
		state.message = spec.composingMsg
		return
	}
	if current.Path != "" {
		if err := current.VerifyDisk(); err != nil {
			state.message = err.Error()
			return
		}
	}
	loadImage := func(relative string) ([]byte, error) {
		if current.Path == "" {
			return nil, os.ErrNotExist
		}
		if spec.useVaultAssets {
			return state.readDocumentOrVaultAsset(current, relative)
		}
		return workspace.ReadAsset(state.session.Root, current.Path, current.SavedLocation(), relative)
	}
	source := state.expandDocumentBytesForExport(current, []byte(current.Editor.CommittedString()))
	if spec.expandBibTeX {
		source = state.expandWorkspaceBibTeXForExport(current, source)
	}
	projected, mediaLoad, err := prepareExportMedia(state, current, source)
	if err != nil {
		showFeedback(state, feedbackError, err.Error(), err.Error())
		return
	}
	source = projected
	if spec.useVaultAssets {
		loadImage = mediaLoad
	} else {
		originalLoad := loadImage
		loadImage = func(relative string) ([]byte, error) {
			if strings.HasPrefix(relative, "__markstack_media__/") {
				return mediaLoad(relative)
			}
			return originalLoad(relative)
		}
	}
	data, msgSuffix, err := spec.render(current, source, loadImage)
	if err != nil {
		msg := err.Error()
		state.message = msg
		if spec.toastRenderErr {
			showFeedback(state, feedbackError, msg, msg)
		}
		return
	}
	baseTitle := strings.TrimSuffix(current.Title, filepath.Ext(current.Title))
	path, err := pick(app.SaveFileOptions{
		Title:            spec.dialogTitle,
		SuggestedName:    baseTitle + spec.nameSuffix,
		DefaultExtension: spec.defaultExt,
	})
	if errors.Is(err, app.ErrCanceled) {
		return
	}
	if err != nil {
		state.message = err.Error()
		return
	}
	if current.Path != "" {
		if err := current.VerifyDisk(); err != nil {
			state.message = err.Error()
			return
		}
	}
	if err := checkTemplateOutput(state, path); err != nil {
		state.message = err.Error()
		showFeedback(state, feedbackError, state.message, state.message)
		return
	}
	if err := spec.write(path, data); err != nil {
		errText := err.Error()
		if errors.Is(err, workspace.ErrConflict) {
			errText = state.local("无法覆盖该导出目标（目标不是普通文件或为符号链接）", "Cannot overwrite export target (not a regular file or is a symlink)")
		}
		state.message = errText
		showFeedback(state, feedbackError, errText, errText)
		return
	}
	if spec.onSuccess != nil {
		spec.onSuccess()
	}
	state.message = spec.successPrefix + filepath.Base(path) + msgSuffix
	showFeedback(state, feedbackSuccess, spec.toastZH, spec.toastEN)
}

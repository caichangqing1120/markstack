package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/editorcore"
	"markstack/internal/i18n"
	"markstack/internal/publication"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

var (
	manuscriptBinderScope       = controlTree.ID(page, "manuscript-binder-scope")
	manuscriptBinderBackdropID  = controlTree.ID(page, "manuscript-binder-backdrop")
	manuscriptBinderCloseID     = controlTree.ID(page, "manuscript-binder-close")
	manuscriptBinderTitleID     = controlTree.ID(page, "manuscript-binder-title")
	manuscriptBinderSelectAllID = controlTree.ID(page, "manuscript-binder-select-all")
	manuscriptBinderClearAllID  = controlTree.ID(page, "manuscript-binder-clear-all")
	manuscriptBinderSaveOrderID = controlTree.ID(page, "manuscript-binder-save-order")
	manuscriptBinderAuditID     = controlTree.ID(page, "manuscript-binder-audit")
	manuscriptBinderPreviewID   = controlTree.ID(page, "manuscript-binder-preview")
	manuscriptBinderExportPDFID = controlTree.ID(page, "manuscript-binder-export-pdf")
	manuscriptBinderExportDocID = controlTree.ID(page, "manuscript-binder-export-docx")
	manuscriptBinderToggleIDs   = controlTree.Sub(page, controlTree.Name("manuscript-binder-toggle"))
	manuscriptBinderUpIDs       = controlTree.Sub(page, controlTree.Name("manuscript-binder-up"))
	manuscriptBinderDownIDs     = controlTree.Sub(page, controlTree.Name("manuscript-binder-down"))
	manuscriptBinderAuditRows   = controlTree.Sub(page, controlTree.Name("manuscript-binder-audit-rows"))
)

type manuscriptBinderState struct {
	open           bool
	manifestFile   string
	chapters       []workspace.BinderChapter
	title          *text.Editor
	titleInput     vivaapp.TextInput
	titleRect      ui.Rect
	rowsRect       ui.Rect
	scroll         float32
	extent         float32
	status         string
	exporting      bool
	savePicker     func(vivaapp.SaveFileOptions) (string, error)
	renderHook     func(ctx context.Context, asDOCX bool, compiled []byte) ([]byte, error)
	auditScan      panelScan[workspace.ManuscriptAuditReport]
	auditRunning   bool
	auditReport    workspace.ManuscriptAuditReport
	auditHasReport bool
	auditErr       string
	auditScroll    float32
	auditExtent    float32
	auditRect      ui.Rect
}

func (mb *manuscriptBinderState) ensureTitle(root string, locale i18n.Locale) *text.Editor {
	if mb.title == nil {
		defaultTitle := i18n.Legacy(locale, "项目技术文集", "Project Manuscript")
		if root != "" {
			defaultTitle = filepath.Base(root)
		}
		mb.title = text.NewEditor(defaultTitle)
	}
	return mb.title
}

func (mb *manuscriptBinderState) selectedStats() (count, totalWords, totalCJK, readingMins int) {
	for _, ch := range mb.chapters {
		if !ch.Included {
			continue
		}
		count++
		totalWords += ch.WordCount
		totalCJK += ch.CJKCount
	}
	latinWords := max(0, totalWords-totalCJK)
	readingMins = editorcore.ReadingMinutes(totalCJK, latinWords)
	return count, totalWords, totalCJK, readingMins
}

func (mb *manuscriptBinderState) collectOpenBuffers(state *model) map[string]string {
	if state == nil || state.session.Root == "" {
		return nil
	}
	absRoot, err := filepath.Abs(state.session.Root)
	if err != nil {
		absRoot = state.session.Root
	}
	canonicalRoot := absRoot
	if eval, evalErr := filepath.EvalSymlinks(absRoot); evalErr == nil {
		canonicalRoot = eval
	}
	var out map[string]string
	for _, tab := range state.session.Tabs {
		if tab == nil || tab.Path == "" || tab.Kind != workspace.MarkdownKind || tab.Editor == nil {
			continue
		}
		cleanPath := filepath.Clean(tab.Path)
		rel, relErr := filepath.Rel(absRoot, cleanPath)
		if relErr != nil || !filepath.IsLocal(rel) {
			if evalTab, evalErr := filepath.EvalSymlinks(cleanPath); evalErr == nil {
				rel, relErr = filepath.Rel(canonicalRoot, evalTab)
			}
		}
		if relErr != nil || !filepath.IsLocal(rel) {
			continue
		}
		if out == nil {
			out = make(map[string]string)
		}
		committed := tab.Editor.CommittedString()
		out[filepath.ToSlash(rel)] = committed
		out[cleanPath] = committed
	}
	return out
}

func (mb *manuscriptBinderState) saveOrder(state *model) error {
	if state.session.Root == "" {
		return os.ErrNotExist
	}
	manifestFile := mb.manifestFile
	if manifestFile != "_binder.md" {
		manifestFile = "SUMMARY.md"
	}
	bookTitle := strings.TrimSpace(state.panels.manuscriptBinder.ensureTitle(state.session.Root, state.effectiveLocale()).String())
	if bookTitle == "" {
		bookTitle = filepath.Base(state.session.Root)
	}
	// Preserve previous manifest in local history before overwriting.
	absRoot, err := filepath.Abs(state.session.Root)
	if err != nil {
		mb.status = err.Error()
		state.message = err.Error()
		state.invalidator.Invalidate()
		return err
	}
	canonicalRoot := absRoot
	if eval, evalErr := filepath.EvalSymlinks(absRoot); evalErr == nil {
		canonicalRoot = eval
	}
	rootHandle, openErr := os.OpenRoot(canonicalRoot)
	if openErr != nil {
		mb.status = openErr.Error()
		state.message = openErr.Error()
		state.invalidator.Invalidate()
		return openErr
	}
	var backupErr error
	if info, statErr := rootHandle.Lstat(manifestFile); statErr == nil && info.Mode()&os.ModeSymlink == 0 && info.Mode().IsRegular() {
		prevBytes, readErr := rootHandle.ReadFile(manifestFile)
		if readErr != nil {
			backupErr = fmt.Errorf("read %s for local history: %w", manifestFile, readErr)
		} else if len(prevBytes) > 0 {
			if state.persistence.snapshots.Dir == "" {
				backupErr = fmt.Errorf("local history unavailable for %s", manifestFile)
			} else if _, snapErr := state.persistence.snapshots.RecordWithReason(
				filepath.Join(state.session.Root, manifestFile),
				prevBytes,
				session.SnapshotReasonBeforeRestore,
			); snapErr != nil {
				backupErr = fmt.Errorf("record local history for %s: %w", manifestFile, snapErr)
			}
		}
	} else if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		backupErr = fmt.Errorf("stat %s for local history: %w", manifestFile, statErr)
	}
	_ = rootHandle.Close()
	if backupErr != nil {
		mb.status = backupErr.Error()
		state.message = backupErr.Error()
		state.invalidator.Invalidate()
		return backupErr
	}
	if err := workspace.SaveBinderManifest(state.session.Root, manifestFile, bookTitle, mb.chapters); err != nil {
		mb.status = err.Error()
		state.message = err.Error()
		state.invalidator.Invalidate()
		return err
	}
	mb.manifestFile = manifestFile
	msg := state.local("已保存 ", "Saved ") + manifestFile
	mb.status = msg
	state.message = msg
	state.showToast(msg, msg)
	state.invalidator.Invalidate()
	return nil
}

func (mb *manuscriptBinderState) openPreview(state *model) error {
	if state.session.Root == "" {
		return os.ErrNotExist
	}
	if state.panels.includedBinderCount() == 0 {
		msg := state.local("请至少勾选一个章节再导出", "Select at least one chapter to export")
		mb.status = msg
		state.message = msg
		state.invalidator.Invalidate()
		return errors.New(msg)
	}
	bookTitle := strings.TrimSpace(state.panels.manuscriptBinder.ensureTitle(state.session.Root, state.effectiveLocale()).String())
	if bookTitle == "" {
		bookTitle = filepath.Base(state.session.Root)
	}
	if err := state.panels.publication.openManuscript(state, state.session.Root, bookTitle, mb.chapters); err != nil {
		mb.status = err.Error()
		state.message = err.Error()
		state.invalidator.Invalidate()
		return err
	}
	return nil
}

func (mb *manuscriptBinderState) prepareExportSnapshot(state *model, asDOCX bool, pick func(vivaapp.SaveFileOptions) (string, error)) (publication.ManuscriptExport, bool, error) {
	if state.session.Root == "" {
		return publication.ManuscriptExport{}, false, os.ErrNotExist
	}
	if state.panels.includedBinderCount() == 0 {
		msg := state.local("请至少勾选一个章节再导出", "Select at least one chapter to export")
		mb.status = msg
		state.message = msg
		return publication.ManuscriptExport{}, false, errors.New(msg)
	}
	ext := "pdf"
	dialogTitle := state.local("导出多章合订 PDF", "Export Compiled PDF")
	if asDOCX {
		ext = "docx"
		dialogTitle = state.local("导出多章合订 DOCX", "Export Compiled DOCX")
	}
	coord := directExportCoordinator{state: state}
	if err := coord.preflightTemplate(ext); err != nil {
		mb.status = err.Error()
		state.message = err.Error()
		return publication.ManuscriptExport{}, false, err
	}
	bookTitle := strings.TrimSpace(state.panels.manuscriptBinder.ensureTitle(state.session.Root, state.effectiveLocale()).String())
	if bookTitle == "" {
		bookTitle = filepath.Base(state.session.Root)
	}
	if pick == nil {
		pick = mb.savePicker
	}
	if pick == nil {
		pick = vivaapp.SaveFile
	}
	outPath, err := pick(vivaapp.SaveFileOptions{
		Title:            dialogTitle,
		SuggestedName:    bookTitle + "." + ext,
		DefaultExtension: ext,
	})
	if errors.Is(err, vivaapp.ErrCanceled) {
		return publication.ManuscriptExport{}, true, nil
	}
	if err != nil {
		mb.status = err.Error()
		state.message = err.Error()
		return publication.ManuscriptExport{}, false, err
	}
	if strings.TrimSpace(outPath) == "" {
		msg := state.local("导出路径不能为空", "Export path cannot be empty")
		mb.status = msg
		state.message = msg
		showFeedback(state, feedbackError, msg, msg)
		return publication.ManuscriptExport{}, false, errors.New(msg)
	}
	templates := publication.ProtectTemplates(state.preferences.ExportTemplates, state.effectiveLocale())
	if err := templates.Check(outPath); err != nil {
		mb.status = err.Error()
		state.message = err.Error()
		showFeedback(state, feedbackError, err.Error(), err.Error())
		return publication.ManuscriptExport{}, false, err
	}
	prefs := state.preferences
	prefs.ExportTemplates = nil
	snap := publication.ManuscriptExport{
		AsDOCX:      asDOCX,
		Root:        state.session.Root,
		BookTitle:   bookTitle,
		Chapters:    slices.Clone(mb.chapters),
		OpenBuffers: mb.collectOpenBuffers(state),
		Prefs:       prefs,
		Theme:       publication.CloneTheme(exportThemeSnapshot(state)),
		Template:    state.preferences.ExportTemplates.Set(ext).Current(),
		Templates:   templates,
		FontEnvPath: os.Getenv("MARKSTACK_PDF_FONT"),
		TargetPath:  outPath,
		Locale:      state.effectiveLocale(),
		RenderHook:  mb.renderHook,
	}
	return snap, false, nil
}

func (mb *manuscriptBinderState) applyExportOutcome(state *model, snap publication.ManuscriptExport, outcome publication.ExportOutcome) error {
	mb.exporting = false
	switch outcome.WriteRes.State {
	case workspace.ExportCommitted:
		var msg string
		if snap.AsDOCX {
			msg = state.local("已导出多章合订 DOCX：", "Exported compiled DOCX: ") + filepath.Base(snap.TargetPath)
			if state.aux.diag != nil {
				state.aux.diag.IncExportDOCX()
			}
			showFeedback(state, feedbackSuccess, "已导出 DOCX", "Exported DOCX")
		} else {
			msg = state.local("已导出多章合订 PDF：", "Exported compiled PDF: ") + filepath.Base(snap.TargetPath)
			if state.aux.diag != nil {
				state.aux.diag.IncExportPDF()
			}
			showFeedback(state, feedbackSuccess, "已导出 PDF", "Exported PDF")
		}
		mb.status = msg
		state.message = msg
		return nil
	case workspace.ExportCommittedDirSyncFailed:
		if state.aux.diag != nil {
			if snap.AsDOCX {
				state.aux.diag.IncExportDOCX()
			} else {
				state.aux.diag.IncExportPDF()
			}
		}
		warn := fmt.Sprintf(
			state.local("已写入 %s，但父目录同步失败：%v", "Exported %s, but parent directory sync failed: %v"),
			filepath.Base(snap.TargetPath),
			outcome.WriteRes.Err,
		)
		mb.status = warn
		state.message = warn
		showFeedback(state, feedbackWarning, "导出文件已写入，但目录同步失败", "Export written, but directory sync failed")
		return nil
	default:
		if outcome.CanceledBeforeCommit {
			msg := state.local("已取消导出", "Export canceled")
			mb.status = msg
			state.message = msg
			return outcome.WriteRes.Err
		}
		if outcome.RenderErr != nil {
			msg := outcome.RenderErr.Error()
			mb.status = msg
			state.message = msg
			showFeedback(state, feedbackError, msg, msg)
			return outcome.RenderErr
		}
		if outcome.WriteRes.Err != nil {
			errText := outcome.WriteRes.Err.Error()
			if errors.Is(outcome.WriteRes.Err, workspace.ErrConflict) {
				errText = state.local("无法覆盖该导出目标（目标不是普通文件或为符号链接）", "Cannot overwrite export target (not a regular file or is a symlink)")
			}
			mb.status = errText
			state.message = errText
			showFeedback(state, feedbackError, errText, errText)
			return outcome.WriteRes.Err
		}
		return nil
	}
}

func (mb *manuscriptBinderState) startExport(state *model, asDOCX bool, pick func(vivaapp.SaveFileOptions) (string, error)) error {
	if directExports.active(state) != nil {
		msg := state.local("当前窗口已有正在进行的导出任务，请等待完成", "An export is already in progress in this window")
		mb.status = msg
		state.message = msg
		showFeedback(state, feedbackWarning, msg, msg)
		return errors.New(msg)
	}
	snap, canceled, err := mb.prepareExportSnapshot(state, asDOCX, pick)
	if err != nil || canceled {
		return err
	}
	jobID := directExportNextID.Add(1)
	ctx, cancel := context.WithCancel(context.Background())
	job := &directExportJob{
		id:         jobID,
		cancel:     cancel,
		workerDone: make(chan struct{}),
		settledUI:  make(chan struct{}),
	}
	if !directExports.tryRegister(state, job) {
		cancel()
		msg := state.local("当前窗口已有正在进行的导出任务，请等待完成", "An export is already in progress in this window")
		mb.status = msg
		state.message = msg
		showFeedback(state, feedbackWarning, msg, msg)
		return errors.New(msg)
	}
	mb.exporting = true
	mb.status = state.local("正在导出多章合订文件…", "Exporting compiled manuscript…")
	state.invalidator.Invalidate()

	coord := directExportCoordinator{state: state}
	go func() {
		defer close(job.workerDone)
		defer cancel()
		outcome := snap.Execute(ctx)
		coord.deliverSettlement(job, func() {
			_ = mb.applyExportOutcome(state, snap, outcome)
		})
	}()
	return nil
}

func (state *studioPanelsState) includedBinderCount() int {
	n := 0
	for _, ch := range state.manuscriptBinder.chapters {
		if ch.Included {
			n++
		}
	}
	return n
}

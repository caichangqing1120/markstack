package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/editorcore"
	"markstack/internal/exportdocx"
	"markstack/internal/exporthtml"
	"markstack/internal/exportpdf"
	"markstack/internal/i18n"
	"markstack/internal/icons"
	"markstack/internal/markdownsyntax"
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
	manuscriptBinderPreviewID   = controlTree.ID(page, "manuscript-binder-preview")
	manuscriptBinderExportPDFID = controlTree.ID(page, "manuscript-binder-export-pdf")
	manuscriptBinderExportDocID = controlTree.ID(page, "manuscript-binder-export-docx")
	manuscriptBinderToggleIDs   = controlTree.Sub(page, controlTree.Name("manuscript-binder-toggle"))
	manuscriptBinderUpIDs       = controlTree.Sub(page, controlTree.Name("manuscript-binder-up"))
	manuscriptBinderDownIDs     = controlTree.Sub(page, controlTree.Name("manuscript-binder-down"))
)

type manuscriptBinderState struct {
	open         bool
	manifestFile string
	chapters     []workspace.BinderChapter
	title        *text.Editor
	titleInput   app.TextInput
	titleRect    ui.Rect
	rowsRect     ui.Rect
	scroll       float32
	extent       float32
	status       string
	exporting    bool
	savePicker   func(app.SaveFileOptions) (string, error)
	renderHook   func(ctx context.Context, asDOCX bool, compiled []byte) ([]byte, error)
}

type manuscriptExportSnapshot struct {
	asDOCX                bool
	root                  string
	bookTitle             string
	chapters              []workspace.BinderChapter
	openBuffers           map[string]string
	prefs                 session.Preferences
	theme                 *exporthtml.ThemeSnapshot
	template              session.ExportTemplate
	templateFiles         []string
	templateProtectPrefix string
	fontEnvPath           string
	targetPath            string
	locale                i18n.Locale
	renderHook            func(ctx context.Context, asDOCX bool, compiled []byte) ([]byte, error)
}

func (snap manuscriptExportSnapshot) local(zh, en string) string {
	return i18n.Legacy(snap.locale, zh, en)
}

func (snap manuscriptExportSnapshot) execute(ctx context.Context) directExportOutcome {
	if ctx.Err() != nil {
		return directExportOutcome{
			writeRes:             workspace.ExportWriteResult{State: workspace.ExportUncommitted, Err: ctx.Err()},
			canceledBeforeCommit: true,
		}
	}
	compiled, err := workspace.CompileManuscriptWithOptions(snap.root, snap.chapters, workspace.CompileManuscriptOptions{
		BookTitle:   snap.bookTitle,
		Preset:      snap.prefs.PDFPreset,
		OpenBuffers: snap.openBuffers,
	})
	if err != nil {
		return directExportOutcome{
			renderErr: err,
			writeRes:  workspace.ExportWriteResult{State: workspace.ExportUncommitted, Err: err},
		}
	}
	if ctx.Err() != nil {
		return directExportOutcome{
			writeRes:             workspace.ExportWriteResult{State: workspace.ExportUncommitted, Err: ctx.Err()},
			canceledBeforeCommit: true,
		}
	}

	var data []byte
	if snap.renderHook != nil {
		data, err = snap.renderHook(ctx, snap.asDOCX, compiled)
	} else {
		loadAsset := func(relative string) ([]byte, error) {
			return loadWorkspaceRootAssetFromRoot(snap.root, relative)
		}
		if snap.asDOCX {
			var ref []byte
			ref, err = loadWordTemplate(snap.template)
			if err == nil {
				data, err = exportdocx.RenderMarkdownWithOptions(compiled, loadAsset, exportdocx.Options{
					Theme:             cloneThemeSnapshot(snap.theme),
					Reference:         ref,
					FooterPageNumbers: true,
				})
			}
		} else {
			var font []byte
			font, err = loadPDFFontFromPath(snap.fontEnvPath)
			if err == nil {
				pdfOpts, _ := buildPDFExportOptionsWithEnv(
					snap.prefs,
					snap.bookTitle,
					true,
					snap.prefs.PDFHeader,
					true,
					snap.prefs.PDFPreset,
					snap.fontEnvPath,
				)
				pdfOpts.Theme = cloneThemeSnapshot(snap.theme)
				pdfOpts.Template, err = loadPDFTemplate(snap.template)
				if err == nil {
					data, err = exportpdf.RenderMarkdownWithOptions(compiled, loadAsset, font, pdfOpts)
					if err != nil {
						err = errors.New(pdfErrorTextWithLocal(snap.local, snap.prefs.PDFEmojiFallback, err))
					}
				}
			}
		}
	}
	if ctx.Err() != nil {
		return directExportOutcome{
			writeRes:             workspace.ExportWriteResult{State: workspace.ExportUncommitted, Err: ctx.Err()},
			canceledBeforeCommit: true,
		}
	}
	if err != nil {
		return directExportOutcome{
			renderErr: err,
			writeRes:  workspace.ExportWriteResult{State: workspace.ExportUncommitted, Err: err},
		}
	}
	if err := checkTemplateOutputFiles(snap.targetPath, snap.templateFiles, snap.templateProtectPrefix); err != nil {
		return directExportOutcome{
			writeRes: workspace.ExportWriteResult{State: workspace.ExportUncommitted, Err: err},
		}
	}
	var writeRes workspace.ExportWriteResult
	if snap.asDOCX {
		writeRes = workspace.WriteExportDOCXContext(ctx, snap.targetPath, data)
	} else {
		writeRes = workspace.WriteExportPDFContext(ctx, snap.targetPath, data)
	}
	canceledBeforeCommit := writeRes.State == workspace.ExportUncommitted && errors.Is(writeRes.Err, context.Canceled)
	return directExportOutcome{
		writeRes:             writeRes,
		canceledBeforeCommit: canceledBeforeCommit,
	}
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

func (state *model) ensureManuscriptTitle() *text.Editor {
	if state.panels.manuscriptBinder.title == nil {
		defaultTitle := state.local("项目技术文集", "Project Manuscript")
		if state.session.Root != "" {
			defaultTitle = filepath.Base(state.session.Root)
		}
		state.panels.manuscriptBinder.title = text.NewEditor(defaultTitle)
	}
	return state.panels.manuscriptBinder.title
}

func (state *model) expandWorkspaceBibTeXForExport(doc *session.Document, raw []byte) []byte {
	return expandWorkspaceBibTeXWithPreset(state, doc, raw, state.preferences.PDFPreset)
}

func expandWorkspaceBibTeXWithPreset(state *model, doc *session.Document, raw []byte, preset string) []byte {
	if state.session.Root == "" || doc == nil || doc.Kind != workspace.MarkdownKind || !strings.Contains(string(raw), "[@") {
		return raw
	}
	root, _ := workspace.DocumentReferenceRoot(state.session.Root, doc.Path)
	if root != state.session.Root {
		return raw
	}
	entries, err := workspace.LoadWorkspaceBibTeX(root)
	if err != nil || len(entries) == 0 {
		return raw
	}
	style := "default"
	lang := editorcore.DetectDocumentLanguage(string(raw))
	if preset == "academic" {
		if lang == "zh" {
			style = "gbt7714"
		} else {
			style = "apa"
		}
	}
	heading := state.local("参考文献", "References")
	if lang == "en" {
		heading = "References"
	}
	return workspace.ExpandCitationsWithStyle(raw, entries, heading, style)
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
	bookTitle := strings.TrimSpace(state.ensureManuscriptTitle().String())
	if bookTitle == "" {
		bookTitle = filepath.Base(state.session.Root)
	}
	// Preserve previous manifest in local history before overwriting.
	if absRoot, err := filepath.Abs(state.session.Root); err == nil {
		canonicalRoot := absRoot
		if eval, evalErr := filepath.EvalSymlinks(absRoot); evalErr == nil {
			canonicalRoot = eval
		}
		if rootHandle, openErr := os.OpenRoot(canonicalRoot); openErr == nil {
			if info, statErr := rootHandle.Lstat(manifestFile); statErr == nil && info.Mode()&os.ModeSymlink == 0 && info.Mode().IsRegular() {
				if prevBytes, readErr := rootHandle.ReadFile(manifestFile); readErr == nil && state.persistence.snapshots.Dir != "" {
					_, _ = state.persistence.snapshots.RecordWithReason(
						filepath.Join(state.session.Root, manifestFile),
						prevBytes,
						session.SnapshotReasonBeforeRestore,
					)
				}
			}
			_ = rootHandle.Close()
		}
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
	bookTitle := strings.TrimSpace(state.ensureManuscriptTitle().String())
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

func (mb *manuscriptBinderState) prepareExportSnapshot(state *model, asDOCX bool, pick func(app.SaveFileOptions) (string, error)) (manuscriptExportSnapshot, bool, error) {
	if state.session.Root == "" {
		return manuscriptExportSnapshot{}, false, os.ErrNotExist
	}
	if state.panels.includedBinderCount() == 0 {
		msg := state.local("请至少勾选一个章节再导出", "Select at least one chapter to export")
		mb.status = msg
		state.message = msg
		return manuscriptExportSnapshot{}, false, errors.New(msg)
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
		return manuscriptExportSnapshot{}, false, err
	}
	bookTitle := strings.TrimSpace(state.ensureManuscriptTitle().String())
	if bookTitle == "" {
		bookTitle = filepath.Base(state.session.Root)
	}
	if pick == nil {
		pick = mb.savePicker
	}
	if pick == nil {
		pick = app.SaveFile
	}
	outPath, err := pick(app.SaveFileOptions{
		Title:            dialogTitle,
		SuggestedName:    bookTitle + "." + ext,
		DefaultExtension: ext,
	})
	if errors.Is(err, app.ErrCanceled) {
		return manuscriptExportSnapshot{}, true, nil
	}
	if err != nil {
		mb.status = err.Error()
		state.message = err.Error()
		return manuscriptExportSnapshot{}, false, err
	}
	if strings.TrimSpace(outPath) == "" {
		msg := state.local("导出路径不能为空", "Export path cannot be empty")
		mb.status = msg
		state.message = msg
		showFeedback(state, feedbackError, msg, msg)
		return manuscriptExportSnapshot{}, false, errors.New(msg)
	}
	if err := checkTemplateOutput(state, outPath); err != nil {
		mb.status = err.Error()
		state.message = err.Error()
		showFeedback(state, feedbackError, err.Error(), err.Error())
		return manuscriptExportSnapshot{}, false, err
	}
	prefs := state.preferences
	prefs.ExportTemplates = nil
	snap := manuscriptExportSnapshot{
		asDOCX:                asDOCX,
		root:                  state.session.Root,
		bookTitle:             bookTitle,
		chapters:              slices.Clone(mb.chapters),
		openBuffers:           mb.collectOpenBuffers(state),
		prefs:                 prefs,
		theme:                 cloneThemeSnapshot(exportThemeSnapshot(state)),
		template:              state.preferences.ExportTemplates.Set(ext).Current(),
		templateFiles:         collectExportTemplateFiles(state.preferences.ExportTemplates),
		templateProtectPrefix: templateText(state, "protect"),
		fontEnvPath:           os.Getenv("MARKSTACK_PDF_FONT"),
		targetPath:            outPath,
		locale:                state.effectiveLocale(),
		renderHook:            mb.renderHook,
	}
	return snap, false, nil
}

func (mb *manuscriptBinderState) applyExportOutcome(state *model, snap manuscriptExportSnapshot, outcome directExportOutcome) error {
	mb.exporting = false
	switch outcome.writeRes.State {
	case workspace.ExportCommitted:
		var msg string
		if snap.asDOCX {
			msg = state.local("已导出多章合订 DOCX：", "Exported compiled DOCX: ") + filepath.Base(snap.targetPath)
			if state.aux.diag != nil {
				state.aux.diag.IncExportDOCX()
			}
			showFeedback(state, feedbackSuccess, "已导出 DOCX", "Exported DOCX")
		} else {
			msg = state.local("已导出多章合订 PDF：", "Exported compiled PDF: ") + filepath.Base(snap.targetPath)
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
			if snap.asDOCX {
				state.aux.diag.IncExportDOCX()
			} else {
				state.aux.diag.IncExportPDF()
			}
		}
		warn := fmt.Sprintf(
			state.local("已写入 %s，但父目录同步失败：%v", "Exported %s, but parent directory sync failed: %v"),
			filepath.Base(snap.targetPath),
			outcome.writeRes.Err,
		)
		mb.status = warn
		state.message = warn
		showFeedback(state, feedbackWarning, "导出文件已写入，但目录同步失败", "Export written, but directory sync failed")
		return nil
	default:
		if outcome.canceledBeforeCommit {
			msg := state.local("已取消导出", "Export canceled")
			mb.status = msg
			state.message = msg
			return outcome.writeRes.Err
		}
		if outcome.renderErr != nil {
			msg := outcome.renderErr.Error()
			mb.status = msg
			state.message = msg
			showFeedback(state, feedbackError, msg, msg)
			return outcome.renderErr
		}
		if outcome.writeRes.Err != nil {
			errText := outcome.writeRes.Err.Error()
			if errors.Is(outcome.writeRes.Err, workspace.ErrConflict) {
				errText = state.local("无法覆盖该导出目标（目标不是普通文件或为符号链接）", "Cannot overwrite export target (not a regular file or is a symlink)")
			}
			mb.status = errText
			state.message = errText
			showFeedback(state, feedbackError, errText, errText)
			return outcome.writeRes.Err
		}
		return nil
	}
}

func (mb *manuscriptBinderState) startExport(state *model, asDOCX bool, pick func(app.SaveFileOptions) (string, error)) error {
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
		outcome := snap.execute(ctx)
		coord.deliverSettlement(job, func() {
			_ = mb.applyExportOutcome(state, snap, outcome)
		})
	}()
	return nil
}

func (state *model) openManuscriptBinderModal() {
	if state.session.Root == "" {
		msg := state.local("请先打开工作区文件夹再使用多章合订导出", "Open a workspace folder before compiling a multi-chapter manuscript")
		state.message = msg
		state.showToast(msg, msg)
		return
	}
	info, err := workspace.DiscoverBinderChaptersWithInfo(state.session.Root)
	if err != nil {
		state.message = err.Error()
		return
	}
	mb := &state.panels.manuscriptBinder
	if buffers := mb.collectOpenBuffers(state); len(buffers) > 0 {
		for i := range info.Chapters {
			if committed, ok := buffers[info.Chapters[i].RelSlash]; ok {
				body := markdownsyntax.StripMetadata([]byte(strings.TrimPrefix(committed, "\ufeff")))
				stats := editorcore.CountStats(string(body))
				info.Chapters[i].WordCount = stats.TotalWords
				info.Chapters[i].CJKCount = stats.CJKChars
			}
		}
	}
	state.settingsOpen = false
	mb.manifestFile = info.ManifestFile
	mb.chapters = info.Chapters
	mb.scroll = 0
	mb.status = ""
	state.ensureManuscriptTitle()
	mb.open = true
	state.focusRequest = manuscriptBinderCloseID
	state.invalidator.Invalidate()
}

func (state *model) closeManuscriptBinderModal() {
	state.panels.manuscriptBinder.open = false
	state.panels.manuscriptBinder.titleRect = ui.Rect{}
	state.panels.manuscriptBinder.rowsRect = ui.Rect{}
	state.invalidator.Invalidate()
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

func (state *model) loadWorkspaceRootAsset(relative string) ([]byte, error) {
	return loadWorkspaceRootAssetFromRoot(state.session.Root, relative)
}

func (state *model) exportManuscriptWithPicker(asDOCX bool, pick func(app.SaveFileOptions) (string, error)) error {
	mb := &state.panels.manuscriptBinder
	snap, canceled, err := mb.prepareExportSnapshot(state, asDOCX, pick)
	if err != nil || canceled {
		return err
	}
	outcome := snap.execute(context.Background())
	return mb.applyExportOutcome(state, snap, outcome)
}

func (state *model) paintManuscriptBinderModal(canvas *gfx.Canvas, theme ui.Theme, palette colors, viewport ui.Rect) {
	mb := &state.panels.manuscriptBinder
	if !mb.open {
		mb.titleRect = ui.Rect{}
		mb.rowsRect = ui.Rect{}
		return
	}
	local := state.local
	titleEd := state.ensureManuscriptTitle()

	canvas.PushLayer(layerManuscriptBinder)
	defer canvas.PopLayer()
	canvas.PushFocusScope(manuscriptBinderScope)
	defer func() {
		canvas.SetEscapeTarget(manuscriptBinderCloseID)
		canvas.TrapFocus(manuscriptBinderScope)
		canvas.PopFocusScope()
	}()

	w := min(float32(780), max(float32(560), viewport.Width-48))
	h := min(float32(560), max(float32(380), viewport.Height-48))
	dialog, clickedBackdrop := paintModalSurface(canvas, palette, viewport, manuscriptBinderBackdropID, local("关闭多章合订窗口", "Close manuscript binder"), true, w, h, palette.elevated)
	if clickedBackdrop {
		state.closeManuscriptBinderModal()
		return
	}

	selCount, totalWords, _, readingMins := mb.selectedStats()
	header := ui.Rect{X: dialog.X, Y: dialog.Y, Width: dialog.Width, Height: 46}
	closeRect := ui.Rect{X: dialog.Right() - 38, Y: dialog.Y + 9, Width: 28, Height: 28}
	iconButton(canvas, manuscriptBinderCloseID, icons.X, "", local("关闭", "Close"), closeRect, false, false, palette, state.closeManuscriptBinderModal)

	readLabel := local("0 分钟", "0 min")
	if totalWords > 0 {
		if readingMins <= 1 {
			readLabel = local("< 1 分钟", "< 1 min")
		} else {
			readLabel = fmt.Sprintf(local("约 %d 分钟", "~%d min"), readingMins)
		}
	}
	summaryText := fmt.Sprintf(local("%d 字", "%d words"), totalWords) + " · " + readLabel
	summaryW := min(float32(210), canvas.TextWidth(summaryText, 12)+8)
	summaryRect := ui.Rect{X: closeRect.X - 10 - summaryW, Y: header.Y + 13, Width: summaryW, Height: 20}
	canvas.Label(ellipsize(canvas, summaryText, summaryRect.Width, 12), summaryRect, gfx.TextStyle{Size: 12, Color: palette.muted})

	hdrTitle := fmt.Sprintf(local("多章成书合订导出 · 已选 %d / %d 章", "Manuscript Binder · %d / %d chapters"), selCount, len(mb.chapters))
	hdrMaxW := max(80, summaryRect.X-(header.X+18)-8)
	canvas.Label(ellipsizeWeight(canvas, hdrTitle, hdrMaxW, 14, gfx.WeightSemibold), ui.Rect{
		X: header.X + 18, Y: header.Y + 12, Width: hdrMaxW, Height: 22,
	}, gfx.TextStyle{Size: 14, Weight: gfx.WeightSemibold, Color: palette.ink})
	canvas.Fill(ui.Rect{X: dialog.X, Y: header.Bottom(), Width: dialog.Width, Height: 1}, palette.border)

	// Book title + Select All / Clear All
	barY := header.Bottom() + 10
	clearRect := ui.Rect{X: dialog.Right() - 16 - 58, Y: barY, Width: 58, Height: 26}
	selAllRect := ui.Rect{X: clearRect.X - 6 - 58, Y: barY, Width: 58, Height: 26}
	button(canvas, manuscriptBinderClearAllID, local("清空", "None"), clearRect, false, palette, func() {
		for i := range mb.chapters {
			mb.chapters[i].Included = false
		}
	})
	button(canvas, manuscriptBinderSelectAllID, local("全选", "All"), selAllRect, false, palette, func() {
		for i := range mb.chapters {
			mb.chapters[i].Included = true
		}
	})

	lblW := float32(64)
	canvas.Label(local("书稿标题", "Book Title"), ui.Rect{X: dialog.X + 18, Y: barY + 3, Width: lblW, Height: 20}, gfx.TextStyle{Size: 12, Color: palette.inkSecondary})
	mb.titleRect = ui.Rect{X: dialog.X + 18 + lblW + 6, Y: barY, Width: max(120, selAllRect.X-(dialog.X+18+lblW+6)-10), Height: 26}
	tVal := titleEd.String()
	focused := canvas.Focused() == manuscriptBinderTitleID
	inTheme := theme
	inTheme.Metrics.FontSizeM = 12
	components.PaintInput(canvas, inTheme, mb.titleRect, components.InputSnapshot{
		ID:              manuscriptBinderTitleID,
		Label:           local("书稿标题", "Book title"),
		Value:           tVal,
		Placeholder:     local("输入导出封面标题…", "Enter manuscript title…"),
		Focused:         focused,
		PlatformEditing: focused && tVal != "",
		ShowCaret:       focused && tVal == "",
	})

	// Chapter list
	const rowH = float32(36)
	listTop := barY + 36
	footerH := float32(74)
	listBox := ui.Rect{X: dialog.X + 16, Y: listTop, Width: dialog.Width - 32, Height: max(60, dialog.Bottom()-listTop-footerH)}
	mb.rowsRect = listBox
	canvas.RoundedBorder(listBox, radiusMD, 1, palette.border, palette.background)

	totalH := float32(len(mb.chapters)) * rowH
	mb.extent = max(0, totalH-(listBox.Height-8))
	mb.scroll = max(0, min(mb.scroll, mb.extent))

	inner := listBox.Inset(gfx.All(4))
	canvas.Clip(inner)
	y := inner.Y - mb.scroll
	for i := range mb.chapters {
		ch := mb.chapters[i]
		row := ui.Rect{X: inner.X, Y: y, Width: inner.Width, Height: rowH}
		y += rowH
		if row.Y >= inner.Bottom() {
			break
		}
		if row.Bottom() <= inner.Y {
			continue
		}
		idx := i
		upRect := ui.Rect{X: row.Right() - 56, Y: row.Y + 6, Width: 24, Height: 24}
		dnRect := ui.Rect{X: row.Right() - 28, Y: row.Y + 6, Width: 24, Height: 24}
		iconButton(canvas, manuscriptBinderUpIDs.At(idx), icons.ArrowUp, "", local("上移章节", "Move chapter up"), upRect, false, idx == 0, palette, func() {
			if idx > 0 {
				mb.chapters[idx-1], mb.chapters[idx] = mb.chapters[idx], mb.chapters[idx-1]
			}
		})
		iconButton(canvas, manuscriptBinderDownIDs.At(idx), icons.ArrowDown, "", local("下移章节", "Move chapter down"), dnRect, false, idx+1 >= len(mb.chapters), palette, func() {
			if idx+1 < len(mb.chapters) {
				mb.chapters[idx+1], mb.chapters[idx] = mb.chapters[idx], mb.chapters[idx+1]
			}
		})

		wordBadge := fmt.Sprintf(local("%d 字", "%d words"), ch.WordCount)
		badgeW := min(float32(84), max(float32(48), canvas.TextWidth(wordBadge, 11)+8))
		badgeRect := ui.Rect{X: upRect.X - 8 - badgeW, Y: row.Y + 9, Width: badgeW, Height: 18}
		canvas.Label(ellipsize(canvas, wordBadge, badgeRect.Width, 11), badgeRect, gfx.TextStyle{Size: 11, Color: palette.muted})

		checkBox := ui.Rect{X: row.X + 8, Y: row.Y + 10, Width: 16, Height: 16}
		paintCheckboxVisual(canvas, checkBox, ch.Included, false, palette)
		textRect := ui.Rect{X: row.X + 30, Y: row.Y + 8, Width: max(60, badgeRect.X-(row.X+30)-8), Height: 20}
		caption := fmt.Sprintf("%d. %s  (%s)", idx+1, ch.Title, ch.RelSlash)
		canvas.Label(ellipsize(canvas, caption, textRect.Width, 12), textRect, gfx.TextStyle{Size: 12, Color: palette.ink})
		toggleArea := ui.Rect{X: row.X + 2, Y: row.Y + 2, Width: max(80, upRect.X-row.X-6), Height: rowH - 4}
		canvas.HitWithOptions(manuscriptBinderToggleIDs.At(idx), toggleArea, ch.Title, gfx.HitOptions{Role: gfx.RoleCheckbox, Selected: ch.Included})
		if canvas.Clicked(manuscriptBinderToggleIDs.At(idx)) {
			mb.chapters[idx].Included = !mb.chapters[idx].Included
		}
	}
	canvas.Unclip()

	// Status line
	statusY := listBox.Bottom() + 6
	statusText := mb.status
	if statusText == "" {
		statusText = local("自动识别 SUMMARY.md 编排与工作区 .bib 文献尾注", "Auto-reads SUMMARY.md order & workspace .bib citations")
	}
	canvas.Label(ellipsize(canvas, statusText, dialog.Width-36, 11), ui.Rect{X: dialog.X + 18, Y: statusY, Width: dialog.Width - 36, Height: 18}, gfx.TextStyle{Size: 11, Color: palette.muted})

	// Footer actions
	fy := statusY + 24
	busy := mb.exporting || directExports.active(state) != nil
	noSelection := selCount == 0

	saveW := float32(90)
	saveRect := ui.Rect{X: dialog.X + 16, Y: fy, Width: saveW, Height: 30}
	paintStyledButton(canvas, manuscriptBinderSaveOrderID, local("保存编排", "Save Order"), local("保存编排", "Save Order"), gfx.Icon{}, saveRect, btnSecondary, false, false, palette, func() {
		_ = mb.saveOrder(state)
	})

	docxW := float32(128)
	pdfW := float32(124)
	previewW := float32(142)
	docxRect := ui.Rect{X: dialog.Right() - 16 - docxW, Y: fy, Width: docxW, Height: 30}
	pdfRect := ui.Rect{X: docxRect.X - 8 - pdfW, Y: fy, Width: pdfW, Height: 30}
	previewRect := ui.Rect{X: pdfRect.X - 8 - previewW, Y: fy, Width: previewW, Height: 30}

	paintStyledButton(canvas, manuscriptBinderPreviewID, local("出版预览与检查…", "Publication Preview and Checks…"), local("出版预览与检查…", "Publication Preview and Checks…"), gfx.Icon{}, previewRect, btnSecondary, false, noSelection, palette, func() {
		_ = mb.openPreview(state)
	})
	paintStyledButton(canvas, manuscriptBinderExportPDFID, local("导出合订 PDF…", "Export PDF…"), local("合并所选章节并导出为带总目录的 PDF", "Compile selected chapters to PDF with TOC"), gfx.Icon{}, pdfRect, btnPrimary, false, busy || noSelection, palette, func() {
		_ = mb.startExport(state, false, nil)
	})
	paintStyledButton(canvas, manuscriptBinderExportDocID, local("导出合订 DOCX…", "Export DOCX…"), local("合并所选章节并导出为单个 DOCX", "Compile selected chapters to DOCX"), gfx.Icon{}, docxRect, btnSecondary, false, busy || noSelection, palette, func() {
		_ = mb.startExport(state, true, nil)
	})
}

func (state *model) onManuscriptBinderKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if !state.panels.manuscriptBinder.open {
		return gfx.EventResult{}, false
	}
	if event.Release {
		return gfx.EventResult{Handled: true}, true
	}
	if event.Key == gfx.KeyEscape {
		state.closeManuscriptBinderModal()
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if event.Target == manuscriptBinderTitleID {
		return gfx.EventResult{}, true
	}
	switch event.Key {
	case gfx.KeyTab, gfx.KeyEnter, gfx.KeySpace:
		return gfx.EventResult{}, true
	}
	return gfx.EventResult{Handled: true}, true
}

func (state *studioPanelsState) onManuscriptBinderScroll(event gfx.ScrollEvent) gfx.EventResult {
	mb := &state.manuscriptBinder
	if !mb.open {
		return gfx.EventResult{}
	}
	if contains(mb.rowsRect, ui.Point{X: event.X, Y: event.Y}) && mb.extent > 0 {
		next := max(0, min(mb.extent, mb.scroll+event.StepY(32)))
		changed := next != mb.scroll
		mb.scroll = next
		return gfx.EventResult{Handled: true, Repaint: changed}
	}
	return gfx.EventResult{Handled: true}
}

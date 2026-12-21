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
	"markstack/internal/exportdocx"
	"markstack/internal/exporthtml"
	"markstack/internal/exportpdf"
	"markstack/internal/exporttemplate"
	"markstack/internal/i18n"
	"markstack/internal/markdownsyntax"
	"markstack/internal/session"
	"markstack/internal/typolint"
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
			ref, err = exporttemplate.LoadWordTemplate(snap.template)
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
				pdfOpts.Template, err = exporttemplate.LoadPDFTemplate(snap.template)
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

func (mb *manuscriptBinderState) prepareExportSnapshot(state *model, asDOCX bool, pick func(vivaapp.SaveFileOptions) (string, error)) (manuscriptExportSnapshot, bool, error) {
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
		pick = vivaapp.SaveFile
	}
	outPath, err := pick(vivaapp.SaveFileOptions{
		Title:            dialogTitle,
		SuggestedName:    bookTitle + "." + ext,
		DefaultExtension: ext,
	})
	if errors.Is(err, vivaapp.ErrCanceled) {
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
		outcome := snap.execute(ctx)
		coord.deliverSettlement(job, func() {
			_ = mb.applyExportOutcome(state, snap, outcome)
		})
	}()
	return nil
}

func (mb *manuscriptBinderState) stopAudit() {
	mb.auditScan.stop()
	mb.auditRunning = false
	mb.auditHasReport = false
	mb.auditReport = workspace.ManuscriptAuditReport{}
	mb.auditErr = ""
	mb.auditScroll = 0
	mb.auditExtent = 0
	mb.auditRect = ui.Rect{}
}

func (mb *manuscriptBinderState) drainAudit(state *model) bool {
	if state == nil || !state.labEnabled(labManuscriptAudit) {
		if mb.auditRunning || mb.auditHasReport || mb.auditErr != "" {
			mb.stopAudit()
		}
		return false
	}
	res, ok := mb.auditScan.receive()
	if !ok {
		return false
	}
	mb.auditRunning = false
	if res.err != nil {
		mb.auditErr = res.err.Error()
		mb.auditHasReport = false
		mb.status = mb.auditErr
		return true
	}
	mb.auditErr = ""
	mb.auditReport = res.data
	mb.auditHasReport = true
	mb.auditScroll = 0
	if len(res.data.Findings) == 0 {
		mb.status = fmt.Sprintf(state.local("书稿一致性审计通过：已检 %d 章，未发现异常", "Manuscript audit passed: %d chapters clean"), res.data.ChaptersScanned)
	} else {
		mb.status = fmt.Sprintf(
			state.local("审计发现 %d 项（断链 %d · 锚点 %d · 术语 %d · 大小写 %d）", "Audit found %d issues (%d links · %d anchors · %d terms · %d casing)"),
			len(res.data.Findings),
			res.data.BrokenLinks,
			res.data.DuplicateAnchors,
			res.data.TerminologyIssues,
			res.data.CasingDrifts,
		)
	}
	return true
}

func (mb *manuscriptBinderState) startAudit(state *model) bool {
	if state == nil || !state.labEnabled(labManuscriptAudit) || state.session.Root == "" {
		return false
	}
	if state.panels.includedBinderCount() == 0 {
		msg := state.local("请至少勾选一个章节再导出", "Select at least one chapter to export")
		mb.status = msg
		state.message = msg
		state.invalidator.Invalidate()
		return false
	}
	root := state.session.Root
	chapters := slices.Clone(mb.chapters)
	openBuffers := mb.collectOpenBuffers(state)
	var topoTerms []markdownsyntax.TypographyTerm
	if terms, err := writingDictionary(state, false); err == nil && len(terms) > 0 {
		topoTerms = typolint.TermsToTypography(terms)
	}
	mb.auditRunning = true
	mb.auditErr = ""
	mb.status = state.local("正在执行书稿跨章一致性审计…", "Running manuscript consistency audit…")
	mb.auditScan.start(state.invalidator.Invalidate, func(ctx context.Context) (workspace.ManuscriptAuditReport, error) {
		return workspace.AuditManuscriptConsistencyWithOptions(
			ctx,
			root,
			chapters,
			topoTerms,
			workspace.ManuscriptAuditOptions{OpenBuffers: openBuffers},
		)
	})
	state.invalidator.Invalidate()
	return true
}

func (mb *manuscriptBinderState) openWithAudit(state *model) {
	if state == nil || !state.labEnabled(labManuscriptAudit) {
		return
	}
	state.openManuscriptBinderModal()
	if mb.open {
		_ = mb.startAudit(state)
	}
}

func (mb *manuscriptBinderState) openAuditFinding(state *model, finding workspace.ManuscriptAuditFinding) {
	if state == nil || state.session.Root == "" || finding.Chapter == "" {
		return
	}
	absPath := filepath.Join(state.session.Root, filepath.FromSlash(finding.Chapter))
	state.closeManuscriptBinderModal()
	if state.prepareDocumentNavigation() && state.openFile(absPath) {
		if cur := state.session.Current(); cur != nil && finding.Line > 1 {
			runePos := runeOffsetForLine(cur.Text(), finding.Line)
			cur.Editor.MoveTo(runePos, false)
			state.resetDocumentView()
		}
		state.deferEditingFocus()
	}
}

func manuscriptAuditKindLabel(local func(string, string) string, kind workspace.ManuscriptAuditKind) string {
	switch kind {
	case workspace.AuditBrokenLink:
		return local("跨章断链", "Broken Link")
	case workspace.AuditDuplicateAnchor:
		return local("重复锚点", "Duplicate Anchor")
	case workspace.AuditTerminology:
		return local("术语规范", "Terminology")
	case workspace.AuditCasingDrift:
		return local("大小写漂移", "Casing Drift")
	default:
		return string(kind)
	}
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

func (state *model) exportManuscriptWithPicker(asDOCX bool, pick func(vivaapp.SaveFileOptions) (string, error)) error {
	mb := &state.panels.manuscriptBinder
	snap, canceled, err := mb.prepareExportSnapshot(state, asDOCX, pick)
	if err != nil || canceled {
		return err
	}
	outcome := snap.execute(context.Background())
	return mb.applyExportOutcome(state, snap, outcome)
}

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/vivaui/viva/app"

	"markstack/internal/editorcore"
	"markstack/internal/exporthtml"
	"markstack/internal/i18n"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

type directExportRequest struct {
	jobID                 uint64
	docID                 int
	docGen                uint64
	docKind               workspace.DocumentKind
	docTitle              string
	baseTitle             string
	docPath               string
	savedLocation         string
	workspaceRoot         string
	source                []byte
	media                 exportMediaSnapshot
	targetPath            string
	locale                i18n.Locale
	pdfPreset             string
	templateFiles         []string
	templateProtectPrefix string
	payload               any
}

func (req directExportRequest) local(zh, en string) string {
	return i18n.Legacy(req.locale, zh, en)
}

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
	snapshot       func(state *model, current *session.Document) any
	render         func(ctx context.Context, req directExportRequest, source []byte, loadImage func(string) ([]byte, error)) (data []byte, messageSuffix string, err error)
	write          func(ctx context.Context, path string, data []byte) workspace.ExportWriteResult
	onSuccess      func()
}

type directExportOutcome struct {
	msgSuffix            string
	renderErr            error
	writeRes             workspace.ExportWriteResult
	canceledBeforeCommit bool
}

type directExportJob struct {
	id          uint64
	docID       int
	docGen      uint64
	cancel      context.CancelFunc
	workerDone  chan struct{}
	settled     atomic.Bool
	settledOnce sync.Once
	settledUI   chan struct{}
}

func (job *directExportJob) markSettledUI() {
	job.settledOnce.Do(func() {
		close(job.settledUI)
	})
}

type directExportRegistry struct {
	mu           sync.Mutex
	jobs         map[*model]*directExportJob
	postOverride map[*model]func(func()) bool
}

var (
	directExportNextID atomic.Uint64
	directExports      = directExportRegistry{
		jobs:         make(map[*model]*directExportJob),
		postOverride: make(map[*model]func(func()) bool),
	}
)

func (reg *directExportRegistry) active(state *model) *directExportJob {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	return reg.jobs[state]
}

func (reg *directExportRegistry) tryRegister(state *model, job *directExportJob) bool {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	if reg.jobs[state] != nil {
		return false
	}
	reg.jobs[state] = job
	return true
}

func (reg *directExportRegistry) release(state *model, jobID uint64) {
	reg.mu.Lock()
	if cur := reg.jobs[state]; cur != nil && cur.id == jobID {
		delete(reg.jobs, state)
	}
	reg.mu.Unlock()
}

func (reg *directExportRegistry) cancel(state *model) {
	if state == nil {
		return
	}
	reg.mu.Lock()
	job := reg.jobs[state]
	delete(reg.jobs, state)
	delete(reg.postOverride, state)
	reg.mu.Unlock()
	if job != nil {
		job.cancel()
		if job.settled.CompareAndSwap(false, true) {
			job.markSettledUI()
		}
	}
}

func (reg *directExportRegistry) setDeliveryPostHook(state *model, fn func(func()) bool) {
	reg.mu.Lock()
	if fn == nil {
		delete(reg.postOverride, state)
	} else {
		reg.postOverride[state] = fn
	}
	reg.mu.Unlock()
}

func (reg *directExportRegistry) deliveryPostHook(state *model) func(func()) bool {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	return reg.postOverride[state]
}

type directExportCoordinator struct {
	state *model
}

func (c directExportCoordinator) preflightTemplate(format string) error {
	if c.state == nil || c.state.preferences.ExportTemplates == nil || format == "" {
		return nil
	}
	t := c.state.preferences.ExportTemplates.Set(format).Current()
	switch format {
	case "docx":
		_, err := loadWordTemplate(t)
		return err
	case "html":
		_, err := loadHTMLTemplate(t)
		return err
	case "pdf":
		_, err := loadPDFTemplate(t)
		return err
	}
	return nil
}

func (c directExportCoordinator) deliverSettlement(job *directExportJob, apply func()) {
	state := c.state
	settle := func() {
		if !job.settled.CompareAndSwap(false, true) {
			return
		}
		defer job.markSettledUI()
		directExports.release(state, job.id)
		if modelIsClosed(state) {
			return
		}
		apply()
	}
	if modelIsClosed(state) {
		if job.settled.CompareAndSwap(false, true) {
			directExports.release(state, job.id)
			job.markSettledUI()
		}
		return
	}
	postFn := directExports.deliveryPostHook(state)
	if postFn == nil {
		state.runtime.uiHandleMu.Lock()
		application := state.runtime.appHandle
		state.runtime.uiHandleMu.Unlock()
		if application != nil {
			postFn = application.Delivery().Post
		}
	}
	if postFn != nil {
		posted := postFn(func() {
			if modelIsClosed(state) {
				if job.settled.CompareAndSwap(false, true) {
					directExports.release(state, job.id)
					job.markSettledUI()
				}
				return
			}
			defer state.runtime.enterUI()()
			settle()
			state.invalidator.Invalidate()
		})
		if !posted {
			if job.settled.CompareAndSwap(false, true) {
				directExports.release(state, job.id)
				job.markSettledUI()
			}
		}
		return
	}
	// Headless Driver path (no native Application): enqueue without blocking on close.
	item := uiTask{gen: state.runtime.windowGen.Load(), keepOnClose: true, fn: settle}
	select {
	case state.runtime.uiQueue <- item:
		state.invalidator.Invalidate()
	case <-state.runtime.uiDone:
		if job.settled.CompareAndSwap(false, true) {
			directExports.release(state, job.id)
			job.markSettledUI()
		}
	}
}

func (c directExportCoordinator) applyOutcome(spec documentExportSpec, req directExportRequest, outcome directExportOutcome) {
	state := c.state
	switch outcome.writeRes.State {
	case workspace.ExportCommitted:
		if spec.onSuccess != nil {
			spec.onSuccess()
		}
		state.message = spec.successPrefix + filepath.Base(req.targetPath) + outcome.msgSuffix
		showFeedback(state, feedbackSuccess, spec.toastZH, spec.toastEN)
	case workspace.ExportCommittedDirSyncFailed:
		if spec.onSuccess != nil {
			spec.onSuccess()
		}
		warn := fmt.Sprintf(
			state.local("已写入 %s，但父目录同步失败：%v", "Exported %s, but parent directory sync failed: %v"),
			filepath.Base(req.targetPath),
			outcome.writeRes.Err,
		)
		state.message = warn
		showFeedback(state, feedbackWarning, "导出文件已写入，但目录同步失败", "Export written, but directory sync failed")
	default:
		if outcome.canceledBeforeCommit {
			state.message = state.local("已取消导出", "Export canceled")
			return
		}
		if outcome.renderErr != nil {
			msg := outcome.renderErr.Error()
			state.message = msg
			if spec.toastRenderErr {
				showFeedback(state, feedbackError, msg, msg)
			}
			return
		}
		if outcome.writeRes.Err != nil {
			errText := outcome.writeRes.Err.Error()
			if errors.Is(outcome.writeRes.Err, workspace.ErrConflict) {
				errText = state.local("无法覆盖该导出目标（目标不是普通文件或为符号链接）", "Cannot overwrite export target (not a regular file or is a symlink)")
			}
			state.message = errText
			showFeedback(state, feedbackError, errText, errText)
		}
	}
}

func cloneThemeSnapshot(src *exporthtml.ThemeSnapshot) *exporthtml.ThemeSnapshot {
	if src == nil {
		return nil
	}
	cp := *src
	return &cp
}

func collectExportTemplateFiles(library *session.ExportLibrary) []string {
	if library == nil {
		return nil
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
	return files
}

func checkTemplateOutputFiles(output string, files []string, protectPrefix string) error {
	if len(files) == 0 {
		return nil
	}
	info, _ := os.Stat(output)
	cleanOutput := filepath.Clean(output)
	for _, file := range files {
		if file == "" {
			continue
		}
		if cleanOutput == filepath.Clean(file) || info != nil && sameTemplateFile(info, file) {
			return fmt.Errorf("%s: %s", protectPrefix, filepath.Base(file))
		}
	}
	return nil
}

func expandDocumentBytesSnapshot(workspaceRoot, docPath string, kind workspace.DocumentKind, raw []byte) []byte {
	if workspaceRoot == "" || kind != workspace.MarkdownKind || !bytes.Contains(raw, []byte("![[")) {
		return raw
	}
	root, rel := workspace.DocumentReferenceRoot(workspaceRoot, docPath)
	return workspace.ExpandTransclusions(root, rel, raw, 3)
}

func expandBibTeXSnapshot(workspaceRoot, docPath string, kind workspace.DocumentKind, raw []byte, preset string, local func(string, string) string) []byte {
	if workspaceRoot == "" || kind != workspace.MarkdownKind || !strings.Contains(string(raw), "[@") {
		return raw
	}
	root, _ := workspace.DocumentReferenceRoot(workspaceRoot, docPath)
	if root != workspaceRoot {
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
	heading := local("参考文献", "References")
	if lang == "en" {
		heading = "References"
	}
	return workspace.ExpandCitationsWithStyle(raw, entries, heading, style)
}

// runDocumentExport enforces the fixed 6-step asynchronous export contract across
// HTML, PDF, DOCX, PNG, and share-card exports:
//  1. Preflight gates (no Save Picker on failure): concurrency cap, kind, IME
//     composition, card/source-drawer draft flush, and initial VerifyDisk.
//  2. Save Picker, empty-path check, post-picker VerifyDisk, and os.SameFile
//     template protection on the UI thread.
//  3. Deep-copied immutable request snapshot (max 1 active direct export per window).
//  4. Pure background render (zero *model/*Document access, zero network).
//  5. Final pre-rename cancellation check and three-state atomic write.
//  6. Explicit Delivery.Post check and at-most-once UI settlement guarded by
//     window liveness and jobID.
func runDocumentExport(state *model, pick func(app.SaveFileOptions) (string, error), spec documentExportSpec) {
	coord := directExportCoordinator{state: state}
	// Step 1: Preflight gates (never open picker when blocked).
	if active := directExports.active(state); active != nil {
		msg := state.local("当前窗口已有正在进行的导出任务，请等待完成", "An export is already in progress in this window")
		state.message = msg
		showFeedback(state, feedbackWarning, msg, msg)
		return
	}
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
	if !state.flushCardDraft() {
		return
	}
	if current.Path != "" {
		if err := current.VerifyDisk(); err != nil {
			state.message = err.Error()
			return
		}
	}
	if err := coord.preflightTemplate(spec.defaultExt); err != nil {
		state.message = err.Error()
		if spec.toastRenderErr {
			showFeedback(state, feedbackError, state.message, state.message)
		}
		return
	}

	// Step 2: Save Picker and template output protection.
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
	if strings.TrimSpace(path) == "" {
		msg := state.local("导出路径不能为空", "Export path cannot be empty")
		state.message = msg
		showFeedback(state, feedbackError, msg, msg)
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

	// Step 3: Deep-copy immutable request snapshot on UI thread.
	jobID := directExportNextID.Add(1)
	var payload any
	if spec.snapshot != nil {
		payload = spec.snapshot(state, current)
	}
	var remoteOwner *remoteImageState
	if state.preferences.ExportCachedRemoteImages {
		remoteOwner = ensureRemoteImages(state)
	}
	mediaSnap := newExportMediaSnapshot(
		state.session.Root,
		current.Path,
		current.SavedLocation(),
		state.imageHost.cfg.Local.AuthorizedRoots,
		state.preferences.ExportCachedRemoteImages,
		remoteOwner,
		state.local("远程图片未缓存或缓存已损坏，请先加载图片再导出", "A remote image is not cached or its cache is damaged; load it before exporting"),
	)
	req := directExportRequest{
		jobID:                 jobID,
		docID:                 current.ID,
		docGen:                state.documentGeneration(current),
		docKind:               current.Kind,
		docTitle:              current.Title,
		baseTitle:             baseTitle,
		docPath:               current.Path,
		savedLocation:         current.SavedLocation(),
		workspaceRoot:         state.session.Root,
		source:                []byte(current.Editor.CommittedString()),
		media:                 mediaSnap,
		targetPath:            path,
		locale:                state.effectiveLocale(),
		pdfPreset:             state.preferences.PDFPreset,
		templateFiles:         collectExportTemplateFiles(state.preferences.ExportTemplates),
		templateProtectPrefix: templateText(state, "protect"),
		payload:               payload,
	}

	ctx, cancel := context.WithCancel(context.Background())
	job := &directExportJob{
		id:         jobID,
		docID:      req.docID,
		docGen:     req.docGen,
		cancel:     cancel,
		workerDone: make(chan struct{}),
		settledUI:  make(chan struct{}),
	}
	if !directExports.tryRegister(state, job) {
		cancel()
		msg := state.local("当前窗口已有正在进行的导出任务，请等待完成", "An export is already in progress in this window")
		state.message = msg
		showFeedback(state, feedbackWarning, msg, msg)
		return
	}

	// Step 4 & 5: Pure background render + commit boundary in worker goroutine.
	go func() {
		defer close(job.workerDone)
		defer cancel()
		outcome := executeDirectExportWorker(ctx, req, spec)
		// Step 6: Safe post-D UI completion notification.
		coord.deliverSettlement(job, func() {
			coord.applyOutcome(spec, req, outcome)
		})
	}()
}

func executeDirectExportWorker(ctx context.Context, req directExportRequest, spec documentExportSpec) directExportOutcome {
	if ctx.Err() != nil {
		return directExportOutcome{
			writeRes:             workspace.ExportWriteResult{State: workspace.ExportUncommitted, Err: ctx.Err()},
			canceledBeforeCommit: true,
		}
	}
	source := expandDocumentBytesSnapshot(req.workspaceRoot, req.docPath, req.docKind, req.source)
	if spec.expandBibTeX {
		source = expandBibTeXSnapshot(req.workspaceRoot, req.docPath, req.docKind, source, req.pdfPreset, req.local)
	}
	projected, mediaLoad, err := prepareExportMediaSnapshot(req.media, source)
	if err != nil {
		return directExportOutcome{
			renderErr: err,
			writeRes:  workspace.ExportWriteResult{State: workspace.ExportUncommitted, Err: err},
		}
	}
	source = projected
	loadImage := mediaLoad
	if !spec.useVaultAssets {
		loadImage = func(relative string) ([]byte, error) {
			if strings.HasPrefix(relative, "__markstack_media__/") {
				return mediaLoad(relative)
			}
			if req.docPath == "" {
				return nil, os.ErrNotExist
			}
			return workspace.ReadAsset(req.workspaceRoot, req.docPath, req.savedLocation, relative)
		}
	}
	if ctx.Err() != nil {
		return directExportOutcome{
			writeRes:             workspace.ExportWriteResult{State: workspace.ExportUncommitted, Err: ctx.Err()},
			canceledBeforeCommit: true,
		}
	}
	data, msgSuffix, renderErr := spec.render(ctx, req, source, loadImage)
	if ctx.Err() != nil {
		return directExportOutcome{
			writeRes:             workspace.ExportWriteResult{State: workspace.ExportUncommitted, Err: ctx.Err()},
			canceledBeforeCommit: true,
		}
	}
	if renderErr != nil {
		return directExportOutcome{
			renderErr: renderErr,
			writeRes:  workspace.ExportWriteResult{State: workspace.ExportUncommitted, Err: renderErr},
		}
	}
	// Step 5: Re-check template target protection and execute three-state atomic write.
	if err := checkTemplateOutputFiles(req.targetPath, req.templateFiles, req.templateProtectPrefix); err != nil {
		return directExportOutcome{
			writeRes: workspace.ExportWriteResult{State: workspace.ExportUncommitted, Err: err},
		}
	}
	writeRes := spec.write(ctx, req.targetPath, data)
	canceledBeforeCommit := writeRes.State == workspace.ExportUncommitted && errors.Is(writeRes.Err, context.Canceled)
	return directExportOutcome{
		msgSuffix:            msgSuffix,
		writeRes:             writeRes,
		canceledBeforeCommit: canceledBeforeCommit,
	}
}

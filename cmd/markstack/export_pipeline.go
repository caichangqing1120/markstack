package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/exporttemplate"
	"markstack/internal/publication"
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
	snapshot       func(state *model, current *session.Document) publication.Renderer
	write          func(ctx context.Context, path string, data []byte) workspace.ExportWriteResult
	onSuccess      func()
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
		_, err := exporttemplate.LoadWordTemplate(t)
		return err
	case "html":
		_, err := exporttemplate.LoadHTMLTemplate(t)
		return err
	case "pdf":
		_, err := exporttemplate.LoadPDFTemplate(t)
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

func (c directExportCoordinator) applyOutcome(spec documentExportSpec, req publication.DirectExport, outcome publication.ExportOutcome) {
	state := c.state
	switch outcome.WriteRes.State {
	case workspace.ExportCommitted:
		if spec.onSuccess != nil {
			spec.onSuccess()
		}
		state.message = spec.successPrefix + filepath.Base(req.TargetPath) + outcome.MsgSuffix
		showFeedback(state, feedbackSuccess, spec.toastZH, spec.toastEN)
	case workspace.ExportCommittedDirSyncFailed:
		if spec.onSuccess != nil {
			spec.onSuccess()
		}
		warn := fmt.Sprintf(
			state.local("已写入 %s，但父目录同步失败：%v", "Exported %s, but parent directory sync failed: %v"),
			filepath.Base(req.TargetPath),
			outcome.WriteRes.Err,
		)
		state.message = warn
		showFeedback(state, feedbackWarning, "导出文件已写入，但目录同步失败", "Export written, but directory sync failed")
	default:
		if outcome.CanceledBeforeCommit {
			state.message = state.local("已取消导出", "Export canceled")
			return
		}
		if outcome.RenderErr != nil {
			msg := outcome.RenderErr.Error()
			state.message = msg
			if spec.toastRenderErr {
				showFeedback(state, feedbackError, msg, msg)
			}
			return
		}
		if outcome.WriteRes.Err != nil {
			errText := outcome.WriteRes.Err.Error()
			if errors.Is(outcome.WriteRes.Err, workspace.ErrConflict) {
				errText = state.local("无法覆盖该导出目标（目标不是普通文件或为符号链接）", "Cannot overwrite export target (not a regular file or is a symlink)")
			}
			state.message = errText
			showFeedback(state, feedbackError, errText, errText)
		}
	}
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
func runDocumentExport(state *model, pick func(vivaapp.SaveFileOptions) (string, error), spec documentExportSpec) {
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
	path, err := pick(vivaapp.SaveFileOptions{
		Title:            spec.dialogTitle,
		SuggestedName:    baseTitle + spec.nameSuffix,
		DefaultExtension: spec.defaultExt,
	})
	if errors.Is(err, vivaapp.ErrCanceled) {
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
	templates := publication.ProtectTemplates(state.preferences.ExportTemplates, state.effectiveLocale())
	if err := templates.Check(path); err != nil {
		state.message = err.Error()
		showFeedback(state, feedbackError, state.message, state.message)
		return
	}

	// Step 3: Deep-copy immutable request snapshot on UI thread.
	jobID := directExportNextID.Add(1)
	worker := publication.ExportWorker{
		ExpandBibTeX: spec.expandBibTeX, UseVaultAssets: spec.useVaultAssets,
		Render: spec.snapshot(state, current), Write: spec.write,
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
	req := publication.DirectExport{
		DocKind:    current.Kind,
		DocTitle:   current.Title,
		Source:     []byte(current.Editor.CommittedString()),
		Media:      mediaSnap,
		TargetPath: path,
		Locale:     state.effectiveLocale(),
		PDFPreset:  state.preferences.PDFPreset,
		Templates:  templates,
	}

	ctx, cancel := context.WithCancel(context.Background())
	job := &directExportJob{
		id:         jobID,
		docID:      current.ID,
		docGen:     state.documentGeneration(current),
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
		outcome := req.Execute(ctx, worker)
		// Step 6: Safe post-D UI completion notification.
		coord.deliverSettlement(job, func() {
			coord.applyOutcome(spec, req, outcome)
		})
	}()
}

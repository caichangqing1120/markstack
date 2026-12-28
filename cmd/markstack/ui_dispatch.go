package main

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/vivaui/viva/text"

	"markstack/cmd/markstack/editoradapter"
	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

var (
	errUIUnavailable = errors.New("UI unavailable")
	errUIInFlight    = errors.New("UI callback has already started")
)

const uiDispatchTimeout = 5 * time.Second

type uiTask struct {
	ctx         context.Context
	gen         uint64
	keepOnClose bool
	fn          func()
}

func (state *uiRuntimeState) isClosed() bool {
	if state == nil || state.uiDone == nil {
		return true
	}
	select {
	case <-state.uiDone:
		return true
	default:
		return false
	}
}

func (state *uiRuntimeState) enterUI() func() {
	runtime.LockOSThread()
	thread := currentUIThreadID()
	if state.uiThreadID.Load() == thread {
		return runtime.UnlockOSThread
	}
	state.uiCallbacks.Lock()
	state.uiThreadID.Store(thread)
	return func() {
		state.uiThreadID.Store(0)
		state.uiCallbacks.Unlock()
		runtime.UnlockOSThread()
	}
}

func (state *model) dispatchUI(ctx context.Context, fn func()) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case <-state.runtime.uiDone:
		return errUIUnavailable
	default:
	}
	if thread := state.runtime.uiThreadID.Load(); thread != 0 && thread == currentUIThreadID() {
		fn()
		return nil
	}
	ctx, cancel := context.WithTimeoutCause(ctx, uiDispatchTimeout, errUIUnavailable)
	defer cancel()
	done := make(chan error, 1)
	var claimed atomic.Bool
	task := func() {
		if err := context.Cause(ctx); err != nil {
			done <- err
			return
		}
		select {
		case <-state.runtime.uiDone:
			done <- errUIUnavailable
		default:
			if !claimed.CompareAndSwap(false, true) {
				return
			}
			fn()
			done <- nil
		}
	}
	if err := state.dispatchUIAsync(ctx, task); err != nil {
		return err
	}
	resultOr := func(fallback error) error {
		if claimed.CompareAndSwap(false, true) {
			return fallback
		}
		select {
		case err := <-done:
			return err
		default:
			return fmt.Errorf("%w: %w", fallback, errUIInFlight)
		}
	}
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return resultOr(context.Cause(ctx))
	case <-state.runtime.uiDone:
		return resultOr(errUIUnavailable)
	}
}

func (state *model) dispatchUIAsync(ctx context.Context, task func()) error {
	if state == nil || task == nil {
		return nil
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	if state.runtime.isClosed() {
		return errUIUnavailable
	}
	var ctxDone <-chan struct{}
	if ctx != nil {
		ctxDone = ctx.Done()
	}
	item := uiTask{
		ctx:         ctx,
		gen:         state.runtime.windowGen.Load(),
		keepOnClose: false,
		fn:          task,
	}
	select {
	case state.runtime.uiQueue <- item:
	case <-ctxDone:
		return context.Cause(ctx)
	case <-state.runtime.uiDone:
		return errUIUnavailable
	}
	if state.runtime.isClosed() {
		return errUIUnavailable
	}
	state.runtime.uiHandleMu.Lock()
	application := state.runtime.appHandle
	state.runtime.uiHandleMu.Unlock()
	if application == nil || !application.Delivery().Post(func() {
		state.drainUIQueue()
		if !state.runtime.isClosed() {
			state.invalidator.Invalidate()
		}
	}) {
		if !state.runtime.isClosed() {
			state.invalidator.Invalidate()
		}
	}
	return nil
}

func (state *uiRuntimeState) uiTextHandler(handler func(vivaapp.TextEvent) (vivaapp.TextState, error)) func(vivaapp.TextEvent) (vivaapp.TextState, error) {
	return func(event vivaapp.TextEvent) (vivaapp.TextState, error) {
		defer state.enterUI()()
		return handler(event)
	}
}

func (state *model) drainUIQueue() {
	if len(state.runtime.uiQueue) == 0 {
		return
	}
	defer state.runtime.enterUI()()
	ranAny := false
	for {
		select {
		case task := <-state.runtime.uiQueue:
			if task.fn == nil {
				continue
			}
			if !task.keepOnClose {
				if state.runtime.isClosed() {
					continue
				}
				if task.ctx != nil && task.ctx.Err() != nil {
					continue
				}
				if task.gen != state.runtime.windowGen.Load() {
					continue
				}
			}
			task.fn()
			ranAny = true
		default:
			if ranAny && !state.runtime.isClosed() {
				state.invalidator.Invalidate()
			}
			return
		}
	}
}

func (state *model) drainAsync() {
	defer state.runtime.enterUI()()
	state.drainUIQueue()
	state.drainWorkspaceSearch()
	state.drainBacklinks()
	state.panels.drainVaultGraph()
	state.drainTags()
	state.drainMediaManager()
	state.drainDiskWatch()
	state.persistence.drainRecoveryErrors()
	state.drainSessionManifestErrors()
	state.drainAutoSave()
	state.drainImageHost()
	state.syncCoord().drainSync()
}

type documentIdentity struct {
	document *session.Document
	editor   *text.Editor
	path     string
}

func identifyDocument(d *session.Document) documentIdentity {
	if d == nil {
		return documentIdentity{}
	}
	return documentIdentity{d, editoradapter.Native(d.Editor), d.Path}
}

// Saving under a new path does not invalidate the editor's current view.
func (v documentIdentity) sameEditor(d *session.Document) bool {
	return v.document == d && (d == nil || v.editor == editoradapter.Native(d.Editor))
}

func (state *model) syncDocumentGenerations() {
	if state.runtime.docGenerations == nil {
		return
	}
	current := make(map[int]documentIdentity, len(state.session.Tabs))
	for _, document := range state.session.Tabs {
		current[document.ID] = identifyDocument(document)
	}
	previous := state.runtime.docIdentities
	state.runtime.docIdentities = current
	for id, prior := range previous {
		if current[id] != prior {
			state.bumpDocumentGeneration(id)
		}
	}
	for id := range current {
		if state.runtime.docGenerations[id] == 0 {
			state.runtime.docGenerations[id] = 1
		}
	}
}

func (state *model) documentGeneration(document *session.Document) uint64 {
	if document == nil {
		return 0
	}
	if state.runtime.docGenerations == nil {
		state.runtime.docGenerations = make(map[int]uint64)
	}
	state.syncDocumentGenerations()
	return state.runtime.docGenerations[document.ID]
}

func (state *model) bumpDocumentGeneration(docID int) {
	if state.runtime.docGenerations == nil {
		state.runtime.docGenerations = make(map[int]uint64)
	}
	state.runtime.docGenerations[docID]++
	state.proposals.expireDocument(docID)
	if state.ai.bar != nil && state.ai.bar.target.documentID == docID {
		state.ai.bar = nil
	}
	if state.mcp.picker != nil && state.mcp.picker.target.documentID == docID {
		state.mcp.picker.cancel()
		state.mcp.picker = nil
	}
}

func (state *model) shutdownBackground() {
	defer state.runtime.enterUI()()
	// Step 1: Mark window closed and advance windowGen before stopping services so any
	// concurrently or previously enqueued async UI task is invalidated immediately.
	select {
	case <-state.runtime.uiDone:
		return
	default:
	}
	close(state.runtime.uiDone)
	state.runtime.windowGen.Add(1)

	// Step 2: Cancel and wait for all background workers and services to stop.
	state.runtime.desktop.stopStartupAsync()
	directExports.cancel(state)
	state.persistence.stopRecentPreviews()
	state.ai.stopAIStreamTicker()
	state.aiCtrl().clearAIGhost()
	state.ai.cancelAISwitcherFetch()
	state.aiCtrl().stopAIChat()
	state.proposals.shutdown()
	if state.ai.cancelBackground != nil {
		state.ai.cancelBackground()
	}
	state.mcp.stopMCPServer()
	if state.mcp.runtime.ClientManager != nil {
		state.mcp.runtime.ClientManager.Shutdown()
	}
	state.ai.workers.Wait()
	state.ai.replay, state.ai.bar, state.mcp.picker = nil, nil, nil
	for _, hook := range state.runtime.shutdownHooks {
		hook()
	}
	state.runtime.shutdownHooks = nil
	state.updates.close()
	watch := &state.persistence.diskWatch
	releasedRoot := watch.releaseDaemon(false)
	if state.session.Root != "" && state.session.Root != releasedRoot &&
		!state.runtime.isDetachedWindow &&
		!anyDetachedWindowUsesRoot(state.runtime.detachedWindows, state.session.Root, map[*model]bool{state: true}) {
		if done := workspace.ReleaseVaultDaemonIfUnreferencedAsync(state.session.Root); done != nil {
			<-done
		}
	}
	watch.waitClosingDaemons()
	detachedWindows.detachClosed(state)
	state.aux.shutdownRuntime()
	state.persistence.stopDiskWatch()
	state.panels.stopVaultGraph()
	state.panels.backlinks.scan.stop()
	state.panels.refPane.clear()
	state.tags.scan.stop()
	state.panels.publication.stop()
	state.media.closeMediaManager()
	state.imageHost.closeForm()
	state.sync.shutdown()
	state.ai.form = nil
	state.imageHost.clearImagePaste()
	state.imageHost.publish.stop()
	state.workspaceSearch.cancelWorkspaceSearch()

	// Steps 3 & 4: Drain queue, discarding all stale !keepOnClose async tasks while
	// executing only explicitly marked keepOnClose synchronization cleanups.
	state.drainUIQueue()
}

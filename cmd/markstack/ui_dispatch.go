package main

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/text"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

var (
	errUIUnavailable = errors.New("UI unavailable")
	errUIInFlight    = errors.New("UI callback has already started")
)

const uiDispatchTimeout = 5 * time.Second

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
	select {
	case state.runtime.uiQueue <- task:
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-state.runtime.uiDone:
		return errUIUnavailable
	}
	state.runtime.uiHandleMu.Lock()
	application := state.runtime.appHandle
	state.runtime.uiHandleMu.Unlock()
	if application == nil || !application.Delivery().Post(func() {
		state.drainUIQueue()
		state.invalidator.Invalidate()
	}) {
		state.invalidator.Invalidate()
	}
	return nil
}

func (state *uiRuntimeState) uiTextHandler(handler func(app.TextEvent) (app.TextState, error)) func(app.TextEvent) (app.TextState, error) {
	return func(event app.TextEvent) (app.TextState, error) {
		defer state.enterUI()()
		return handler(event)
	}
}

func (state *model) drainUIQueue() {
	if len(state.runtime.uiQueue) == 0 {
		return
	}
	defer state.runtime.enterUI()()
	for {
		select {
		case fn := <-state.runtime.uiQueue:
			fn()
		default:
			state.invalidator.Invalidate()
			return
		}
	}
}

func (state *model) drainAsync() {
	defer state.runtime.enterUI()()
	state.drainUIQueue()
	state.drainWorkspaceSearch()
	state.drainBacklinks()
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

func (state *model) syncDocumentGenerations() {
	if state.runtime.docGenerations == nil {
		return
	}
	current := make(map[int]documentIdentity, len(state.session.Tabs))
	for _, document := range state.session.Tabs {
		current[document.ID] = documentIdentity{document, document.Editor, document.Path}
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
	select {
	case <-state.runtime.uiDone:
		return
	default:
	}
	close(state.runtime.uiDone)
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
	if state.mcp.clientManager != nil {
		state.mcp.clientManager.Shutdown()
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
	shutdownRuntimeServices(state)
	state.persistence.stopDiskWatch()
	state.panels.backlinks.scan.stop()
	state.tags.scan.stop()
	state.panels.publication.stop()
	state.media.closeMediaManager()
	state.imageHost.closeForm()
	state.sync.shutdown()
	state.ai.form = nil
	state.imageHost.clearImagePaste()
	state.imageHost.publish.stop()
	state.workspaceSearch.cancelWorkspaceSearch()
	state.drainUIQueue()
}

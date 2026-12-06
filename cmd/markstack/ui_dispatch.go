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

func (state *model) enterUI() func() {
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
	case <-state.uiDone:
		return errUIUnavailable
	default:
	}
	if thread := state.uiThreadID.Load(); thread != 0 && thread == currentUIThreadID() {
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
		case <-state.uiDone:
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
	case <-state.uiDone:
		return resultOr(errUIUnavailable)
	}
}

func (state *model) dispatchUIAsync(ctx context.Context, task func()) error {
	select {
	case state.uiQueue <- task:
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-state.uiDone:
		return errUIUnavailable
	}
	state.uiHandleMu.Lock()
	application := state.appHandle
	state.uiHandleMu.Unlock()
	if application != nil {
		application.Post(state.drainUIQueue)
	} else {
		state.invalidator.Invalidate()
	}
	return nil
}

func (state *model) uiTextHandler(handler func(app.TextEvent) (app.TextState, error)) func(app.TextEvent) (app.TextState, error) {
	return func(event app.TextEvent) (app.TextState, error) {
		defer state.enterUI()()
		return handler(event)
	}
}

func (state *model) drainUIQueue() {
	if len(state.uiQueue) == 0 {
		return
	}
	defer state.enterUI()()
	for {
		select {
		case fn := <-state.uiQueue:
			fn()
		default:
			state.invalidator.Invalidate()
			return
		}
	}
}

func (state *model) drainAsync() {
	defer state.enterUI()()
	state.drainUIQueue()
	state.drainWorkspaceSearch()
	state.drainBacklinks()
	state.drainTags()
	state.drainMediaManager()
	state.drainDiskWatch()
	state.drainRecoveryErrors()
	state.drainSessionManifestErrors()
	state.drainAutoSave()
	state.drainImageHost()
	state.drainSync()
}

type documentIdentity struct {
	document *session.Document
	editor   *text.Editor
	path     string
}

func (state *model) syncDocumentGenerations() {
	if state.docGenerations == nil {
		return
	}
	current := make(map[int]documentIdentity, len(state.session.Tabs))
	for _, document := range state.session.Tabs {
		current[document.ID] = documentIdentity{document, document.Editor, document.Path}
	}
	previous := state.docIdentities
	state.docIdentities = current
	for id, prior := range previous {
		if current[id] != prior {
			state.bumpDocumentGeneration(id)
		}
	}
	for id := range current {
		if state.docGenerations[id] == 0 {
			state.docGenerations[id] = 1
		}
	}
}

func (state *model) documentGeneration(document *session.Document) uint64 {
	if document == nil {
		return 0
	}
	if state.docGenerations == nil {
		state.docGenerations = make(map[int]uint64)
	}
	state.syncDocumentGenerations()
	return state.docGenerations[document.ID]
}

func (state *model) bumpDocumentGeneration(docID int) {
	if state.docGenerations == nil {
		state.docGenerations = make(map[int]uint64)
	}
	state.docGenerations[docID]++
	state.proposals.expireDocument(docID)
	if state.aiBar != nil && state.aiBar.target.documentID == docID {
		state.aiBar = nil
	}
	if state.mcpPicker != nil && state.mcpPicker.target.documentID == docID {
		state.mcpPicker.cancel()
		state.mcpPicker = nil
	}
}

func (state *model) shutdownBackground() {
	defer state.enterUI()()
	select {
	case <-state.uiDone:
		return
	default:
	}
	close(state.uiDone)
	state.stopAIStreamTicker()
	state.clearAIGhost()
	state.cancelAISwitcherFetch()
	state.stopAIChat()
	state.proposals.shutdown()
	if state.cancelAIBackground != nil {
		state.cancelAIBackground()
	}
	state.stopMCPServer()
	if state.mcpClientManager != nil {
		state.mcpClientManager.Shutdown()
	}
	state.aiWorkers.Wait()
	state.aiReplay, state.aiBar, state.mcpPicker = nil, nil, nil
	for _, hook := range state.shutdownHooks {
		hook()
	}
	state.shutdownHooks = nil
	state.updates.close()
	if state.session.Root != "" {
		workspace.CloseVaultDaemon(state.session.Root)
	}
	shutdownRuntimeServices(state)
	state.stopDiskWatch()
	state.backlinks.scan.stop()
	state.closeMediaManager()
	state.imageHost.closeForm()
	state.sync.shutdown()
	state.aiForm = nil
	state.clearImagePaste()
	state.cancelWorkspaceSearch()
	state.drainUIQueue()
}

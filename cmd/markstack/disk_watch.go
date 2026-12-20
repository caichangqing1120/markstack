package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"markstack/internal/diskwatch"
	"markstack/internal/icons"
	"markstack/internal/session"
	"markstack/internal/workspace"
	"markstack/internal/workspace/treeindex"
)

const (
	diskPollInterval            = diskwatch.DefaultInterval
	diskWatcherFallbackInterval = diskwatch.DefaultWatcherInterval
	treeReloadDebounce          = time.Second
)

var (
	largePreviewText    = largeFilePreviewLabel(nil)
	diskReloadID        = controlTree.ID(page, "disk-reload")
	diskIgnoreID        = controlTree.ID(page, "disk-ignore")
	diskSaveAsID        = controlTree.ID(page, "disk-save-as")
	diskReloadConfirmID = controlTree.ID(page, "disk-reload-confirm")
	diskReloadCancelID  = controlTree.ID(page, "disk-reload-cancel")
	diskReloadScope     = controlTree.ID(page, "disk-reload-scope")
	diskReloadBackdrop  = controlTree.ID(page, "disk-reload-backdrop")
)

func largeFilePreviewLabel(local func(zh, en string) string) string {
	zh, en := "超大文件只读视图（>%d MiB）", "Large file read-only view (>%d MiB)"
	label := zh
	if local != nil {
		label = local(zh, en)
	}
	return fmt.Sprintf(label, workspace.MaxDocumentSize>>20)
}

type diskWatchEntry struct {
	path                  string
	baseline, observed    workspace.DiskRevision
	ignored, ignoredDirty bool
}

type diskReloadRequest struct {
	document *session.Document
	editor   *text.Editor
	draft    string
	revision workspace.DiskRevision
}

type diskWatch struct {
	entries            map[*session.Document]diskWatchEntry
	poller             *diskwatch.Poller
	targetsBuf         []diskwatch.Target
	syncedTargets      []diskwatch.Target
	syncedHasOSWatcher bool
	syncedTreeRoot     string
	syncedTreeFallback bool
	timer              *time.Timer
	due                time.Time
	confirm            *diskReloadRequest
	treeRoot           string
	treeDigest         uint64
	treeSeeded         bool
	treeScan           panelScan[uint64]
	reloadScan         panelScan[[]workspace.Node]
	reloadPendingAt    time.Time
	reloadRoot         string
	lastDaemonSeq      uint64
	daemonRoot         string
	daemonUnsub        func()
	daemonClosing      []<-chan struct{}
	csvValid           bool
	csvDocID           int
	csvSavedRev        workspace.DiskRevision
	csvHasDelimiter    bool
}

func sameDiskTargets(a, b []diskwatch.Target) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].DocID != b[i].DocID || a[i].Path != b[i].Path || !a[i].Baseline.Same(b[i].Baseline) {
			return false
		}
	}
	return true
}

func applyReadOnlyTextEvent(editor *text.Editor, event app.TextEvent) app.TextState {
	if editor == nil {
		return app.TextState{}
	}
	if event.Kind == app.TextSetSelection {
		event.Apply(editor)
	} else if event.Kind == app.TextCommandEvent {
		switch event.Command {
		case app.TextSelectAll, app.TextMoveLeft, app.TextMoveRight, app.TextMoveWordLeft, app.TextMoveWordRight,
			app.TextMoveLeftAndModifySelection, app.TextMoveRightAndModifySelection, app.TextMoveWordLeftAndModifySelection,
			app.TextMoveWordRightAndModifySelection, app.TextMoveLineStart, app.TextMoveLineEnd, app.TextMoveDocumentStart,
			app.TextMoveDocumentEnd, app.TextMoveLineStartAndModifySelection, app.TextMoveLineEndAndModifySelection,
			app.TextMoveDocumentStartAndModifySelection, app.TextMoveDocumentEndAndModifySelection:
			event.Apply(editor)
		}
	}
	return app.TextStateOf(editor)
}

// Stage C-2 (Integrator-C): main.go:371 can inline applyReadOnlyTextEvent and
// remove this thin *model wrapper.
func (state *model) onReadOnlyTextEvent(event app.TextEvent) (app.TextState, error) {
	return applyReadOnlyTextEvent(state.session.Current().Editor, event), nil
}

func (state *model) syncDiskWatch() {
	watch := &state.persistence.diskWatch
	for document := range watch.entries {
		found := false
		for _, tab := range state.session.Tabs {
			if tab == document && tab.Path != "" {
				found = true
				break
			}
		}
		if !found {
			delete(watch.entries, document)
		}
	}
	watch.targetsBuf = watch.targetsBuf[:0]
	for _, document := range state.session.Tabs {
		if document.Path == "" {
			continue
		}
		entry := watch.entries[document]
		baseline := document.SavedRevision()
		if entry.path != document.Path || !entry.baseline.Same(baseline) {
			if watch.entries == nil {
				watch.entries = make(map[*session.Document]diskWatchEntry)
			}
			watch.entries[document] = diskWatchEntry{path: document.Path, baseline: baseline, observed: baseline}
		}
		watch.targetsBuf = append(watch.targetsBuf, diskwatch.Target{
			DocID:    document.ID,
			Path:     document.Path,
			Baseline: baseline,
		})
	}
	if state.session.Root != watch.treeRoot {
		prevRoot := watch.treeRoot
		watch.treeScan.stop()
		watch.reloadScan.stop()
		watch.reloadPendingAt = time.Time{}
		watch.reloadRoot = ""
		watch.treeRoot = state.session.Root
		watch.treeDigest = 0
		watch.treeSeeded = false
		watch.lastDaemonSeq = 0
		watch.detachForRoot(prevRoot, state.session.Root, state.runtime.isDetachedWindow, state.runtime.detachedWindows, state)
		if state.session.Root != "" {
			watch.attachDaemon(state.session.Root, state.invalidator.Invalidate)
		}
	}
	if len(watch.entries) == 0 && state.session.Root == "" {
		state.persistence.stopDiskWatch()
		return
	}

	hasOSWatcher := false
	if watch.treeRoot != "" {
		if daemon := workspace.PeekVaultDaemon(watch.treeRoot); daemon != nil && daemon.HasWatcher() {
			hasOSWatcher = true
		}
	}
	watch.ensurePoller(state)
	if !sameDiskTargets(watch.syncedTargets, watch.targetsBuf) || watch.syncedHasOSWatcher != hasOSWatcher {
		watch.syncedTargets = append(watch.syncedTargets[:0], watch.targetsBuf...)
		watch.syncedHasOSWatcher = hasOSWatcher
		watch.poller.Sync(watch.syncedTargets, hasOSWatcher)
	}
	treeFallback := state.session.Root != "" && !hasOSWatcher
	if watch.syncedTreeRoot != state.session.Root || watch.syncedTreeFallback != treeFallback {
		watch.syncedTreeRoot = state.session.Root
		watch.syncedTreeFallback = treeFallback
		watch.poller.SyncTreeFallback(state.session.Root, treeFallback)
	}

	// Arm a one-shot timer ONLY for debounced workspace tree reload (reloadPendingAt).
	// Idle open documents never arm a periodic UI timer; diskwatch.Poller wakes UI
	// exclusively when an observed revision actually changes.
	if !watch.reloadPendingAt.IsZero() && watch.timer == nil {
		now := time.Now()
		due := watch.reloadPendingAt
		wait := max(time.Millisecond, due.Sub(now))
		watch.due = due
		watch.timer = time.AfterFunc(wait, state.invalidator.Invalidate)
	}
}

func (watch *diskWatch) ensurePoller(state *model) {
	if watch.poller != nil {
		return
	}
	watch.poller = diskwatch.NewPoller(diskwatch.Config{
		Interval:          diskPollInterval,
		WatcherInterval:   diskWatcherFallbackInterval,
		ComputeTreeDigest: diskwatch.ComputeTreeDigest,
		OnChange: func(ctx context.Context, changed []diskwatch.Observation) {
			_ = state.dispatchUIAsync(ctx, func() {
				watch.applyObservations(state, changed)
			})
		},
		OnTreeChange: func(ctx context.Context, root string, digest uint64) {
			_ = state.dispatchUIAsync(ctx, func() {
				watch.applyTreeDigestChange(state, root, digest)
			})
		},
	})
}

func (watch *diskWatch) detachForRoot(previousRoot, currentRoot string, isDetached bool, detached []detachedWindowEntry, self *model) {
	if previousRoot == "" || previousRoot == currentRoot {
		return
	}
	if watch.daemonRoot == previousRoot {
		watch.releaseDaemon(true)
		return
	}
	if isDetached {
		return
	}
	if anyDetachedWindowUsesRoot(detached, previousRoot, map[*model]bool{self: true}) {
		return
	}
	if workspace.PeekVaultDaemon(previousRoot) != nil {
		watch.releaseUnownedDaemonAsync(previousRoot)
	}
}

func (watch *diskWatch) attachDaemon(root string, notify func()) {
	if root == "" {
		return
	}
	if watch.daemonRoot == root && watch.daemonUnsub != nil {
		return
	}
	if watch.daemonRoot != "" {
		watch.releaseDaemon(true)
	}
	if daemon, err := workspace.AcquireVaultDaemon(root); err == nil && daemon != nil {
		watch.daemonRoot = root
		watch.daemonUnsub = daemon.SubscribeNotify(notify)
		watch.lastDaemonSeq = daemon.FSEventSeq()
		watch.treeSeeded = daemon.WatcherReady()
	}
}

func (watch *diskWatch) pruneClosingDaemons() {
	if len(watch.daemonClosing) == 0 {
		return
	}
	kept := watch.daemonClosing[:0]
	for _, ch := range watch.daemonClosing {
		select {
		case <-ch:
		default:
			kept = append(kept, ch)
		}
	}
	clear(watch.daemonClosing[len(kept):])
	watch.daemonClosing = kept
}

func (watch *diskWatch) releaseDaemon(async bool) string {
	unsub := watch.daemonUnsub
	watch.daemonUnsub = nil
	if unsub != nil {
		unsub()
	}
	root := watch.daemonRoot
	watch.daemonRoot = ""
	if root == "" {
		return ""
	}
	watch.pruneClosingDaemons()
	if async {
		if done := workspace.ReleaseVaultDaemonAsync(root); done != nil {
			watch.daemonClosing = append(watch.daemonClosing, done)
		}
	} else {
		workspace.ReleaseVaultDaemon(root)
	}
	return root
}

func (watch *diskWatch) releaseUnownedDaemonAsync(root string) {
	if root == "" {
		return
	}
	watch.pruneClosingDaemons()
	if done := workspace.ReleaseVaultDaemonIfUnreferencedAsync(root); done != nil {
		watch.daemonClosing = append(watch.daemonClosing, done)
	}
}

func (watch *diskWatch) waitClosingDaemons() {
	closing := watch.daemonClosing
	watch.daemonClosing = nil
	for _, ch := range closing {
		<-ch
	}
}

func (state *persistenceState) stopDiskWatch() {
	watch := &state.diskWatch
	if watch.timer != nil {
		watch.timer.Stop()
	}
	if watch.poller != nil {
		watch.poller.Stop()
	}
	watch.treeScan.stop()
	watch.reloadScan.stop()
	watch.releaseDaemon(true)
	watch.pruneClosingDaemons()
	closing := watch.daemonClosing
	*watch = diskWatch{daemonClosing: closing}
}

func workspaceNodesDiff(oldNodes, newNodes []workspace.Node) (changed, imageChanged bool) {
	return treeindex.NodesDiff(oldNodes, newNodes)
}

func documentHasCSVDelimiter(watch *diskWatch, doc *session.Document) bool {
	if doc == nil {
		return false
	}
	rev := doc.SavedRevision()
	dirty := doc.Dirty()
	if !dirty && watch.csvValid && watch.csvDocID == doc.ID && watch.csvSavedRev.Same(rev) {
		return watch.csvHasDelimiter
	}
	has := strings.ContainsAny(doc.Text(), ",\t")
	if !dirty {
		watch.csvValid = true
		watch.csvDocID = doc.ID
		watch.csvSavedRev = rev
		watch.csvHasDelimiter = has
	} else {
		watch.csvValid = false
	}
	return has
}

func (watch *diskWatch) applyObservations(state *model, changed []diskwatch.Observation) {
	if modelIsClosed(state) || len(changed) == 0 {
		return
	}
	for _, obs := range changed {
		var target *session.Document
		for _, tab := range state.session.Tabs {
			if tab != nil && tab.ID == obs.DocID && tab.Path == obs.Path {
				target = tab
				break
			}
		}
		if target == nil || !target.SavedRevision().Same(obs.Baseline) {
			continue
		}
		watch.applyObservation(state, target, obs.Observed, false)
	}
}

func (watch *diskWatch) applyObservation(state *model, document *session.Document, observed workspace.DiskRevision, showAgain bool) diskWatchEntry {
	entry := watch.entries[document]
	if entry.path != document.Path || !entry.baseline.Same(document.SavedRevision()) {
		state.syncDiskWatch()
		entry = watch.entries[document]
	}
	if entry.path == "" {
		return entry
	}
	if showAgain || !observed.Same(entry.observed) {
		entry.ignored = false
	}
	entry.observed = observed
	watch.entries[document] = entry
	if watch.poller != nil {
		watch.poller.RecordObserved(document.ID, entry.path, entry.baseline, observed)
	}
	if state.preferences.ExternalChangePolicy == "auto_reload" && !showAgain && observed.Available() && !observed.Same(entry.baseline) &&
		entry.baseline.Same(document.SavedRevision()) && !document.Dirty() && !state.hasCommittedProjectionFor(document) && !state.documentComposing(document) && state.session.Pending() == nil {
		selection := document.Editor.Selection()
		if document.Editor.Caret() == selection.Start {
			selection.Start, selection.End = selection.End, selection.Start
		}
		if err := state.session.Reload(document, observed, false); err == nil {
			count := document.Editor.RuneCount()
			document.Editor.SetSelection(text.Range{Start: min(selection.Start, count), End: min(selection.End, count)})
			if state.session.Current() == document {
				state.resetDocumentView()
			}
			state.syncDiskWatch()
			return watch.entries[document]
		}
	}
	return entry
}

func (watch *diskWatch) applyTreeDigestChange(state *model, root string, digest uint64) {
	if modelIsClosed(state) || root == "" || state.session.Root != root || watch.treeRoot != root {
		return
	}
	watch.treeSeeded = true
	watch.treeDigest = digest
	if state.tree.fileAction != fileActionNone {
		return
	}
	watch.reloadPendingAt = time.Now()
	state.drainDiskWatch()
}

func (state *model) drainDiskWatch() {
	watch := &state.persistence.diskWatch
	var activeDaemon *workspace.VaultDaemon
	if watch.treeRoot != "" {
		activeDaemon = workspace.PeekVaultDaemon(watch.treeRoot)
	}
	now := time.Now()
	scheduleReload := func(delay time.Duration) {
		if state.session.Root == "" || state.session.Root != watch.treeRoot {
			return
		}
		target := now.Add(delay)
		if watch.reloadPendingAt.IsZero() || target.After(watch.reloadPendingAt) {
			watch.reloadPendingAt = target
		}
		if watch.timer == nil || watch.due.After(watch.reloadPendingAt) {
			if watch.timer != nil {
				watch.timer.Stop()
			}
			wait := max(time.Millisecond, time.Until(watch.reloadPendingAt))
			watch.due = watch.reloadPendingAt
			watch.timer = time.AfterFunc(wait, state.invalidator.Invalidate)
		}
	}
	if activeDaemon != nil {
		if !watch.treeSeeded && activeDaemon.WatcherReady() {
			watch.treeSeeded = true
		}
		if seq := activeDaemon.FSEventSeq(); seq != watch.lastDaemonSeq {
			watch.lastDaemonSeq = seq
			if state.session.Root == watch.treeRoot && watch.treeRoot != "" {
				scheduleReload(treeReloadDebounce)
			}
		}
	}
	if res, ready := watch.treeScan.receive(); ready && res.err == nil && state.session.Root == watch.treeRoot && watch.treeRoot != "" {
		if !watch.treeSeeded {
			watch.treeDigest = res.data
			watch.treeSeeded = true
		} else if res.data != watch.treeDigest && state.tree.fileAction == fileActionNone {
			watch.treeDigest = res.data
			scheduleReload(0)
		}
	}
	if !watch.reloadPendingAt.IsZero() && !now.Before(watch.reloadPendingAt) && watch.reloadScan.ready == nil &&
		state.tree.fileAction == fileActionNone && state.session.Root == watch.treeRoot && watch.treeRoot != "" {
		root := state.session.Root
		watch.reloadPendingAt = time.Time{}
		if watch.timer != nil {
			watch.timer.Stop()
			watch.timer = nil
		}
		watch.due = time.Time{}
		watch.reloadRoot = root
		watch.reloadScan.start(state.invalidator.Invalidate, func(ctx context.Context) ([]workspace.Node, error) {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return workspace.Scan(root)
		})
	}
	if res, ready := watch.reloadScan.receive(); ready && res.err == nil && state.session.Root == watch.reloadRoot && watch.reloadRoot != "" {
		merged := mergeLazyExpandedSubtrees(state, res.data)
		changed, imageChanged := treeindex.NodesDiff(state.session.Nodes, merged)
		if changed {
			state.session.Nodes = merged
			state.tree.invalidateTreeCache()
			state.refreshBacklinks()
		}
		if imageChanged {
			state.html.clearImages()
			state.media.markdownPath = ""
			state.media.markdownBlocks = nil
			state.media.markdownInlineBlocks = nil
		}
	}
	// Normal idle path returns immediately: watch.due is zero unless reloadPendingAt
	// armed a one-shot timer or a test explicitly forced an immediate poll.
	if watch.due.IsZero() || now.Before(watch.due) {
		return
	}
	if watch.timer != nil {
		watch.timer.Stop()
		watch.timer = nil
	}
	watch.due = time.Time{}
	if len(watch.entries) > 0 {
		if watch.poller != nil {
			if changed := watch.poller.PollNow(); len(changed) > 0 {
				watch.applyObservations(state, changed)
			}
		} else {
			for document, entry := range watch.entries {
				if document.Path != entry.path || !document.SavedRevision().Same(entry.baseline) {
					continue
				}
				state.observeDisk(document, false)
			}
		}
	}
	if state.session.Root != "" && state.tree.fileAction == fileActionNone && watch.treeScan.ready == nil &&
		(activeDaemon == nil || !activeDaemon.HasWatcher()) {
		root := state.session.Root
		watch.treeScan.start(state.invalidator.Invalidate, func(ctx context.Context) (uint64, error) {
			return diskwatch.ComputeTreeDigest(ctx, root)
		})
	}
	state.syncDiskWatch()
}

func (state *model) observeDisk(document *session.Document, showAgain bool) diskWatchEntry {
	entry := state.persistence.diskWatch.entries[document]
	if entry.path != document.Path || !entry.baseline.Same(document.SavedRevision()) {
		state.syncDiskWatch()
		entry = state.persistence.diskWatch.entries[document]
	}
	if entry.path == "" {
		return entry
	}
	observed := workspace.ReadDiskRevision(entry.path)
	return state.persistence.diskWatch.applyObservation(state, document, observed, showAgain)
}

// Stage C-2 (Integrator-C): ui.go:1031 can call state.persistence.diskWatch.openReload(state, ...)
// and remove this thin *model wrapper.
func (state *model) openDiskReload(document *session.Document, expected workspace.DiskRevision) {
	state.persistence.diskWatch.openReload(state, document, expected)
}

func (watch *diskWatch) openReload(state *model, document *session.Document, expected workspace.DiskRevision) {
	if !state.prepareDocumentNavigation() || state.session.Current() != document {
		return
	}
	if !state.observeDisk(document, false).observed.Same(expected) {
		state.message = state.local("磁盘版本已再次变化，请重试", "Disk file changed again; please retry")
		return
	}
	if document.Dirty() {
		watch.confirm = &diskReloadRequest{document, document.Editor, document.Editor.CommittedString(), expected}
		return
	}
	state.reloadDisk(document, expected, false)
}

func (state *model) reloadDisk(document *session.Document, expected workspace.DiskRevision, discardDraft bool) {
	if state.documentComposing(document) {
		state.message = session.ErrCompositionPending.Error()
		return
	}
	if err := state.session.Reload(document, expected, discardDraft); err != nil {
		state.observeDisk(document, false)
		state.message = state.local("重新加载失败：", "Reload failed: ") + err.Error()
		return
	}
	state.media.rollbackPendingImageRenames(state.session.Root, document)
	delete(state.media.imageRenames, document.ID)
	state.resetDocumentView()
	state.syncDiskWatch()
	state.refreshBacklinks()
	state.message = state.local("已加载磁盘版本", "Reloaded from disk")
	if state.mode == editMode || state.mode == splitMode || document.ReadOnly() {
		state.deferEditingFocus()
	}
}

// Stage C-2 (Integrator-C): ui.go:278 can call state.persistence.diskWatch.paintBanners(state, ...)
// and remove this thin *model wrapper.
func (state *model) paintDocumentBanners(canvas *gfx.Canvas, palette colors, bounds ui.Rect) ui.Rect {
	return state.persistence.diskWatch.paintBanners(state, canvas, palette, bounds)
}

func (watch *diskWatch) paintBanners(state *model, canvas *gfx.Canvas, palette colors, bounds ui.Rect) ui.Rect {
	document := state.session.Current()
	if document == nil {
		return bounds
	}
	reserve := func(height float32, bg, line ui.Color) ui.Rect {
		bar := ui.Rect{X: bounds.X, Y: bounds.Y, Width: bounds.Width, Height: height}
		bounds.Y += height
		bounds.Height = max(0, bounds.Height-height)
		canvas.Fill(bar, bg)
		canvas.Fill(ui.Rect{X: bar.X, Y: bar.Y + bar.Height - 1, Width: bar.Width, Height: 1}, line)
		return bar
	}
	bounds = paintCrashRecoveryBanner(state, canvas, palette, bounds, reserve)
	if document.ReadOnly() {
		bar := reserve(34, palette.bar, palette.border).Inset(gfx.Insets{Left: 14, Right: 14})
		label := fmt.Sprintf(state.local("%s · 前 %d KiB / %.1f MiB", "%s · First %d KiB of %.1f MiB"), largeFilePreviewLabel(state.local), workspace.LargePreviewSize>>10, float64(document.DiskSize())/(1<<20))
		canvas.DrawIcon(icons.Info, ui.Rect{X: bar.X, Y: bar.Y + (bar.Height-14)/2, Width: 14, Height: 14}, palette.muted)
		canvas.Label(ellipsize(canvas, label, bar.Width-22, palette.textSize(12)), ui.Rect{X: bar.X + 20, Y: bar.Y, Width: max(0, bar.Width-20), Height: bar.Height}, gfx.TextStyle{Size: palette.textSize(12), Color: palette.inkSecondary})
	} else if _, bound := state.csvBinding(document); !bound && state.labEnabled(labCSVGrid) && document.Kind == workspace.PlainKind && isTabularDataFile(document.Path) && documentHasCSVDelimiter(watch, document) {
		bar := reserve(34, palette.bar, palette.border).Inset(gfx.Insets{Left: 14, Right: 14})
		btnW := float32(142)
		btnRect := ui.Rect{X: bar.Right() - btnW, Y: bar.Y + 5, Width: btnW, Height: 24}
		docPath := document.Path
		button(canvas, csvOpenTableViewBtnID, state.local("转为表格视图编辑", "Open as Table"), btnRect, false, palette, func() {
			state.openCSVFileAsMarkdownTable(docPath)
		})
		hint := state.local("检测到 CSV / TSV 结构化表格数据，可切换原位表格视图排序、求和并直接保存回原文件", "CSV / TSV tabular file detected — switch to in-place table grid to sort, summarize & save back")
		canvas.DrawIcon(icons.Table, ui.Rect{X: bar.X, Y: bar.Y + (bar.Height-14)/2, Width: 14, Height: 14}, palette.accent)
		canvas.Label(ellipsize(canvas, hint, max(40, btnRect.X-(bar.X+22)-8), palette.textSize(12)), ui.Rect{
			X: bar.X + 22, Y: bar.Y, Width: max(40, btnRect.X-(bar.X+22)-8), Height: bar.Height,
		}, gfx.TextStyle{Size: palette.textSize(12), Color: palette.inkSecondary})
	} else if _, isCSVGrid := state.csvBinding(document); isCSVGrid {
		bar := reserve(34, palette.bar, palette.border).Inset(gfx.Insets{Left: 14, Right: 14})
		btnW := float32(126)
		btnRect := ui.Rect{X: bar.Right() - btnW, Y: bar.Y + 5, Width: btnW, Height: 24}
		button(canvas, csvSwitchRawBtnID, state.local("切回原始 CSV", "Raw CSV Text"), btnRect, false, palette, func() {
			state.switchCSVTableBackToRaw()
		})
		hint := state.local("CSV 原位网格视图：按 Cmd/Ctrl+S 将无损序列化写回原 .csv/.tsv 文件", "In-place CSV grid view: Cmd/Ctrl+S writes RFC-4180 CSV/TSV directly back to disk")
		canvas.DrawIcon(icons.Table, ui.Rect{X: bar.X, Y: bar.Y + (bar.Height-14)/2, Width: 14, Height: 14}, palette.accent)
		canvas.Label(ellipsize(canvas, hint, max(40, btnRect.X-(bar.X+22)-8), palette.textSize(12)), ui.Rect{
			X: bar.X + 22, Y: bar.Y, Width: max(40, btnRect.X-(bar.X+22)-8), Height: bar.Height,
		}, gfx.TextStyle{Size: palette.textSize(12), Color: palette.inkSecondary})
	}
	entry, watched := watch.entries[document]
	dirty := document.Dirty() || state.documentComposing(document)
	if !watched || entry.path != document.Path || !entry.baseline.Same(document.SavedRevision()) || entry.observed.Same(entry.baseline) || entry.ignored && entry.ignoredDirty == dirty {
		return bounds
	}
	message := state.local("文件已在磁盘上更改", "The file changed on disk")
	if !entry.observed.Available() {
		message = state.local("磁盘文件已移除或不可访问", "The disk file was removed or is unavailable")
	}
	if dirty {
		message += state.local("，当前草稿仍保留", "; your current draft is preserved")
	}
	buttonWidth := float32(180)
	if dirty {
		buttonWidth = 314
	}
	stack := bounds.Width < buttonWidth+244
	height := float32(38)
	if stack {
		height = 68
	}
	bar := reserve(height, palette.warningBg, palette.warning.WithAlpha(0.28))
	labelWidth, actionsY := bar.Width-buttonWidth-44, bar.Y+5
	if stack {
		labelWidth, actionsY = bar.Width-44, bar.Y+33
	}
	canvas.DrawIcon(icons.TriangleAlert, ui.Rect{X: bar.X + 14, Y: bar.Y + 11, Width: 15, Height: 15}, palette.warning)
	canvas.Label(ellipsize(canvas, message, labelWidth, palette.textSize(12)), ui.Rect{X: bar.X + 35, Y: bar.Y + 4, Width: labelWidth, Height: 28}, gfx.TextStyle{Size: palette.textSize(12), Weight: gfx.WeightMedium, Color: palette.ink})
	ignore := func() {
		entry.ignored, entry.ignoredDirty = true, dirty
		watch.entries[document] = entry
		state.focusRequest = state.pendingCompositionFocus()
	}
	if dirty {
		x := bar.X + max(0, bar.Width-buttonWidth-10)
		if entry.observed.Available() {
			paintStyledButton(canvas, diskReloadID, state.local("加载磁盘版本", "Load disk version"), "", gfx.Icon{}, ui.Rect{X: x, Y: actionsY, Width: 112, Height: 28}, btnSecondary, false, false, palette, func() { watch.openReload(state, document, entry.observed) })
		}
		paintStyledButton(canvas, diskIgnoreID, state.local("保留当前草稿", "Keep current draft"), "", gfx.Icon{}, ui.Rect{X: x + 118, Y: actionsY, Width: 110, Height: 28}, btnSecondary, false, false, palette, ignore)
		paintStyledButton(canvas, diskSaveAsID, state.local("另存为", "Save As"), "", gfx.Icon{}, ui.Rect{X: x + 234, Y: actionsY, Width: 74, Height: 28}, btnPrimary, false, false, palette, func() { state.saveActive(true) })
	} else {
		x := bar.X + max(0, bar.Width-buttonWidth-10)
		if entry.observed.Available() {
			paintStyledButton(canvas, diskReloadID, state.local("重新加载", "Reload"), "", gfx.Icon{}, ui.Rect{X: x, Y: actionsY, Width: 88, Height: 28}, btnPrimary, false, false, palette, func() { watch.openReload(state, document, entry.observed) })
		}
		paintStyledButton(canvas, diskIgnoreID, state.local("忽略", "Ignore"), "", gfx.Icon{}, ui.Rect{X: x + 96, Y: actionsY, Width: 76, Height: 28}, btnSecondary, false, false, palette, ignore)
	}
	return bounds
}

// Stage C-2 (Integrator-C): ui.go:378 can call state.persistence.diskWatch.paintReloadConfirmation(state, ...)
// and remove this thin *model wrapper.
func (state *model) paintDiskReloadConfirmation(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	state.persistence.diskWatch.paintReloadConfirmation(state, canvas, palette, viewport)
}

func (watch *diskWatch) paintReloadConfirmation(state *model, canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	request := watch.confirm
	if request == nil {
		return
	}
	canvas.PushLayer(layerModal)
	defer canvas.PopLayer()
	canvas.PushFocusScope(diskReloadScope)
	defer canvas.PopFocusScope()
	canvas.TrapFocus(diskReloadScope)
	width := min(float32(440), viewport.Width-40)
	box, _ := paintModalSurface(canvas, palette, viewport, diskReloadBackdrop, state.local("重载磁盘版本确认", "Confirm reloading from disk"), false, width, 174, palette.elevated)
	canvas.Label(state.local("放弃草稿并加载磁盘版本？", "Discard the draft and load the disk version?"), ui.Rect{X: box.X + 24, Y: box.Y + 20, Width: width - 48, Height: 28}, gfx.TextStyle{Size: state.uiSize(16), Weight: gfx.WeightSemibold, Color: palette.ink})
	canvas.Label(ellipsize(canvas, request.document.Title, width-48, state.uiSize(13)), ui.Rect{X: box.X + 24, Y: box.Y + 54, Width: width - 48, Height: 24}, gfx.TextStyle{Size: state.uiSize(13), Color: palette.muted})
	paintStyledButton(canvas, diskReloadCancelID, state.local("取消", "Cancel"), "", gfx.Icon{}, ui.Rect{X: box.X + width - 242, Y: box.Y + 118, Width: 78, Height: 32}, btnSecondary, false, false, palette, func() { watch.confirm = nil })
	paintStyledButton(canvas, diskReloadConfirmID, state.local("放弃草稿并加载", "Discard draft and load"), "", gfx.Icon{}, ui.Rect{X: box.X + width - 156, Y: box.Y + 118, Width: 132, Height: 32}, btnDanger, false, false, palette, func() {
		watch.confirm = nil
		document := state.session.Current()
		if document != request.document || document.Editor != request.editor || document.Editor.CommittedString() != request.draft {
			state.message = state.local("当前草稿已变化，请重新确认", "The current draft changed; please confirm again")
			return
		}
		state.reloadDisk(document, request.revision, true)
	})
	canvas.SetInitialFocus(diskReloadCancelID)
	canvas.SetEscapeTarget(diskReloadCancelID)
}

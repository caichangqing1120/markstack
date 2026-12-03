package main

import (
	"fmt"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"markstack/internal/icons"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

const (
	diskPollInterval = 2 * time.Second
	largePreviewText = "超大文件只读视图（>16 MiB）"
)

var (
	diskReloadID        = controlTree.ID(page, "disk-reload")
	diskIgnoreID        = controlTree.ID(page, "disk-ignore")
	diskSaveAsID        = controlTree.ID(page, "disk-save-as")
	diskReloadConfirmID = controlTree.ID(page, "disk-reload-confirm")
	diskReloadCancelID  = controlTree.ID(page, "disk-reload-cancel")
	diskReloadScope     = controlTree.ID(page, "disk-reload-scope")
	diskReloadBackdrop  = controlTree.ID(page, "disk-reload-backdrop")
)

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
	entries map[*session.Document]diskWatchEntry
	timer   *time.Timer
	due     time.Time
	confirm *diskReloadRequest
}

func (state *model) onReadOnlyTextEvent(event app.TextEvent) (app.TextState, error) {
	editor := state.session.Current().Editor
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
	return app.TextStateOf(editor), nil
}

func (state *model) syncDiskWatch() {
	watch := &state.diskWatch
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
	for _, document := range state.session.Tabs {
		if document.Path == "" {
			continue
		}
		entry := watch.entries[document]
		baseline := document.SavedRevision()
		if entry.path == document.Path && entry.baseline.Same(baseline) {
			continue
		}
		if watch.entries == nil {
			watch.entries = make(map[*session.Document]diskWatchEntry)
		}
		watch.entries[document] = diskWatchEntry{path: document.Path, baseline: baseline, observed: baseline}
	}
	if len(watch.entries) == 0 {
		state.stopDiskWatch()
	} else if watch.timer == nil {
		watch.due = time.Now().Add(diskPollInterval)
		watch.timer = time.AfterFunc(diskPollInterval, state.invalidator.Invalidate)
	}
}

func (state *model) stopDiskWatch() {
	watch := &state.diskWatch
	if watch.timer != nil {
		watch.timer.Stop()
	}
	*watch = diskWatch{}
}

func (state *model) drainDiskWatch() {
	watch := &state.diskWatch
	if watch.timer == nil || time.Now().Before(watch.due) {
		return
	}
	watch.timer.Stop()
	for document, entry := range watch.entries {
		if document.Path != entry.path || !document.SavedRevision().Same(entry.baseline) {
			continue
		}
		state.observeDisk(document, false)
	}
	watch.timer = nil
	state.syncDiskWatch()
}

func (state *model) observeDisk(document *session.Document, showAgain bool) diskWatchEntry {
	entry := state.diskWatch.entries[document]
	if entry.path != document.Path || !entry.baseline.Same(document.SavedRevision()) {
		state.syncDiskWatch()
		entry = state.diskWatch.entries[document]
	}
	if entry.path == "" {
		return entry
	}
	observed := workspace.ReadDiskRevision(entry.path)
	if showAgain || !observed.Same(entry.observed) {
		entry.ignored = false
	}
	entry.observed = observed
	state.diskWatch.entries[document] = entry
	return entry
}

func (state *model) openDiskReload(document *session.Document, expected workspace.DiskRevision) {
	if !state.prepareDocumentNavigation() || state.session.Current() != document {
		return
	}
	if !state.observeDisk(document, false).observed.Same(expected) {
		state.message = "磁盘版本已再次变化，请重试"
		return
	}
	if document.Dirty() {
		state.diskWatch.confirm = &diskReloadRequest{document, document.Editor, document.Editor.CommittedString(), expected}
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
		state.message = "重新加载失败：" + err.Error()
		return
	}
	state.rollbackPendingImageRenames(state.session.Root, document)
	delete(state.imageRenames, document.ID)
	state.resetDocumentView()
	state.syncDiskWatch()
	state.refreshBacklinks()
	state.message = "已加载磁盘版本"
	if state.mode == editMode || state.mode == splitMode || document.ReadOnly() {
		state.deferEditingFocus()
	}
}

func (state *model) paintDocumentBanners(canvas *gfx.Canvas, palette colors, bounds ui.Rect) ui.Rect {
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
	if document.ReadOnly() {
		bar := reserve(34, palette.bar, palette.border).Inset(gfx.Insets{Left: 14, Right: 14})
		label := fmt.Sprintf("%s · 前 %d KiB / %.1f MiB", largePreviewText, workspace.LargePreviewSize>>10, float64(document.DiskSize())/(1<<20))
		canvas.DrawIcon(icons.Info, ui.Rect{X: bar.X, Y: bar.Y + (bar.Height-14)/2, Width: 14, Height: 14}, palette.muted)
		canvas.Label(ellipsize(canvas, label, bar.Width-22, palette.textSize(12)), ui.Rect{X: bar.X + 20, Y: bar.Y, Width: max(0, bar.Width-20), Height: bar.Height}, gfx.TextStyle{Size: palette.textSize(12), Color: palette.inkSecondary})
	}
	entry, watched := state.diskWatch.entries[document]
	dirty := document.Dirty() || state.documentComposing(document)
	if !watched || entry.path != document.Path || !entry.baseline.Same(document.SavedRevision()) || entry.observed.Same(entry.baseline) || entry.ignored && entry.ignoredDirty == dirty {
		return bounds
	}
	message := "文件已在磁盘上更改"
	if !entry.observed.Available() {
		message = "磁盘文件已移除或不可访问"
	}
	if dirty {
		message += "，当前草稿仍保留"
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
		state.diskWatch.entries[document] = entry
		state.focusRequest = state.pendingCompositionFocus()
	}
	if dirty {
		x := bar.X + max(0, bar.Width-buttonWidth-10)
		if entry.observed.Available() {
			paintStyledButton(canvas, diskReloadID, "加载磁盘版本", "", gfx.Icon{}, ui.Rect{X: x, Y: actionsY, Width: 112, Height: 28}, btnSecondary, false, false, palette, func() { state.openDiskReload(document, entry.observed) })
		}
		paintStyledButton(canvas, diskIgnoreID, "保留当前草稿", "", gfx.Icon{}, ui.Rect{X: x + 118, Y: actionsY, Width: 110, Height: 28}, btnSecondary, false, false, palette, ignore)
		paintStyledButton(canvas, diskSaveAsID, "另存为", "", gfx.Icon{}, ui.Rect{X: x + 234, Y: actionsY, Width: 74, Height: 28}, btnPrimary, false, false, palette, func() { state.saveActive(true) })
	} else {
		x := bar.X + max(0, bar.Width-buttonWidth-10)
		if entry.observed.Available() {
			paintStyledButton(canvas, diskReloadID, "重新加载", "", gfx.Icon{}, ui.Rect{X: x, Y: actionsY, Width: 88, Height: 28}, btnPrimary, false, false, palette, func() { state.openDiskReload(document, entry.observed) })
		}
		paintStyledButton(canvas, diskIgnoreID, "忽略", "", gfx.Icon{}, ui.Rect{X: x + 96, Y: actionsY, Width: 76, Height: 28}, btnSecondary, false, false, palette, ignore)
	}
	return bounds
}

func (state *model) paintDiskReloadConfirmation(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	request := state.diskWatch.confirm
	if request == nil {
		return
	}
	canvas.PushLayer(12)
	defer canvas.PopLayer()
	canvas.PushFocusScope(diskReloadScope)
	defer canvas.PopFocusScope()
	canvas.TrapFocus(diskReloadScope)
	width := min(float32(440), viewport.Width-40)
	box, _ := paintModalSurface(canvas, palette, viewport, diskReloadBackdrop, "重载磁盘版本确认", false, width, 174, palette.elevated)
	canvas.Label("放弃草稿并加载磁盘版本？", ui.Rect{X: box.X + 24, Y: box.Y + 20, Width: width - 48, Height: 28}, gfx.TextStyle{Size: state.uiSize(16), Weight: gfx.WeightSemibold, Color: palette.ink})
	canvas.Label(ellipsize(canvas, request.document.Title, width-48, state.uiSize(13)), ui.Rect{X: box.X + 24, Y: box.Y + 54, Width: width - 48, Height: 24}, gfx.TextStyle{Size: state.uiSize(13), Color: palette.muted})
	paintStyledButton(canvas, diskReloadCancelID, "取消", "", gfx.Icon{}, ui.Rect{X: box.X + width - 242, Y: box.Y + 118, Width: 78, Height: 32}, btnSecondary, false, false, palette, func() { state.diskWatch.confirm = nil })
	paintStyledButton(canvas, diskReloadConfirmID, "放弃草稿并加载", "", gfx.Icon{}, ui.Rect{X: box.X + width - 156, Y: box.Y + 118, Width: 132, Height: 32}, btnDanger, false, false, palette, func() {
		state.diskWatch.confirm = nil
		document := state.session.Current()
		if document != request.document || document.Editor != request.editor || document.Editor.CommittedString() != request.draft {
			state.message = "当前草稿已变化，请重新确认"
			return
		}
		state.reloadDisk(document, request.revision, true)
	})
	canvas.SetInitialFocus(diskReloadCancelID)
	canvas.SetEscapeTarget(diskReloadCancelID)
}

package main

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// syncCoordinator encapsulates encrypted local backup export/restore,
// bidirectional cloud sync scheduling and background drain, sync settings form
// persistence, and the sync conflict resolution modal.
// Host interactions flow through state's subsystem fields (sync, session,
// preferences, ai, imageHost, persistence, and invalidator).
type syncCoordinator struct {
	state *model
}

// Thin delegating shims retained for callers outside the Sync file partition:
// - app_documents.go, autosave.go, settings.go, settings_sync_test.go
// - ui_dispatch.go
// - command_palette.go, app_events.go, ui.go

func (state *model) scheduleAutoSync() {
	syncCoordinator{state: state}.scheduleAutoSync()
}

func (state *model) drainSync() {
	syncCoordinator{state: state}.drainSync()
}

func (state *model) openSyncConflicts() {
	syncCoordinator{state: state}.openConflicts()
}

func (state *model) onSyncConflictKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	return syncCoordinator{state: state}.onConflictKey(event)
}

func (state *model) paintSyncConflictModal(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	syncCoordinator{state: state}.paintConflictModal(canvas, palette, viewport)
}

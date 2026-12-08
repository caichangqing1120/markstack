package main

// syncCoordinator encapsulates encrypted local backup export/restore,
// bidirectional cloud sync scheduling and background drain, sync settings form
// persistence, and the sync conflict resolution modal.
// Host interactions flow through state's subsystem fields (sync, session,
// preferences, ai, imageHost, persistence, and invalidator).
type syncCoordinator struct {
	state *model
}

func (state *model) syncCoord() syncCoordinator {
	return syncCoordinator{state: state}
}

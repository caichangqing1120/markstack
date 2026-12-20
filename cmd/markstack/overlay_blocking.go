package main

// Declarative blocking predicates derived from the ordered overlayKeyPrecedence
// table. Each overlay entry declares whether it is active and which lower
// surfaces it blocks, so canvas gating, global shortcut suppression,
// file-context right-click guards and AI ghost suppression cannot drift apart
// from the keyboard precedence order.

func (d overlayDispatcher) blockingActive(flag func(overlayKeyEntry) bool) bool {
	if d.state == nil {
		return false
	}
	for _, entry := range overlayKeyPrecedence {
		if entry.active != nil && flag(entry) && entry.active(d.state) {
			return true
		}
	}
	return false
}

func (d overlayDispatcher) blocksCanvas() bool {
	return d.blockingActive(func(entry overlayKeyEntry) bool { return entry.blocksCanvas })
}

func (d overlayDispatcher) blocksGhost() bool {
	return d.blockingActive(func(entry overlayKeyEntry) bool { return entry.blocksGhost })
}

func modalBlockingFileContext(state *model) bool {
	if state == nil {
		return false
	}
	for _, entry := range overlayKeyPrecedence {
		if entry.active != nil && entry.blocksFileContext && entry.active(state) {
			return true
		}
	}
	// The tab rename modal shares the fileContext entry with the context menu;
	// the menu itself must not block opening another context menu.
	return state.tree.tabRename.open
}

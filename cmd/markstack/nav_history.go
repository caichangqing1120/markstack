package main

import (
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"markstack/internal/session"
)

const maxNavHistoryEntries = 64

type navPoint struct {
	path          string
	documentID    int
	caret         int
	previewScroll float32
}

type navHistoryState struct {
	entries []navPoint
	index   int // points to the next push slot (== len when not stepped back)
}

func (state *model) captureNavPoint() (navPoint, bool) {
	current := state.session.Current()
	if current == nil {
		return navPoint{}, false
	}
	caret := current.Editor.Caret()
	if state.mode == renderedMode && state.rich.active && state.rich.input != nil {
		if bStart, ok := state.sourceCaretFromRich(); ok {
			caret = utf8.RuneCountInString(current.Text()[:bStart])
		}
	}
	return navPoint{
		path:          current.Path,
		documentID:    current.ID,
		caret:         caret,
		previewScroll: state.previewScroll,
	}, true
}

func (state *model) sourceCaretFromRich() (int, bool) {
	if !state.rich.active || state.rich.input == nil {
		return 0, false
	}
	sel := state.rich.input.Selection()
	return min(state.rich.block.End, state.rich.block.Start+max(0, min(sel.Start, sel.End))), true
}

func (state *model) recordNavPoint() {
	pt, ok := state.captureNavPoint()
	if !ok {
		return
	}
	h := &state.navHistory
	if h.index < len(h.entries) {
		h.entries = h.entries[:h.index]
	}
	if n := len(h.entries); n > 0 {
		last := h.entries[n-1]
		if last.documentID == pt.documentID && last.path == pt.path && last.caret == pt.caret {
			return
		}
	}
	h.entries = append(h.entries, pt)
	if len(h.entries) > maxNavHistoryEntries {
		drop := len(h.entries) - maxNavHistoryEntries
		h.entries = append([]navPoint(nil), h.entries[drop:]...)
	}
	h.index = len(h.entries)
}

func (state *model) canNavigateBack() bool {
	return state.navHistory.index > 0
}

func (state *model) canNavigateForward() bool {
	return state.navHistory.index+1 < len(state.navHistory.entries)
}

func (state *model) navigateBack() bool {
	h := &state.navHistory
	if h.index <= 0 || len(h.entries) == 0 {
		return false
	}
	if h.index == len(h.entries) {
		if cur, ok := state.captureNavPoint(); ok {
			last := h.entries[len(h.entries)-1]
			if cur.documentID != last.documentID || cur.path != last.path || cur.caret != last.caret {
				h.entries = append(h.entries, cur)
			}
		}
	}
	targetIdx := min(h.index-1, len(h.entries)-1)
	if targetIdx < 0 {
		return false
	}
	if !state.applyNavPoint(h.entries[targetIdx]) {
		return false
	}
	h.index = targetIdx
	return true
}

func (state *model) navigateForward() bool {
	h := &state.navHistory
	if h.index+1 >= len(h.entries) {
		return false
	}
	targetIdx := h.index + 1
	if !state.applyNavPoint(h.entries[targetIdx]) {
		return false
	}
	h.index = targetIdx
	return true
}

func (state *model) applyNavPoint(pt navPoint) bool {
	if !state.prepareDocumentNavigation() {
		return false
	}
	var doc *session.Document
	for idx, tab := range state.session.Tabs {
		if (pt.path != "" && tab.Path == pt.path) || (pt.path == "" && tab.ID == pt.documentID) {
			state.session.Active = idx
			doc = tab
			break
		}
	}
	if doc == nil && pt.path != "" {
		if !state.openFile(pt.path) {
			return false
		}
		doc = state.session.Current()
	}
	if doc == nil {
		return false
	}
	state.resetDocumentView()
	runeTotal := doc.Editor.RuneCount()
	caret := max(0, min(pt.caret, runeTotal))
	doc.Editor.MoveTo(caret, false)
	state.pendingSourceAnchor = caret
	state.previewScroll = max(0, pt.previewScroll)
	if state.mode == editMode || state.mode == splitMode {
		state.focusRequest = sourceID
	} else if state.mode == renderedMode {
		state.focusRequest = renderedModeID
	} else {
		state.focusRequest = readModeID
	}
	state.invalidator.Invalidate()
	return true
}

func (state *model) handleNavShortcut(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if event.Release {
		return gfx.EventResult{}, false
	}
	navMod := primaryModifier() | gfx.ModifierAlt
	if event.Modifiers != navMod {
		return gfx.EventResult{}, false
	}
	switch event.Key {
	case gfx.KeyLeft:
		if state.navigateBack() {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}, true
		}
	case gfx.KeyRight:
		if state.navigateForward() {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}, true
		}
	}
	return gfx.EventResult{}, false
}

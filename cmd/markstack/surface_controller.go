package main

import (
	"github.com/vivaui/viva/gfx"
)

type surfaceKind uint8

const (
	surfaceRich surfaceKind = iota
	surfaceTable
	surfaceCodeBlock
	surfaceHTML
	surfaceSelection
	surfaceSourceLocation
)

var allSurfaceKinds = [...]surfaceKind{
	surfaceRich,
	surfaceTable,
	surfaceCodeBlock,
	surfaceHTML,
	surfaceSelection,
	surfaceSourceLocation,
}

// activeSurfaceController coordinates the lifecycle of the six canvas editing
// surfaces: rich markdown blocks, table cells, fenced code blocks, rich HTML
// leaves, rendered selections, and the in-place source drawer. Exactly one
// surface owns focus at a time; composition and dirty drafts block switching.
type activeSurfaceController struct {
	state *model
}

func (c activeSurfaceController) active(kind surfaceKind) bool {
	s := c.state
	if s == nil {
		return false
	}
	switch kind {
	case surfaceRich:
		return s.rich.active
	case surfaceTable:
		return s.table.active
	case surfaceCodeBlock:
		return s.codeBlock.active
	case surfaceHTML:
		return s.html.active || s.html.atomic
	case surfaceSelection:
		return s.selection.active
	case surfaceSourceLocation:
		return s.sourceLocation != nil && (s.sourceLocation.editor != nil || s.sourceLocation.properties != nil)
	}
	return false
}

// Composing reports the native editor that owns uncommitted IME composition
// text across every editable surface, including the block source drawer.
func (c activeSurfaceController) Composing() (gfx.ID, bool) {
	s := c.state
	if s == nil {
		return gfx.ID{}, false
	}
	if loc := propertySidebar(s); loc != nil && loc.editor != nil {
		if _, composing := loc.editor.Composition(); composing {
			return blockDrawerInputID, true
		}
	}
	if table := s.selection.tableText; s.selection.active && table != nil && table.input != nil {
		if _, composing := table.input.Composition(); composing {
			return renderedSelectionID, true
		}
	}
	if s.rich.active && s.rich.input != nil {
		if _, composing := s.rich.input.Composition(); composing {
			return richInputID, true
		}
		if c.liveSpanComposing() {
			return richInputID, true
		}
	}
	if s.codeBlock.active && s.codeBlock.codeBlockComposing() {
		return codeInputID, true
	}
	if s.codeBlock.languageInput != nil {
		if _, composing := s.codeBlock.languageInput.Composition(); composing {
			return codeLanguageInputID, true
		}
	}
	if s.table.active && s.table.tableComposing() {
		return tableInputID, true
	}
	if s.html.active && s.html.input != nil && s.html.htmlComposing() {
		return htmlInputID, true
	}
	if s.sourceLocation != nil && s.sourceLocation.editor != nil {
		if _, composing := s.sourceLocation.editor.Composition(); composing {
			return blockDrawerInputID, true
		}
	}
	if current := s.session.Current(); current != nil && current.Composing() {
		return sourceID, true
	}
	return gfx.ID{}, false
}

// FlushDraft commits pending drafts for the active surface. Invalid drafts
// leave focus and warning state untouched and return false.
func (c activeSurfaceController) FlushDraft() bool {
	s := c.state
	if s == nil {
		return true
	}
	if !c.flushLiveInlineSpan() {
		return false
	}
	if !s.flushCardDraft() {
		return false
	}
	if loc := s.sourceLocation; loc != nil && loc.hasDraft() {
		loc.blockPendingExit(s)
		return false
	}
	return true
}

// Deactivate stops one surface. A dirty source drawer is never discarded.
func (c activeSurfaceController) Deactivate(kind surfaceKind) bool {
	s := c.state
	if s == nil {
		return true
	}
	switch kind {
	case surfaceRich:
		if s.rich.revealState.live != nil {
			if !c.flushLiveInlineSpan() {
				return false
			}
		}
		s.deactivateRenderedView(s.session.Current())
	case surfaceTable:
		s.table = tableEditor{}
	case surfaceCodeBlock:
		s.codeBlock = codeBlockEditor{}
	case surfaceHTML:
		s.html.active = false
		s.html.atomic = false
	case surfaceSelection:
		s.selection = renderedSelection{}
	case surfaceSourceLocation:
		if s.sourceLocation != nil && s.sourceLocation.hasDraft() {
			return false
		}
		s.sourceLocation = nil
	}
	return true
}

func (c activeSurfaceController) clearSiblings(target surfaceKind) bool {
	for _, kind := range allSurfaceKinds {
		if kind == target {
			continue
		}
		if !c.Deactivate(kind) {
			return false
		}
	}
	return true
}

// ActivateExclusive locks the current composition owner, flushes pending
// drafts, and atomically clears the other five surfaces.
func (c activeSurfaceController) ActivateExclusive(target surfaceKind) bool {
	s := c.state
	if s == nil {
		return false
	}
	if focus, composing := c.Composing(); composing {
		s.focusRequest = focus
		return false
	}
	if !c.FlushDraft() {
		return false
	}
	if !c.clearSiblings(target) {
		return false
	}
	return true
}

// DeactivateAll clears every editing surface for document, tab, and view mode
// switches while preserving a dirty source drawer for its owning document.
func (c activeSurfaceController) DeactivateAll() {
	s := c.state
	if s == nil {
		return
	}
	for _, kind := range allSurfaceKinds {
		if kind == surfaceSourceLocation {
			if loc := s.sourceLocation; loc != nil && !loc.hasDraft() {
				s.sourceLocation = nil
			}
			continue
		}
		c.Deactivate(kind)
	}
}

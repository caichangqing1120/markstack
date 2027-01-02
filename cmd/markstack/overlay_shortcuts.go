package main

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/internal/workspace"
)

func (d overlayDispatcher) modalBlocksGlobalShortcuts() bool {
	return d.blockingActive(func(entry overlayKeyEntry) bool { return entry.blocksGlobalShortcuts })
}

func (d overlayDispatcher) shortcutsBlockedByOverlay() bool {
	return d.state.chrome.fileMenuOpen || d.modalBlocksGlobalShortcuts()
}

func (d overlayDispatcher) inlineOverlayActive() bool {
	s := d.state
	return s.chrome.fileMenuOpen ||
		!s.chrome.formatMenu.trigger.IsZero() ||
		s.persistence.recentOpen ||
		s.tree.fileAction == fileActionTrashConfirm ||
		s.chrome.headingMenuOpen ||
		s.chrome.linkOpen ||
		s.codeBlock.languageInput != nil ||
		s.slash.documentID != 0 ||
		s.selection.active
}

// fileMenuCompositionFocus keeps popup pointer focus on the composing input.
func (d overlayDispatcher) fileMenuCompositionFocus(target gfx.ID) gfx.ID {
	focus := d.state.pendingCompositionFocus()
	if focus == (gfx.ID{}) {
		return gfx.ID{}
	}
	if d.state.chrome.fileMenuOpen || keepsEditingFocus(target) || target == statusModeID {
		return focus
	}
	return gfx.ID{}
}

func (d overlayDispatcher) dispatchGlobalShortcut(event gfx.KeyEvent) (gfx.EventResult, bool) {
	s := d.state
	if event.Release || event.Key == gfx.KeyUnknown || event.Key == gfx.KeySpace ||
		d.shortcutsBlockedByOverlay() || !s.pendingFormatCompositionFocus().IsZero() {
		return gfx.EventResult{}, false
	}
	if result := s.onShortcut(event); result.Handled {
		return result, true
	}
	if result, ok := s.handleNavShortcut(event); ok {
		return result, true
	}
	return gfx.EventResult{}, false
}

func (d overlayDispatcher) dispatchInlineControlKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if event.Release {
		return gfx.EventResult{}, false
	}
	s := d.state
	if result, handled := onImageToolbarKey(s, event); handled {
		return result, true
	}
	if event.Target == tagsRenameInputID && s.tags.renaming {
		switch event.Key {
		case gfx.KeyEnter:
			s.applyTagRenameToChangeset(s.tags.activeTag, s.tags.ensureRenameEditor().String())
			return gfx.EventResult{Handled: true, Repaint: true}, true
		case gfx.KeyEscape:
			s.tags.renaming = false
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
	}
	if event.Key == gfx.KeyEscape && (event.Target == searchID || event.Target == tagsFilterID) {
		input := &s.searchInput
		if event.Target == tagsFilterID {
			input = &s.tags.filterInput
		}
		if input.Editor != nil {
			if _, composing := input.Editor.Composition(); composing {
				return gfx.EventResult{}, true
			}
			if input.Editor.String() != "" {
				input.Editor = text.NewEditor("")
				return gfx.EventResult{Handled: true, Repaint: true, Focus: event.Target}, true
			}
		}
	}
	if !event.Release && event.Key == gfx.KeyF2 && event.Modifiers == 0 && !modalBlockingFileContext(s) && !s.tree.itemMenu.open && s.session.Root != "" && s.tree.fileAction == fileActionNone && !s.tree.tabRename.open {
		if node, ok := resolveVisibleTreeNode(s.visible, event.Target); ok && workspace.RenameAvailable() {
			s.tree.selection = node.Path
			s.beginFileAction(fileActionRename)
			return gfx.EventResult{Handled: true, Repaint: true, Focus: treeNameID}, true
		}
	}
	if event.Target == treeNameID && s.tree.fileAction != fileActionNone {
		if s.tree.nameInput.Editor != nil {
			if _, composing := s.tree.nameInput.Editor.Composition(); composing {
				return gfx.EventResult{}, true
			}
		}
		switch event.Key {
		case gfx.KeyEnter:
			s.applyFileAction()
			return gfx.EventResult{Handled: true, Repaint: true}, true
		case gfx.KeyEscape:
			s.cancelFileAction()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: searchID}, true
		}
	}
	if s.chrome.headingMenuOpen && event.Key == gfx.KeyEscape {
		s.chrome.headingMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}, true
	}
	if event.Target == findInputID {
		if _, composing := s.find.input.Editor.Composition(); composing {
			return gfx.EventResult{}, true
		}
		switch event.Key {
		case gfx.KeyEnter:
			if event.Modifiers == gfx.ModifierAlt && s.session.Current() != nil && s.session.Current().Kind == workspace.MarkdownKind {
				s.referenceFindMatch()
				return gfx.EventResult{Handled: true, Repaint: true, Focus: s.focusRequest}, true
			}
			direction := 1
			if event.Modifiers&gfx.ModifierShift != 0 {
				direction = -1
			}
			if focus, moved := s.find.step(direction); !focus.IsZero() {
				s.focusRequest = focus
			} else if moved {
				selectDocumentMatch(s)
			}
			return gfx.EventResult{Handled: true, Repaint: true}, true
		case gfx.KeyEscape:
			return gfx.EventResult{Handled: true, Repaint: true, Focus: closeDocumentFind(s)}, true
		}
	}
	if event.Target == replaceInputID {
		if _, composing := s.find.replaceInput.Editor.Composition(); composing {
			return gfx.EventResult{}, true
		}
		switch event.Key {
		case gfx.KeyEnter:
			replaceDocumentMatches(s, false)
			return gfx.EventResult{Handled: true, Repaint: true, Focus: replaceInputID}, true
		case gfx.KeyEscape:
			return gfx.EventResult{Handled: true, Repaint: true, Focus: closeDocumentFind(s)}, true
		}
	}
	if event.Target == workspaceQueryID && s.workspaceSearch.open {
		switch event.Key {
		case gfx.KeyEnter:
			s.runWorkspaceSearch()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: workspaceQueryID}, true
		case gfx.KeyEscape:
			s.closeWorkspaceSearch()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: searchID}, true
		}
	}
	if (event.Target == linkInputID || event.Target == linkLabelID) && s.chrome.linkOpen {
		if focus := s.pendingFormatCompositionFocus(); !focus.IsZero() {
			return gfx.EventResult{}, false
		}
		focus := s.linkReturnFocus()
		switch event.Key {
		case gfx.KeyTab:
			if s.sourceLink.inline != nil {
				if event.Target == linkInputID {
					focus = linkLabelID
				} else {
					focus = linkInputID
				}
				return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}, true
			}
		case gfx.KeyEnter:
			s.applyLinkBlock()
			if s.chrome.linkOpen {
				focus = linkInputID
			}
			return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}, true
		case gfx.KeyEscape:
			s.dismissLinkEditor()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}, true
		}
	}
	return gfx.EventResult{}, false
}

func isFileSubmenuTarget(target gfx.ID) bool {
	if _, ok := target.In(menuWorkspaceTemplates); ok {
		return true
	}
	switch target {
	case menuDailyTemplateID, menuWelcomeID,
		menuManuscriptBinderID, menuImportCSVID,
		menuExportPNGID, menuExportShareCardID,
		menuCopyWeChatID, menuCopyZhihuID, menuCopyRichGenericID, menuCopyRichHTMLID,
		menuRichStyleClassicID, menuRichStyleBlueID, menuRichStyleEditorialID, menuRichStyleDarkID,
		menuPDFTOCID:
		return true
	}
	return false
}

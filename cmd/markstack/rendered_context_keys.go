package main

import (
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"markstack/internal/keybindings"
)

func (state *model) onRenderedContextKey(event gfx.KeyEvent) gfx.EventResult {
	if !state.renderedContext.open || event.Release {
		return gfx.EventResult{}
	}
	if event.Key == gfx.KeyEscape || event.Target == renderedContextDismissID {
		if state.renderedContext.submenu.IsAnyOpen() {
			trigger := renderedContextItems.At(renderedContextParagraph)
			if state.renderedContext.submenu.IsOpen(renderedContextItems.At(renderedContextTable)) {
				trigger = renderedContextItems.At(renderedContextTable)
			} else if state.renderedContext.submenu.IsOpen(renderedContextItems.At(renderedContextInsert)) {
				trigger = renderedContextItems.At(renderedContextInsert)
			} else if state.renderedContext.submenu.IsOpen(renderedContextItems.At(renderedContextAI)) {
				trigger = renderedContextItems.At(renderedContextAI)
			}
			state.renderedContext.submenu = state.renderedContext.submenu.Close()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: trigger, FocusVisible: true}
		}
		focus := state.renderedContext.target
		state.closeRenderedContextMenu()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}
	}
	menu := &state.renderedContext
	forwardShortcut := event.Modifiers&^gfx.ModifierShift != 0
	if event.Modifiers == gfx.ModifierShift && event.Key != gfx.KeyTab {
		context := keybindings.ContextGlobal
		switch menu.target {
		case richInputID:
			context = keybindings.ContextRich
		case tableInputID:
			context = keybindings.ContextTable
		case codeInputID:
			context = keybindings.ContextCode
		}
		forwardShortcut = state.preferences.Shortcuts.Resolve(keybindingsEvent(event), context) != keybindings.None
	}
	if forwardShortcut {
		target := menu.target
		state.closeRenderedContextMenu()
		state.invalidator.Invalidate()
		event.Target = target
		return state.onShortcut(event)
	}
	if trigger := renderedContextItems.At(renderedContextAI); state.renderedContextCanAI(*menu) {
		if event.Target == trigger && (event.Key == gfx.KeyRight || event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace) {
			menu.submenu = menu.submenu.Open(trigger)
			return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedContextAIItems.At(0), FocusVisible: true}
		}
		if index, child := event.Target.In(renderedContextAIItems); child && menu.submenu.IsOpen(trigger) {
			switch event.Key {
			case gfx.KeyEnter, gfx.KeySpace:
				return state.performContextAI(*menu, index)
			case gfx.KeyLeft:
				menu.submenu = menu.submenu.Close()
				return gfx.EventResult{Handled: true, Repaint: true, Focus: trigger, FocusVisible: true}
			case gfx.KeyUp, gfx.KeyDown, gfx.KeyTab:
				step := 1
				if event.Key == gfx.KeyUp || event.Modifiers == gfx.ModifierShift {
					step = -1
				}
				next := (index + step + len(aiSelectionActions)) % len(aiSelectionActions)
				return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedContextAIItems.At(next), FocusVisible: true}
			}
		}
	}
	if command, ok := components.SubmenuCommandForKey(event.Key); ok {
		switch command {
		case components.SubmenuCommandOpen:
			if event.Target == renderedContextItems.At(renderedContextParagraph) && state.renderedContextCanParagraph(*menu) {
				menu.submenu = menu.submenu.Open(event.Target)
				return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedContextParagraphItems.At(0), FocusVisible: true}
			}
			if event.Target == renderedContextItems.At(renderedContextTable) && state.renderedContextCanTable(*menu) {
				menu.submenu = menu.submenu.Open(event.Target)
				return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedContextTableItems.At(0), FocusVisible: true}
			}
			if event.Target == renderedContextItems.At(renderedContextInsert) && state.renderedContextCanInsert(*menu) {
				menu.submenu = menu.submenu.Open(event.Target)
				return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedContextInsertItems.At(0), FocusVisible: true}
			}
		case components.SubmenuCommandClose:
			if menu.submenu.IsAnyOpen() {
				trigger := renderedContextItems.At(renderedContextParagraph)
				if menu.submenu.IsOpen(renderedContextItems.At(renderedContextTable)) {
					trigger = renderedContextItems.At(renderedContextTable)
				} else if menu.submenu.IsOpen(renderedContextItems.At(renderedContextInsert)) {
					trigger = renderedContextItems.At(renderedContextInsert)
				}
				menu.submenu = menu.submenu.Close()
				return gfx.EventResult{Handled: true, Repaint: true, Focus: trigger, FocusVisible: true}
			}
		}
	}
	if index, ok := event.Target.In(renderedContextParagraphItems); ok && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace) {
		context := *menu
		result := state.performRenderedContextParagraph(context, index)
		state.closeRenderedContextMenu()
		return result
	}
	if index, ok := event.Target.In(renderedContextTableItems); ok && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace) {
		context := *menu
		result := state.performRenderedContextTable(context, index)
		state.closeRenderedContextMenu()
		return result
	}
	if index, ok := event.Target.In(renderedContextInsertItems); ok && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace) {
		context := *menu
		result := state.performRenderedContextInsert(context, index)
		state.closeRenderedContextMenu()
		return result
	}
	if index, ok := event.Target.In(renderedContextItems); ok && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace) {
		if index == renderedContextParagraph {
			if !state.renderedContextCanParagraph(*menu) {
				return gfx.EventResult{Handled: true}
			}
			menu.submenu = menu.submenu.Open(event.Target)
			return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedContextParagraphItems.At(0), FocusVisible: true}
		}
		if index == renderedContextTable {
			if !state.renderedContextCanTable(*menu) {
				return gfx.EventResult{Handled: true}
			}
			menu.submenu = menu.submenu.Open(event.Target)
			return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedContextTableItems.At(0), FocusVisible: true}
		}
		if index == renderedContextInsert {
			if !state.renderedContextCanInsert(*menu) {
				return gfx.EventResult{Handled: true}
			}
			menu.submenu = menu.submenu.Open(event.Target)
			return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedContextInsertItems.At(0), FocusVisible: true}
		}
		context := state.renderedContext
		result := performRenderedContextAction(state, context, index)
		state.closeRenderedContextMenu()
		return result
	}
	navigationKey := event.Key
	if event.Key == gfx.KeyTab {
		navigationKey = gfx.KeyDown
		if event.Modifiers&gfx.ModifierShift != 0 {
			navigationKey = gfx.KeyUp
		}
	}
	if _, child := event.Target.In(renderedContextParagraphItems); child && menu.submenu.IsAnyOpen() {
		if next, ok := menu.paragraphScroll.Navigate(navigationKey, event.Target, true); ok {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: next, FocusVisible: true}
		}
	} else if _, child := event.Target.In(renderedContextTableItems); child && menu.submenu.IsAnyOpen() {
		if next, ok := menu.tableScroll.Navigate(navigationKey, event.Target, true); ok {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: next, FocusVisible: true}
		}
	} else if _, child := event.Target.In(renderedContextInsertItems); child && menu.submenu.IsAnyOpen() {
		if next, ok := menu.insertScroll.Navigate(navigationKey, event.Target, true); ok {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: next, FocusVisible: true}
		}
	} else if next, ok := menu.rootScroll.Navigate(navigationKey, event.Target, true); ok {
		menu.submenu = menu.submenu.Close()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: next, FocusVisible: true}
	}
	if event.Key == gfx.KeyTab {
		return gfx.EventResult{Handled: true}
	}
	if event.Modifiers != 0 {
		target := state.renderedContext.target
		state.closeRenderedContextMenu()
		state.invalidator.Invalidate()
		event.Target = target
		return state.onShortcut(event)
	}
	return gfx.EventResult{}
}

func (state *renderedContextMenu) scrollRenderedContext(event gfx.ScrollEvent) gfx.EventResult {
	menu := state
	point := ui.Point{X: event.X, Y: event.Y}
	if menu.submenu.IsAnyOpen() && contains(menu.tableRect, point) {
		return gfx.EventResult{Handled: true, Repaint: menu.tableScroll.Wheel(event)}
	}
	if menu.submenu.IsAnyOpen() && contains(menu.paragraphRect, point) {
		return gfx.EventResult{Handled: true, Repaint: menu.paragraphScroll.Wheel(event)}
	}
	if menu.submenu.IsAnyOpen() && contains(menu.insertRect, point) {
		return gfx.EventResult{Handled: true, Repaint: menu.insertScroll.Wheel(event)}
	}
	if menu.submenu.IsAnyOpen() && contains(menu.aiRect, point) {
		return gfx.EventResult{Handled: true, Repaint: menu.aiScroll.Wheel(event)}
	}
	if contains(menu.rootRect, point) {
		changed := menu.rootScroll.Wheel(event)
		if changed {
			menu.submenu = menu.submenu.Close()
		}
		return gfx.EventResult{Handled: true, Repaint: changed}
	}
	return gfx.EventResult{Handled: true}
}

func (state *model) shortcutFromRenderedContext(event gfx.KeyEvent) (gfx.KeyEvent, gfx.EventResult, bool) {
	if !state.renderedContext.open || event.Release {
		return event, gfx.EventResult{}, false
	}
	context := state.renderedContext
	valid := state.renderedContextMatches(context)
	if !valid {
		state.closeRenderedContextMenu()
		state.invalidator.Invalidate()
		return event, gfx.EventResult{}, false
	}
	_, readOnlyRow := context.target.In(renderedRows)
	_, readOnlyCell := context.target.In(renderedTableCells)
	if event.Modifiers == primaryModifier() && (context.target == richInputID || context.target == tableInputID || context.target == codeInputID || readOnlyRow || readOnlyCell) {
		var action int
		switch event.Text {
		case "c", "C":
			action = renderedContextCopy
		case "x", "X":
			action = renderedContextCut
		case "v", "V":
			action = renderedContextPaste
		case "a", "A":
			action = renderedContextSelectAll
		default:
			action = -1
		}
		if action >= 0 {
			result := performRenderedContextAction(state, context, action)
			state.closeRenderedContextMenu()
			state.invalidator.Invalidate()
			return event, result, true
		}
	}
	state.closeRenderedContextMenu()
	state.invalidator.Invalidate()
	event.Target = context.target
	return event, gfx.EventResult{}, false
}

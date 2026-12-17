package main

import (
	"fmt"

	"markstack/internal/keybindings"
	"markstack/internal/session"
)

// shortcutController owns the two shortcut preferences (the style name and
// the user's bindings) that every window of a group shares, and the rule for
// writing them: read the newest preferences from disk, replace only the
// shortcut field that changed, and keep every other field as stored.
type shortcutController struct{ state *model }

func (state *model) shortcutCtrl() shortcutController { return shortcutController{state: state} }

// groupShortcuts is the shared value of the two shortcut fields.
type groupShortcuts struct {
	valid bool
	style string
	keys  keybindings.Overrides
}

func (c shortcutController) shared() (groupShortcuts, bool) {
	windowGroupMu.Lock()
	defer windowGroupMu.Unlock()
	g := c.state.runtime.windowGroup
	if g == nil || !g.shortcuts.valid {
		return groupShortcuts{}, false
	}
	return g.shortcuts, true
}

// publish makes the window's two shortcut fields the group's shared value
// and copies them into the other windows of the group.
func (c shortcutController) publish(style string, keys keybindings.Overrides) {
	value := groupShortcuts{valid: true, style: style, keys: keys}
	windowGroupMu.Lock()
	g := ensureWindowGroupLocked(c.state)
	g.shortcuts = value
	var members []*model
	for candidate, cg := range windowGroups {
		if cg == g && candidate != nil {
			members = append(members, candidate)
		}
	}
	windowGroupMu.Unlock()
	for _, member := range members {
		member.preferences.ShortcutStyle = style
		member.preferences.Shortcuts = keys
		if member != c.state {
			member.invalidator.Invalidate()
		}
	}
}

// withShared puts the group's shortcut fields into preferences a window is
// about to save, so a window with an older copy never writes them back.
func (c shortcutController) withShared(next session.Preferences) session.Preferences {
	if value, ok := c.shared(); ok {
		next.ShortcutStyle, next.Shortcuts = value.style, value.keys
	}
	return next
}

// latest is the newest stored preferences, or this window's preferences when
// none can be read, with the group's shortcut fields.
func (c shortcutController) latest() session.Preferences {
	state := c.state
	base := state.preferences
	if state.settingsStore != nil {
		if loaded, err := state.settingsStore.Load(); err == nil {
			base = loaded
		}
	}
	return c.withShared(base)
}

// write saves a shortcut change. Only the shortcut fields from update are
// taken; the rest comes from disk. On failure nothing in memory changes.
func (c shortcutController) write(update func(*session.Preferences)) bool {
	state := c.state
	next := c.latest()
	update(&next)
	next = next.Normalized()
	if !next.Valid() {
		state.settingsError = state.settingsErrorText(session.ErrCorruptPreferences)
		state.message = state.settingsError
		return false
	}
	if state.settingsStore != nil {
		if err := state.settingsStore.Save(next); err != nil {
			state.settingsError = state.settingsErrorText(err)
			state.message = state.settingsError
			return false
		}
	}
	if state.message == state.settingsError {
		state.message = ""
	}
	state.settingsError = ""
	c.publish(next.ShortcutStyle, next.Shortcuts)
	state.invalidator.Invalidate()
	state.syncCoord().scheduleAutoSync()
	return true
}

// setBindings saves new user bindings under the current style.
func (c shortcutController) setBindings(keys keybindings.Overrides) bool {
	return c.write(func(next *session.Preferences) {
		next.Shortcuts = keys.WithStyle(next.Shortcuts.Style())
	})
}

// setStyle switches the style and keeps the user's bindings.
func (c shortcutController) setStyle(style keybindings.Style) bool {
	return c.write(func(next *session.Preferences) {
		*next = next.WithShortcutStyle(style.Name())
	})
}

// adopt applies restored shortcut fields (sync, backup, restore defaults) to
// the group instead of letting a window's old copy override them.
func (c shortcutController) adopt(prefs session.Preferences) {
	c.publish(prefs.ShortcutStyle, prefs.Shortcuts)
}

func (c shortcutController) currentStyle() keybindings.Style {
	return c.state.preferences.Shortcuts.Style()
}

func (c shortcutController) styleName(style keybindings.Style) string {
	switch style {
	case keybindings.StyleTypora:
		return "Typora"
	case keybindings.StyleVSCode:
		return "VS Code"
	}
	return c.state.local("MarkStack 默认", "MarkStack Default")
}

// switchFromPalette changes the style and confirms it in a one-line toast.
func (c shortcutController) switchFromPalette(style keybindings.Style) {
	state := c.state
	if !c.setStyle(style) {
		return
	}
	message := fmt.Sprintf(state.local("已切换为 %s 快捷键风格", "Switched to the %s shortcut style"), c.styleName(style))
	if count := state.preferences.Shortcuts.ConflictCount(); count > 0 {
		message += fmt.Sprintf(state.local(" · %d 个冲突", " · %d conflicts"), count)
	}
	state.toast = toastState{label: message, tone: feedbackInfo}
	state.invalidator.Invalidate()
}

// needsNewVersion reports settings an older MarkStack cannot read: a
// non-default style, or a binding for the insert-table action.
func (c shortcutController) needsNewVersion() bool {
	prefs := c.state.preferences
	return prefs.ShortcutStyle != "" || prefs.Shortcuts.Customized(keybindings.FormatTable)
}

// sourceReturnModes remembers, per document, the mode the Typora source
// toggle entered source mode from.
type sourceReturnModes struct{ modes map[int]viewMode }

func (memory *sourceReturnModes) remember(document int, mode viewMode) {
	if memory.modes == nil {
		memory.modes = make(map[int]viewMode)
	}
	memory.modes[document] = mode
}

func (memory *sourceReturnModes) lookup(document int) (viewMode, bool) {
	mode, ok := memory.modes[document]
	return mode, ok
}

func (memory *sourceReturnModes) forget(document int) { delete(memory.modes, document) }

package main

import (
	"errors"
	"fmt"
	"slices"

	"github.com/vivaui/viva/keymap"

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
		// An open command palette lists key labels and the current style.
		if panel := &member.palette; panel.query != nil && panel.mode != paletteModeFiles {
			panel.entries = member.paletteEntriesForMode(panel.mode)
			panel.results, panel.lastQuery = nil, ""
		}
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

// latest is the newest stored preferences with the group's shortcut fields.
// With a store that cannot be read it fails: a write or a sync built on this
// window's copy would replace settings it never saw.
func (c shortcutController) latest() (session.Preferences, error) {
	state := c.state
	base := state.preferences
	if state.settingsStore != nil {
		loaded, err := state.settingsStore.Load()
		if err != nil {
			return session.Preferences{}, err
		}
		base = loaded
	}
	return c.withShared(base), nil
}

// stored is what a shortcut write starts from: the preferences on disk,
// including shortcut fields another process saved there, or, without a
// store, this window's preferences with the group's shortcut fields.
func (c shortcutController) stored() (session.Preferences, error) {
	state := c.state
	if state.settingsStore == nil {
		return c.withShared(state.preferences), nil
	}
	return state.settingsStore.Load()
}

// write saves a shortcut change. It reads the newest stored preferences and
// lets update replace only the shortcut field it changes; every other field
// stays as stored. update returns an error to stop without writing. On a
// store error the message is shown; on any error nothing in memory changes.
func (c shortcutController) write(update func(*session.Preferences) error) error {
	state := c.state
	next, err := c.stored()
	if err == nil {
		if err = update(&next); err != nil {
			return err
		}
		next = next.Normalized()
		if !next.Valid() {
			err = session.ErrCorruptPreferences
		}
	}
	if err == nil && state.settingsStore != nil {
		err = state.settingsStore.Save(next)
	}
	if err != nil {
		state.settingsError = state.settingsErrorText(err)
		state.message = state.settingsError
		return errShortcutWrite
	}
	if state.message == state.settingsError {
		state.message = ""
	}
	state.settingsError = ""
	c.publish(next.ShortcutStyle, next.Shortcuts)
	state.invalidator.Invalidate()
	c.syncWindow().syncCoord().scheduleAutoSync()
	return nil
}

// errShortcutWrite reports that the preferences could not be read or saved;
// the reason is already in settingsError.
var errShortcutWrite = errors.New("shortcut write failed")

// syncWindow is the window of the group that runs synchronization: the
// primary window, or this one when it has no group.
func (c shortcutController) syncWindow() *model {
	windowGroupMu.Lock()
	defer windowGroupMu.Unlock()
	if g := c.state.runtime.windowGroup; g != nil && g.primary != nil && !modelIsClosed(g.primary) {
		return g.primary
	}
	return c.state
}

// changeBindings applies change to the newest stored user bindings, so a
// binding another window saved meanwhile is kept, and saves the result. An
// error from change stops the write and is returned as is.
func (c shortcutController) changeBindings(change func(keybindings.Overrides) (keybindings.Overrides, error)) error {
	return c.write(func(next *session.Preferences) error {
		updated, err := change(next.Shortcuts)
		if err != nil {
			return err
		}
		next.Shortcuts = updated.WithStyle(next.Shortcuts.Style())
		return nil
	})
}

// setBinding records one action's binding over the newest stored bindings.
func (c shortcutController) setBinding(action keybindings.Action, chord keymap.Chord) error {
	return c.changeBindings(func(stored keybindings.Overrides) (keybindings.Overrides, error) {
		return stored.Bind(action, chord)
	})
}

// errShortcutsChanged reports that the stored bindings are no longer the
// ones a confirmation showed.
var errShortcutsChanged = errors.New("shortcuts changed since the confirmation opened")

// setStyle switches the style and keeps the user's bindings.
func (c shortcutController) setStyle(style keybindings.Style) bool {
	return c.write(func(next *session.Preferences) error {
		*next = next.WithShortcutStyle(style.Name())
		return nil
	}) == nil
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

// sourceReturnModes remembers, per open document, the mode the Typora
// source toggle entered source mode from.
type sourceReturnModes struct {
	modes map[*session.Document]viewMode
}

func (memory *sourceReturnModes) remember(document *session.Document, mode viewMode) {
	if memory.modes == nil {
		memory.modes = make(map[*session.Document]viewMode)
	}
	memory.modes[document] = mode
}

func (memory *sourceReturnModes) lookup(document *session.Document) (viewMode, bool) {
	mode, ok := memory.modes[document]
	return mode, ok
}

func (memory *sourceReturnModes) forget(document *session.Document) { delete(memory.modes, document) }

// keepOnly drops the records of documents that are no longer open.
func (memory *sourceReturnModes) keepOnly(open []*session.Document) {
	for document := range memory.modes {
		if !slices.Contains(open, document) {
			delete(memory.modes, document)
		}
	}
}

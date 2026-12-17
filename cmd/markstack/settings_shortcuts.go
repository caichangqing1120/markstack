package main

import (
	"errors"
	"fmt"
	"runtime"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/keybindings"
	"markstack/internal/syncbackup"
)

var (
	shortcutStyleButtons    = controlTree.Sub(page, controlTree.Name("shortcut-style"))
	shortcutConflictShowID  = controlTree.ID(page, "shortcut-conflict-show")
	shortcutSearchID        = controlTree.ID(page, "shortcut-search")
	confirmResetSuspendedID = controlTree.ID(page, "confirm-reset-suspended")
	cancelResetSuspendedID  = controlTree.ID(page, "cancel-reset-suspended")
)

// shortcutPanel is the settings page state of the shortcut list. It lives in
// settingsPanel so the model gains no field.
type shortcutPanel struct {
	search       *text.Editor
	searchInput  app.TextInput
	resetPending keybindings.Action
	// jump is the row the conflict banner asked to focus.
	jump keybindings.Action
	// styleStop is the style option that held the Tab stop last frame.
	styleStop   gfx.ID
	clearCount  int
	clearRemote int
}

func (panel *shortcutPanel) ensureSearch() *text.Editor {
	if panel.search == nil {
		panel.search = text.NewEditor("")
	}
	return panel.search
}

// input is the native text input of the shortcut search field.
func (panel *shortcutPanel) input() *app.TextInput {
	panel.searchInput.Editor = panel.ensureSearch()
	return &panel.searchInput
}

func (panel *shortcutPanel) query() string {
	if panel.search == nil {
		return ""
	}
	return strings.TrimSpace(panel.search.String())
}

// shortcutRows is the number of rows the page header takes before the list.
func (view settingsView) shortcutHeaderRows() (styleRows, bannerRows int) {
	styleRows = 2
	if view.state.shortcutCtrl().needsNewVersion() {
		styleRows++
	}
	if view.state.preferences.Shortcuts.ConflictCount() > 0 {
		bannerRows = 1
	}
	return styleRows, bannerRows
}

// visibleShortcutGroups is the list after the search filter.
func (view settingsView) visibleShortcutGroups() []shortcutGroup {
	query := view.state.settings.shortcuts.query()
	if query == "" {
		return shortcutGroups()
	}
	if search := view.state.settings.shortcuts.search; search != nil {
		if _, composing := search.Composition(); composing {
			return shortcutGroups()
		}
	}
	var groups []shortcutGroup
	for _, group := range shortcutGroups() {
		var actions []keybindings.Action
		for _, action := range group.actions {
			if shortcutMatchesQuery(view.state, action, query) {
				actions = append(actions, action)
			}
		}
		if len(actions) > 0 {
			groups = append(groups, shortcutGroup{category: group.category, actions: actions})
		}
	}
	return groups
}

func (view settingsView) shortcutsContentHeight() float32 {
	styleRows, bannerRows := view.shortcutHeaderRows()
	height := view.groupHeight(styleRows, 0) + view.groupGap()
	if bannerRows > 0 {
		height += view.groupHeight(bannerRows, 0) + view.groupGap()
	}
	height += view.groupHeight(1, 0) + view.groupGap()
	for _, group := range view.visibleShortcutGroups() {
		height += view.groupHeight(len(group.actions), 0) + view.groupGap()
	}
	return height + view.groupHeight(1, 0) + view.groupGap()
}

func keycapLabel(chord keymap.Chord) string {
	keys := chord.Keycaps(nil)
	if runtime.GOOS == "darwin" {
		return strings.Join(keys, "")
	}
	return strings.Join(keys, "+")
}

func (view settingsView) actionName(action keybindings.Action) string {
	zh, en, _ := action.Labels()
	return view.state.local(zh, en)
}

// shortcutNote is the explanation shown beside a row and read by a screen
// reader: a user binding not usable here, keys other actions' user bindings
// hold, and keys the style gives away.
func (view settingsView) shortcutNote(action keybindings.Action) string {
	state := view.state
	local := state.local
	shortcuts := state.preferences.Shortcuts
	var notes []string
	if suspension, ok := shortcuts.Suspended(action); ok {
		switch suspension.Reason {
		case keybindings.SuspendReserved:
			if runtime.GOOS == "darwin" {
				notes = append(notes, local("这个快捷键在 macOS 上被系统占用", "This shortcut is reserved by macOS"))
			} else {
				notes = append(notes, local("这个快捷键在本系统上被系统占用", "This shortcut is reserved by this system"))
			}
		default:
			notes = append(notes, fmt.Sprintf(local("你在其他电脑上设置的 %s 在这里暂停用", "%s set on another computer is paused here"), suspension.Saved))
		}
	}
	for _, occupied := range shortcuts.Occupied(action) {
		notes = append(notes, fmt.Sprintf(local("%s 与“%s”冲突", "%s conflicts with %s"), keycapLabel(occupied.Chord), view.actionName(occupied.By)))
	}
	if len(shortcuts.Chords(action)) == 0 {
		for _, yielded := range shortcuts.Yielded(action) {
			notes = append(notes, fmt.Sprintf(local("此风格下让给“%s”", "Given to %s in this style"), view.actionName(yielded.By)))
			break
		}
	}
	for _, moved := range shortcuts.Moved(action) {
		notes = append(notes, fmt.Sprintf(local("此风格下 %s 改为%s", "In this style %s goes to %s"), keycapLabel(moved.Chord), view.actionName(moved.By)))
	}
	return strings.Join(notes, local("；", "; "))
}

func (view settingsView) paintShortcutStyle(bounds ui.Rect) ui.Rect {
	state := view.state
	local := state.local
	styleRows, _ := view.shortcutHeaderRows()
	card := view.group(bounds, local("快捷键风格", "Shortcut Style"), styleRows)
	current := state.preferences.Shortcuts.Style()
	styles := keybindings.Styles()
	options := make([]settingOption, len(styles))
	for index, style := range styles {
		name := state.shortcutCtrl().styleName(style)
		options[index] = settingOption{
			id:      shortcutStyleButtons.At(int(style)),
			value:   style.Name(),
			caption: name,
			label:   fmt.Sprintf(local("快捷键风格，%s，%d 项中的第 %d 项", "Shortcut style, %[1]s, %[3]d of %[2]d"), name, len(styles), index+1),
		}
		if style == current {
			options[index].label = fmt.Sprintf(local("快捷键风格，%s，已选中，%d 项中的第 %d 项", "Shortcut style, %[1]s, selected, %[3]d of %[2]d"), name, len(styles), index+1)
		}
	}
	mark := view.canvas.Mark()
	view.segments(view.row(card, 0, "", settingsLongControl+60), current.Name(), options, true, func(value string) {
		style, _ := keybindings.ParseStyle(value)
		view.selectShortcutStyle(style)
	})
	state.settings.shortcuts.styleStop, _ = view.canvas.OneTabStop(mark, state.settings.shortcuts.styleStop, nil)
	view.label(local("切换风格会保留你的自定义快捷键。", "Switching styles keeps your custom shortcuts."), view.cardRow(card, 1), 12, gfx.WeightRegular, view.palette.muted)
	if styleRows > 2 {
		view.label(local("这些设置需要 MarkStack 新版本；1.2.15 及更早版本打开时会使用默认设置。", "These settings need a newer MarkStack; version 1.2.15 and earlier open them with default settings."), view.cardRow(card, 2), 12, gfx.WeightRegular, view.palette.muted)
	}
	bounds.Y += view.groupHeight(styleRows, 0) + view.groupGap()
	return bounds
}

func (view settingsView) selectShortcutStyle(style keybindings.Style) {
	state := view.state
	state.settings.capturing = keybindings.None
	if style == state.preferences.Shortcuts.Style() {
		return
	}
	if state.shortcutCtrl().setStyle(style) {
		state.settings.feedback = ""
	}
}

// firstConflictAction is the first row the conflict banner points to.
func firstConflictAction(state *model) keybindings.Action {
	for _, group := range shortcutGroups() {
		for _, action := range group.actions {
			if len(state.preferences.Shortcuts.Occupied(action)) > 0 {
				return action
			}
		}
	}
	return keybindings.None
}

func (view settingsView) paintShortcuts(bounds ui.Rect) {
	state := view.state
	local := state.local
	panel := &state.settings.shortcuts
	shortcuts := state.preferences.Shortcuts
	bounds = view.paintShortcutStyle(bounds)
	if count := shortcuts.ConflictCount(); count > 0 {
		card := view.group(bounds, "", 1)
		row := view.row(card, 0, fmt.Sprintf(local("⚠ %d 个快捷键冲突，已保留你的设置。", "⚠ %d shortcut conflicts; your settings are kept."), count), 90)
		view.button(shortcutConflictShowID, local("查看冲突", "Show Conflicts"), row, false, true, func() {
			panel.search = text.NewEditor("")
			panel.jump = firstConflictAction(state)
			state.settings.scroll = 0
		})
		bounds.Y += view.groupHeight(1, 0) + view.groupGap()
	}
	searchCard := view.group(bounds, "", 1)
	searchRow := view.cardRow(searchCard, 0)
	searchRow.Y += (searchRow.Height - view.btnH()) / 2
	searchRow.Height = view.btnH()
	view.paintSearchInput(searchRow, shortcutSearchID, local("搜索动作或快捷键", "Search actions or shortcuts"), local("搜索动作或快捷键…", "Search actions or shortcuts…"), panel.ensureSearch().String())
	if view.canvas.Clicked(shortcutSearchID) {
		state.settings.capturing = keybindings.None
	}
	bounds.Y += view.groupHeight(1, 0) + view.groupGap()
	for _, group := range view.visibleShortcutGroups() {
		card := view.group(bounds, view.shortcutCategory(group.category), len(group.actions))
		for index, action := range group.actions {
			view.paintShortcutRow(card, index, action)
		}
		bounds.Y += view.groupHeight(len(group.actions), 0) + view.groupGap()
	}
	card := view.group(bounds, local("自定义快捷键", "Custom Shortcuts"), 1)
	view.buttonVariant(resetShortcutsID, local("清除所有自定义快捷键", "Clear All Custom Shortcuts"), gfx.Icon{}, view.row(card, 0, local("清除你录制和禁用的快捷键，保留当前风格", "Removes keys you recorded or disabled; keeps the current style"), settingsLongControl), btnDangerSubtle, !shortcuts.IsZero(), func() {
		state.settings.capturing = keybindings.None
		// The counts come from the bindings before clearing.
		panel.clearCount = shortcuts.Count()
		panel.clearRemote = shortcuts.SuspendedCount()
		state.settings.shortcutsResetAll = true
		state.settings.feedback = ""
	})
}

func (view settingsView) paintShortcutRow(card ui.Rect, index int, action keybindings.Action) {
	state := view.state
	local := state.local
	shortcuts := state.preferences.Shortcuts
	name := view.actionName(action)
	note := view.shortcutNote(action)
	row := view.rowAt(card, card.Y+float32(index)*view.rowH(), view.rowH(), index > 0, name, note, 210)
	var labels []string
	for _, chord := range shortcuts.Chords(action) {
		labels = append(labels, chord.Label())
	}
	caption := strings.Join(labels, " / ")
	if caption == "" {
		caption = local("未设置", "Not set")
	}
	capturing := state.settings.capturing == action
	if capturing {
		caption = local("按下新键…", "Press keys…")
	}
	spoken := name + local("，", ", ") + caption
	if shortcuts.Customized(action) {
		spoken += local("，已自定义", ", customized")
	}
	if note != "" {
		spoken += local("，", ", ") + note
	}
	keycapRect := ui.Rect{X: row.X, Y: row.Y + 1, Width: 146, Height: row.Height - 2}
	id := shortcutBindingButtons.At(int(action))
	if state.settings.shortcuts.jump == action {
		view.canvas.RequestFocus(id)
		state.settings.shortcuts.jump = keybindings.None
	}
	view.paintKeycapButton(id, caption, spoken, keycapRect, capturing, func() {
		if focus := state.pendingFormatCompositionFocus(); !focus.IsZero() {
			state.settings.feedback = local("请先完成文字输入", "Finish typing first")
			return
		}
		state.settings.capturing = action
		state.settings.feedback = fmt.Sprintf(local("正在录制「%s」快捷键：请按下组合键，按 Esc 取消", "Recording %s: press a shortcut, Esc to cancel"), name)
	})
	changed := shortcuts.Customized(action)
	variant := btnGhost
	if changed {
		variant = btnSecondary
	}
	target := strings.Join(chordLabels(shortcuts.StyleChords(action)), " / ")
	if target == "" {
		target = local("未设置", "Not set")
	}
	resetSpoken := fmt.Sprintf(local("恢复“%s”为%s风格的 %s", "Restore %s to the %s style's %s"), name, state.shortcutCtrl().styleName(shortcuts.Style()), target)
	paintStyledButton(view.canvas, shortcutResetButtons.At(int(action)), local("恢复", "Restore"), resetSpoken, gfx.Icon{}, ui.Rect{X: row.X + 154, Y: row.Y, Width: 56, Height: row.Height}, variant, false, !changed, view.palette, func() {
		view.restoreShortcut(action)
	})
}

func chordLabels(chords []keymap.Chord) []string {
	labels := make([]string, 0, len(chords))
	for _, chord := range chords {
		labels = append(labels, chord.Label())
	}
	return labels
}

// restoreShortcut resets one action after checking the candidate bindings:
// every style key of the action must end up with it.
func (view settingsView) restoreShortcut(action keybindings.Action) {
	state := view.state
	local := state.local
	shortcuts := state.preferences.Shortcuts
	if with, conflict := shortcuts.ResetConflict(action); conflict {
		state.settings.feedback = fmt.Sprintf(local("恢复会与“%s”冲突，先修改“%s”", "Restoring would conflict with %s; change %s first"), view.actionName(with), view.actionName(with))
		return
	}
	if _, suspended := shortcuts.Suspended(action); suspended {
		state.settings.shortcuts.resetPending = action
		return
	}
	if state.shortcutCtrl().setBindings(shortcuts.Reset(action)) {
		state.settings.capturing = keybindings.None
		state.settings.feedback = local("已恢复默认快捷键", "Shortcut restored")
	}
}

func (state *model) changeShortcutSettings(shortcuts keybindings.Overrides) bool {
	return state.shortcutCtrl().setBindings(shortcuts)
}

func (state *model) onSettingsShortcut(event gfx.KeyEvent) gfx.EventResult {
	if !state.settingsOpen || state.settings.section != settingsShortcuts || state.settings.capturing == keybindings.None {
		return gfx.EventResult{Handled: state.settingsOpen}
	}
	return state.captureSettingsShortcut(event)
}

func (state *model) onSettingsKey(event gfx.KeyEvent) gfx.EventResult {
	if result := state.onFontPickerKey(event); result.Handled {
		return result
	}
	if result := state.onLanguagePreviewKey(event); result.Handled {
		return result
	}
	if !state.settingsOpen || state.settings.section != settingsShortcuts {
		return gfx.EventResult{}
	}
	if state.settings.capturing == keybindings.None {
		return shortcutSettingsNavigationKey(state, event)
	}
	if event.Release {
		return gfx.EventResult{Handled: true}
	}
	if event.Key == gfx.KeyEscape {
		state.settings.capturing = keybindings.None
		state.settings.feedback = ""
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return state.captureSettingsShortcut(event)
}

// shortcutSettingsNavigationKey moves between the style options with the
// arrow, Home and End keys, applying each at once, and clears the shortcut
// search on Escape before Escape closes anything else.
func shortcutSettingsNavigationKey(state *model, event gfx.KeyEvent) gfx.EventResult {
	if event.Release || event.Modifiers != 0 || state.settings.shortcutsResetAll {
		return gfx.EventResult{}
	}
	panel := &state.settings.shortcuts
	if event.Key == gfx.KeyEscape && event.Target == shortcutSearchID && panel.query() != "" {
		if _, composing := panel.search.Composition(); composing {
			return gfx.EventResult{}
		}
		panel.search = text.NewEditor("")
		return gfx.EventResult{Handled: true, Repaint: true, Focus: shortcutSearchID}
	}
	index, ok := event.Target.In(shortcutStyleButtons)
	if !ok {
		return gfx.EventResult{}
	}
	styles := keybindings.Styles()
	next := index
	switch event.Key {
	case gfx.KeyLeft:
		next = max(0, index-1)
	case gfx.KeyRight:
		next = min(len(styles)-1, index+1)
	case gfx.KeyHome:
		next = 0
	case gfx.KeyEnd:
		next = len(styles) - 1
	default:
		return gfx.EventResult{}
	}
	style := styles[next]
	if style != state.preferences.Shortcuts.Style() {
		state.settings.capturing = keybindings.None
		state.shortcutCtrl().setStyle(style)
	}
	return gfx.EventResult{Handled: true, Repaint: true, Focus: shortcutStyleButtons.At(int(state.preferences.Shortcuts.Style()))}
}

func (state *model) captureSettingsShortcut(event gfx.KeyEvent) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true}
	if event.Release {
		return result
	}
	if focus := state.pendingFormatCompositionFocus(); !focus.IsZero() {
		result.Focus = focus
		return result
	}
	chord, ok := keymap.FromEvent(event)
	if !ok || chord.Modifiers&(gfx.ModifierControl|gfx.ModifierMeta|gfx.ModifierAlt) == 0 && (chord.Key < gfx.KeyF1 || chord.Key > gfx.KeyF12) {
		state.settings.feedback = state.local("需搭配修饰键（Cmd/Ctrl/Alt）或使用功能键 F1–F12", "Use a modifier (Cmd/Ctrl/Alt) or F1–F12")
		return result
	}
	updated, err := state.preferences.Shortcuts.Bind(state.settings.capturing, chord)
	if err != nil {
		var conflict *keybindings.ConflictError
		switch {
		case errors.As(err, &conflict):
			zh, en, _ := conflict.With.Labels()
			state.settings.feedback = fmt.Sprintf(state.local("与“%s”冲突，未修改", "Conflicts with %s; unchanged"), state.local(zh, en))
		case errors.Is(err, keybindings.ErrReservedChord):
			state.settings.feedback = state.local("该组合键为系统或文本编辑保留快捷键（如复制/粘贴/关闭窗口），不可占用", "Reserved by system or text editing; choose another")
		default:
			state.settings.feedback = state.local("无法识别该快捷键组合，请重试", "Unrecognized key combination; try again")
		}
		return result
	}
	if state.changeShortcutSettings(updated) {
		state.settings.capturing = keybindings.None
		state.settings.feedback = state.local("快捷键已更新", "Shortcut updated")
	}
	return result
}

func (view settingsView) paintResetShortcuts(bounds ui.Rect) {
	state := view.state
	local := state.local
	panel := &state.settings.shortcuts
	lines := []string{fmt.Sprintf(local("将清除 %d 项自定义快捷键。", "%d custom shortcuts will be cleared."), panel.clearCount)}
	if panel.clearRemote > 0 {
		lines[0] = fmt.Sprintf(local("将清除 %d 项自定义快捷键，其中 %d 项是在其他电脑上设置的、在本机不可用。", "%d custom shortcuts will be cleared, including %d set on another computer that are not available here."), panel.clearCount, panel.clearRemote)
	}
	if state.sync.cfg.Provider != syncbackup.ProviderNone && state.sync.cfg.SyncPreferences {
		lines = append(lines, local("开启偏好同步后，其他电脑也会应用这次清除。", "With preference sync on, your other computers apply this too."))
	}
	lines = append(lines, fmt.Sprintf(local("当前快捷键风格：%s（不变）", "Current shortcut style: %s (unchanged)"), state.shortcutCtrl().styleName(state.preferences.Shortcuts.Style())))
	card := view.group(bounds, local("清除所有自定义快捷键？", "Clear all custom shortcuts?"), len(lines)+1)
	for index, line := range lines {
		view.label(line, view.cardRow(card, index), 12, gfx.WeightRegular, view.palette.muted)
	}
	actions := view.row(card, len(lines), "", 244)
	view.button(cancelResetShortcutsID, local("取消", "Cancel"), ui.Rect{X: actions.X, Y: actions.Y, Width: 90, Height: actions.Height}, false, true, func() {
		state.settings.shortcutsResetAll = false
	})
	actions.X, actions.Width = actions.X+98, 146
	view.buttonVariant(confirmResetShortcutsID, local("清除全部", "Clear All"), gfx.Icon{}, actions, btnDanger, true, func() {
		// The empty set is built only now, after the user confirmed.
		if state.changeShortcutSettings(state.preferences.Shortcuts.Cleared()) {
			state.settings.shortcutsResetAll = false
			state.settings.feedback = local("已清除所有自定义快捷键", "Custom shortcuts cleared")
		}
	})
	view.canvas.SetInitialFocus(cancelResetShortcutsID)
	view.canvas.SetEscapeTarget(cancelResetShortcutsID)
}

// paintResetSuspendedShortcut confirms restoring a binding recorded on
// another computer: restoring deletes it, also there when preferences sync.
func (view settingsView) paintResetSuspendedShortcut(bounds ui.Rect) {
	state := view.state
	local := state.local
	panel := &state.settings.shortcuts
	action := panel.resetPending
	card := view.group(bounds, fmt.Sprintf(local("恢复“%s”？", "Restore %s?"), view.actionName(action)), 2)
	view.label(local("这个快捷键是在其他电脑上设置的，在这里暂停用。恢复后会删除它；开启偏好同步时，其他电脑也会删除。", "This shortcut was set on another computer and is paused here. Restoring deletes it; with preference sync on, it is deleted there too."), view.cardRow(card, 0), 12, gfx.WeightRegular, view.palette.muted)
	actions := view.row(card, 1, "", 244)
	view.button(cancelResetSuspendedID, local("取消", "Cancel"), ui.Rect{X: actions.X, Y: actions.Y, Width: 90, Height: actions.Height}, false, true, func() {
		panel.resetPending = keybindings.None
	})
	actions.X, actions.Width = actions.X+98, 146
	view.buttonVariant(confirmResetSuspendedID, local("恢复", "Restore"), gfx.Icon{}, actions, btnDanger, true, func() {
		if state.changeShortcutSettings(state.preferences.Shortcuts.Reset(action)) {
			panel.resetPending = keybindings.None
			state.settings.feedback = local("已恢复默认快捷键", "Shortcut restored")
		}
	})
	view.canvas.SetInitialFocus(cancelResetSuspendedID)
	view.canvas.SetEscapeTarget(cancelResetSuspendedID)
}

// shortcutMatchesQuery matches a search against an action. A query that
// parses as modifiers and a key matches the action's chords exactly;
// anything else matches the Chinese and English action names.
func shortcutMatchesQuery(state *model, action keybindings.Action, query string) bool {
	if chord, ok := parseShortcutQuery(query); ok {
		for _, candidate := range state.preferences.Shortcuts.Chords(action) {
			if keybindings.Normalize(candidate) == chord {
				return true
			}
		}
		return false
	}
	zh, en, _ := action.Labels()
	lower := strings.ToLower(query)
	return strings.Contains(strings.ToLower(zh), lower) || strings.Contains(strings.ToLower(en), lower) ||
		strings.Contains(strings.ToLower(state.local(zh, en)), lower)
}

var shortcutQueryModifiers = map[string]gfx.Modifiers{
	"ctrl": gfx.ModifierControl, "control": gfx.ModifierControl, "⌃": gfx.ModifierControl,
	"cmd": gfx.ModifierMeta, "command": gfx.ModifierMeta, "⌘": gfx.ModifierMeta, "meta": gfx.ModifierMeta,
	"alt": gfx.ModifierAlt, "option": gfx.ModifierAlt, "opt": gfx.ModifierAlt, "⌥": gfx.ModifierAlt,
	"shift": gfx.ModifierShift, "⇧": gfx.ModifierShift,
}

// parseShortcutQuery reads "ctrl+b", "Ctrl B", "⌥⇧⌘T" or "ctrl++" as a
// chord. It needs at least one modifier, so a plain word stays a name search.
func parseShortcutQuery(query string) (keymap.Chord, bool) {
	query = strings.ToLower(strings.TrimSpace(query))
	var modifiers gfx.Modifiers
	var key string
	if strings.ContainsAny(query, "⌃⌘⌥⇧") && !strings.ContainsAny(query, "+ ") {
		for _, char := range query {
			if modifier, ok := shortcutQueryModifiers[string(char)]; ok {
				modifiers |= modifier
				continue
			}
			key += string(char)
		}
	} else {
		trimmed := query
		if strings.HasSuffix(trimmed, "++") {
			key = "+"
			trimmed = strings.TrimSuffix(trimmed, "++")
		}
		parts := strings.FieldsFunc(trimmed, func(char rune) bool { return char == '+' || char == ' ' })
		if key == "" {
			if len(parts) < 2 {
				return keymap.Chord{}, false
			}
			key = parts[len(parts)-1]
			parts = parts[:len(parts)-1]
		}
		for _, part := range parts {
			if part == "primary" {
				modifiers |= keymap.Primary
				continue
			}
			modifier, ok := shortcutQueryModifiers[part]
			if !ok {
				return keymap.Chord{}, false
			}
			modifiers |= modifier
		}
	}
	if modifiers == 0 || key == "" {
		return keymap.Chord{}, false
	}
	switch key {
	case "pgup", "pageup":
		key = "page_up"
	case "pgdn", "pagedown":
		key = "page_down"
	case "esc":
		key = "escape"
	case "del":
		key = "delete"
	case "↵", "return":
		key = "enter"
	case "⌫":
		key = "backspace"
	case "←":
		key = "left"
	case "→":
		key = "right"
	case "↑":
		key = "up"
	case "↓":
		key = "down"
	case "space":
		key = " "
	}
	chord, ok := keymap.Parse(modifiers, key)
	if !ok {
		return keymap.Chord{}, false
	}
	return keybindings.Normalize(chord), true
}

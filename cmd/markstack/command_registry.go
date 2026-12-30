package main

import (
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
	"markstack/internal/workspace"
)

type commandID string

type labGate uint8

const (
	labGateNone labGate = iota
	labGateDocumentMap
	labGateGraph
	labGateGhostText
	labGateMCPServer
	labGateCSVGrid
	labGateFocusTimer
	labGateManuscriptAudit
)

type topMenuSpec struct {
	id     gfx.ID
	zh, en string
	icon   gfx.Icon
}

var topMenuSpecs = [6]topMenuSpec{
	{fileMenuID, "文件", "File", icons.Menu},
	{paragraphMenuID, "段落", "Paragraph", icons.Pilcrow},
	{formatMenuID, "格式", "Format", icons.TextSelect},
	{viewMenuID, "显示", "View", icons.Columns2},
	{themeMenuID, "主题", "Themes", icons.Sun},
	{helpMenuID, "帮助", "Help", icons.CircleHelp},
}

type readingThemeSpec struct {
	id     commandID
	key    string
	zh, en string
}

var readingThemeSpecs = [8]readingThemeSpec{
	{cmdIDThemePaper, "paper", "素纸", "Paper"},
	{cmdIDThemeWarm, "warm", "宣暖", "Warm"},
	{cmdIDThemeMist, "mist", "云雾", "Mist"},
	{cmdIDThemePine, "pine", "松烟", "Pine"},
	{cmdIDThemeGraphite, "graphite", "石墨", "Graphite"},
	{cmdIDThemeSakura, "sakura", "樱染", "Sakura"},
	{cmdIDThemeAmber, "amber", "琥珀", "Amber"},
	{cmdIDThemeNord, "nord", "北境", "Nord"},
}

type richCopyStyleSpec struct {
	id        commandID
	controlID gfx.ID
	key       string
	zh, en    string
}

var richCopyStyleSpecs = [4]richCopyStyleSpec{
	{cmdIDRichStyleClassic, menuRichStyleClassicID, "classic", "经典简约", "Classic"},
	{cmdIDRichStyleWeChatBlue, menuRichStyleBlueID, "wechat-blue", "科技蓝", "WeChat Blue"},
	{cmdIDRichStyleEditorial, menuRichStyleEditorialID, "editorial", "雅致社论红", "Editorial"},
	{cmdIDRichStyleDarkCode, menuRichStyleDarkID, "dark-code", "暗夜 Mac 代码框", "Dark Code Box"},
}

var headingCommandIDs = [7]commandID{
	cmdIDFormatParagraph,
	cmdIDFormatHeading1,
	cmdIDFormatHeading2,
	cmdIDFormatHeading3,
	cmdIDFormatHeading4,
	cmdIDFormatHeading5,
	cmdIDFormatHeading6,
}

var calloutCommandIDs = [5]commandID{
	cmdIDFormatCalloutNote,
	cmdIDFormatCalloutTip,
	cmdIDFormatCalloutImportant,
	cmdIDFormatCalloutWarning,
	cmdIDFormatCalloutCaution,
}

type commandSpec struct {
	id                 commandID
	zh, en             string
	paletteZh          string
	paletteEn          string
	action             keybindings.Action
	icon               gfx.Icon
	lab                labGate
	keepOpen           bool
	visible            func(commandRegistry) bool
	enabled            func(commandRegistry) bool
	checked            func(commandRegistry) bool
	run                func(commandRegistry)
	runMenu            func(commandRegistry)
	restoreEditorFocus bool // Reuse the ordinary action and restore its invoking editor.
}

func (s commandSpec) paletteLabels() (zh, en string) {
	zh, en = s.zh, s.en
	if s.paletteZh != "" {
		zh = s.paletteZh
	}
	if s.paletteEn != "" {
		en = s.paletteEn
	}
	return zh, en
}

// commandRegistry provides declarative lookup and execution for commands shared
// across macOS native menus, Windows/Linux in-window menus, the File/Export
// dropdowns, and the Command Palette.
type commandRegistry struct {
	state *model
}

// menuBarController owns native menu synchronization, top-bar menu trigger
// painting, File/Export dropdowns, and in-window Markdown menu popovers.
type menuBarController struct {
	state *model
}

// paletteController owns Command Palette entry building, filtering, key
// routing, and rendering.
type paletteController struct {
	state *model
}

func (m menuBarController) registry() commandRegistry {
	return commandRegistry{state: m.state}
}

func (p paletteController) registry() commandRegistry {
	return commandRegistry{state: p.state}
}

func formatSpec(id commandID, zh, en string, cmd formatCommand) commandSpec {
	return commandSpec{
		id:      id,
		zh:      zh,
		en:      en,
		action:  formatCommandAction(cmd),
		enabled: commandRegistry.canFormat,
		run:     func(r commandRegistry) { r.state.runFormat(cmd) },
	}
}

func tableActionSpec(id commandID, zh, en, paletteZh, paletteEn string, act markdownedit.TableAction) commandSpec {
	var kb keybindings.Action
	if act <= markdownedit.TableDelete {
		kb = keybindings.TableRowAbove + keybindings.Action(act)
	}
	return commandSpec{
		id:        id,
		zh:        zh,
		en:        en,
		paletteZh: paletteZh,
		paletteEn: paletteEn,
		action:    kb,
		icon:      tableActionIcon(act),
		enabled:   commandRegistry.canEditTable,
		run:       func(r commandRegistry) { r.runFormatTableAction(act) },
	}
}

func viewModeSpec(id commandID, zh, en, paletteZh, paletteEn string, mode viewMode, kb keybindings.Action, icon gfx.Icon) commandSpec {
	return commandSpec{
		id:        id,
		zh:        zh,
		en:        en,
		paletteZh: paletteZh,
		paletteEn: paletteEn,
		action:    kb,
		icon:      icon,
		enabled:   func(r commandRegistry) bool { return r.canUseViewMode(mode) },
		checked:   func(r commandRegistry) bool { return r.state.mode == mode },
		run: func(r commandRegistry) {
			if mode == readMode {
				r.toggleReadMode()
			} else {
				r.setViewMode(mode)
			}
		},
	}
}

func buildCommandSpecCatalog() []commandSpec {
	var specs []commandSpec
	specs = append(specs, commandSpecsFileWorkspace()...)
	specs = append(specs, commandSpecsExportPublish()...)
	specs = append(specs, commandSpecsSettingsHelp()...)
	specs = append(specs, commandSpecsViewWriting()...)
	specs = append(specs, commandSpecsSyncAI()...)
	specs = append(specs, commandSpecsFormatting()...)
	specs = append(specs, commandSpecsInlineFormatting()...)
	specs = append(specs, commandSpecsTables()...)
	specs = append(specs, commandSpecsGenerated()...)
	return specs
}

var (
	registeredCommandSpecs []commandSpec
	commandSpecIndex       map[commandID]int
)

func init() {
	registeredCommandSpecs = buildCommandSpecCatalog()
	commandSpecIndex = make(map[commandID]int, len(registeredCommandSpecs))
	for i, spec := range registeredCommandSpecs {
		if _, dup := commandSpecIndex[spec.id]; dup {
			panic("duplicate commandRegistry ID: " + string(spec.id))
		}
		commandSpecIndex[spec.id] = i
	}
}

func (r commandRegistry) allSpecs() []commandSpec {
	return registeredCommandSpecs
}

func (r commandRegistry) spec(id commandID) (commandSpec, bool) {
	idx, ok := commandSpecIndex[id]
	if !ok {
		return commandSpec{}, false
	}
	return registeredCommandSpecs[idx], true
}

func (r commandRegistry) mustSpec(id commandID) commandSpec {
	spec, ok := r.spec(id)
	if !ok {
		panic("unknown commandRegistry ID: " + string(id))
	}
	return spec
}

func (r commandRegistry) labEnabled(gate labGate) bool {
	switch gate {
	case labGateNone:
		return true
	case labGateDocumentMap:
		return r.state.labEnabled(labDocumentMap)
	case labGateGraph:
		return r.state.labEnabled(labGraph)
	case labGateGhostText:
		return r.state.labEnabled(labGhostText)
	case labGateMCPServer:
		return r.state.labEnabled(labMCPServer)
	case labGateCSVGrid:
		return r.state.labEnabled(labCSVGrid)
	case labGateFocusTimer:
		return r.state.labEnabled(labFocusTimer)
	case labGateManuscriptAudit:
		return r.state.labEnabled(labManuscriptAudit)
	default:
		return false
	}
}

func (r commandRegistry) visible(id commandID) bool {
	spec := r.mustSpec(id)
	if !r.labEnabled(spec.lab) {
		return false
	}
	if spec.visible != nil {
		return spec.visible(r)
	}
	return true
}

func (r commandRegistry) enabled(id commandID) bool {
	spec := r.mustSpec(id)
	if spec.enabled != nil {
		return spec.enabled(r)
	}
	return true
}

func (r commandRegistry) checked(id commandID) bool {
	spec := r.mustSpec(id)
	if spec.checked != nil {
		return spec.checked(r)
	}
	return false
}

func (r commandRegistry) execute(id commandID) {
	spec := r.mustSpec(id)
	if spec.run != nil {
		r.state.chrome.view.NoteCommand(id)
		spec.run(r)
	}
}

func (r commandRegistry) executeFromMenu(id commandID) {
	spec := r.mustSpec(id)
	r.state.chrome.view.NoteCommand(id)
	if spec.runMenu != nil {
		spec.runMenu(r)
		return
	}
	if spec.run != nil {
		if spec.restoreEditorFocus {
			r.state.runFileMenuEditingAction(func() { spec.run(r) })
			return
		}
		spec.run(r)
	}
}

func (r commandRegistry) shortcutLabel(action keybindings.Action) string {
	if action == keybindings.ViewSource {
		// Menus and the palette only enter source mode, so they show the
		// first key that does the same, not the Typora round-trip key. A
		// label is not replayed, so a function key is shown too.
		toggle, hasToggle := r.state.preferences.Shortcuts.Style().SourceToggleChord()
		for _, chord := range r.state.preferences.Shortcuts.Chords(action) {
			if !hasToggle || chord != toggle {
				return keycapLabel(chord)
			}
		}
		return ""
	}
	return r.state.preferences.Shortcuts.Label(action)
}

func (r commandRegistry) menuChord(action keybindings.Action) keymap.Chord {
	if action == keybindings.None {
		return keymap.Chord{}
	}
	shortcuts := r.state.preferences.Shortcuts
	chords := shortcuts.Chords(action)
	if len(chords) == 0 {
		return keymap.Chord{}
	}
	c := chords[0]
	if action == keybindings.ViewSource {
		return sourceMenuChord(shortcuts, chords)
	}
	if c.Modifiers&(gfx.ModifierMeta|gfx.ModifierControl|gfx.ModifierAlt) == 0 {
		return keymap.Chord{}
	}
	return c
}

// sourceMenuChord is the chord the Source Mode menu item carries. A native
// menu replays its chord through the shortcut handler before running the
// item, so the item must never carry the Typora chord that toggles back out
// of source mode. It takes the first effective chord that is not that toggle
// and that resolves to Source Mode alone; with none, the item has no chord
// and choosing it only enters source mode.
func sourceMenuChord(shortcuts keybindings.Overrides, chords []keymap.Chord) keymap.Chord {
	toggle, hasToggle := shortcuts.Style().SourceToggleChord()
	for _, chord := range chords {
		if hasToggle && chord == toggle {
			continue
		}
		if chord.Modifiers&(gfx.ModifierMeta|gfx.ModifierControl|gfx.ModifierAlt) == 0 {
			continue
		}
		safe := true
		for context := keybindings.ContextGlobal; context <= keybindings.ContextSource; context++ {
			if shortcuts.ResolveChord(chord, context) != keybindings.ViewSource {
				safe = false
				break
			}
		}
		if safe {
			return chord
		}
	}
	return keymap.Chord{}
}

// toggleSourceFromShortcut is the Typora style's source-mode round trip: the
// style's own chord enters source mode from an editable Markdown document
// and, pressed again, returns to the mode it came from. Other chords, other
// styles, menus and the palette only enter source mode.
func (r commandRegistry) toggleSourceFromShortcut(event gfx.KeyEvent) (bool, gfx.EventResult) {
	state := r.state
	toggle, ok := state.preferences.Shortcuts.Style().SourceToggleChord()
	pressed, valid := keymap.FromEvent(event)
	if !ok || !valid || keybindings.Normalize(pressed) != toggle {
		return false, gfx.EventResult{}
	}
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind || current.ReadOnly() {
		return false, gfx.EventResult{}
	}
	state.chrome.view.KeepSourceReturn(openDocumentKeys(state.session.Tabs))
	if state.mode != editMode {
		from := state.mode
		r.setViewMode(editMode)
		if state.mode == editMode {
			state.chrome.view.RememberSourceReturn(current, from)
			return true, gfx.EventResult{Handled: true, Repaint: true, Focus: sourceID}
		}
		return true, gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	target := renderedMode
	if mode, found := state.chrome.view.SourceReturnMode(current); found && r.canUseViewMode(mode) {
		target = mode
	}
	if !r.canUseViewMode(target) {
		return true, gfx.EventResult{Handled: true, Repaint: true, Focus: sourceID}
	}
	r.setViewMode(target)
	if state.mode == target {
		state.chrome.view.ForgetSourceReturn(current)
	}
	return true, gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
}

func openSettingsClean(state *model, section settingsSection) {
	if state.panels.presentation.open {
		if state.panels.presentation.close() {
			state.deferEditingFocus()
			state.invalidator.Invalidate()
		}
	}
	if state.panels.vaultHealth.open {
		state.closeVaultHealthModal()
	}
	if state.panels.changeset.open {
		state.rejectAllChangeset()
	}
	if state.panels.vaultGraph.open {
		state.closeVaultGraphModal()
	}
	if state.panels.manuscriptBinder.open {
		state.closeManuscriptBinderModal()
	}
	state.openSettingsSection(section)
}

func (r commandRegistry) runNativeAction(action func(commandRegistry)) func() gfx.EventResult {
	base := r.state
	return func() gfx.EventResult {
		target := activeWindowModel(base)
		if target == nil {
			target = base
		}
		defer target.runtime.enterUI()()
		action(commandRegistry{state: target})
		target.invalidator.Invalidate()
		return gfx.EventResult{Handled: true, Repaint: true}
	}
}

func (r commandRegistry) nativeItem(id commandID) vivaapp.MenuBarItem {
	spec := r.mustSpec(id)
	return r.nativeItemDisabled(id, spec.enabled != nil && !spec.enabled(r))
}

func (r commandRegistry) nativeItemDisabled(id commandID, disabled bool) vivaapp.MenuBarItem {
	spec := r.mustSpec(id)
	return vivaapp.MenuBarItem{
		Title:    r.state.local(spec.zh, spec.en),
		Shortcut: r.menuChord(spec.action),
		Disabled: disabled,
		Checked:  spec.checked != nil && spec.checked(r),
		OnSelect: r.runNativeAction(func(ar commandRegistry) { ar.executeFromMenu(id) }),
	}
}

func (r commandRegistry) fileEntry(controlID gfx.ID, id commandID) fileMenuEntry {
	spec := r.mustSpec(id)
	opt := components.DropdownMenuItem{
		ID:       controlID,
		Label:    r.state.local(spec.zh, spec.en),
		Icon:     spec.icon,
		Shortcut: r.shortcutLabel(spec.action),
		Disabled: spec.enabled != nil && !spec.enabled(r),
	}
	if spec.checked != nil {
		opt.Kind = components.DropdownMenuCheckbox
		opt.Checked = spec.checked(r)
	}
	return fileMenuEntry{
		keepOpen: spec.keepOpen,
		option:   opt,
		action:   func() { r.executeFromMenu(id) },
	}
}

func (r commandRegistry) dropdownItem(controlID gfx.ID, id commandID) markdownMenuItem {
	spec := r.mustSpec(id)
	return r.dropdownItemDisabled(controlID, id, spec.enabled != nil && !spec.enabled(r))
}

func (r commandRegistry) dropdownItemDisabled(controlID gfx.ID, id commandID, disabled bool) markdownMenuItem {
	spec := r.mustSpec(id)
	item := markdownMenuItem{
		option: components.DropdownMenuItem{
			ID:       controlID,
			Label:    r.state.local(spec.zh, spec.en),
			Shortcut: r.shortcutLabel(spec.action),
			Disabled: disabled,
		},
		action: func() { r.executeFromMenu(id) },
	}
	if spec.checked != nil {
		item = item.checked(spec.checked(r))
	}
	return item
}

func (r commandRegistry) dropdownItemWithIcon(controlID gfx.ID, id commandID) markdownMenuItem {
	item := r.dropdownItem(controlID, id)
	item.option.Icon = r.mustSpec(id).icon
	return item
}

func (r commandRegistry) paletteEntry(id commandID) paletteEntry {
	spec := r.mustSpec(id)
	zh, en := spec.paletteLabels()
	return paletteEntry{
		icon:     spec.icon,
		zh:       zh,
		en:       en,
		shortcut: r.shortcutLabel(spec.action),
		run:      func() { r.execute(id) },
	}
}

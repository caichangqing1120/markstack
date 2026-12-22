package main

import (
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/i18n"
	"markstack/internal/icons"
	"markstack/internal/session"
)

var (
	fontPickerScope       = controlTree.ID(page, "font-picker-scope")
	fontPickerBackdropID  = controlTree.ID(page, "font-picker-backdrop")
	fontPickerSearchID    = controlTree.ID(page, "font-picker-search")
	fontPickerCloseID     = controlTree.ID(page, "font-picker-close")
	fontPickerApplyID     = controlTree.ID(page, "font-picker-apply")
	codeSizeDecreaseID    = controlTree.ID(page, "code-size-decrease")
	codeSizeIncreaseID    = controlTree.ID(page, "code-size-increase")
	fontPickerRows        = controlTree.Sub(page, controlTree.Name("font-picker-rows"))
	fontSlotButtons       = controlTree.Sub(page, controlTree.Name("font-slot-buttons"))
	enumerateFontFamilies = vivaapp.FontFamilies
)

type fontPickerState struct {
	open, preview bool
	slot          session.FontSlot
	family        string
	query         *text.Editor
	input         vivaapp.TextInput
	queryValue    string
	feedback      string
	installed     []string
	choices       []session.FontChoice
	selected, top int
	listBounds    ui.Rect
}

func (state *model) openFontPicker(slot session.FontSlot) {
	state.closeFontPicker()
	installed := enumerateFontFamilies()
	state.aux.fontFamilies = installed
	picker := &state.settings.fontPicker
	*picker = fontPickerState{open: true, slot: slot, family: state.fontFamily(slot), query: text.NewEditor(""), installed: installed, queryValue: "\x00"}
	picker.input = vivaapp.TextInput{Editor: picker.query, NavigationKeys: true}
	state.filterFontPicker()
	for index, choice := range picker.choices {
		if strings.EqualFold(choice.Family, picker.family) {
			picker.selected = index
			break
		}
	}
	state.focusRequest = fontPickerSearchID
	state.invalidator.Invalidate()
}

func (state *model) filterFontPicker() {
	picker := &state.settings.fontPicker
	query := picker.query.String()
	if query == picker.queryValue {
		return
	}
	picker.queryValue = query
	picker.choices = state.preferences.FontChoices(picker.slot, picker.installed, query)
	picker.selected, picker.top = 0, 0
	if query != "" && len(picker.choices) != 0 {
		state.previewFontChoice(0)
	}
}

func (state *model) previewFontChoice(index int) {
	picker := &state.settings.fontPicker
	if index < 0 || index >= len(picker.choices) {
		return
	}
	picker.selected, picker.family, picker.preview = index, picker.choices[index].Family, true
	state.syncNativeBodyFont()
	state.invalidator.Invalidate()
}

func (state *model) closeFontPicker() {
	picker := &state.settings.fontPicker
	if !picker.open {
		return
	}
	picker.open, picker.preview = false, false
	state.syncNativeBodyFont()
	if state.settingsOpen && state.settings.section == settingsWriting {
		state.focusRequest = fontSlotButtons.At(int(picker.slot))
	}
	state.invalidator.Invalidate()
}

func (state *model) applyFontChoice() {
	picker := &state.settings.fontPicker
	if picker.selected >= len(picker.choices) {
		return
	}
	if err := state.setFontFamily(picker.slot, picker.choices[picker.selected].Family); err != nil {
		picker.feedback = session.PreferencesErrorText(state.effectiveLocale(), err)
		return
	}
	state.closeFontPicker()
}

func (state *model) onFontPickerKey(event gfx.KeyEvent) gfx.EventResult {
	picker := &state.settings.fontPicker
	if !state.settingsOpen || !picker.open || event.Modifiers != 0 {
		return gfx.EventResult{}
	}
	switch event.Key {
	case gfx.KeyEscape, gfx.KeyEnter, gfx.KeyUp, gfx.KeyDown, gfx.KeyHome, gfx.KeyEnd, gfx.KeyPageUp, gfx.KeyPageDown:
	default:
		return gfx.EventResult{}
	}
	if event.Release {
		return gfx.EventResult{Handled: true}
	}
	if _, composing := picker.query.Composition(); composing {
		return gfx.EventResult{}
	}
	if event.Key == gfx.KeyEnter && event.Target == fontPickerCloseID {
		return gfx.EventResult{}
	}
	state.filterFontPicker()
	switch event.Key {
	case gfx.KeyEscape:
		slot := picker.slot
		state.closeFontPicker()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: fontSlotButtons.At(int(slot))}
	case gfx.KeyEnter:
		state.applyFontChoice()
	case gfx.KeyUp:
		state.previewFontChoice(max(0, picker.selected-1))
	case gfx.KeyDown:
		state.previewFontChoice(min(len(picker.choices)-1, picker.selected+1))
	case gfx.KeyHome:
		state.previewFontChoice(0)
	case gfx.KeyEnd:
		state.previewFontChoice(len(picker.choices) - 1)
	case gfx.KeyPageUp:
		state.previewFontChoice(max(0, picker.selected-6))
	case gfx.KeyPageDown:
		state.previewFontChoice(min(len(picker.choices)-1, picker.selected+6))
	}
	picker.top = max(0, min(picker.top, picker.selected))
	if picker.selected >= picker.top+6 {
		picker.top = picker.selected - 5
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (picker *fontPickerState) onScroll(event gfx.ScrollEvent) gfx.EventResult {
	if !contains(picker.listBounds, ui.Point{X: event.X, Y: event.Y}) {
		return gfx.EventResult{Handled: true}
	}
	step := int(event.StepY(1))
	if step == 0 && event.DeltaY != 0 {
		step = 1
		if event.DeltaY < 0 {
			step = -1
		}
	}
	picker.top = max(0, min(max(0, len(picker.choices)-6), picker.top+step))
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (view settingsView) paintFontPicker(viewport ui.Rect) {
	state, canvas, palette := view.state, view.canvas, view.palette
	picker := &state.settings.fontPicker
	if !picker.open {
		return
	}
	state.filterFontPicker()
	canvas.PushLayer(layerSettingsBanner)
	defer canvas.PopLayer()
	canvas.PushFocusScope(fontPickerScope)
	defer canvas.PopFocusScope()
	canvas.TrapFocus(fontPickerScope)
	canvas.SetInitialFocus(fontPickerSearchID)
	canvas.Fill(viewport, ui.RGBA(0, 0, 0, .24))
	canvas.HitWithOptions(fontPickerBackdropID, viewport, state.local("关闭字体选择", "Close font picker"), gfx.HitOptions{Role: gfx.RoleButton})
	if canvas.Clicked(fontPickerBackdropID) {
		state.closeFontPicker()
		return
	}
	width, height := min(float32(560), viewport.Width-32), min(float32(412), viewport.Height-32)
	box := ui.Rect{X: viewport.X + (viewport.Width-width)/2, Y: viewport.Y + (viewport.Height-height)/2, Width: width, Height: height}
	canvas.RoundedBorder(box, radiusCard, 1, palette.borderControl, palette.elevated)
	view.label(state.local("选择字体", "Choose Font"), ui.Rect{X: box.X + 18, Y: box.Y + 12, Width: box.Width - 64, Height: 28}, 16, gfx.WeightSemibold, palette.ink)
	iconButton(canvas, fontPickerCloseID, icons.X, "", state.local("取消字体预览", "Cancel font preview"), ui.Rect{X: box.X + box.Width - 40, Y: box.Y + 12, Width: 26, Height: 26}, false, false, palette, state.closeFontPicker)
	query := ui.Rect{X: box.X + 16, Y: box.Y + 49, Width: box.Width - 32, Height: 32}
	view.paintSearchInput(query, fontPickerSearchID, state.local("搜索已安装字体", "Search installed fonts"), state.local("输入中文或英文字体名称…", "Type a font family name…"), picker.query.String())
	sample := gfx.TextStyle{Size: 18, Color: palette.ink, Face: gfx.FontFamily(picker.family)}
	if picker.slot == session.FontBody {
		sample.Face = state.bodyFace()
	} else if picker.slot == session.FontCode {
		sample.Mono, sample.MonoFace = true, state.codeFace()
	}
	canvas.Label("墨栈 Aa 0123 · 中文 English 日本語 한국어", ui.Rect{X: box.X + 18, Y: box.Y + 91, Width: box.Width - 36, Height: 34}, sample)
	picker.listBounds = ui.Rect{X: box.X + 12, Y: box.Y + 132, Width: box.Width - 24, Height: 6 * 34}
	for index := picker.top; index < min(len(picker.choices), picker.top+6); index++ {
		choice := picker.choices[index]
		row := ui.Rect{X: picker.listBounds.X, Y: picker.listBounds.Y + float32(index-picker.top)*34, Width: picker.listBounds.Width, Height: 32}
		id := fontPickerRows.At(index)
		if canvas.Hovered() == id && index != picker.selected {
			state.previewFontChoice(index)
		}
		if index == picker.selected {
			canvas.Rounded(row, radiusMD, palette.selected)
		}
		name := choice.Family
		if name == "" && picker.slot == session.FontCode {
			// The next row lets the user pin a family independently of the default.
			name = state.local("默认代码字体", "Default code font")
		} else if name == "" {
			name = defaultFontLabel(state.effectiveLocale(), picker.slot)
		}
		description := ""
		if !choice.Available {
			description = state.local("未安装 · 使用系统回退", "Not installed · system fallback")
		} else if session.RecommendedFont(picker.slot, choice.Family) {
			description = state.local("精选", "Recommended")
		}
		canvas.Label(name, ui.Rect{X: row.X + 10, Y: row.Y, Width: row.Width - 178, Height: row.Height}, gfx.TextStyle{Size: 13, Color: palette.ink, Face: gfx.FontFamily(choice.Family)})
		view.label(description, ui.Rect{X: row.X + row.Width - 170, Y: row.Y, Width: 160, Height: row.Height}, 10.5, gfx.WeightRegular, palette.muted)
		view.control(id, name+" "+description, row, radiusMD, index == picker.selected, true, func() {
			state.previewFontChoice(index)
			state.applyFontChoice()
		})
	}
	if len(picker.choices) == 0 {
		view.label(state.local("没有匹配的已安装字体", "No installed fonts match"), picker.listBounds, 12, gfx.WeightRegular, palette.muted)
	}
	footer := ui.Rect{X: box.X + 18, Y: box.Y + box.Height - 48, Width: box.Width - 142, Height: 34}
	if picker.feedback != "" {
		view.label(picker.feedback, footer, 10.5, gfx.WeightRegular, palette.danger)
	} else {
		view.label(state.local("↑↓ 预览 · Enter 应用 · Esc 撤销", "↑↓ preview · Enter apply · Esc cancel"), footer, 10.5, gfx.WeightRegular, palette.muted)
	}
	view.buttonVariant(fontPickerApplyID, state.local("应用", "Apply"), icons.Check, ui.Rect{X: box.X + box.Width - 108, Y: footer.Y, Width: 90, Height: 32}, btnPrimary, len(picker.choices) != 0, state.applyFontChoice)
}

func (view settingsView) paintFontSlots(bounds ui.Rect) {
	card := view.group(bounds, view.state.local("独立字体", "Independent Fonts"), 3)
	for slot, label := range []string{view.state.local("界面字体", "Interface font"), view.state.local("正文字体", "Body font"), view.state.local("代码字体", "Code font")} {
		font := session.FontSlot(slot)
		family := view.state.fontFamily(font)
		if family == "" {
			family = defaultFontLabel(view.state.effectiveLocale(), font)
		} else if !session.FontAvailable(view.state.aux.fontFamilies, family) {
			family += view.state.local("（回退）", " (fallback)")
		}
		row := view.row(card, slot, label, settingsLongControl)
		view.buttonVariant(fontSlotButtons.At(slot), family, icons.ChevronDown, row, btnSecondary, true, func() { view.state.openFontPicker(font) })
	}
}

func defaultFontLabel(locale i18n.Locale, slot session.FontSlot) string {
	switch slot {
	case session.FontBody:
		return i18n.Legacy(locale, "跟随正文预设", "Follow body preset")
	case session.FontCode:
		if family := gfx.MonoFamilyName(markdownCodeFace); family != "" {
			return i18n.Legacy(locale, "默认", "Default") + " · " + family
		}
		return i18n.Legacy(locale, "默认代码字体", "Default code font")
	default:
		return i18n.Legacy(locale, "系统默认", "System Default")
	}
}

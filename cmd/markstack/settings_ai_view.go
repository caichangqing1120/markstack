package main

import (
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/aiclient"
	"markstack/internal/icons"
)

// =============================================================================
// Height Calculations (kept strictly synchronized with Paint functions)
// =============================================================================

func (view settingsView) aiSubviewHeaderH() float32 { return view.palette.scaled(42) }

func (view settingsView) aiActionBarH() float32 { return view.palette.scaled(44) }

func (view settingsView) aiNoteH() float32 { return view.palette.scaled(26) }

func (view settingsView) aiModelRowH() float32 { return view.palette.scaled(48) }

func (view settingsView) aiSectionContentHeight() float32 {
	form := view.state.ai.form
	if form != nil && form.subview == aiSubviewProvider {
		return view.aiProviderFormHeight()
	}
	providers := view.state.aiCtrl().aiDisplayProviders()
	var listH float32
	if len(providers) == 0 {
		listH = view.rowH()
	} else {
		listH = float32(len(providers)) * view.subRowH()
	}
	// Providers card: list + footer row
	height := view.credentialStorageHeight() + view.groupGap() + view.headingH() + listH + view.rowH()
	if view.state.ai.aiEnabled() {
		height += view.groupGap() + view.aiModelsCardHeight() + view.groupGap() + view.headingH() + 5*view.rowH()
	}
	return height
}

func (view settingsView) aiModelsCardHeight() float32 {
	form := view.state.ai.form
	// Header subRow + manual model row
	body := 2*view.subRowH() + view.rowH()
	if form != nil && len(form.models) > 0 {
		if len(form.models) > aiModelPageSize {
			body += view.rowH() // search bar
		}
		filtered := form.filteredModels()
		if len(filtered) == 0 {
			body += view.rowH()
		} else {
			isCLI := aiclient.IsCLIProvider(view.state.ai.config.Provider)
			start := form.modelPage * aiModelPageSize
			end := min(start+aiModelPageSize, len(filtered))
			for _, item := range filtered[start:end] {
				if _, sub := aiclient.ModelTitleSubtitle(view.state.local, item, isCLI); sub != "" {
					body += view.aiModelRowH()
				} else {
					body += view.rowH()
				}
			}
			if len(filtered) > aiModelPageSize {
				body += view.rowH() // pager
			}
		}
	}
	return view.headingH() + body
}

func (view settingsView) aiProviderFormHeight() float32 {
	form := view.state.ai.form
	height := view.aiSubviewHeaderH() + view.palette.scaled(22)
	var body float32
	if form.editorMode() == "cli" {
		// provider dropdown + name + CLI path (subRow) + advanced toggle
		body = 3*view.rowH() + view.subRowH()
		if form.showAdvanced {
			body += 2 * view.rowH() // CLI env textarea
		}
		height += view.headingH() + body + view.aiNoteH()
	} else {
		// provider dropdown + name + baseURL + apiKey + advanced toggle
		body = 5 * view.rowH()
		if form.showAdvanced {
			body += 4 * view.rowH() // protocol + auth + 2-row headers
		}
		height += view.headingH() + body
	}
	return height + view.aiActionBarH()
}

func (view settingsView) mcpSectionContentHeight() float32 {
	form := view.state.ai.form
	if form != nil && form.subview == aiSubviewExternalMCP {
		return view.mcpExternalFormHeight()
	}
	// Local MCP card: 5 subRows + masked preview box
	localH := view.headingH() + 5*view.subRowH() + view.palette.scaled(86)
	// External MCP card: items (subRows or 1 empty row) + footer row
	count := len(view.state.ai.config.MCPServers)
	var listH float32
	if count == 0 {
		listH = view.rowH()
	} else {
		listH = float32(count) * view.subRowH()
	}
	extH := view.headingH() + listH + view.rowH()
	return localH + view.groupGap() + extH
}

func (view settingsView) mcpExternalFormHeight() float32 {
	form := view.state.ai.form
	// transport + name + target + args/token + advanced toggle
	body := 5 * view.rowH()
	if form != nil && form.extShowAdvanced {
		body += 2 * view.rowH() // env or headers textarea
	}
	return view.aiSubviewHeaderH() + view.headingH() + body + view.aiActionBarH()
}

// =============================================================================
// Shared UI Helpers (Fields, Dropdowns, Collapsible Rows, Sub-view Header)
// =============================================================================

func (view settingsView) paintInputAt(area ui.Rect, id gfx.ID, label, placeholder string, secure bool, multiline bool) {
	view.paintTextField(area, id, view.state.ai.form.fields[id], label, placeholder, secure, multiline)
}

func (view settingsView) paintTextField(area ui.Rect, id gfx.ID, input *vivaapp.TextInput, label, placeholder string, secure bool, multiline bool) {
	if input == nil {
		return
	}
	focused := view.canvas.Focused() == id
	value := input.Editor.String()
	if secure {
		value = input.Editor.CommittedString()
	}
	inputTheme := view.theme
	inputTheme.Metrics.FontSizeM = view.state.preferences.UISize(12)
	inputTheme.Input = view.palette.borderControl
	if multiline {
		components.PaintTextarea(view.canvas, inputTheme, area, components.TextareaSnapshot{
			ID: id, Label: label, Placeholder: placeholder, Value: value, Focused: focused,
			NativeEditing: focused && value != "",
		})
		return
	}
	components.PaintInput(view.canvas, inputTheme, area, components.InputSnapshot{
		ID: id, Label: label, Placeholder: placeholder, Value: value, Secure: secure,
		Focused: focused, PlatformEditing: focused && value != "", ShowCaret: focused && value == "",
	})
}

func (view settingsView) paintFieldRowAt(card ui.Rect, y, height float32, divider bool, id gfx.ID, label, subtitle, placeholder string, secure bool, multiline bool) {
	controlW := min(float32(310), card.Width*0.58)
	area := view.rowAt(card, y, height, divider, label, subtitle, controlW)
	if multiline {
		area = ui.Rect{X: area.X, Y: y + 6, Width: area.Width, Height: height - 12}
	}
	view.paintInputAt(area, id, label, placeholder, secure, multiline)
}

func (view settingsView) paintSubviewHeader(bounds ui.Rect, title string) float32 {
	state := view.state
	local := state.local
	headerH := view.aiSubviewHeaderH()
	backRect := ui.Rect{X: bounds.X, Y: bounds.Y + (headerH-view.btnH())/2 - 2, Width: 76, Height: view.btnH()}
	view.buttonVariant(aiSubviewBackID, local("返回", "Back"), icons.ArrowLeft, backRect, btnGhost, true, state.aiCtrl().closeAIMCPSubview)
	titleRect := ui.Rect{X: backRect.X + backRect.Width + 8, Y: bounds.Y, Width: max(0, bounds.Width-backRect.Width-8), Height: headerH - 4}
	view.label(title, titleRect, 14, gfx.WeightSemibold, view.palette.ink)
	return bounds.Y + headerH
}

func (view settingsView) paintCollapsibleRow(card ui.Rect, y float32, divider bool, id gfx.ID, label string, expanded bool, toggle func()) {
	row := view.cardRowAt(card, y, view.rowH(), divider)
	icon := icons.ChevronRight
	if expanded {
		icon = icons.ChevronDown
	}
	color := view.palette.inkSecondary
	if view.canvas.Hovered() == id {
		color = view.palette.ink
	}
	const iconSize = float32(14)
	view.canvas.DrawIcon(icon, ui.Rect{X: row.X, Y: row.Y + (row.Height-iconSize)/2, Width: iconSize, Height: iconSize}, color)
	view.label(label, ui.Rect{X: row.X + 20, Y: row.Y, Width: max(0, row.Width-20), Height: row.Height}, 12, gfx.WeightMedium, color)
	view.control(id, label, row, radiusSM, expanded, true, toggle)
}

func (view settingsView) paintDropdown(key string, id gfx.ID, bounds ui.Rect, current string, options []aiSelectOption, apply func(string)) {
	form := view.state.ai.form
	caption := current
	for _, opt := range options {
		if !opt.header && opt.value == current {
			caption = opt.label
			break
		}
	}
	open := form.openSelect == key
	hovered := view.canvas.Hovered() == id
	fill, border := view.palette.elevated, view.palette.borderControl
	if open {
		border = view.palette.accent
	} else if hovered {
		fill = view.palette.elevated.Mix(view.palette.ink, 0.04)
	}
	view.canvas.RoundedBorder(bounds, radiusMD, 1, border, fill)
	const iconSize = float32(13)
	textRect := ui.Rect{X: bounds.X + 10, Y: bounds.Y, Width: max(0, bounds.Width-30), Height: bounds.Height}
	view.label(caption, textRect, 12, gfx.WeightMedium, view.palette.ink)
	view.canvas.DrawIcon(icons.ChevronDown, ui.Rect{
		X: bounds.X + bounds.Width - 20, Y: bounds.Y + (bounds.Height-iconSize)/2,
		Width: iconSize, Height: iconSize,
	}, view.palette.muted)
	if view.canvas.FocusVisible() == id {
		view.canvas.RoundedBorder(bounds, radiusMD, 1.5, view.palette.accent, ui.Color{})
	}
	view.canvas.HitWithOptions(id, bounds, caption, gfx.HitOptions{Role: gfx.RoleButton, Hint: caption, Selected: open})
	if view.canvas.Clicked(id) {
		if open {
			form.openSelect = ""
		} else {
			form.openSelect = key
			form.selectScroll = 0
			open = true
		}
	}
	if open {
		form.selectAnchor = bounds
		form.selectCurrent = current
		form.selectOptions = options
		form.selectApply = apply
	}
}

func (view settingsView) paintAIMCPPopover(viewport ui.Rect) {
	form := view.state.ai.form
	if form == nil || form.openSelect == "" || len(form.selectOptions) == 0 || form.selectAnchor.Width <= 0 {
		return
	}
	canvas := view.canvas
	canvas.PushLayer(layerSettingsPopover)
	defer canvas.PopLayer()

	// Dismiss when clicking outside the dropdown menu
	canvas.HitWithOptions(aiSelectBackdropID, viewport, view.state.local("关闭菜单", "Close menu"), gfx.HitOptions{Role: gfx.RoleButton, Backdrop: true, SkipFocus: true})
	if canvas.Clicked(aiSelectBackdropID) {
		form.openSelect = ""
		return
	}

	itemH := view.palette.scaled(28)
	headerH := view.palette.scaled(24)
	const pad = float32(4)
	var contentH float32
	for _, opt := range form.selectOptions {
		if opt.header {
			contentH += headerH
		} else {
			contentH += itemH
		}
	}
	menuW := max(form.selectAnchor.Width, float32(180))
	maxH := min(float32(360), max(itemH*4, viewport.Height-24))
	menuH := min(contentH+2*pad, maxH)

	x := form.selectAnchor.X
	if x+menuW > viewport.X+viewport.Width-8 {
		x = viewport.X + viewport.Width - 8 - menuW
	}
	x = max(viewport.X+8, x)

	y := form.selectAnchor.Y + form.selectAnchor.Height + 4
	if y+menuH > viewport.Y+viewport.Height-8 {
		above := form.selectAnchor.Y - 4 - menuH
		if above >= viewport.Y+8 {
			y = above
		} else {
			y = max(viewport.Y+8, viewport.Y+viewport.Height-8-menuH)
		}
	}
	menuRect := ui.Rect{X: x, Y: y, Width: menuW, Height: menuH}
	form.selectMenuRect = menuRect
	paintPopoverSurface(canvas, view.palette, menuRect)

	inner := ui.Rect{X: menuRect.X + pad, Y: menuRect.Y + pad, Width: menuRect.Width - 2*pad, Height: menuRect.Height - 2*pad}
	scrollable := contentH > inner.Height+0.5
	var offsetY float32
	var listW float32 = inner.Width
	var area components.ScrollArea
	if scrollable {
		const gutter = float32(5)
		listW = inner.Width - gutter - 4
		scrollTheme := view.theme
		scrollTheme.Border = view.palette.scrollbar
		area = components.BeginScrollArea(canvas, scrollTheme, inner, ui.Size{Width: listW, Height: contentH}).
			Offset(0, form.selectScroll).ScrollbarSize(gutter).ReserveScrollbars().
			VerticalScrollbar(aiSelectScrollbarID, view.state.local("滚动菜单", "Scroll menu"), "")
		geom := area.BeginContent()
		form.selectScroll = geom.OffsetY
		form.selectMaxScroll = geom.MaxOffsetY
		offsetY = geom.OffsetY
	} else {
		form.selectScroll = 0
		form.selectMaxScroll = 0
	}

	curY := inner.Y - offsetY
	optionIndex := 0
	for index, opt := range form.selectOptions {
		if opt.header {
			if curY > inner.Bottom() {
				break
			}
			if curY+headerH >= inner.Y {
				if index > 0 {
					canvas.Fill(ui.Rect{X: inner.X + 8, Y: curY + 2, Width: listW - 16, Height: 1}, view.palette.border)
				}
				headRect := ui.Rect{X: inner.X + 10, Y: curY + 3, Width: listW - 16, Height: headerH - 3}
				view.label(opt.label, headRect, 11, gfx.WeightSemibold, view.palette.muted)
			}
			curY += headerH
			continue
		}
		id := aiSelectOptionIDs.At(optionIndex)
		optionIndex++
		if curY > inner.Bottom() {
			break
		}
		if curY+itemH < inner.Y {
			curY += itemH
			continue
		}
		itemRect := ui.Rect{X: inner.X, Y: curY, Width: listW, Height: itemH}
		selected := opt.value == form.selectCurrent
		color, weight := view.palette.ink, float32(gfx.WeightRegular)
		if selected {
			canvas.Rounded(itemRect, radiusSM, view.palette.selected)
			color, weight = view.palette.accent, gfx.WeightSemibold
		} else if canvas.Hovered() == id {
			canvas.Rounded(itemRect, radiusSM, view.palette.hover)
		}
		if selected {
			canvas.DrawIcon(icons.Check, ui.Rect{X: itemRect.X + 8, Y: itemRect.Y + (itemRect.Height-13)/2, Width: 13, Height: 13}, view.palette.accent)
		}
		view.label(opt.label, itemRect.Inset(gfx.Insets{Left: 26, Right: 8}), 12, weight, color)
		value := opt.value
		view.control(id, opt.label, itemRect, radiusSM, selected, true, func() {
			apply := form.selectApply
			form.openSelect = ""
			if apply != nil {
				apply(value)
			}
		})
		curY += itemH
	}
	if scrollable {
		area.EndContent()
	}
}

func (view settingsView) paintActiveBadge(id gfx.ID, caption string, bounds ui.Rect) {
	view.canvas.Rounded(bounds, radiusMD, view.palette.selected)
	view.center(caption, bounds, 12, gfx.WeightSemibold, view.palette.accent)
	view.canvas.HitWithOptions(id, bounds, caption, gfx.HitOptions{Role: gfx.RoleButton, Hint: caption, Disabled: true, Selected: true})
}

func aiButtonPart(area ui.Rect, index, count int) ui.Rect {
	width := (area.Width - float32(count-1)*8) / float32(count)
	return ui.Rect{X: area.X + float32(index)*(width+8), Y: area.Y, Width: width, Height: area.Height}
}

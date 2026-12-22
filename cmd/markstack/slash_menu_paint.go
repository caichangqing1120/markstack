package main

import (
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/editorcore"
	"markstack/internal/icons"
	"markstack/internal/markdownedit"
)

func slashMenuWheel(state *model, event gfx.ScrollEvent) (gfx.EventResult, bool) {
	if state.slash.documentID == 0 {
		return gfx.EventResult{}, false
	}
	matches := state.slashMatches()
	visRows := state.slash.maxRows
	if visRows <= 0 {
		visRows = 8
	}
	maxStart := max(0, len(matches)-visRows)
	step := int(event.StepY(36) / 18)
	if step == 0 {
		if event.DeltaY > 0 {
			step = 1
		} else if event.DeltaY < 0 {
			step = -1
		}
	}
	next := min(max(0, state.slash.scroll+step), maxStart)
	changed := next != state.slash.scroll
	state.slash.scroll = next
	return gfx.EventResult{Handled: true, Repaint: changed}, true
}
func (state *model) paintSlashMenu(canvas *gfx.Canvas, palette colors, bounds ui.Rect) {
	if state.slash.documentID == 0 {
		return
	}
	matches := state.slashMatches()
	if state.slash.documentID == 0 || state.rich.rect.Width <= 0 {
		state.slash = slashMenu{}
		return
	}
	menu := &state.slash
	effectiveQuery := strings.TrimSpace(menu.query)
	if menu.typed {
		if _, parsedQ, found := editorcore.SlashQuery(state.rich.input.CommittedString()); found {
			effectiveQuery = strings.TrimSpace(parsedQ)
		}
	}
	showSections := effectiveQuery == "" && len(matches) > 0

	const pad = float32(8)
	const rowH = float32(36)
	const sectionH = float32(22)
	const maxVisibleRows = 8
	const stepperH = float32(42)

	tableSelected := len(matches) > 0 && isTableSlashCommand(matches[menu.selected])
	sidePreview := bounds.Width >= 580
	previewH := float32(170)
	if tableSelected {
		previewH = 194
	}
	previewH = min(previewH, max(float32(112), bounds.Height*0.48))
	previewReserve := float32(0)
	if !sidePreview && len(matches) > 0 {
		previewReserve = previewH + 8
	}
	extraStepperH := float32(0)
	if tableSelected {
		extraStepperH = stepperH
	}
	secBudget := float32(0)
	if showSections {
		secBudget = 3 * sectionH
	}
	maxRows := min(maxVisibleRows, max(1, int((bounds.Height-2*pad-secBudget-extraStepperH-previewReserve-12)/rowH)))
	menu.maxRows = maxRows

	maxStart := max(0, len(matches)-maxRows)
	windowStart := min(max(0, menu.scroll), maxStart)
	if menu.scroll == 0 && menu.selected >= maxRows {
		windowStart = min(max(0, menu.selected-maxRows/2), maxStart)
	}
	menu.scroll = windowStart
	windowEnd := min(len(matches), windowStart+maxRows)

	visibleCount := max(1, windowEnd-windowStart)
	sectionHeaders := 0
	if showSections {
		for slot := range windowEnd - windowStart {
			row := windowStart + slot
			if slot == 0 || slashSectionOfCommand(matches[row]) != slashSectionOfCommand(matches[row-1]) {
				sectionHeaders++
			}
		}
	}

	width := min(float32(296), bounds.Width-12)
	height := 2*pad + float32(visibleCount)*rowH + float32(sectionHeaders)*sectionH + extraStepperH
	previewW := width
	totalW, totalH := width, height
	if len(matches) > 0 {
		if sidePreview {
			previewW = min(float32(264), bounds.Width-width-20)
			totalW += previewW + 8
			totalH = max(height, previewH)
		} else {
			totalH += previewH + 8
		}
	}
	anchorTop, anchorBottom := state.rich.rect.Y, state.rich.rect.Y+state.rich.rect.Height
	if caret, ok := state.rich.CaretBounds(); ok && contains(bounds, gfx.Point{X: caret.X, Y: caret.Y}) {
		anchorTop, anchorBottom = caret.Y, caret.Y+caret.Height
	}
	y := anchorBottom + 6
	if y+totalH > bounds.Y+bounds.Height {
		y = max(bounds.Y+4, anchorTop-totalH-6)
	}
	y = max(bounds.Y+4, min(y, bounds.Y+bounds.Height-totalH-4))
	box := ui.Rect{X: max(bounds.X+4, min(state.rich.rect.X, bounds.X+bounds.Width-totalW-8)), Y: y, Width: width, Height: height}
	menu.rect = box
	menu.previewRect = ui.Rect{}
	canvas.PushLayer(layerInlinePopover)
	defer canvas.PopLayer()
	paintPopoverSurface(canvas, palette, box)

	if len(matches) == 0 {
		canvas.Label(
			state.local("无匹配块类型", "No matching blocks"),
			ui.Rect{X: box.X + pad + 6, Y: box.Y + pad, Width: width - 2*(pad+6), Height: rowH},
			gfx.TextStyle{Size: palette.textSize(12.5), Color: palette.muted},
		)
		return
	}
	previewBox := ui.Rect{X: box.X, Y: box.Y + box.Height + 8, Width: previewW, Height: previewH}
	if sidePreview {
		previewBox.X, previewBox.Y = box.X+box.Width+8, box.Y
	}
	menu.previewRect = previewBox
	paintSlashPreview(state, canvas, palette, previewBox, matches[menu.selected])

	curY := box.Y + pad
	for slot, command := range matches[windowStart:windowEnd] {
		row := windowStart + slot
		if showSections && (slot == 0 || slashSectionOfCommand(command) != slashSectionOfCommand(matches[row-1])) {
			secTitle := slashSectionTitle(state, slashSectionOfCommand(command))
			secRect := ui.Rect{X: box.X + pad + 6, Y: curY + 2, Width: width - 2*(pad+6), Height: sectionH - 2}
			canvas.Label(secTitle, secRect, gfx.TextStyle{Size: palette.textSize(11), Weight: gfx.WeightMedium, Color: palette.muted})
			curY += sectionH
		}

		label, syntax := state.local("AI 助手", "AI assistant"), "/ai"
		if command != slashCommandAI {
			cmd := slashCommands[command]
			label, syntax = state.local(cmd.label, cmd.en), cmd.syntax
		}
		icon := slashIconForCommand(command)
		idIdx := command
		if command == slashCommandAI {
			idIdx = len(slashCommands)
		}
		id := slashItems.At(idIdx)
		rect := ui.Rect{X: box.X + pad, Y: curY, Width: width - 2*pad, Height: rowH - 2}
		curY += rowH

		selected := row == menu.selected
		hovered := canvas.Hovered() == id
		ink := palette.ink
		iconColor := palette.inkSecondary
		tileFill := palette.well
		if selected {
			canvas.Rounded(rect, radiusMD, palette.selected)
			tileFill = palette.selected
			ink, iconColor = palette.ink, palette.accent
		} else if hovered {
			canvas.Rounded(rect, radiusMD, palette.hover)
			tileFill = palette.well.Mix(palette.ink, 0.05)
			iconColor = palette.ink
		}

		const tileSize = float32(26)
		const iconSize = float32(14.5)
		tile := ui.Rect{X: rect.X + 5, Y: rect.Y + (rect.Height-tileSize)/2, Width: tileSize, Height: tileSize}
		canvas.Rounded(tile, 6, tileFill)
		if selected {
			canvas.RoundedBorder(tile, 6, 1, palette.accent.WithAlpha(0.24), ui.Color{})
		}
		canvas.DrawIcon(icon, ui.Rect{X: tile.X + (tileSize-iconSize)/2, Y: tile.Y + (tileSize-iconSize)/2, Width: iconSize, Height: iconSize}, iconColor)

		badgeLabel := syntax
		if badgeLabel != "" && !strings.HasPrefix(badgeLabel, "/") && !strings.HasPrefix(badgeLabel, "[") && !strings.HasPrefix(badgeLabel, "!") && !strings.HasPrefix(badgeLabel, "`") && !strings.HasPrefix(badgeLabel, "$") && !strings.HasPrefix(badgeLabel, "|") && !strings.HasPrefix(badgeLabel, "#") && !strings.HasPrefix(badgeLabel, "-") && !strings.HasPrefix(badgeLabel, ">") && !strings.HasPrefix(badgeLabel, "1") {
			badgeLabel = "/" + badgeLabel
		}
		badgeW := paintKbdRight(canvas, badgeLabel, rect.X+rect.Width-6, rect.Y+rect.Height/2, true, selected, palette)
		labelX := tile.X + tileSize + 9
		labelW := max(0, rect.X+rect.Width-10-badgeW-labelX)
		canvas.Label(
			ellipsizeWeight(canvas, label, labelW, palette.textSize(13), gfx.WeightRegular),
			ui.Rect{X: labelX, Y: rect.Y, Width: labelW, Height: rect.Height},
			gfx.TextStyle{Size: palette.textSize(13), Weight: gfx.WeightRegular, Color: ink},
		)
		canvas.HitWithOptions(id, rect, label, gfx.HitOptions{Role: gfx.RoleButton, Selected: selected, SkipFocus: true})
		if canvas.Clicked(id) {
			chosen := command
			canvas.AfterPaint(func() { state.insertSlashCommand(chosen) })
		}
	}

	if tableSelected {
		divY := box.Y + height - stepperH
		canvas.Fill(ui.Rect{X: box.X + pad + 4, Y: divY + 2, Width: width - 2*(pad+4), Height: 1}, palette.border)
		line := divY + 9
		slotGap := float32(8)
		slotW := (width - 2*pad - slotGap) / 2
		for axis, field := range []*int{&menu.rows, &menu.columns} {
			left := box.X + pad + float32(axis)*(slotW+slotGap)
			track := ui.Rect{X: left, Y: line, Width: slotW, Height: 26}
			canvas.Rounded(track, radiusSM, palette.well.WithAlpha(0.65))
			label, limit := state.local(" 行", " Rows"), 20
			if axis == 1 {
				label, limit = state.local(" 列", " Cols"), 12
			}
			canvas.LabelCenter(
				strconv.Itoa(*field)+label,
				ui.Rect{X: left + 24, Y: line, Width: max(0, slotW-48), Height: 26},
				gfx.TextStyle{Size: palette.textSize(11.5), Weight: gfx.WeightMedium, Color: palette.ink},
			)
			iconButton(canvas, slashSize.At(2*axis), icons.Minus, "", state.local("减少", "Decrease ")+strings.TrimSpace(label), ui.Rect{X: left + 1, Y: line + 1, Width: 24, Height: 24}, false, *field <= 1, palette, func() {
				*field = max(1, *field-1)
				state.focusRequest = richInputID
			})
			iconButton(canvas, slashSize.At(2*axis+1), icons.Plus, "", state.local("增加", "Increase ")+strings.TrimSpace(label), ui.Rect{X: left + slotW - 25, Y: line + 1, Width: 24, Height: 24}, false, *field >= limit, palette, func() {
				*field = min(limit, *field+1)
				state.focusRequest = richInputID
			})
		}
	}
}
func slashRawPrefix(source string, rich *renderedEditor, start int, committed, beforeText string) (string, bool) {
	if rich.virtual || (rich.block.Start >= 0 && rich.block.End <= len(source) && source[rich.block.Start:rich.block.End] == rich.block.Visible) {
		return beforeText, true
	}
	if rich.block.Visible != committed || start < 0 || rich.block.End < start || rich.block.End > len(source) {
		return "", false
	}
	locator := markdownedit.NewLocator([]byte(source))
	bi := locator.BlockAt(rich.block.Start)
	if bi < 0 || bi >= len(locator.Blocks) || locator.Blocks[bi].Visible != committed {
		return "", false
	}
	slashStart := locator.VisibleToSource(bi, len(beforeText))
	slashEnd := locator.VisibleToSourceUpstream(bi, len(committed))
	if slashStart < start || slashEnd < slashStart || slashEnd > rich.block.End {
		return "", false
	}
	return source[start:slashStart] + source[slashEnd:rich.block.End], true
}
func nextFootnoteNumber(source string) int {
	maxNum := 0
	for i := 0; i+3 < len(source); i++ {
		if source[i] != '[' || source[i+1] != '^' {
			continue
		}
		j := i + 2
		if j >= len(source) || source[j] < '1' || source[j] > '9' {
			continue
		}
		for j < len(source) && source[j] >= '0' && source[j] <= '9' {
			j++
		}
		if j < len(source) && source[j] == ']' {
			if n, err := strconv.Atoi(source[i+2 : j]); err == nil && n > maxNum {
				maxNum = n
			}
			i = j
		}
	}
	return maxNum + 1
}

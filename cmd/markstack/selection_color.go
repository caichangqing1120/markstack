package main

import (
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/editoradapter"
	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/editing"
	"markstack/internal/icons"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"markstack/internal/markdownsyntax"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

var (
	selectionColorButtons  = controlTree.Sub(page, controlTree.Name("selection-color"))
	selectionColorSwatches = controlTree.Sub(page, controlTree.Name("selection-color-swatches"))
	selectionColorInputID  = controlTree.ID(page, "selection-color-input")
	selectionColorApplyID  = controlTree.ID(page, "selection-color-apply")
	selectionColorResetID  = controlTree.ID(page, "selection-color-reset")
	selectionColorClearID  = controlTree.ID(page, "selection-color-clear")
)

type selectionColorPopup struct {
	open        bool
	documentID  int
	source      string
	selection   editing.Selection
	property    command.ColorProperty
	returnFocus gfx.ID
	editor      *text.Editor
	input       vivaapp.TextInput
	bounds      gfx.Rect
}

var selectionColorPalette = [...]struct{ zh, en, value string }{
	{"黑色", "Black", "#171717"}, {"灰色", "Gray", "#737373"},
	{"红色", "Red", "#dc2626"}, {"橙色", "Orange", "#ea580c"},
	{"黄色", "Yellow", "#fef08a"}, {"绿色", "Green", "#16a34a"},
	{"青色", "Teal", "#0d9488"}, {"蓝色", "Blue", "#2563eb"},
	{"紫色", "Purple", "#9333ea"}, {"粉色", "Pink", "#db2777"},
}

func selectionColorSourceSelection(state *model) (editing.Selection, gfx.ID, bool) {
	current := state.session.Current()
	if current == nil || current.ReadOnly() || current.Kind != workspace.MarkdownKind || !state.pendingFormatCompositionFocus().IsZero() {
		return editing.Selection{}, gfx.ID{}, false
	}
	if state.mode == renderedMode && state.rich.revealState.live != nil {
		// A live span draft edits raw inline source; color formatting does not
		// apply and must not trigger a full inline scan while painting.
		return editing.Selection{}, gfx.ID{}, false
	}
	var sel editing.Selection
	focus := sourceID
	if state.mode == renderedMode {
		var ok bool
		sel, ok = state.renderedInlineSelection(false)
		if !ok {
			return sel, focus, false
		}
		focus = richInputID
		if state.selection.active {
			focus = renderedSelectionID
		}
	} else if state.mode == editMode || state.mode == splitMode {
		native := directedCodeSelection(editoradapter.Native(current.Editor))
		sel = editing.TextSelection(current.Editor.ByteOffset(native.Start), current.Editor.ByteOffset(native.End))
	} else {
		return sel, focus, false
	}
	if sel.Anchor == sel.Head || sel.Validate(current.Text()) != nil {
		return sel, focus, false
	}
	a, b := sel.Range()
	blocks := state.preview.sourceBlocks
	if state.preview.source != current.Text() || len(blocks) == 0 {
		blocks = markdownedit.Parse([]byte(current.Text()))
	}
	covered := false
	for _, block := range blocks {
		if block.End <= a || block.Start >= b {
			continue
		}
		if block.IsCard() || block.HasRawInlineHTML || block.Kind != markdownedit.Paragraph && block.Kind != markdownedit.Heading && block.Kind != markdownedit.Quote && block.Kind != markdownedit.ListItem {
			return sel, focus, false
		}
		covered = true
	}
	for _, in := range state.preview.parseInlines(current.Text()) {
		if in.Span.Start < b && in.Span.End > a && (in.Kind == "code" || in.Kind == "math" || in.Kind == "image") {
			return sel, focus, false
		}
	}
	return sel, focus, covered
}

func openForegroundColor(state *model) { openSelectionColor(state, command.ForegroundColor) }
func openBackgroundColor(state *model) { openSelectionColor(state, command.BackgroundColor) }

func openSelectionColor(state *model, property command.ColorProperty) {
	if hasBlockingOverlay(state) || state.find.open || state.chrome.linkOpen || state.slash.documentID != 0 || state.refuseComposingFormat() {
		return
	}
	sel, focus, ok := selectionColorSourceSelection(state)
	if !ok {
		return
	}
	current := state.session.Current()
	if probe := command.SetInlineColor([]byte(current.Text()), sel, property, "#2563eb", current.Newline()); probe.Err != nil {
		state.message = command.ErrorText(state.effectiveLocale(), probe.Err)
		return
	}
	state.ai.selectionMenu = false
	state.chrome.selectionColor = selectionColorPopup{open: true, documentID: current.ID, source: current.Text(), selection: sel,
		property: property, returnFocus: focus, editor: text.NewEditor("#2563eb")}
	state.chrome.selectionColor.editor.SetSelection(text.Range{End: 7})
	state.focusRequest = selectionColorInputID
	state.invalidator.Invalidate()
}

func closeSelectionColor(state *model) gfx.ID {
	focus := state.chrome.selectionColor.returnFocus
	state.chrome.selectionColor = selectionColorPopup{}
	state.focusRequest = focus
	state.invalidator.Invalidate()
	return focus
}

func (popup *selectionColorPopup) textInput() *vivaapp.TextInput {
	if !popup.open || popup.editor == nil {
		return nil
	}
	popup.input.Editor = popup.editor
	return &popup.input
}

func selectionColorComposing(popup *selectionColorPopup) bool {
	if popup.editor == nil {
		return false
	}
	_, composing := popup.editor.Composition()
	return composing
}

func onSelectionColorKey(state *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
	popup := &state.chrome.selectionColor
	if !popup.open {
		return gfx.EventResult{}, false
	}
	if event.Release || selectionColorComposing(popup) {
		return gfx.EventResult{}, true
	}
	if event.Key == gfx.KeyEscape {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: closeSelectionColor(state)}, true
	}
	if event.Key == gfx.KeyEnter && event.Target == selectionColorInputID {
		applySelectionColor(state, strings.TrimSpace(popup.editor.CommittedString()), false)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}, true
	}
	if event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace {
		if event.Target == selectionColorApplyID || event.Target == selectionColorResetID || event.Target == selectionColorClearID {
			return gfx.EventResult{}, true
		}
	}
	if event.Target != selectionColorInputID && event.Key != gfx.KeyTab {
		return gfx.EventResult{Handled: true}, true
	}
	return gfx.EventResult{}, true
}

func onSelectionColorPointer(state *model, event gfx.PointerEvent) (gfx.EventResult, bool) {
	popup := &state.chrome.selectionColor
	if !popup.open || modalBlockingFileContext(state) {
		return gfx.EventResult{}, false
	}
	if selectionColorComposing(popup) && event.Target != selectionColorInputID {
		return gfx.EventResult{Handled: true, Focus: selectionColorInputID}, true
	}
	if event.Kind == gfx.PointerDown && !contains(popup.bounds, gfx.Point{X: event.X, Y: event.Y}) {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: closeSelectionColor(state)}, true
	}
	return gfx.EventResult{}, true
}

func applySelectionColor(state *model, value string, clearBoth bool) {
	popup := state.chrome.selectionColor
	current := state.session.Current()
	if !popup.open || current == nil || current.ID != popup.documentID || current.Text() != popup.source || selectionColorComposing(&popup) || !state.pendingFormatCompositionFocus().IsZero() {
		return
	}
	var result command.Result
	if clearBoth {
		result = command.ClearInlineColors([]byte(popup.source), popup.selection, current.Newline())
	} else {
		result = command.SetInlineColor([]byte(popup.source), popup.selection, popup.property, value, current.Newline())
	}
	if result.Err != nil {
		state.message = command.ErrorText(state.effectiveLocale(), result.Err)
		state.focusRequest = selectionColorInputID
		return
	}
	closeSelectionColor(state)
	commitInlineSelectionResult(state, popup.selection, popup.returnFocus, result)
}

func clearSelectionColors(state *model) {
	if state.refuseComposingFormat() {
		return
	}
	sel, focus, ok := selectionColorSourceSelection(state)
	if !ok {
		return
	}
	current := state.session.Current()
	commitInlineSelectionResult(state, sel, focus, command.ClearInlineColors([]byte(current.Text()), sel, current.Newline()))
}

func commitInlineSelectionResult(state *model, sel editing.Selection, focus gfx.ID, result command.Result) {
	if focus != sourceID {
		state.commitRenderedInline(sel, result, false)
		return
	}
	current := state.session.Current()
	if result.Err != nil {
		state.message = command.ErrorText(state.effectiveLocale(), result.Err)
		return
	}
	if len(result.Patches) > 0 {
		next := command.Apply([]byte(current.Text()), result.Patches)
		if !current.FitsSavedSize(len(next)) {
			state.message = state.local("内容超过文档大小限制，原文未改", "Content exceeds the document size limit; the source is unchanged")
			return
		}
		patches := make([]session.Patch, len(result.Patches))
		for i, patch := range result.Patches {
			patches[i] = session.Patch{Start: patch.Start, End: patch.End, Text: patch.Text}
		}
		if err := current.ApplyPatches(patches, runeSelection([]byte(current.Text()), sel), runeSelection(next, result.Sel)); err != nil {
			state.message = err.Error()
			return
		}
	}
	state.message, state.focusRequest = "", sourceID
	state.invalidator.Invalidate()
}

func paintSelectionColor(state *model, canvas *gfx.Canvas, palette colors) bool {
	popup := &state.chrome.selectionColor
	if !popup.open {
		return false
	}
	current := state.session.Current()
	if current == nil || current.ID != popup.documentID || current.Text() != popup.source || state.settingsOpen || state.session.Pending() != nil || state.mode == readMode {
		closeSelectionColor(state)
		return false
	}
	clip := state.previewRect
	if popup.returnFocus == sourceID {
		clip = state.sourceRect
	}
	resetCaption, clearCaption := state.local("重置此颜色", "Reset color"), state.local("清除全部颜色", "Clear colors")
	actionWidth := max(canvas.TextWidthWeight(resetCaption, palette.textSize(12), gfx.WeightMedium), canvas.TextWidthWeight(clearCaption, palette.textSize(12), gfx.WeightMedium)) + 46
	width, height := min(max(float32(280), actionWidth*2+30), clip.Width-16), float32(196)
	stackActions := (width-30)/2 < actionWidth
	if stackActions {
		height += 34
	}
	if width < max(230, actionWidth+24) || clip.Height < height+12 {
		closeSelectionColor(state)
		return false
	}
	anchor := floatingLinkAnchorBounds(state, clip)
	x := max(clip.X+8, min(anchor.X, clip.X+clip.Width-width-8))
	y := max(clip.Y+6, min(anchor.Y, clip.Y+clip.Height-height-6))
	box := ui.Rect{X: x, Y: y, Width: width, Height: height}
	popup.bounds = box
	canvas.PushLayer(layerInlinePopover)
	defer canvas.PopLayer()
	paintPopoverSurface(canvas, palette, box)
	title := state.local("文字颜色", "Text color")
	if popup.property == command.BackgroundColor {
		title = state.local("背景颜色", "Background color")
	}
	proposalLabel(canvas, palette, ui.Rect{X: x + 12, Y: y + 8, Width: width - 24, Height: 24}, title, palette.ink, 13)
	for i, swatch := range selectionColorPalette {
		bounds := ui.Rect{X: x + 12 + float32(i%5)*(width-24)/5, Y: y + 40 + float32(i/5)*32, Width: (width - 40) / 5, Height: 26}
		color := parseHexUIColor(swatch.value, palette.ink)
		canvas.RoundedBorder(bounds, radiusSM, 1, palette.borderControl, color)
		id := selectionColorSwatches.At(i)
		canvas.HitWithOptions(id, bounds, state.local(swatch.zh, swatch.en), gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
		if canvas.Clicked(id) {
			value := swatch.value
			canvas.AfterPaint(func() { applySelectionColor(state, value, false) })
		}
	}
	field := ui.Rect{X: x + 12, Y: y + 110, Width: width - 68, Height: 28}
	theme, _ := state.look()
	theme.Metrics.FontSizeM = palette.textSize(12)
	focused := canvas.Focused() == selectionColorInputID
	components.PaintInput(canvas, theme, field, components.InputSnapshot{ID: selectionColorInputID, Label: state.local("自定义十六进制颜色", "Custom hex color"), Value: popup.editor.String(), Placeholder: "#RRGGBB", Focused: focused, PlatformEditing: focused})
	_, validColor := markdownsyntax.NormalizeSafeCSSColor(strings.TrimSpace(popup.editor.CommittedString()))
	paintStyledButton(canvas, selectionColorApplyID, "", state.local("应用颜色", "Apply color"), icons.Check, ui.Rect{X: x + width - 48, Y: y + 110, Width: 36, Height: 28}, btnPrimary, false, !validColor || selectionColorComposing(popup), palette, func() {
		applySelectionColor(state, strings.TrimSpace(state.chrome.selectionColor.editor.CommittedString()), false)
	})
	resetBounds := ui.Rect{X: x + 12, Y: y + 151, Width: (width - 30) / 2, Height: 28}
	clearBounds := ui.Rect{X: x + 18 + (width-30)/2, Y: y + 151, Width: (width - 30) / 2, Height: 28}
	if stackActions {
		resetBounds.Width = width - 24
		clearBounds = ui.Rect{X: x + 12, Y: y + 185, Width: width - 24, Height: 28}
	}
	paintStyledButton(canvas, selectionColorResetID, resetCaption, "", icons.Undo2, resetBounds, btnGhost, false, false, palette, func() { applySelectionColor(state, "", false) })
	paintStyledButton(canvas, selectionColorClearID, clearCaption, "", icons.Eraser, clearBounds, btnGhost, false, false, palette, func() { applySelectionColor(state, "", true) })
	return true
}

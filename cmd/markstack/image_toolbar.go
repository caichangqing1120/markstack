package main

import (
	"errors"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/icons"
	"markstack/internal/markdownmedia"
	"markstack/internal/session"
)

var imageToolbarButtons = controlTree.Sub(page, controlTree.Name("image-toolbar"))

type previewImageAction struct {
	id          gfx.ID
	index, part int
	bounds      ui.Rect
}

type imageToolbarState struct {
	document  *session.Document
	source    string
	image     markdownPreviewImage
	trigger   gfx.ID
	dismissed gfx.ID
	bounds    ui.Rect
}

func setImageToolbarAttrs(state *model, attrs markdownmedia.ImageAttrs) {
	toolbar := &state.media.toolbar
	current := state.session.Current()
	if current == nil || state.refuseComposingFormat() || !state.flushCardDraft() || toolbar.document != current || toolbar.source != current.Text() || current.ReadOnly() || state.mode == readMode {
		return
	}
	patch, err := toolbar.image.ref.SetAttributes(current.Text(), attrs)
	if err == nil {
		err = changeImageSource(state, current, toolbar.image.ref, []markdownmedia.Patch{patch}, toolbar.image.ref.Destination, nil)
	}
	if err != nil {
		showFeedback(state, feedbackError, err.Error(), err.Error())
	}
}

func deleteToolbarImage(state *model) {
	toolbar := &state.media.toolbar
	current := state.session.Current()
	if current == nil || state.refuseComposingFormat() || !state.flushCardDraft() || toolbar.document != current || toolbar.source != current.Text() || current.ReadOnly() || state.mode == readMode {
		return
	}
	ref := toolbar.image.ref
	if err := validateImageReference(current, ref); err != nil {
		showFeedback(state, feedbackError, err.Error(), err.Error())
		return
	}
	if ref.Start < 0 || ref.End > len(current.Text()) || ref.Start >= ref.End {
		return
	}
	if err := current.EditRange(ref.Start, ref.End, "", session.RangeEditSelection{}); err != nil {
		showFeedback(state, feedbackError, err.Error(), err.Error())
		return
	}
	state.media.toolbar = imageToolbarState{}
	state.deactivateRenderedView(current)
	state.invalidator.Invalidate()
}

func onImageToolbarPointer(state *model, event gfx.PointerEvent) bool {
	current := state.session.Current()
	if current == nil || state.mode != renderedMode && state.mode != readMode {
		changed := state.media.toolbar.document != nil
		state.media.toolbar = imageToolbarState{}
		return changed
	}
	if hasBlockingOverlay(state) {
		return false
	}
	if event.Kind == gfx.PointerMove {
		for _, action := range state.preview.imageActions {
			if !contains(action.bounds, ui.Point{X: event.X, Y: event.Y}) {
				continue
			}
			image, ok := state.media.previewActionImage(action)
			if ok && state.media.toolbar.trigger != action.id {
				state.media.toolbar = imageToolbarState{document: current, source: current.Text(), image: image, trigger: action.id}
				return true
			}
		}
	}
	if event.Kind == gfx.PointerDown && state.media.toolbar.document != nil {
		if _, toolbar := event.Target.In(imageToolbarButtons); toolbar || event.Target == state.media.toolbar.trigger {
			return false
		}
		state.media.toolbar = imageToolbarState{}
		return true
	}
	return false
}

func onImageToolbarKey(state *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
	if state.media.toolbar.document == nil || event.Release || event.Key != gfx.KeyEscape || !state.pendingCompositionFocus().IsZero() {
		return gfx.EventResult{}, false
	}
	trigger := state.media.toolbar.trigger
	state.media.toolbar = imageToolbarState{dismissed: trigger}
	return gfx.EventResult{Handled: true, Repaint: true, Focus: trigger}, true
}

func paintDocumentImageToolbar(state *model, canvas *gfx.Canvas, palette colors, current *session.Document, viewport ui.Rect) {
	toolbar := &state.media.toolbar
	if state.mode == splitMode || hasBlockingOverlay(state) || !state.pendingCompositionFocus().IsZero() {
		return
	}
	if toolbar.document != nil && (toolbar.document != current || toolbar.source != current.Text()) {
		*toolbar = imageToolbarState{}
	}
	var anchor ui.Rect
	for _, action := range state.preview.imageActions {
		image, ok := state.media.previewActionImage(action)
		if !ok {
			continue
		}
		if canvas.Focused() == action.id && toolbar.dismissed != action.id {
			*toolbar = imageToolbarState{document: current, source: current.Text(), image: image, trigger: action.id}
		}
		if toolbar.trigger == action.id {
			anchor = action.bounds
		}
	}
	if toolbar.document == nil || anchor.Height <= 0 {
		return
	}
	editable := state.mode == renderedMode && !current.ReadOnly() && state.media.markdownSource == current.Text()
	width, height := float32(68), float32(38)
	stacked := editable && viewport.Width < 354
	if editable {
		width = 342
		if stacked {
			width, height = 224, 70
		}
	}
	if viewport.Width < width+12 || viewport.Height < height+12 {
		return
	}
	top := anchor.Y - height - 6
	availableBottom := viewport.Bottom()
	if loc := state.sourceLocation; loc != nil && loc.rect.Width > 0 {
		availableBottom = min(availableBottom, loc.rect.Y)
	}
	if top < viewport.Y+6 && anchor.Bottom()+height+12 <= availableBottom {
		top = anchor.Bottom() + 6
	}
	box := ui.Rect{
		X: min(max(viewport.X+6, anchor.X+(anchor.Width-width)/2), viewport.Right()-width-6),
		Y: max(viewport.Y+6, min(top, availableBottom-height-6)), Width: width, Height: height,
	}
	toolbar.bounds = box
	canvas.PushLayer(layerDropdownMenu)
	defer canvas.PopLayer()
	paintPopoverSurface(canvas, palette, box)
	x, y := box.X+5, box.Y+5
	attrs := toolbar.image.ref.Attributes(current.Text())
	if editable {
		for index, option := range []struct {
			value, zh, en string
			icon          gfx.Icon
		}{{"left", "图片左对齐", "Align image left", icons.ImageAlignLeft}, {"center", "图片居中", "Center image", icons.ImageAlignCenter}, {"right", "图片右对齐", "Align image right", icons.ImageAlignRight}} {
			active := attrs.Align == option.value || attrs.Align == "" && index == 0
			iconButton(canvas, imageToolbarButtons.At(index), option.icon, "", state.local(option.zh, option.en), ui.Rect{X: x, Y: y, Width: 28, Height: 28}, active, false, palette, func() {
				next := attrs
				next.Align = option.value
				setImageToolbarAttrs(state, next)
			})
			x += 29
		}
		x += 4
		for index, option := range []struct {
			pixels        int
			label, zh, en string
		}{{280, state.local("小", "S"), "图片宽度 280 像素", "Image width 280 pixels"}, {480, state.local("中", "M"), "图片宽度 480 像素", "Image width 480 pixels"}, {0, state.local("自动", "Auto"), "图片自适应宽度", "Automatic image width"}} {
			active := attrs.WidthPx == option.pixels && (option.pixels > 0 || attrs.WidthPercent == 0)
			controlWidth := float32(34)
			if option.pixels == 0 {
				controlWidth = 46
			}
			paintStyledButton(canvas, imageToolbarButtons.At(index+3), option.label, state.local(option.zh, option.en), gfx.Icon{}, ui.Rect{X: x, Y: y, Width: controlWidth, Height: 28}, btnGhost, active, false, palette, func() {
				next := attrs
				next.WidthPx, next.WidthPercent = option.pixels, 0
				next.LegacyWidth = false
				setImageToolbarAttrs(state, next)
			})
			x += controlWidth + 1
		}
		x += 4
		if stacked {
			x, y = box.X+(width-116)/2, y+32
		} else {
			canvas.Fill(ui.Rect{X: x - 3, Y: y + 5, Width: 1, Height: 18}, palette.border)
		}
	}
	iconButton(canvas, imageToolbarButtons.At(6), icons.Maximize2, "", state.local("查看原图", "View original image"), ui.Rect{X: x, Y: y, Width: 28, Height: 28}, false, false, palette, func() { state.openImageInspectorBitmap(current, toolbar.image) })
	x += 29
	iconButton(canvas, imageToolbarButtons.At(7), icons.Copy, "", state.local("复制图片地址", "Copy image address"), ui.Rect{X: x, Y: y, Width: 28, Height: 28}, false, false, palette, func() {
		if err := vivaapp.SetClipboardText(toolbar.image.ref.Destination); err != nil {
			showFeedback(state, feedbackError, err.Error(), err.Error())
			return
		}
		showFeedback(state, feedbackSuccess, "已复制图片地址", "Image address copied")
	})
	x += 29
	if editable {
		iconButton(canvas, imageToolbarButtons.At(9), icons.FolderOpen, "", state.local("管理这张图片", "Manage this image"), ui.Rect{X: x, Y: y, Width: 28, Height: 28}, false, false, palette, func() {
			ref := toolbar.image.ref
			if !state.prepareDocumentNavigation() || current.Text() != toolbar.source {
				return
			}
			openDocumentAssets(state)
			if assets := state.media.manager.documentAssets; assets != nil {
				for i, candidate := range assets.refs {
					if candidate.Start == ref.Start && candidate.End == ref.End && candidate.Destination == ref.Destination {
						assets.index = i
						assets.inspect(state)
						break
					}
				}
			}
		})
		x += 29
		iconButton(canvas, imageToolbarButtons.At(8), icons.Trash2, "", state.local("删除图片引用，保留文件", "Remove image reference; keep the file"), ui.Rect{X: x, Y: y, Width: 28, Height: 28}, false, false, palette, func() { deleteToolbarImage(state) })
	}
}

func (cache *mediaCacheState) previewActionImage(action previewImageAction) (markdownPreviewImage, bool) {
	image, ok := cache.markdownBlocks[action.index]
	if action.part >= 0 {
		parts := cache.markdownInlineBlocks[action.index]
		ok = action.part < len(parts)
		if ok {
			image = parts[action.part].markdownPreviewImage
		}
	}
	return image, ok && image.ref.Destination != "" && image.bitmap.Width > 0
}

func validateImageReference(current *session.Document, target markdownmedia.ImageReference) error {
	for _, ref := range markdownmedia.ImageReferences([]byte(current.Text())) {
		if ref.Start == target.Start && ref.End == target.End && ref.Destination == target.Destination {
			return nil
		}
	}
	return errors.New("image reference changed")
}

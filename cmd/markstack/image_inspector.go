package main

import (
	"path"
	"strconv"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"

	"markstack/internal/icons"
	"markstack/internal/markdownmedia"
	"markstack/internal/session"
	"markstack/internal/viewportmotion"
	"markstack/internal/workspace"
)

var (
	imageWidths         = controlTree.Sub(page, controlTree.Name("image-widths"))
	imageRenameID       = controlTree.ID(page, "image-rename")
	imageCopyPathID     = controlTree.ID(page, "image-copy-path")
	imageNameID         = controlTree.ID(page, "image-name")
	imageRenameApplyID  = controlTree.ID(page, "image-rename-apply")
	imageRenameCancelID = controlTree.ID(page, "image-rename-cancel")
)

var imageWidthPresets = [...]int{100, 75, 50}
var imageWidthLabels = [...]string{"100%", "75%", "50%"}

type imageInspectorState struct {
	open        bool
	documentID  int
	path        string
	source      string
	alt         string
	bitmap      gfx.Bitmap
	zoom        float32
	fitZoom     float32
	deviceScale float32
	offset      ui.Point
	bounds      ui.Rect
	geometry    components.ImageViewGeometry
	dragging    bool
	lastPoint   ui.Point
	ref         markdownmedia.ImageReference
	rename      *text.Editor
	nameInput   vivaapp.TextInput
	errorText   string
}

func (state *model) openImageInspectorBitmap(document *session.Document, image markdownPreviewImage) {
	if image.bitmap.Width <= 0 || image.bitmap.Height <= 0 || document == nil {
		return
	}
	state.syncDocumentView()
	state.chrome.fileMenuOpen = false
	state.persistence.recentOpen = false
	state.media.imageInspector = imageInspectorState{
		open: true, documentID: document.ID, path: document.Path, source: document.Text(),
		alt: image.alt, bitmap: image.bitmap, ref: image.ref,
	}
	state.invalidator.Invalidate()
}

func (inspector *imageInspectorState) close() {
	*inspector = imageInspectorState{}
}

func (inspector *imageInspectorState) changeZoom(direction int) {
	if direction > 0 {
		if inspector.zoom == 0 {
			inspector.zoom = max(1, inspector.geometry.Scale*inspector.deviceScale*1.25)
		} else {
			inspector.zoom *= 1.5
		}
		inspector.zoom = min(inspector.zoom, max(16, inspector.fitZoom*4))
	} else if inspector.zoom > 0 {
		inspector.zoom /= 1.5
		if inspector.zoom <= inspector.fitZoom*1.05 {
			inspector.zoom = 0
		}
	}
	inspector.offset = ui.Point{}
}

func (state *model) onImageInspectorKey(event gfx.KeyEvent) gfx.EventResult {
	inspector := &state.media.imageInspector
	if event.Target == imageNameID && state.media.imageInspector.rename != nil {
		switch event.Key {
		case gfx.KeyEnter:
			state.applyInspectorRename()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
		case gfx.KeyEscape:
			state.focusRequest = inspector.cancelRename()
			state.invalidator.Invalidate()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: imageRenameID}
		default:
			return gfx.EventResult{}
		}
	}
	switch event.Key {
	case gfx.KeyTab:
		if event.Modifiers&^gfx.ModifierShift == 0 {
			return gfx.EventResult{}
		}
	case gfx.KeyEnter, gfx.KeySpace:
		if event.Modifiers == 0 {
			return gfx.EventResult{}
		}
	case gfx.KeyEscape:
		inspector.close()
		state.invalidator.Invalidate()
	case gfx.KeyLeft:
		inspector.pan(40, 0)
		state.invalidator.Invalidate()
	case gfx.KeyRight:
		inspector.pan(-40, 0)
		state.invalidator.Invalidate()
	case gfx.KeyUp:
		inspector.pan(0, 40)
		state.invalidator.Invalidate()
	case gfx.KeyDown:
		inspector.pan(0, -40)
		state.invalidator.Invalidate()
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (inspector *imageInspectorState) startRename() gfx.ID {
	name := path.Base(inspector.ref.Destination)
	inspector.rename = text.NewEditor(name)
	inspector.rename.SetSelection(text.Range{End: inspector.rename.RuneCount() - len([]rune(path.Ext(name)))})
	inspector.errorText = ""
	return imageNameID
}

func (state *model) applyInspectorRename() {
	inspector := &state.media.imageInspector
	if inspector.rename == nil {
		return
	}
	if _, composing := inspector.rename.Composition(); composing {
		state.focusRequest = imageNameID
		return
	}
	if err := state.renameMarkdownImage(inspector.rename.String()); err != nil {
		inspector.errorText = err.Error()
		state.focusRequest = imageNameID
		state.invalidator.Invalidate()
		return
	}
	state.focusRequest = inspector.cancelRename()
	state.invalidator.Invalidate()
}

func (inspector *imageInspectorState) cancelRename() gfx.ID {
	inspector.rename = nil
	inspector.errorText = ""
	return imageRenameID
}

func (state *model) copyInspectorImagePath() {
	dest := state.media.imageInspector.ref.Destination
	if dest == "" {
		return
	}
	if err := vivaapp.SetClipboardText(dest); err != nil {
		state.media.imageInspector.errorText = err.Error()
		return
	}
	msg := state.local("已复制图片路径", "Copied image path")
	state.message = msg
	state.showToast(msg, msg)
}

func (state *model) paintImageEditing(canvas *gfx.Canvas, theme ui.Theme, palette colors, size ui.Size) {
	inspector := &state.media.imageInspector
	const left, top = float32(20), float32(topBarHeight + 48)
	current := state.session.Current()
	if current == nil || current.ReadOnly() {
		paintStyledButton(canvas, imageCopyPathID, state.local("复制路径", "Copy Path"), "", icons.Copy, ui.Rect{X: left, Y: top, Width: 96, Height: 28}, btnSecondary, false, false, palette, state.copyInspectorImagePath)
		return
	}
	attrs := inspector.ref.Attributes(current.Text())
	currentWidth := strconv.Itoa(attrs.WidthPercent)
	if attrs.WidthPx == 0 && attrs.WidthPercent == 0 {
		currentWidth = "100"
	}
	opts := make([]settingOption, len(imageWidthPresets))
	for i, percent := range imageWidthPresets {
		opts[i] = settingOption{id: imageWidths.At(i), value: strconv.Itoa(percent), caption: imageWidthLabels[i], label: state.local("设置显示宽度 ", "Set display width ") + imageWidthLabels[i]}
	}
	paintSegmentedControl(canvas, ui.Rect{X: left, Y: top, Width: 156, Height: 28}, currentWidth, opts, true, palette, func(val string) {
		for _, percent := range imageWidthPresets {
			if strconv.Itoa(percent) == val {
				inspector.errorText = ""
				if err := state.setMarkdownImageWidth(percent); err != nil {
					inspector.errorText = err.Error()
				}
				inspector.offset = ui.Point{}
				break
			}
		}
	})
	name := path.Base(inspector.ref.Destination)
	nextX := left + 166
	if inspector.ref.Destination != "" && inspector.rename == nil {
		paintStyledButton(canvas, imageCopyPathID, state.local("复制路径", "Copy Path"), "", icons.Copy, ui.Rect{X: nextX, Y: top, Width: 96, Height: 28}, btnSecondary, false, false, palette, state.copyInspectorImagePath)
		nextX += 104
	}
	if _, err := workspace.ImageAssetName(inspector.ref.Destination, "image"); err != nil {
		return
	}
	if inspector.rename == nil {
		paintStyledButton(canvas, imageRenameID, state.local("重命名", "Rename"), "", icons.Pencil, ui.Rect{X: nextX, Y: top, Width: 82, Height: 28}, btnSecondary, false, false, palette, func() { state.focusRequest = inspector.startRename(); state.invalidator.Invalidate() })
		return
	}
	field := ui.Rect{X: left, Y: top + 34, Width: min(float32(276), max(60, size.Width-112)), Height: 28}
	inputTheme := theme
	inputTheme.Metrics.FontSizeM = palette.textSize(12)
	components.PaintInput(canvas, inputTheme, field, components.InputSnapshot{ID: imageNameID, Label: state.local("图片文件名", "Image filename"), Value: inspector.rename.String(), Placeholder: name, Focused: canvas.Focused() == imageNameID, PlatformEditing: canvas.Focused() == imageNameID})
	iconButton(canvas, imageRenameApplyID, icons.Check, "", state.local("确认重命名", "Confirm rename"), ui.Rect{X: field.X + field.Width + 6, Y: field.Y + 1, Width: 26, Height: 26}, false, false, palette, state.applyInspectorRename)
	iconButton(canvas, imageRenameCancelID, icons.X, "", state.local("取消重命名", "Cancel rename"), ui.Rect{X: field.X + field.Width + 36, Y: field.Y + 1, Width: 26, Height: 26}, false, false, palette, func() { state.focusRequest = inspector.cancelRename(); state.invalidator.Invalidate() })
}

func (inspector *imageInspectorState) onPointer(event gfx.PointerEvent) gfx.EventResult {
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonPrimary && event.Target == imageCanvasID {
		inspector.dragging = true
		inspector.lastPoint = ui.Point{X: event.X, Y: event.Y}
		return gfx.EventResult{Handled: true}
	}
	if !inspector.dragging {
		return gfx.EventResult{}
	}
	if event.Kind == gfx.PointerUp {
		inspector.dragging = false
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if event.Kind != gfx.PointerMove {
		return gfx.EventResult{}
	}
	inspector.pan(event.X-inspector.lastPoint.X, event.Y-inspector.lastPoint.Y)
	inspector.lastPoint = ui.Point{X: event.X, Y: event.Y}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (inspector *imageInspectorState) onScroll(event gfx.ScrollEvent) gfx.EventResult {
	bounds, image := inspector.bounds, inspector.geometry.Image
	if event.DeltaY == 0 || !contains(bounds, ui.Point{X: event.X, Y: event.Y}) {
		return gfx.EventResult{Handled: true}
	}
	scale := inspector.geometry.Scale * inspector.deviceScale
	if event.DeltaY < 0 {
		inspector.changeZoom(1)
	} else {
		inspector.changeZoom(-1)
	}
	if scale > 0 && inspector.zoom > 0 {
		ratio := inspector.zoom / scale
		inspector.offset.X = viewportmotion.ZoomOffset(event.X-bounds.X, bounds.Width, image.X-bounds.X, image.Width, ratio)
		inspector.offset.Y = viewportmotion.ZoomOffset(event.Y-bounds.Y, bounds.Height, image.Y-bounds.Y, image.Height, ratio)
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (inspector *imageInspectorState) pan(deltaX, deltaY float32) {
	maximumX := max(0, (inspector.geometry.Image.Width-inspector.bounds.Width)/2)
	maximumY := max(0, (inspector.geometry.Image.Height-inspector.bounds.Height)/2)
	inspector.offset.X = min(max(inspector.offset.X+deltaX, -maximumX), maximumX)
	inspector.offset.Y = min(max(inspector.offset.Y+deltaY, -maximumY), maximumY)
}

func (state *model) paintImageInspector(canvas *gfx.Canvas, theme ui.Theme, palette colors, size ui.Size) {
	inspector := &state.media.imageInspector
	if !inspector.open {
		return
	}
	current := state.session.Current()
	if current == nil || current.ID != inspector.documentID || current.Path != inspector.path || current.Text() != inspector.source {
		inspector.close()
		state.invalidator.Invalidate()
		return
	}
	viewport := ui.Rect{X: 0, Y: topBarHeight, Width: size.Width, Height: size.Height - topBarHeight}
	hudHeight := float32(44)
	if inspector.ref.Destination != "" {
		hudHeight = 82
		if inspector.rename != nil {
			hudHeight += 36
		}
		if inspector.errorText != "" {
			hudHeight += 24
		}
	}
	top := float32(topBarHeight) + hudHeight + 12
	inspector.bounds = ui.Rect{X: 20, Y: top, Width: max(40, size.Width-40), Height: max(40, size.Height-top-20)}
	if inspector.zoom == 0 && inspector.ref.Destination != "" {
		scale := markdownImageScale(inspector.ref.Title)
		inspector.bounds.X += inspector.bounds.Width * (1 - scale) / 2
		inspector.bounds.Y += inspector.bounds.Height * (1 - scale) / 2
		inspector.bounds.Width *= scale
		inspector.bounds.Height *= scale
	}
	canvas.PushLayer(layerModal)
	canvas.PushFocusScope(imageScope)
	canvas.Fill(viewport, palette.sidebar)
	canvas.Fill(ui.Rect{X: 0, Y: topBarHeight, Width: size.Width, Height: hudHeight}, palette.elevated)
	canvas.Fill(ui.Rect{X: 0, Y: topBarHeight + hudHeight - 1, Width: size.Width, Height: 1}, palette.border)
	canvas.HitWithOptions(imageBackdropID, ui.Rect{Width: size.Width, Height: size.Height}, state.local("关闭图片查看", "Close image viewer"), gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
	if canvas.Clicked(imageBackdropID) {
		inspector.close()
		state.invalidator.Invalidate()
	}
	inspector.deviceScale = canvas.PixelScale()
	inspector.geometry = components.PaintImageView(canvas, theme, inspector.bounds, components.ImageViewOptions{
		Bitmap: inspector.bitmap, Zoom: inspector.zoom, Pan: inspector.offset,
	})
	if inspector.zoom == 0 {
		inspector.fitZoom = inspector.geometry.Scale * inspector.deviceScale
	}
	canvas.HitWithOptions(imageCanvasID, inspector.bounds, state.local("拖动图片", "Drag image"), gfx.HitOptions{Role: gfx.RoleButton, Hint: state.local("拖动以平移图片", "Drag to pan the image"), SkipFocus: true})
	left := size.Width - 182
	rowY := float32(topBarHeight + 8)
	title := inspector.alt
	if title == "" {
		title = path.Base(inspector.ref.Destination)
	}
	canvas.Label(ellipsizeWeight(canvas, title, max(80, left-40), palette.textSize(13), gfx.WeightSemibold), ui.Rect{X: 20, Y: rowY, Width: max(80, left-40), Height: 28}, gfx.TextStyle{Size: palette.textSize(13), Weight: gfx.WeightSemibold, Color: palette.ink})
	findCommand(canvas, imageZoomOutID, "−", state.local("缩小图片", "Zoom image out"), ui.Rect{X: left, Y: rowY, Width: 28, Height: 28}, false, inspector.zoom > 0, palette, func() { inspector.changeZoom(-1); state.invalidator.Invalidate() })
	findCommand(canvas, imageFitID, state.local("适应", "Fit"), state.local("适应窗口", "Fit to window"), ui.Rect{X: left + 32, Y: rowY, Width: 50, Height: 28}, false, inspector.zoom > 0, palette, func() {
		inspector.zoom = 0
		inspector.offset = ui.Point{}
	})
	labeledButton(canvas, imageZoomInID, "+", state.local("放大图片", "Zoom image in"), ui.Rect{X: left + 86, Y: rowY, Width: 28, Height: 28}, false, palette, func() { inspector.changeZoom(1); state.invalidator.Invalidate() })
	iconButton(canvas, imageCloseID, icons.X, "", state.local("关闭图片", "Close image"), ui.Rect{X: left + 128, Y: rowY, Width: 28, Height: 28}, false, false, palette, func() { inspector.close(); state.invalidator.Invalidate() })
	if inspector.ref.Destination != "" {
		state.paintImageEditing(canvas, theme, palette, size)
		if inspector.errorText != "" {
			width := max(40, size.Width-40)
			canvas.Label(ellipsize(canvas, inspector.errorText, width, palette.textSize(12)), ui.Rect{X: 20, Y: top - 34, Width: width, Height: 22}, gfx.TextStyle{Size: palette.textSize(12), Weight: gfx.WeightMedium, Color: palette.danger})
		}
	}
	if inspector.open && inspector.zoom == 0 && (canvas.Focused() == imageZoomOutID || canvas.Focused() == imageFitID) {
		canvas.RequestFocus(imageZoomInID)
	}
	canvas.SetInitialFocus(imageCloseID)
	canvas.SetEscapeTarget(imageCloseID)
	canvas.TrapFocus(imageScope)
	canvas.PopFocusScope()
	canvas.PopLayer()
}

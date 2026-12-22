package main

import (
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/markdownmedia"
)

const (
	maxMediaThumbCache     = 96
	maxMediaThumbBytes     = 32 << 20
	maxMediaThumbDim       = 384
	maxMediaPreviewReadLen = 16 << 20
)

var mediaThumbClock atomic.Uint64

type mediaThumbEntry struct {
	loaded   bool
	ok       bool
	bitmap   gfx.Bitmap
	width    int
	height   int
	lastUsed uint64
	byteCost int
}

func (state *mediaCacheState) mediaThumb(root, relative string) mediaThumbEntry {
	panel := &state.manager
	if root == "" || relative == "" {
		return mediaThumbEntry{loaded: true}
	}
	if panel.thumbs == nil {
		panel.thumbs = make(map[string]mediaThumbEntry)
	}
	if cached, ok := panel.thumbs[relative]; ok {
		cached.lastUsed = mediaThumbClock.Add(1)
		panel.thumbs[relative] = cached
		return cached
	}
	entry := loadMediaThumbEntry(root, relative)
	entry.lastUsed = mediaThumbClock.Add(1)
	entry.byteCost = len(entry.bitmap.Pix)
	evictMediaThumbLRU(panel.thumbs, entry.byteCost)
	panel.thumbs[relative] = entry
	return entry
}

func evictMediaThumbLRU(thumbs map[string]mediaThumbEntry, incomingBytes int) {
	totalBytes := incomingBytes
	for _, e := range thumbs {
		totalBytes += e.byteCost
	}
	for len(thumbs) > 0 && (len(thumbs) >= maxMediaThumbCache || totalBytes > maxMediaThumbBytes) {
		var oldestKey string
		var oldestTick uint64
		first := true
		for k, e := range thumbs {
			if first || e.lastUsed < oldestTick {
				first = false
				oldestKey = k
				oldestTick = e.lastUsed
			}
		}
		if first {
			break
		}
		totalBytes -= thumbs[oldestKey].byteCost
		delete(thumbs, oldestKey)
	}
}

func downsampleMediaThumb(src gfx.Bitmap, maxDim int) gfx.Bitmap {
	if src.Width <= maxDim && src.Height <= maxDim || src.Width <= 0 || src.Height <= 0 || len(src.Pix) < src.Height*src.Stride {
		return src
	}
	var dstW, dstH int
	if src.Width >= src.Height {
		dstW = maxDim
		dstH = max(1, src.Height*maxDim/src.Width)
	} else {
		dstH = maxDim
		dstW = max(1, src.Width*maxDim/src.Height)
	}
	dst := make([]byte, dstW*dstH*4)
	for y := range dstH {
		sy := y * src.Height / dstH
		rowOff := sy * src.Stride
		for x := range dstW {
			sx := x * src.Width / dstW
			so := rowOff + sx*4
			do := (y*dstW + x) * 4
			copy(dst[do:do+4], src.Pix[so:so+4])
		}
	}
	id := src.ID ^ (uint64(dstW)<<32 | uint64(dstH)<<16 | 0x5448)
	if id == 0 {
		id = 1
	}
	return gfx.Bitmap{Pix: dst, Width: dstW, Height: dstH, Stride: dstW * 4, ID: id}
}

func loadMediaThumbEntry(root, relative string) mediaThumbEntry {
	entry := mediaThumbEntry{loaded: true}
	clean := filepath.Clean(filepath.FromSlash(relative))
	if !filepath.IsLocal(clean) {
		return entry
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return entry
	}
	defer dir.Close()
	f, err := dir.Open(clean)
	if err != nil {
		return entry
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxMediaPreviewReadLen+1))
	if err != nil || len(data) == 0 || len(data) > maxMediaPreviewReadLen {
		return entry
	}
	bitmap, err := decodeRichImage(data)
	if err != nil || bitmap.Width <= 0 || bitmap.Height <= 0 {
		return entry
	}
	entry.ok = true
	entry.width = bitmap.Width
	entry.height = bitmap.Height
	entry.bitmap = downsampleMediaThumb(bitmap, maxMediaThumbDim)
	entry.byteCost = len(entry.bitmap.Pix)
	return entry
}

func fitRectContain(box ui.Rect, imgW, imgH int) ui.Rect {
	if box.Width <= 0 || box.Height <= 0 || imgW <= 0 || imgH <= 0 {
		return ui.Rect{}
	}
	scale := min(box.Width/float32(imgW), box.Height/float32(imgH))
	if scale <= 0 {
		return ui.Rect{}
	}
	w := max(1, float32(imgW)*scale)
	h := max(1, float32(imgH)*scale)
	return ui.Rect{
		X:      box.X + (box.Width-w)/2,
		Y:      box.Y + (box.Height-h)/2,
		Width:  w,
		Height: h,
	}
}

func paintMediaThumbBox(canvas *gfx.Canvas, entry mediaThumbEntry, relative string, box ui.Rect, palette colors) {
	canvas.RoundedBorder(box, radiusSM, 1, palette.border, palette.bar)
	if entry.ok && entry.bitmap.Width > 0 && entry.bitmap.Height > 0 {
		inner := box.Inset(gfx.All(2))
		dst := fitRectContain(inner, entry.width, entry.height)
		canvas.Clip(inner)
		canvas.DrawBitmap(entry.bitmap, dst)
		canvas.Unclip()
		return
	}
	ext := strings.ToLower(path.Ext(relative))
	if ext == ".svg" {
		canvas.LabelCenter("SVG", box, gfx.TextStyle{Size: 9.5, Weight: gfx.WeightSemibold, Color: palette.accent, Mono: true})
		return
	}
	iconSize := min(float32(16), min(box.Width, box.Height)*0.55)
	canvas.DrawIcon(icons.Image, ui.Rect{
		X:      box.X + (box.Width-iconSize)/2,
		Y:      box.Y + (box.Height-iconSize)/2,
		Width:  iconSize,
		Height: iconSize,
	}, palette.muted)
}

func (state *mediaCacheState) activeMediaPreview(rows []markdownmedia.AuditedImage) *markdownmedia.AuditedImage {
	panel := &state.manager
	if len(rows) == 0 {
		return nil
	}
	if panel.previewRel != "" {
		for i := range rows {
			if rows[i].Relative == panel.previewRel {
				return &rows[i]
			}
		}
	}
	// Prefer first selected orphan when available so users inspect what they checked.
	if panel.orphans && len(panel.selected) > 0 {
		for i := range rows {
			if panel.selected[rows[i].Relative] {
				return &rows[i]
			}
		}
	}
	return &rows[0]
}

func (state *model) paintMediaPreviewPane(canvas *gfx.Canvas, palette colors, bounds ui.Rect, image *markdownmedia.AuditedImage) {
	if bounds.Width < 160 || bounds.Height < 140 {
		return
	}
	if image == nil {
		canvas.LabelCenter(state.local("选择图片以预览详情", "Select an image to preview"), bounds, gfx.TextStyle{Size: state.preferences.UISize(12), Color: palette.muted})
		return
	}
	entry := state.media.mediaThumb(state.media.manager.root, image.Relative)
	stageH := min(float32(196), max(112, bounds.Height*0.52))
	stage := ui.Rect{X: bounds.X, Y: bounds.Y, Width: bounds.Width, Height: stageH}
	canvas.RoundedBorder(stage, radiusMD, 1, palette.border, palette.bar)
	if entry.ok && entry.bitmap.Width > 0 && entry.bitmap.Height > 0 {
		inner := stage.Inset(gfx.All(10))
		dst := fitRectContain(inner, entry.width, entry.height)
		canvas.Clip(inner)
		canvas.DrawBitmap(entry.bitmap, dst)
		canvas.Unclip()
	} else {
		ext := strings.ToUpper(strings.TrimPrefix(path.Ext(image.Relative), "."))
		placeholder := state.local("矢量图或无法解码", "Vector or preview unavailable")
		if ext == "SVG" {
			placeholder = state.local("SVG 矢量图形", "SVG vector asset")
		}
		canvas.DrawIcon(icons.Image, ui.Rect{
			X:      stage.X + (stage.Width-26)/2,
			Y:      stage.Y + stage.Height/2 - 22,
			Width:  26,
			Height: 26,
		}, palette.muted)
		canvas.LabelCenter(placeholder, ui.Rect{X: stage.X + 10, Y: stage.Y + stage.Height/2 + 10, Width: stage.Width - 20, Height: 20}, gfx.TextStyle{Size: state.preferences.UISize(11.5), Color: palette.muted})
	}

	y := stage.Y + stage.Height + 12
	name := path.Base(image.Relative)
	canvas.Label(ellipsizeWeight(canvas, name, bounds.Width, state.preferences.UISize(13), gfx.WeightSemibold), ui.Rect{X: bounds.X, Y: y, Width: bounds.Width, Height: 20}, gfx.TextStyle{Size: state.preferences.UISize(13), Weight: gfx.WeightSemibold, Color: palette.ink})
	y += 20
	canvas.Label(ellipsize(canvas, image.Relative, bounds.Width, state.preferences.UISize(11)), ui.Rect{X: bounds.X, Y: y, Width: bounds.Width, Height: 16}, gfx.TextStyle{Size: state.preferences.UISize(11), Color: palette.muted, Mono: true})
	y += 22

	dimText := state.local("尺寸未知", "Dimensions n/a")
	if entry.ok {
		dimText = fmt.Sprintf("%d × %d px", entry.width, entry.height)
	} else if strings.EqualFold(path.Ext(image.Relative), ".svg") {
		dimText = state.local("矢量格式", "Vector")
	}
	metaLine := fmt.Sprintf("%s  ·  %s", formatByteSize(image.Bytes), dimText)
	canvas.Label(ellipsize(canvas, metaLine, bounds.Width, state.preferences.UISize(11.5)), ui.Rect{X: bounds.X, Y: y, Width: bounds.Width, Height: 18}, gfx.TextStyle{Size: state.preferences.UISize(11.5), Weight: gfx.WeightMedium, Color: palette.inkSecondary})
	y += 24

	if len(image.Documents) == 0 {
		badgeRect := ui.Rect{X: bounds.X, Y: y, Width: bounds.Width, Height: 28}
		canvas.RoundedBorder(badgeRect, radiusSM, 1, palette.warning.WithAlpha(0.35), palette.elevated.Mix(palette.warning, 0.10))
		canvas.Label(ellipsize(canvas, state.local("未引用 · 可安全移入系统回收站", "Unreferenced · Safe to move to Trash"), badgeRect.Width-16, state.preferences.UISize(11)), ui.Rect{X: badgeRect.X + 8, Y: badgeRect.Y, Width: badgeRect.Width - 16, Height: badgeRect.Height}, gfx.TextStyle{Size: state.preferences.UISize(11), Weight: gfx.WeightMedium, Color: palette.warning})
		return
	}

	canvas.Label(fmt.Sprintf(state.local("引用文档（%d 篇）", "Referenced by (%d)"), len(image.Documents)), ui.Rect{X: bounds.X, Y: y, Width: bounds.Width, Height: 18}, gfx.TextStyle{Size: state.preferences.UISize(11), Weight: gfx.WeightMedium, Color: palette.muted})
	y += 20
	maxY := bounds.Y + bounds.Height
	for i, doc := range image.Documents {
		if y+18 > maxY {
			more := fmt.Sprintf(state.local("… 以及另外 %d 篇", "… and %d more"), len(image.Documents)-i)
			canvas.Label(more, ui.Rect{X: bounds.X, Y: y, Width: bounds.Width, Height: 16}, gfx.TextStyle{Size: state.preferences.UISize(11), Color: palette.muted})
			break
		}
		state.paintMediaReferenceRow(canvas, palette, i, doc, ui.Rect{X: bounds.X, Y: y, Width: bounds.Width, Height: 18}, state.preferences.UISize(11.5))
		if !state.media.manager.open {
			return
		}
		y += 18
	}
}

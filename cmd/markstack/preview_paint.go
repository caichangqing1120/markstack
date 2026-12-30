package main

import (
	"fmt"
	"sort"

	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
)

func centerTechnicalRows(runs []technicalRun, width float32) {
	for start := 0; start < len(runs); {
		end, left, right := start, runs[start].bounds.X, runs[start].bounds.X+runs[start].bounds.Width
		for end < len(runs) && runs[end].rowTop == runs[start].rowTop {
			left = min(left, runs[end].bounds.X)
			right = max(right, runs[end].bounds.X+runs[end].bounds.Width)
			end++
		}
		shift := max(0, (width-left-right)/2)
		for index := start; index < end; index++ {
			runs[index].bounds.X += shift
		}
		start = end
	}
}

func (view *previewView) firstVisible(top float32) int {
	return sort.Search(len(view.blocks), func(index int) bool {
		block := &view.blocks[index]
		return block.top+block.height >= top
	})
}

func (view *previewView) proseGap(y float32) (int, bool) {
	i := view.firstVisible(y)
	if i < 1 || i >= len(view.blocks) {
		return 0, false
	}
	for _, b := range view.blocks[i-1 : i+1] {
		if b.folded || b.lazyPending || b.previewBlockContent == nil || b.height <= 0 || b.imageWidth > 0 || len(b.inline) > 0 || b.card.label != "" || (b.kind != markdown.Paragraph && b.kind != markdown.Heading && b.kind != markdown.Item) {
			return 0, false
		}
	}
	a, b := &view.blocks[i-1], &view.blocks[i]
	from, to := a.top+a.height, b.top
	if y < from || y >= to {
		return 0, false
	}
	if y-from < to-y {
		return i - 1, true
	}
	return i, true
}

func (view *previewView) Paint(canvas *gfx.Canvas, paint components.MarkdownPaint) {
	view.paint(canvas, paint, -1, -1, base.TextRange{}, nil, -1, -1)
}

func paintCodeCard(canvas *gfx.Canvas, bounds ui.Rect, appearance markdownAppearance, active bool) {
	const codeRadius = float32(10)
	if active {
		ring := ui.Rect{X: bounds.X - 1.5, Y: bounds.Y - 1.5, Width: bounds.Width + 3, Height: bounds.Height + 3}
		canvas.Elevate(ring, codeRadius+1.5, gfx.ShadowXS)
		canvas.Rounded(ring, codeRadius+1.5, appearance.palette.accent.WithAlpha(0.55))
	}
	canvas.RoundedBorder(bounds, codeRadius, 1, appearance.codeBorder, appearance.codeFill)
	if active {
		divider := appearance.codeBorder
		if divider == appearance.codeFill {
			divider = appearance.palette.border
		}
		canvas.Fill(ui.Rect{X: bounds.X + 1, Y: bounds.Y + codeHeaderHeight - 1, Width: max(0, bounds.Width-2), Height: 1}, divider.WithAlpha(0.55))
	}
}

func paintTaskCheckboxBadge(canvas *gfx.Canvas, box ui.Rect, checked, hovered bool, palette colors) {
	const radius = float32(4.5)
	if checked {
		fill := palette.accent
		if hovered {
			fill = palette.accent.Mix(ui.RGB(255, 255, 255), 0.12)
		}
		canvas.Rounded(box, radius, fill)
		canvas.DrawIcon(icons.Check, box.Inset(gfx.All(2.5)), ui.RGB(255, 255, 255))
		return
	}
	borderCol := palette.borderControl
	boxFill := palette.elevated
	if hovered {
		borderCol = palette.accent.WithAlpha(0.65)
		boxFill = palette.elevated.Mix(palette.accent, 0.06)
	}
	canvas.RoundedBorder(box, radius, 1.35, borderCol, boxFill)
}

func (view *previewView) taskStatusAt(index int) (isTask, checked bool) {
	for _, tm := range view.taskMarkers {
		if tm.index == index {
			return true, tm.checked
		}
		if tm.index > index {
			break
		}
	}
	return false, false
}

func (view *previewView) PaintExcept(canvas *gfx.Canvas, paint components.MarkdownPaint, excluded int) {
	view.paint(canvas, paint, excluded, -1, base.TextRange{}, nil, -1, -1)
}

func (view *previewView) PaintSelected(canvas *gfx.Canvas, paint components.MarkdownPaint, index int, selection base.TextRange) {
	view.paint(canvas, paint, -1, index, selection, nil, -1, -1)
}

func (view *previewView) PaintMarked(canvas *gfx.Canvas, paint components.MarkdownPaint, index int, marked base.TextRange, color ui.Color) {
	if index < 0 || index >= len(view.blocks) || color.Alpha <= 0 {
		return
	}
	view.ensureBlockLaidOut(canvas, index)
	block := &view.blocks[index]
	if block.folded || block.lazyPending {
		return
	}
	paint.X += block.inset + block.centerX
	paint.Y += block.top
	paint.Look = components.MarkdownLook{Selection: color}
	paint.Links = 0
	paint.Selection = marked
	view.reuse.markedCanvas.Reset()
	view.reuse.markedMeasure.Canvas = canvas
	view.reuse.markedCanvas.SetTextEngine(&view.reuse.markedMeasure)
	block.view.Paint(&view.reuse.markedCanvas, paint)
	for _, rectangle := range view.reuse.markedCanvas.Rectangles() {
		if rectangle.Color == color {
			rectangle.Bounds.Y += rectangle.Bounds.Height - 2
			rectangle.Bounds.Height = 1
			canvas.Fill(rectangle.Bounds, color)
		}
	}
}

func technicalVisibleLen(runs []technicalRun) int {
	maxEnd := 0
	for _, run := range runs {
		if end := run.start + run.visibleLength(); end > maxEnd {
			maxEnd = end
		}
	}
	return maxEnd
}

func (view *previewView) PaintFindMatch(canvas *gfx.Canvas, match renderedMatch, x, y float32, color ui.Color) {
	if match.block < 0 || match.block >= len(view.blocks) || match.start < 0 || match.start >= match.end {
		return
	}
	view.ensureBlockLaidOut(canvas, match.block)
	block := &view.blocks[match.block]
	if block.kind != markdown.Table {
		visibleLen := block.view.TextLen()
		if len(block.technical) > 0 {
			visibleLen = max(visibleLen, technicalVisibleLen(block.technical))
		} else if block.plainText != "" {
			visibleLen = max(visibleLen, len(block.plainText))
		}
		if match.end > visibleLen {
			return
		}
	}
	if block.kind != markdown.Table && len(block.technical) == 0 && block.plainText != "" {
		available := max(1, block.width-block.plainInset)
		rows := canvas.WrapRowsStyle(nil, block.plainText, block.plainStyle, available)
		rowHeight := block.lineHeight
		if rowHeight <= 0 {
			rowHeight = block.plainStyle.Size * 1.4
		}
		hlHeight := min(rowHeight, block.plainStyle.Size*1.4)
		for rowIndex, row := range rows {
			if match.end <= row.Start || match.start >= row.End {
				continue
			}
			from := max(match.start, row.Start) - row.Start
			to := min(match.end, row.End) - row.Start
			for _, span := range canvas.TextSelectionStyle(nil, block.plainText[row.Start:row.End], block.plainStyle, from, to) {
				canvas.Fill(ui.Rect{
					X:      x + block.plainInset + block.centerX + span.X,
					Y:      y + block.top + float32(rowIndex)*rowHeight,
					Width:  span.Width,
					Height: hlHeight,
				}, color)
			}
		}
		return
	}
	view.reuse.markedCanvas.Reset()
	view.reuse.markedMeasure.Canvas = canvas
	view.reuse.markedCanvas.SetTextEngine(&view.reuse.markedMeasure)
	paint := components.MarkdownPaint{
		X: x + block.inset + block.centerX, Y: y + block.top,
		Look:      components.MarkdownLook{Selection: color},
		Selection: base.TextRange{Anchor: match.start, Focus: match.end},
	}
	if block.kind == markdown.Table {
		block.table.paintFindMatch(&view.reuse.markedCanvas, paint, match, view.appearance)
	} else if len(block.technical) > 0 {
		if block.view.TextLen() > 0 {
			block.view.Paint(&view.reuse.markedCanvas, paint)
			view.reuse.markedCanvas.Reset()
			view.reuse.markedCanvas.SetTextEngine(&view.reuse.markedMeasure)
		}
		paint.X = x + block.centerX
		paintTechnicalInline(&view.reuse.markedCanvas, block.technical, paint, view.appearance, 0, true)
	} else {
		block.view.Paint(&view.reuse.markedCanvas, paint)
	}
	for _, rectangle := range view.reuse.markedCanvas.Rectangles() {
		if rectangle.Color == color {
			canvas.Fill(rectangle.Bounds, color)
		}
	}
}

func (view *previewView) PaintSelectionRange(canvas *gfx.Canvas, paint components.MarkdownPaint, selection *renderedSelection) {
	view.paint(canvas, paint, -1, -1, base.TextRange{}, selection, -1, -1)
}

func (view *previewView) PaintExceptTableCell(canvas *gfx.Canvas, paint components.MarkdownPaint, blockIndex, cellIndex int) {
	view.paint(canvas, paint, -1, -1, base.TextRange{}, nil, blockIndex, cellIndex)
}

func (view *previewView) paint(canvas *gfx.Canvas, paint components.MarkdownPaint, excluded, selected int, selection base.TextRange, selectionRange *renderedSelection, tableIndex, cellIndex int) {
	view.clickedImage = -1
	view.clickedInlineValid = false
	view.imageActions = view.imageActions[:0]
	appearance := view.appearance
	canvas.Clip(paint.Clip)
	defer canvas.Unclip()
	for index := view.firstVisible(paint.Clip.Y - paint.Y); index < len(view.blocks); index++ {
		block := &view.blocks[index]
		top := paint.Y + block.top
		if top > paint.Clip.Y+paint.Clip.Height {
			break
		}
		if top+block.height < paint.Clip.Y {
			continue
		}
		if block.lazyPending || block.folded {
			continue
		}
		if block.rule > 0 {
			canvas.Fill(ui.Rect{X: paint.X, Y: paint.Y + block.rule, Width: block.width, Height: 1}, appearance.headingRule)
		}
		if block.quoted && appearance.quoteFill.Alpha > 0 {
			canvas.Fill(ui.Rect{X: paint.X, Y: top, Width: block.width, Height: block.height}, appearance.quoteFill)
		}
		if block.card.label != "" {
			part := paint
			part.Y, part.Base = top, paint.Base+block.base
			var cardSelection *base.TextRange
			if selectionRange != nil {
				if start, end, ok := selectionRange.projectedRange(index, len(block.card.readingText())); ok {
					cardSelection = &base.TextRange{Anchor: start, Focus: end}
				} else if selectionRange.locator == nil && index >= selectionRange.first && index <= selectionRange.last {
					start, end := 0, len(block.card.readingText())
					if index == selectionRange.first {
						start = selectionRange.firstOffset
					}
					if index == selectionRange.last {
						end = selectionRange.lastOffset
					}
					cardSelection = &base.TextRange{Anchor: start, Focus: end}
				}
			}
			block.card.paint(canvas, view, block, part, index == excluded, appearance, cardSelection)
			if cardSelection != nil && selectionRange.locator != nil && len(block.card.readingText()) == 0 {
				canvas.Fill(ui.Rect{X: paint.X, Y: top, Width: block.width, Height: block.height}, paint.Look.Selection)
			}
			continue
		}
		if index == excluded {
			continue
		}
		part := paint
		part.Y, part.Base = top, paint.Base+block.base
		part.X += block.centerX
		if block.kind == markdown.Code {
			part.Y += codeHeaderHeight
		}
		part.Look.Text = appearance.headingColor(block.heading, view.night)
		if block.quoted {
			part.Look.Line = appearance.quoteBar
		}
		isTask, taskChecked := view.taskStatusAt(index)
		if block.kind == markdown.Item && !block.quoted {
			part.Look.Muted = paint.Look.Text
		}
		if isTask && taskChecked {
			part.Look.Text = appearance.palette.muted
			part.Look.Muted = appearance.palette.muted
		}
		if index == selected {
			part.Selection = selection
		} else if selectionRange != nil {
			length := block.view.TextLen()
			if block.kind == markdown.Table {
				length = block.table.visibleLength()
			} else if len(block.inline) > 0 {
				length = len(block.inlineText)
			} else if block.vector.Width > 0 {
				length = len(block.sourceText)
			} else if length == 0 && len(block.technical) > 0 {
				length = technicalVisibleLen(block.technical)
			} else if length == 0 && block.plainText != "" {
				length = len(block.plainText)
			}
			if start, end, ok := selectionRange.projectedRange(index, length); ok {
				part.Selection = base.TextRange{Anchor: start, Focus: end}
			} else if selectionRange.locator == nil && index >= selectionRange.first && index <= selectionRange.last {
				start, end := 0, length
				if index == selectionRange.first {
					start = selectionRange.firstOffset
				}
				if index == selectionRange.last {
					end = selectionRange.lastOffset
				}
				part.Selection = base.TextRange{Anchor: start, Focus: end}
			}
		}

		if block.vector.Width > 0 {
			selectionColor := ui.Color{}
			if part.Look.Selection.Alpha > 0 && part.Selection.Anchor != part.Selection.Focus {
				selectionColor = part.Look.Selection
			}
			paintTechnicalVector(canvas, block, paint.X, top+8, paint.Clip, appearance, part.Look.Text, selectionColor)
		} else if len(block.technical) > 0 {
			block.technicalOrigin = ui.Point{X: part.X, Y: part.Y}
			if block.quoted {
				canvas.Fill(ui.Rect{X: paint.X + 2, Y: top, Width: 3, Height: block.height}, part.Look.Line)
			}
			if block.kind == markdown.Item {
				if isTask && view.mode == splitMode {
					paintSplitTaskCheckbox(canvas, paint.X, top, block.inset, block.level, block.lineHeight, taskChecked, appearance)
				} else {
					view.paintListMarker(canvas, index, part.X+block.technical[0].bounds.X, part.Y, block.inlineSize, block.lineHeight, part.Look.Muted)
				}
			}
			paintTechnicalInline(canvas, block.technical, part, appearance, paint.Base, block.technicalEditable || selectionRange != nil)
		} else if block.imageRemoteLabel != "" {
			bounds := ui.Rect{X: paint.X, Y: top, Width: block.imageWidth, Height: block.imageHeight}
			canvas.RoundedBorder(bounds, 6, 1, part.Look.Line.WithAlpha(.45), part.Look.Line.WithAlpha(.08))
			canvas.Label(ellipsize(canvas, block.imageRemoteLabel, max(0, bounds.Width-24), 12), ui.Rect{X: bounds.X + 12, Y: bounds.Y, Width: max(0, bounds.Width-24), Height: bounds.Height}, gfx.TextStyle{Size: 12, Color: part.Look.Text, Face: view.fontFace})
			if !view.passiveImages {
				view.imageActions = append(view.imageActions, previewImageAction{id: previewImages.At(index), index: index, part: -1, bounds: bounds})
				canvas.HitWithOptions(previewImages.At(index), bounds, block.imageRemoteLabel, gfx.HitOptions{Role: gfx.RoleButton, Hint: view.localText("只为这张图片发起网络请求", "Make a network request for this image")})
				if canvas.Clicked(previewImages.At(index)) {
					view.clickedImage = index
				}
			}
		} else if block.image.Width > 0 {
			imgX := paint.X
			if block.imageAlign == "center" {
				imgX = paint.X + max(0, (block.width-block.imageWidth)/2)
			} else if block.imageAlign == "right" {
				imgX = paint.X + max(0, block.width-block.imageWidth)
			}
			imageBounds := ui.Rect{X: imgX, Y: top, Width: block.imageWidth, Height: block.imageHeight}
			canvas.DrawBitmap(view.animationFrame(canvas, block.image, imageBounds, paint.Clip), imageBounds)
			if !view.passiveImages {
				view.imageActions = append(view.imageActions, previewImageAction{id: previewImages.At(index), index: index, part: -1, bounds: imageBounds})
				canvas.HitWithOptions(previewImages.At(index), imageBounds, fmt.Sprintf(view.localText("查看图片 %s", "View image %s"), block.imageAlt), gfx.HitOptions{Role: gfx.RoleButton, Hint: view.localText("查看本地图片", "View local image")})
				if canvas.Clicked(previewImages.At(index)) {
					view.clickedImage = index
				}
			}
		} else if len(block.inline) > 0 {
			for _, run := range block.inline {
				bounds := run.bounds
				bounds.X += paint.X
				bounds.Y += top
				if run.remoteLabel != "" {
					canvas.RoundedBorder(bounds, 6, 1, part.Look.Line.WithAlpha(.45), part.Look.Line.WithAlpha(.08))
					canvas.Label(ellipsize(canvas, run.remoteLabel, max(0, bounds.Width-16), 12), bounds.Inset(gfx.Insets{Left: 8, Right: 8}), gfx.TextStyle{Size: 12, Color: part.Look.Text, Face: view.fontFace})
					if !view.passiveImages {
						id := previewInlineImages.At(index*64 + run.partIndex)
						canvas.HitWithOptions(id, bounds, run.remoteLabel, gfx.HitOptions{Role: gfx.RoleButton})
						if canvas.Clicked(id) {
							view.clickedInline = run.markdownPreviewImage
							view.clickedInlineValid = true
						}
					}
				} else if run.bitmap.Width > 0 {
					canvas.DrawBitmap(view.animationFrame(canvas, run.bitmap, bounds, paint.Clip), bounds)
					if view.passiveImages {
						continue
					}
					id := previewInlineImages.At(index*64 + run.partIndex)
					view.imageActions = append(view.imageActions, previewImageAction{id: id, index: index, part: run.partIndex, bounds: bounds})
					canvas.HitWithOptions(id, bounds, fmt.Sprintf(view.localText("查看图片 %s", "View image %s"), run.alt), gfx.HitOptions{Role: gfx.RoleButton, Hint: view.localText("查看本地图片", "View local image")})
					if canvas.Clicked(id) {
						view.clickedInline = run.markdownPreviewImage
						view.clickedInlineValid = true
					}
				} else {
					if paint.Look.Selection.Alpha > 0 {
						from := max(0, min(part.Selection.Anchor, part.Selection.Focus)-run.textStart)
						to := min(len(run.text), max(part.Selection.Anchor, part.Selection.Focus)-run.textStart)
						if from < to {
							style := gfx.TextStyle{Size: block.inlineSize, Face: view.fontFace}
							for _, span := range canvas.TextSelectionStyle(nil, run.text, style, from, to) {
								canvas.Fill(ui.Rect{X: bounds.X + span.X, Y: bounds.Y, Width: span.Width, Height: bounds.Height}, paint.Look.Selection)
							}
						}
					}
					canvas.Label(run.text, bounds, gfx.TextStyle{Size: block.inlineSize, Color: paint.Look.Text, Face: view.fontFace})
				}
			}
		} else if block.kind == markdown.Table {
			part.Look.Line = appearance.tableBorder
			skip := -1
			if index == tableIndex {
				skip = cellIndex
			}
			selectedTable := false
			if selectionRange != nil {
				_, _, selectedTable = selectionRange.projectedRange(index, block.table.visibleLength())
			}
			block.table.paint(canvas, part, skip, appearance, paint.Base, selectedTable, selectionRange != nil && selectionRange.tableText != nil)
		} else {
			part.X += block.inset
			if block.kind == markdown.Code {
				paintCodeCard(canvas, ui.Rect{X: paint.X, Y: top, Width: block.width, Height: block.height}, appearance, false)
				if appearance.codeInk.Alpha > 0 {
					part.Look.Text = appearance.codeInk
				}
				part.Look.Line, part.Look.CodeFill = gfx.Color{}, gfx.Color{}
				if block.emptyMath {
					canvas.Label(view.localText("数学公式 · LaTeX", "Math Block · LaTeX"), ui.Rect{X: part.X + 10, Y: top, Width: block.width - 20, Height: codeHeaderHeight}, gfx.TextStyle{Size: 12, Color: part.Look.Muted})
					bodyH := max(24, block.height-codeHeaderHeight)
					canvas.Label(view.localText("点击输入 LaTeX 公式（如 E = mc^2）", "Click to enter LaTeX formula (e.g. E = mc^2)"), ui.Rect{X: part.X + 12, Y: top + codeHeaderHeight, Width: max(0, block.width-24), Height: bodyH}, gfx.TextStyle{Size: max(12, block.inlineSize-1), Color: part.Look.Muted})
					continue
				}
				if block.diagramError != nil {
					note := mermaidMessage(view.hooks.locale, block.diagramError)
					label := ui.Rect{X: part.X + 10, Y: top + block.height - mermaidNoteHeight, Width: max(0, block.width-20), Height: mermaidNoteHeight}
					canvas.Label(ellipsize(canvas, note, label.Width, 12), label, gfx.TextStyle{Size: 12, Color: part.Look.Muted})
				}
				if block.mathFallback {
					canvas.Label(view.localText("不支持的公式 · LaTeX", "Unsupported formula · LaTeX"), ui.Rect{X: part.X + 10, Y: top, Width: block.width - 20, Height: codeHeaderHeight}, gfx.TextStyle{Size: 12, Color: part.Look.Muted})
				}
			}
			block.view.Paint(canvas, part)
			if _, ok := view.lists.Item(index); ok && block.kind == markdown.Item {
				view.paintListMarker(canvas, index, part.X+24+20*float32(block.level), part.Y, block.inlineSize, block.lineHeight, part.Look.Muted)
			}
			if isTask && view.mode == splitMode {
				paintSplitTaskCheckbox(canvas, paint.X, top, block.inset, block.level, block.lineHeight, taskChecked, appearance)
			}
		}
	}
}

func paintSplitTaskCheckbox(canvas *gfx.Canvas, baseX, top, inset float32, level int, lineH float32, checked bool, appearance markdownAppearance) {
	if lineH <= 0 {
		lineH = 26
	}
	indent := max(float32(0), inset) + float32(level)*20
	marker := ui.Rect{X: baseX + indent, Y: top, Width: 24, Height: max(24, lineH)}
	canvas.Fill(marker, appearance.palette.background)
	const boxSize = float32(16)
	box := ui.Rect{
		X:      marker.X + (marker.Width-boxSize)/2,
		Y:      marker.Y + (lineH-boxSize)/2,
		Width:  boxSize,
		Height: boxSize,
	}
	paintTaskCheckboxBadge(canvas, box, checked, false, appearance.palette)
}

func (view *previewView) animationFrame(canvas *gfx.Canvas, poster gfx.Bitmap, box, clip gfx.Rect) gfx.Bitmap {
	if box.Y >= clip.Y+clip.Height || box.Y+box.Height <= clip.Y || box.X >= clip.X+clip.Width || box.X+box.Width <= clip.X {
		return poster
	}
	frame, wait, ok := view.asyncImage.player.Show(poster.ID)
	if !ok {
		return poster
	}
	if wait > 0 {
		canvas.RequestFrameIn(wait)
	}
	return previewBitmap(frame)
}

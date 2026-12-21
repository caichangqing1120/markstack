package main

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"markstack/cmd/markstack/vivaapp"

	"markstack/internal/editing"
	"markstack/internal/richedit"
	htmlcommand "markstack/internal/richedit/command"
	"markstack/internal/session"
)

type richHTMLView struct {
	parsed                 richedit.Document
	documentID             int
	source                 string
	rect                   ui.Rect
	height                 float32
	scroll                 float32
	blockY                 []float32
	active                 bool
	blockIndex             int
	leafIndex              int
	leaf                   richedit.Leaf
	input                  *text.Editor
	textInput              vivaapp.TextInput
	inputRect              ui.Rect
	segments               []htmlTextSegment
	wrapCanvas             *gfx.Canvas
	lastPointerUp          ui.Point
	clickPoint             ui.Point
	placeCaret             bool
	goalX                  float32
	goalCaret              int
	goalActive             bool
	dragging               bool
	blockedSelection       bool
	links                  []string
	images                 map[string]gfx.Bitmap
	imagePress             htmlImagePress
	inputFocused           bool
	leafTargets            []htmlLeafTarget
	crossSelection         *htmlCrossSelection
	crossAnchor            int
	selection              editing.Selection
	atomic                 bool
	atomicStart, atomicEnd int
	pendingSelection       *editing.Selection

	listExit *htmlListExitHint

	compositionStart text.Range
	compositionLive  bool
	workspaceMatch   *renderedMatch
	scrollPending    bool
	scrollBlock      int
}

func (view *richHTMLView) sync(current *session.Document) {
	if view.documentID == current.ID && view.source == current.Text() {
		return
	}
	view.documentID, view.source = current.ID, current.Text()
	view.parsed = richedit.Parse([]byte(view.source))
	view.scroll = 0
	view.active = false
	view.atomic = false
	view.listExit = nil
	view.pendingSelection = nil
	view.clearImages()
	view.workspaceMatch = nil
	view.scrollPending = false
	view.crossSelection = nil
	view.compositionLive = false
}

func (state *model) paintRichHTML(canvas *gfx.Canvas, theme ui.Theme, palette colors, bounds ui.Rect) {
	current := state.session.Current()
	if state.mode == editMode {
		state.html.rect = ui.Rect{}
		state.html.active = false
		state.html.crossSelection = nil
		state.paintSource(canvas, theme, palette, bounds)
		return
	}
	state.html.sync(current)
	state.html.inputFocused = canvas.Focused() == htmlInputID
	if state.html.workspaceMatch != nil && (state.html.rect.Width != bounds.Width || state.html.rect.Height != bounds.Height) {
		state.html.scrollBlock, state.html.scrollPending = state.html.workspaceMatch.block, true
	}
	state.html.rect = bounds
	state.html.inputRect = ui.Rect{}
	state.html.segments = state.html.segments[:0]
	state.html.leafTargets = state.html.leafTargets[:0]
	state.html.links = state.html.links[:0]
	width := min(float32(900), max(80, bounds.Width-72))
	left := bounds.X + (bounds.Width-width)/2
	y := bounds.Y + 44 - state.html.scroll
	if cap(state.html.blockY) < len(state.html.parsed.Blocks) {
		state.html.blockY = make([]float32, len(state.html.parsed.Blocks))
	} else {
		state.html.blockY = state.html.blockY[:len(state.html.parsed.Blocks)]
	}
	canvas.Clip(bounds)
	defer canvas.Unclip()
	leafBase := 0
	for index := 0; index < len(state.html.parsed.Blocks); {
		block := &state.html.parsed.Blocks[index]
		if block.Kind == richedit.TableCell {
			end := index
			for end < len(state.html.parsed.Blocks) && state.html.parsed.Blocks[end].Kind == richedit.TableCell {
				end++
			}
			y += state.paintRichHTMLTable(canvas, palette, index, end, leafBase, left, y, width) + 18
			for cell := index; cell < end; cell++ {
				leafBase += len(state.html.parsed.Blocks[cell].Leaves)
			}
			index = end
			continue
		}
		state.html.blockY[index] = y - (bounds.Y - state.html.scroll)
		y += state.paintRichHTMLBlock(canvas, palette, block, index, leafBase, left, y, width) + 17
		leafBase += len(block.Leaves)
		index++
	}
	if state.mode == renderedMode && state.html.atomic {
		v := &state.html
		top := bounds.Y + 44 - v.scroll
		for i, b := range v.parsed.Blocks {
			if v.selection.Head >= b.Start && v.selection.Head <= b.End {
				top = bounds.Y + v.blockY[i] - v.scroll
				if v.selection.Gap == editing.GapAfterBlock {
					top += 24
				}
				break
			}
		}
		r := ui.Rect{X: left, Y: top, Width: width, Height: 24}
		v.inputRect = r
		if v.selection.Card >= 0 {
			canvas.RoundedOutline(r, 3, 2, palette.accent)
		} else {
			canvas.Fill(ui.Rect{X: left, Y: top, Width: 1, Height: 22}, palette.accent)
		}
		canvas.HitWithOptions(htmlInputID, r, state.local("HTML 块选区", "HTML block selection"), gfx.HitOptions{Role: gfx.RoleTextField, Value: "", TextBounds: r, TextSize: 16, TextColor: ui.Color{}, HideNativeOverlays: true, NavigationKeys: true, Multiline: true})
	}
	state.html.height = max(0, y-(bounds.Y-state.html.scroll)+36)
	if state.html.scrollPending && state.html.scrollBlock >= 0 && state.html.scrollBlock < len(state.html.blockY) {
		state.html.scroll = max(0, min(state.html.blockY[state.html.scrollBlock]-80, max(0, state.html.height-bounds.Height)))
		state.html.scrollPending = false
		state.invalidator.Invalidate()
	}
}

func (state *model) paintRichHTMLBlock(canvas *gfx.Canvas, palette colors, block *richedit.Block, blockIndex, leafBase int, left, top, width float32) float32 {
	scale := float32(1)
	if state.mode == readMode {
		scale = state.readingSize() / 16
	}
	size, lineHeight := 16*scale, 27*scale
	indent := float32(0)
	switch block.Kind {
	case richedit.Heading:
		switch block.Level {
		case 1:
			size, lineHeight = 32*scale, 44*scale
		case 2:
			size, lineHeight = 24*scale, 35*scale
		case 3:
			size, lineHeight = 20*scale, 30*scale
		default:
			size, lineHeight = 18*scale, 27*scale
		}
	case richedit.ListItem:
		indent = 24
		marker := "•"
		if block.Number > 0 {
			marker = strconv.Itoa(block.Number) + "."
			indent = 36
		}
		markerStyle := gfx.TextStyle{Size: 16 * scale, Color: palette.muted, Face: state.bodyFace()}
		markerWidth := canvas.TextWidthStyle(marker, markerStyle)
		indent = max(indent, markerWidth+8)
		canvas.Label(marker, ui.Rect{X: left + indent - markerWidth - 6, Y: top, Width: markerWidth + 3, Height: lineHeight}, markerStyle)
	case richedit.Quote:
		indent = 18
		canvas.Fill(ui.Rect{X: left + 2, Y: top, Width: 3, Height: lineHeight}, palette.border)
	case richedit.Code, richedit.Unknown:
		size, lineHeight = 13*scale, 21*scale
	}
	textLeft := left + indent
	if block.Kind == richedit.Unknown || block.ReadOnly {
		height := paintRichHTMLText(canvas, block.Visible, gfx.TextStyle{Size: size, Color: palette.muted, Face: state.bodyFace()}, textLeft, top, width-indent, lineHeight)
		state.paintHTMLSourceHit(canvas, blockIndex, ui.Rect{X: left, Y: top, Width: width, Height: height})
		return height
	}
	if block.Kind == richedit.Code {
		canvas.Fill(ui.Rect{X: left, Y: top - 6, Width: width, Height: lineHeight + 12}, palette.sidebar)
	}
	if state.html.active && state.mode == renderedMode && state.html.blockIndex == blockIndex && state.html.input != nil {
		return state.paintHTMLActiveBlock(canvas, palette, block, blockIndex, textLeft, top, width-indent, size, lineHeight)
	}
	if len(block.Leaves) == 0 {
		return lineHeight
	}
	x, y := textLeft, top
	visibleOffset := 0
	for leafIndex, leaf := range block.Leaves {
		style := gfx.TextStyle{Size: size, Weight: gfx.WeightRegular, Color: palette.ink, Italic: leaf.Italic, Mono: leaf.Mono, Face: state.bodyFace(), MonoFace: state.codeFace()}
		if leaf.Mono && state.preferences.CodeSize != 0 {
			style.Size = state.codeSize()
		}
		if block.Kind == richedit.Heading || leaf.Bold {
			style.Weight = gfx.WeightSemibold
		}
		if leaf.SafeLink {
			style.Color = palette.accent
		}
		if block.Kind == richedit.Code || block.ReadOnly {
			style.Color = palette.muted
		}
		value := leaf.Visible
		missingImage := false
		if leaf.ImageSource != "" {
			if leaf.SafeAsset {
				if bitmap, ok := state.richHTMLBitmap(leaf.ImageSource); ok {
					if x != textLeft {
						x, y = textLeft, y+lineHeight
					}
					scale := min(float32(1), (left+width-textLeft)/float32(bitmap.Width), 260/float32(bitmap.Height))
					imageBounds := ui.Rect{X: textLeft, Y: y, Width: float32(bitmap.Width) * scale, Height: float32(bitmap.Height) * scale}
					canvas.DrawBitmap(bitmap, imageBounds)
					current := state.session.Current()
					imageID := htmlImages.At(leafBase + leafIndex)
					if state.documentComposing(current) {
						canvas.HitWithOptions(imageID, imageBounds, leaf.Visible, gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
					} else {
						if canvas.FocusVisible() == imageID {
							ring := ui.Rect{X: imageBounds.X - 2, Y: imageBounds.Y - 2, Width: imageBounds.Width + 4, Height: imageBounds.Height + 4}
							canvas.RoundedOutline(ring, 2, 2, palette.accent)
						}
						canvas.HitWithOptions(imageID, imageBounds, state.local("查看图片 ", "View image ")+leaf.Visible, gfx.HitOptions{Role: gfx.RoleButton, Hint: state.local("查看本地图片", "View local image")})
						if canvas.Clicked(imageID) && state.mode == readMode {
							state.openImageInspectorBitmap(current, markdownPreviewImage{bitmap: bitmap, alt: leaf.Visible})
						}
					}
					x, y = textLeft, y+imageBounds.Height+8
					visibleOffset += len(leaf.Visible)
					continue
				}
			}
			value = "▧ " + value
			missingImage = true
		}
		if value == "" {
			value = " "
		}
		segments := make([]htmlTextSegment, 0, 2)
		paintRichHTMLRun(canvas, value, style, textLeft, left+width, &x, &y, lineHeight, leaf.Underline, leaf.Strike, func(start, end int, bounds ui.Rect) {
			segment := htmlTextSegment{start: min(start, len(leaf.Visible)), end: min(end, len(leaf.Visible)), bounds: bounds, style: style}
			segments = append(segments, segment)
			if state.html.crossSelection != nil && blockIndex >= state.html.crossSelection.blockIndex && blockIndex <= state.html.crossSelection.lastBlock && value == leaf.Visible {
				selection := state.html.crossSelection
				first, last := 0, len(block.Visible)
				if blockIndex == selection.blockIndex {
					first = selection.start
				}
				if blockIndex == selection.lastBlock {
					last = selection.end
				}
				from := max(segment.start, first-visibleOffset)
				to := min(segment.end, last-visibleOffset)
				if to > from {
					color := palette.accent
					color.Alpha = 0.25
					for _, span := range canvas.TextSelectionStyle(nil, value[start:end], style, from-start, to-start) {
						canvas.Fill(ui.Rect{X: bounds.X + span.X, Y: bounds.Y, Width: span.Width, Height: min(lineHeight, style.Size*1.4)}, color)
					}
				}
			}
			if state.find.open && state.find.mode == state.mode && value == leaf.Visible {
				for matchIndex, match := range state.find.visual {
					if match.block != blockIndex {
						continue
					}
					from := max(segment.start, match.start-visibleOffset)
					to := min(segment.end, match.end-visibleOffset)
					if to <= from {
						continue
					}
					color := palette.accent
					color.Alpha = 0.18
					if matchIndex == state.find.index {
						color.Alpha = 0.36
					}
					for _, span := range canvas.TextSelectionStyle(nil, value[start:end], style, from-start, to-start) {
						canvas.Fill(ui.Rect{X: bounds.X + span.X, Y: bounds.Y, Width: span.Width, Height: min(lineHeight, style.Size*1.4)}, color)
					}
				}
			}
			if match := state.html.workspaceMatch; match != nil && match.block == blockIndex && value == leaf.Visible {
				from := max(segment.start, match.start-visibleOffset)
				to := min(segment.end, match.end-visibleOffset)
				if to > from {
					color := palette.accent
					color.Alpha = 0.36
					for _, span := range canvas.TextSelectionStyle(nil, value[start:end], style, from-start, to-start) {
						canvas.Fill(ui.Rect{X: bounds.X + span.X, Y: bounds.Y, Width: span.Width, Height: min(lineHeight, style.Size*1.4)}, color)
					}
				}
			}

		})
		if missingImage {
			x += 4
		}
		visibleOffset += len(leaf.Visible)
		if len(segments) == 0 {
			segments = append(segments, htmlTextSegment{bounds: ui.Rect{X: x, Y: y, Width: 18, Height: lineHeight}, style: style})
		}
		for segmentIndex := range segments {
			segment := &segments[segmentIndex]
			segment.bounds.Width = max(1, htmlTextAdvance(canvas, value[segment.start:segment.end], style))
			if leaf.Visible == "" {
				segment.bounds.Width = max(18, segment.bounds.Width)
			} else {
				segment.bounds.Width += 3
			}
		}
		if leafIndex+1 < len(block.Leaves) && leaf.ImageSource == "" && leaf.Visible != "" {
			x += 3
		}
		for _, segment := range segments {
			state.html.leafTargets = append(state.html.leafTargets, htmlLeafTarget{
				blockIndex: blockIndex, leafIndex: leafIndex, visibleStart: visibleOffset - len(leaf.Visible),
				value: value, segment: segment,
			})
		}
		if state.mode == readMode && leaf.SafeLink && !block.ReadOnly {
			id := htmlLinks.At(len(state.html.links))
			state.html.links = append(state.html.links, leaf.Link)
			for _, segment := range segments {
				canvas.HitWithOptions(id, segment.bounds, state.local("打开 HTML 链接 ", "Open HTML link ")+leaf.Link, gfx.HitOptions{Role: gfx.RoleLink, Hint: leaf.Link})
			}
			if canvas.Clicked(id) {
				if err := vivaapp.OpenURL(leaf.Link); err != nil {
					state.message = err.Error()
				}
			}
		}
		if state.mode != renderedMode {
			continue
		}
		if missingImage {
			for _, segment := range segments {
				canvas.HitWithOptions(htmlImages.At(leafBase+leafIndex), segment.bounds, state.local("选择 HTML 图片", "Select HTML image"), gfx.HitOptions{Role: gfx.RoleButton})
			}
		}
		if leaf.Editable {
			id := htmlLeafRows.At(leafBase + leafIndex)
			for _, segment := range segments {
				canvas.HitWithOptions(id, segment.bounds, state.local("编辑 HTML 文本 ", "Edit HTML text ")+leaf.Visible, gfx.HitOptions{Role: gfx.RoleButton, Hint: state.local("编辑文字", "Edit text")})
			}
			if canvas.Clicked(id) {
				state.focusRequest = state.activateHTMLLeafAt(blockIndex, leafIndex).Focus
				state.html.clickPoint, state.html.placeCaret = state.html.lastPointerUp, true
				state.invalidator.Invalidate()
			}
		}
	}
	height := max(lineHeight, y-top+lineHeight)
	if block.Kind == richedit.Code {
		state.paintHTMLSourceHit(canvas, blockIndex, ui.Rect{X: left, Y: top, Width: width, Height: height})
	}
	return height
}

func (state *model) paintHTMLSourceHit(canvas *gfx.Canvas, blockIndex int, bounds ui.Rect) {
	if state.mode != renderedMode {
		return
	}
	id := htmlBlocks.At(blockIndex)
	canvas.HitWithOptions(id, bounds, state.local("查看只读 HTML 原文", "View read-only HTML source"), gfx.HitOptions{Role: gfx.RoleButton, Hint: state.local("查看原始 HTML", "View original HTML")})
	if canvas.Clicked(id) {
		state.focusRequest = state.html.htmlBlockClick(blockIndex).Focus
		state.invalidator.Invalidate()
	}
}

func (state *model) onHTMLPointer(event gfx.PointerEvent) gfx.EventResult {
	view := &state.html
	if result := state.onHTMLImagePointer(event); result != (gfx.EventResult{}) {
		return result
	}
	if event.Kind == gfx.PointerUp && event.Button == gfx.PointerButtonPrimary && event.ClickCount == 2 && view.atomic && view.selection.Card >= 0 {
		return state.openHTMLAtomicInterior()
	}
	if event.Kind == gfx.PointerUp && event.Button == gfx.PointerButtonPrimary {
		view.lastPointerUp = ui.Point{X: event.X, Y: event.Y}
	}
	if !view.active || state.mode != renderedMode || event.Target != htmlInputID {
		return gfx.EventResult{}
	}
	switch event.Kind {
	case gfx.PointerDown:
		if event.Button == gfx.PointerButtonPrimary {
			view.dragging, view.blockedSelection = true, false
			view.crossSelection = nil
			if offset, ok := view.OffsetAt(ui.Point{X: event.X, Y: event.Y}); ok {
				view.crossAnchor = offset
			}
		}
	case gfx.PointerMove, gfx.PointerUp:
		if view.dragging && !view.containsActivePoint(ui.Point{X: event.X, Y: event.Y}) {
			if view.selectAcrossLeaf(ui.Point{X: event.X, Y: event.Y}) {
				view.blockedSelection = false
				state.message = ""
				if event.Kind == gfx.PointerUp {
					view.dragging = false
				}
				return gfx.EventResult{Handled: true, Repaint: true}
			}
			view.crossSelection = nil
			view.blockedSelection = true
			state.message = state.local("此选区包含受保护的 HTML 内容，原文未改", "This selection contains protected HTML content; the source is unchanged")
			if event.Kind == gfx.PointerUp {
				view.dragging = false
			}
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if event.Kind == gfx.PointerUp {
			view.dragging = false
		}
		if view.containsActivePoint(ui.Point{X: event.X, Y: event.Y}) {
			view.crossSelection = nil
		}
	}
	return gfx.EventResult{}
}

func (state *model) activateHTMLLeaf(flatIndex int) gfx.EventResult {
	for blockIndex, block := range state.html.parsed.Blocks {
		if flatIndex < len(block.Leaves) {
			return state.activateHTMLLeafAt(blockIndex, flatIndex)
		}
		flatIndex -= len(block.Leaves)
	}
	return gfx.EventResult{}
}

func (state *model) activateHTMLLeafAt(blockIndex, leafIndex int) gfx.EventResult {
	if state.mode != renderedMode || blockIndex < 0 || blockIndex >= len(state.html.parsed.Blocks) {
		return gfx.EventResult{}
	}
	block := &state.html.parsed.Blocks[blockIndex]
	if block.ReadOnly || leafIndex < 0 || leafIndex >= len(block.Leaves) || !block.Leaves[leafIndex].Editable {
		return gfx.EventResult{}
	}
	leaf := block.Leaves[leafIndex]
	if !(activeSurfaceController{state: state}).ActivateExclusive(surfaceHTML) {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	state.html.active = true
	state.html.compositionLive = false
	state.html.blockIndex, state.html.leafIndex = blockIndex, leafIndex
	state.html.leaf = leaf
	state.html.blockedSelection = false
	state.html.crossSelection = nil
	state.html.placeCaret = false
	state.html.input = text.NewEditor(block.Visible)
	state.html.input.MoveTo(utf8.RuneCountInString(block.Visible[:state.html.visibleBeforeLeaf(blockIndex, leafIndex)+len(leaf.Visible)]), false)
	state.html.atomic = false
	return gfx.EventResult{Handled: true, Repaint: true, Focus: htmlInputID}
}

func (state *model) onHTMLTextEvent(event vivaapp.TextEvent) (vivaapp.TextState, error) {
	view := &state.html
	current := state.session.Current()
	if event.Kind == vivaapp.TextCommandEvent && (event.Command == vivaapp.TextUndo || event.Command == vivaapp.TextRedo) {
		return state.stepHTMLHistory(event.Command == vivaapp.TextUndo), nil
	}
	if view.atomic {
		return state.onHTMLAtomicText(event)
	}
	if !view.active || view.input == nil || current == nil || current.ID != view.documentID || current.Text() != view.source {
		return vivaapp.TextStateOf(view.input), richedit.ErrStaleLeaf
	}
	if event.Kind == vivaapp.TextPasteNoText {
		return state.pasteHTMLClipboardImage()
	}
	if event.Kind == vivaapp.TextCommandEvent && (event.Command == vivaapp.TextInsertNewline || event.Command == vivaapp.TextInsertLineBreak) {
		state.insertHTMLParagraph()
		return view.nativeTextState(), nil
	}
	if event.Kind == vivaapp.TextCommandEvent && event.Command == vivaapp.TextInsertTab {
		state.navigateHTMLTable(false)
		return view.nativeTextState(), nil
	}
	if event.Kind == vivaapp.TextCancelComposition {
		event.Apply(view.input)
		view.compositionLive = false
		return view.nativeTextState(), nil
	}
	if _, composing := view.input.Composition(); composing && htmlSelectionEvent(event) {
		return view.nativeTextState(), nil
	}
	if view.crossSelection != nil {
		if event.Kind == vivaapp.TextSetMarked {
			state.message = state.local("请先完成跨段选区替换，再开始输入法组合", "Finish replacing the cross-paragraph selection before starting IME composition")
			return view.nativeTextState(), nil
		}
		if event.Kind == vivaapp.TextInsert || event.Kind == vivaapp.TextPaste || event.Kind == vivaapp.TextCommandEvent && (event.Command == vivaapp.TextDeleteBackward || event.Command == vivaapp.TextDeleteForward) {
			value := event.Text
			if event.Kind == vivaapp.TextCommandEvent {
				value = ""
			}
			if e := state.applyHTMLCrossSelection(value); e != nil {
				state.message = e.Error()
			}
			return view.nativeTextState(), nil
		}
	}
	if view.blockedSelection && htmlMutation(event) {
		state.message = state.local("此选区包含受保护的 HTML 内容，原文未改", "This selection contains protected HTML content; the source is unchanged")
		return view.nativeTextState(), nil
	}
	if event.Kind == vivaapp.TextCommandEvent && event.Command == vivaapp.TextDeleteBackward && (state.reverseHTMLListExit() || state.mergeHTMLParagraph()) {
		return view.nativeTextState(), nil
	}
	if err := view.markCommitRefusal(event); err != nil {
		view.input.CancelComposition()
		view.compositionLive = false
		state.message = err.Error()
		return view.nativeTextState(), nil
	}
	previous := view.input.CommittedString()
	before := orientedHTMLSelection(view.input)
	_, wasComposing := view.input.Composition()
	if event.Kind == vivaapp.TextSetMarked && !wasComposing {
		view.compositionStart = before
		view.compositionLive = true
	}
	if event.Kind == vivaapp.TextPaste && strings.ContainsAny(event.Text, "\r\n\u0085\u2028\u2029") {
		sel := view.input.Selection()
		r := htmlcommand.InsertHTMLMultiline([]byte(view.source), view.blockIndex, byteOffsetOfRune(previous, sel.Start), view.blockIndex, byteOffsetOfRune(previous, sel.End), event.Text, current.Newline())
		if e := state.applyHTMLCommand(r); e != nil {
			state.message = e.Error()
		}
		return view.nativeTextState(), nil
	}
	if beforeSource, e := view.sourceSelection(); e == nil {
		view.pendingSelection = &beforeSource
	}
	defer func() { view.pendingSelection = nil }()
	event.Apply(view.input)
	if _, composing := view.input.Composition(); composing {
		return view.nativeTextState(), nil
	}
	value := view.input.String()
	if value == previous {
		view.compositionLive = false
		return view.nativeTextState(), nil
	}
	diff := htmlcommand.Diff([]byte(previous), []byte(value))
	if len(diff) == 0 {
		return view.nativeTextState(), nil
	}
	p := diff[0]
	// A native replacement range can extend beyond its selected range. The diff
	// uses committed visible coordinates while the journal preserves orientation.
	r := htmlcommand.ReplaceBlockRange([]byte(view.source), view.blockIndex, p.Start, p.End, p.Text, current.Newline())
	after := orientedHTMLSelection(view.input)
	if r.Err == nil && len(r.Patches) > 0 {
		next := htmlcommand.Apply([]byte(view.source), r.Patches)
		doc := richedit.Parse(next)
		b := doc.Blocks[view.blockIndex]
		a, e := richedit.SourceOffset(next, b, byteOffsetOfRune(value, after.Start))
		z, e2 := richedit.SourceOffset(next, b, byteOffsetOfRune(value, after.End))
		if e == nil && e2 == nil {
			r.Sel = editing.TextSelection(a, z)
		}
	}
	if e := state.applyHTMLCommand(r); e != nil {
		view.compositionLive = false
		if view.input.String() != previous {
			view.input.Undo()
			view.input.SetSelection(before)
		}
		state.message = e.Error()
	}
	return view.nativeTextState(), nil
}

func (view *richHTMLView) markCommitRefusal(event vivaapp.TextEvent) error {
	if event.Kind != vivaapp.TextInsert && event.Kind != vivaapp.TextUnmark {
		return nil
	}
	mark, composing := view.input.Composition()
	if !composing {
		return nil
	}
	value := view.input.String()
	a, z := view.input.ByteOffset(mark.Start), view.input.ByteOffset(mark.End)
	inserted := event.Text
	if event.Kind == vivaapp.TextUnmark {
		inserted = value[a:z]
	} else if event.HasReplacement && (event.Replacement.Start != mark.Start || event.Replacement.End != mark.End) {
		a, z = view.input.ByteOffset(event.Replacement.Start), view.input.ByteOffset(event.Replacement.End)
		if a > z {
			a, z = z, a
		}
	}
	if unsupportedLeafText(value[:a] + inserted + value[z:]) {
		return richedit.ErrReadOnlyLeaf
	}
	return nil
}

func unsupportedLeafText(value string) bool {
	return strings.ContainsAny(value, "\x00\r\n") || !utf8.ValidString(value)
}

func htmlSelectionEvent(event vivaapp.TextEvent) bool {
	if event.Kind == vivaapp.TextSetSelection {
		return true
	}
	if event.Kind != vivaapp.TextCommandEvent {
		return false
	}
	switch event.Command {
	case vivaapp.TextSelectAll,
		vivaapp.TextMoveLeft, vivaapp.TextMoveRight, vivaapp.TextMoveLeftAndModifySelection, vivaapp.TextMoveRightAndModifySelection,
		vivaapp.TextMoveLineStart, vivaapp.TextMoveLineEnd, vivaapp.TextMoveLineStartAndModifySelection, vivaapp.TextMoveLineEndAndModifySelection,
		vivaapp.TextMoveDocumentStart, vivaapp.TextMoveDocumentEnd, vivaapp.TextMoveDocumentStartAndModifySelection, vivaapp.TextMoveDocumentEndAndModifySelection,
		vivaapp.TextMoveWordLeft, vivaapp.TextMoveWordRight, vivaapp.TextMoveWordLeftAndModifySelection, vivaapp.TextMoveWordRightAndModifySelection:
		return true
	}
	return false
}

func htmlMutation(event vivaapp.TextEvent) bool {
	switch event.Kind {
	case vivaapp.TextInsert, vivaapp.TextSetMarked, vivaapp.TextPaste:
		return true
	case vivaapp.TextCommandEvent:
		return event.Command == vivaapp.TextDeleteBackward || event.Command == vivaapp.TextDeleteForward || event.Command == vivaapp.TextInsertNewline || event.Command == vivaapp.TextInsertLineBreak || event.Command == vivaapp.TextInsertTab
	default:
		return false
	}
}

func (view *richHTMLView) refreshLeaf() {
	if view.blockIndex < 0 || view.blockIndex >= len(view.parsed.Blocks) {
		view.active = false
		return
	}
	block := view.parsed.Blocks[view.blockIndex]
	if len(block.Leaves) == 0 {
		view.leaf = richedit.Leaf{}
		view.leafIndex = 0
		return
	}
	view.leafIndex = max(0, min(view.leafIndex, len(block.Leaves)-1))
	view.leaf = block.Leaves[view.leafIndex]
}

func paintRichHTMLRun(canvas *gfx.Canvas, value string, style gfx.TextStyle, left, right float32, x, y *float32, lineHeight float32, underline, strike bool, visit func(start, end int, bounds ui.Rect)) {
	position := 0
	for len(value) > 0 {
		available := max(8, right-*x-4)
		row, next := canvas.WrapRow(value, 0, style.Size, style.Weight, available)
		segment := value[row.Start:row.End]
		measured := htmlTextAdvance(canvas, segment, style)
		if measured > right-*x && *x > left {
			*x, *y = left, *y+lineHeight
			continue
		}
		if segment != "" {
			bounds := ui.Rect{X: *x, Y: *y, Width: min(measured+2, right-*x), Height: lineHeight}
			if visit != nil {
				visit(position+row.Start, position+row.End, bounds)
			}
			canvas.Label(segment, bounds, style)
			if underline || strike {
				lineY := *y + lineHeight - 5
				if strike {
					lineY = *y + lineHeight/2
				}
				canvas.Fill(ui.Rect{X: *x, Y: lineY, Width: min(measured, right-*x), Height: 1}, style.Color)
			}
			*x += measured
		}
		if next < 0 {
			break
		}
		position += next
		value = value[next:]
		*x, *y = left, *y+lineHeight
	}
}

func paintRichHTMLText(canvas *gfx.Canvas, value string, style gfx.TextStyle, left, top, width, lineHeight float32) float32 {
	x, y := left, top
	paintRichHTMLRun(canvas, value, style, left, left+width, &x, &y, lineHeight, false, false, nil)
	return max(lineHeight, y-top+lineHeight)
}

func (state *model) paintRichHTMLTable(canvas *gfx.Canvas, palette colors, first, end, leafBase int, left, top, width float32) float32 {
	columns := 1
	for _, cell := range state.html.parsed.Blocks[first:end] {
		columns = max(columns, cell.Column+1)
	}
	cellWidth := width / float32(columns)
	y := top
	for rowStart := first; rowStart < end; {
		rowEnd := rowStart + 1
		for rowEnd < end && state.html.parsed.Blocks[rowEnd].Row == state.html.parsed.Blocks[rowStart].Row {
			rowEnd++
		}
		rowHeight := float32(34)
		for index := rowStart; index < rowEnd; index++ {
			cell := &state.html.parsed.Blocks[index]
			state.html.blockY[index] = y - (state.html.rect.Y - state.html.scroll)
			x := left + float32(cell.Column)*cellWidth
			contentHeight := state.paintRichHTMLBlock(canvas, palette, cell, index, leafBase, x+9, y+4, cellWidth-18)
			rowHeight = max(rowHeight, contentHeight+8)
			leafBase += len(cell.Leaves)
		}
		canvas.Fill(ui.Rect{X: left, Y: y, Width: width, Height: 1}, palette.border)
		for column := 0; column <= columns; column++ {
			canvas.Fill(ui.Rect{X: left + float32(column)*cellWidth, Y: y, Width: 1, Height: rowHeight}, palette.border)
		}
		y += rowHeight
		rowStart = rowEnd
	}
	canvas.Fill(ui.Rect{X: left, Y: y - 1, Width: width, Height: 1}, palette.border)
	return y - top
}

func (state *richHTMLView) richHTMLHeadingEntries() []outlineEntry {
	var entries []outlineEntry
	for _, block := range state.parsed.Blocks {
		if block.Kind == richedit.Heading {
			entries = append(entries, outlineEntry{Title: strings.TrimSpace(block.Visible), Level: block.Level, Rune: utf8.RuneCountInString(state.source[:block.Start])})
		}
	}
	return entries
}

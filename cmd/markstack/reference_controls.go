package main

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/chromestate"
	"markstack/internal/docfind"
	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/markdownview"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

const (
	referenceHeader = float32(34)
	referenceTop    = float32(previewTopInset)
)

var (
	refTreeOpenID    = controlTree.ID(page, "reference-tree-open")
	refPaneToggleID  = controlTree.ID(page, "reference-toggle")
	refPaneSwapID    = controlTree.ID(page, "reference-swap")
	refPaneLayoutID  = controlTree.ID(page, "reference-layout")
	refPaneBackID    = controlTree.ID(page, "reference-back")
	refPaneAlignID   = controlTree.ID(page, "reference-align")
	refPaneFindID    = controlTree.ID(page, "reference-find")
	refPaneBodyID    = controlTree.ID(page, "reference-body")
	refPaneDividerID = controlTree.ID(page, "reference-divider")
)

func (rp *referencePaneState) toggleWidth(s *model, pal colors, available, unit float32) (string, float32) {
	cur := s.session.Current()
	if !rp.open && (cur == nil || cur.Kind != workspace.MarkdownKind) {
		return "", 0
	}
	if available < 490 {
		return "", 0
	}
	if available < 820 {
		return "", unit
	}
	// Changing locale must not move the neighboring view controls under
	// a pending pointer event. The menu keeps the longer translated name.
	title := s.local("并排阅读", "Side by side")
	return title, 38 + 5.5*pal.textSize(12)
}
func (rp *referencePaneState) paintToggle(s *model, c *gfx.Canvas, p colors, caption string, rect ui.Rect) {
	if rp.chart != nil {
		label := s.local("文档结构图", "Document Map")
		if caption != "" {
			caption = ellipsize(c, label, max(0, rect.Width-34), p.textSize(12))
		}
		iconButton(c, refPaneToggleID, icons.DocumentMap, caption, label, rect, true, false, p, s.closeReferencePane)
		return
	}
	label := s.local("并排阅读", "Side-by-side Reading")
	if rp.open {
		label = s.local("收起参考栏，保留两处位置", "Hide reference and keep both positions")
	}
	iconButton(c, refPaneToggleID, icons.ParallelReading, caption, s.preferences.Shortcuts.Hint(label, keybindings.ViewReference), rect, rp.open, !s.cmdReg().enabled(cmdIDViewPinReference), p, s.toggleReferencePane)
}
func (rp *referencePaneState) split(s *model, canvas *gfx.Canvas, theme ui.Theme, p colors, bounds ui.Rect) ui.Rect {
	rp.bounds = bounds
	rp.windowWidth = s.chrome.viewport.Width
	g := rp.layout.Geometry(bounds.Width, bounds.Height)
	rp.geometry = g
	main, ref, divider := bounds, bounds, bounds
	cursor := gfx.PointerCursorResizeHorizontal
	if g.Stacked {
		main.Y += g.MainStart
		main.Height = g.MainSize
		ref.Y += g.RefStart
		ref.Height = g.RefSize
		divider.Y += g.Divider - .5
		divider.Height = 1
		cursor = gfx.PointerCursorResizeVertical
	} else {
		main.X += g.MainStart
		main.Width = g.MainSize
		ref.X += g.RefStart
		ref.Width = g.RefSize
		divider.X += g.Divider - .5
		divider.Width = 1
	}
	if main.Width < 160 || main.Height < 78 {
		rp.rect, rp.bodyRect = ui.Rect{}, ui.Rect{}
		return bounds
	}
	s.paintReferencePane(canvas, theme, p, ref)
	if !rp.open {
		return bounds
	}
	main = rp.paintHeader(s, canvas, p, main, false)
	// The grip extends three pixels into each pane. Keep content below its
	// input layer, including the last visible line of the upper pane.
	canvas.PushLayer(layerChromeSurface)
	defer canvas.PopLayer()
	canvas.Fill(divider, p.border)
	handle := divider
	if g.Stacked {
		if !rp.layout.Leading {
			main.Height -= 3
		}
		handle.X += (divider.Width - 26) / 2
		handle.Width = 26
		handle.Y--
		handle.Height = 3
		divider.Y -= 3
		divider.Height = 7
		divider = divider.Inset(gfx.Insets{Left: 4, Right: 4})
	} else {
		handle.Y += (divider.Height - 26) / 2
		handle.Height = 26
		handle.X--
		handle.Width = 3
		divider.X -= 3
		divider.Width = 7
	}
	color := p.borderControl
	if canvas.Hovered() == refPaneDividerID || canvas.FocusVisible() == refPaneDividerID || s.chrome.paneDragging == refPaneDividerID {
		color = p.accent
	}
	canvas.Rounded(handle, 1.5, color)
	label := s.local("调整分隔线，双击均分", "Resize panes, double-click to center")
	canvas.HitWithOptions(refPaneDividerID, divider, label, gfx.HitOptions{Role: gfx.RoleSlider, Cursor: cursor, Hint: label})
	return main
}
func (rp *referencePaneState) paintHeader(s *model, c *gfx.Canvas, p colors, bounds ui.Rect, ref bool) ui.Rect {
	local := s.local
	bar := bounds
	bar.Height = referenceHeader
	c.Fill(bar, p.bar)
	c.Fill(ui.Rect{X: bar.X, Y: bar.Bottom() - 1, Width: bar.Width, Height: 1}, p.border)
	x := bar.Right() - 5
	slot := func(w float32) ui.Rect { x -= w + 2; return ui.Rect{X: x, Y: bar.Y + 4, Width: w, Height: 26} }
	action := func(id gfx.ID, icon gfx.Icon, hint string, run func()) {
		iconButton(c, id, icon, "", hint, slot(26), false, false, p, func() { c.AfterPaint(run) })
	}
	current := s.session.Current()
	title := current.Title
	marker, ink := icons.WritingPage, p.accent
	if ref {
		marker, ink = icons.ReferencePage, p.muted
		title = rp.Title
		action(refPaneCloseID, icons.CollapseReading, local("收起参考栏", "Hide reference"), s.closeReferencePane)
		if current.Kind == workspace.MarkdownKind && !current.ReadOnly() && ((rp.Document != nil && !rp.Document.ReadOnly() && rp.Document.Kind == workspace.MarkdownKind) || (rp.Document == nil && workspace.IsMarkdown(rp.Path))) {
			label := local("在此编辑", "Edit here")
			if s.mode == readMode {
				label = local("设为主栏", "Make primary")
			}
			w := c.TextWidthWeight(label, p.textSize(12), gfx.WeightMedium) + 18
			if x-w-bar.X < 115 {
				action(refPaneOpenTabID, icons.EditInPlace, label, s.activateReferencePaneTab)
			} else {
				paintStyledButton(c, refPaneOpenTabID, label, label, gfx.Icon{}, slot(w), btnSecondary, false, false, p, func() { c.AfterPaint(s.activateReferencePaneTab) })
			}
		}
		action(refPaneFindID, icons.FindInPage, local("查找参考正文或跳转章节", "Search reference or jump to heading"), func() { s.paletteCtrl().openReference() })
		if rp.back != nil {
			action(refPaneBackID, icons.BackToPassage, local("返回原处", "Return to previous position"), func() { rp.target = rp.back; rp.back = nil; rp.caret = nil; s.invalidator.Invalidate() })
		}
	} else {
		action(refPaneSwapID, icons.SwapPanes, local("交换位置", "Swap panes"), func() {
			rp.layout.Leading = !rp.layout.Leading
			rp.afterLayout(s)
		})
		if bounds.Width >= 300 && rp.bounds.Width >= 660 {
			icon, hint := icons.ArrangeRows, local("上下排列", "Stack vertically")
			if rp.geometry.Stacked {
				icon, hint = icons.ArrangeColumns, local("左右排列", "Arrange side by side")
			}
			action(refPaneLayoutID, icon, hint, func() { rp.layout.Stacked = !rp.layout.Stacked; rp.afterLayout(s) })
		}
		if current.Kind == workspace.MarkdownKind && x-bar.X >= 180 {
			action(refPaneAlignID, icons.MirrorParagraph, local("显示同一段", "Show current paragraph alongside"), func() {
				if current == s.session.Current() && rp.begin(s) {
					rp.show(session.ReferenceFor(current), s.currentReferenceAnchor())
					s.invalidator.Invalidate()
				}
			})
		}
	}
	if current != rp.Document && current.Title == rp.Title {
		path := current.Path
		if ref {
			path = rp.Path
		}
		if path != "" {
			title = filepath.Join(filepath.Base(filepath.Dir(path)), title)
		}
	}
	if rp.Document == current {
		if ref {
			title = local("参考 · ", "Reference · ") + rp.sectionTitle(rp.position().Byte)
		} else if s.mode == readMode {
			title = local("阅读", "Reading")
		} else {
			title = local("编辑", "Editing")
		}
		if !ref && len(rp.headings) > 0 {
			at := s.currentReferenceAnchor().Byte
			if rp.mainTarget != nil {
				at = rp.mainTarget.Byte
			}
			title += " · " + rp.sectionTitle(at)
		}
	}
	c.DrawIcon(marker, ui.Rect{X: bar.X + 10, Y: bar.Y + 9, Width: 15, Height: 15}, ink)
	box := ui.Rect{X: bar.X + 32, Y: bar.Y, Width: max(0, x-bar.X-36), Height: bar.Height}
	c.Label(ellipsizeWeight(c, title, box.Width, p.textSize(12), gfx.WeightMedium), box, gfx.TextStyle{Size: p.textSize(12), Weight: gfx.WeightMedium, Color: p.inkSecondary})
	bounds.Y += bar.Height
	bounds.Height = max(0, bounds.Height-bar.Height)
	return bounds
}
func (rp *referencePaneState) sectionTitle(at int) string {
	i := sort.Search(len(rp.headings), func(i int) bool { return rp.headings[i].Start > at })
	if i > 0 {
		return rp.headings[i-1].Title
	}
	return rp.Title
}
func (rp *referencePaneState) afterLayout(s *model) {
	rp.stopInput()
	if focus := (eventRouter{state: s}).activeEditorFocus(); !focus.IsZero() {
		s.focusRequest, s.focusReset = focus, false
	}
	s.invalidator.Invalidate()
}

func (rp *referencePaneState) resize(x, y float32) {
	pos := x - rp.bounds.X
	if rp.geometry.Stacked {
		pos = y - rp.bounds.Y
	}
	rp.layout.Resize(rp.geometry, pos)
}

func (rp *referencePaneState) resizeKey(e gfx.KeyEvent) gfx.EventResult {
	g := rp.geometry
	pos := g.Divider
	switch {
	case e.Key == gfx.KeyEnter || e.Key == gfx.KeySpace:
		pos = g.Span / 2
	case e.Key == gfx.KeyLeft && !g.Stacked || e.Key == gfx.KeyUp && g.Stacked:
		pos -= 16
	case e.Key == gfx.KeyRight && !g.Stacked || e.Key == gfx.KeyDown && g.Stacked:
		pos += 16
	default:
		return gfx.EventResult{}
	}
	rp.layout.Resize(g, pos)
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (rp *referencePaneState) shortcut(s *model, e gfx.KeyEvent) gfx.EventResult {
	if rp.chart != nil {
		if a := rp.chart.Key(e); a.Kind != 0 {
			return rp.mapAction(s, a)
		}
	}
	if !rp.open || e.Target != refPaneBodyID || e.Release {
		return gfx.EventResult{}
	}
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: refPaneBodyID}
	switch {
	case e.Modifiers == primaryModifier() && (strings.EqualFold(e.Text, "x") || strings.EqualFold(e.Text, "v")):
		return result
	case e.Modifiers == primaryModifier() && (strings.EqualFold(e.Text, "z") || strings.EqualFold(e.Text, "y")) || e.Modifiers == primaryModifier()|gfx.ModifierShift && strings.EqualFold(e.Text, "z"):
		// A read-only pane has no edit history. Do not pass these to the primary.
		return result
	case e.Modifiers == primaryModifier() && strings.EqualFold(e.Text, "a"):
		rp.reading.Selection.SelectAll(len(rp.preview.blocks), func(i int) int {
			if rp.preview.blocks[i].lazyPending {
				return len(markdownview.Plain(&rp.parsed, i))
			}
			return rp.preview.readingVisibleLength(i)
		})
	case e.Modifiers == primaryModifier() && strings.EqualFold(e.Text, "c"):
		result.ClipboardText = rp.preview.readingSelectedText(&rp.reading, &rp.parsed)
	case e.Modifiers == 0 && e.Key == gfx.KeyEscape:
		rp.reading.Reset()
		rp.stopInput()
		result.Focus = (eventRouter{state: s}).activeEditorFocus()
		if result.Focus.IsZero() {
			if s.mode == readMode {
				result.Focus = readModeID
			} else {
				result.Focus = renderedModeID
			}
		}
	case e.Modifiers == 0 && (e.Key == gfx.KeyHome || e.Key == gfx.KeyEnd || e.Key == gfx.KeyPageDown || e.Key == gfx.KeyPageUp || e.Key == gfx.KeyDown || e.Key == gfx.KeyUp):
		_, offset, _ := rp.scrollArea(nil, ui.Theme{}).ScrollForKey(0, rp.scroll, e.Key, 32)
		rp.scrollTo(offset)
	default:
		return gfx.EventResult{}
	}
	return result
}

func (rp *referencePaneState) pointer(s *model, event gfx.PointerEvent) gfx.EventResult {
	if rp.chart != nil {
		return rp.mapAction(s, rp.chart.Pointer(event))
	}
	if !rp.open {
		return gfx.EventResult{}
	}
	if event.Kind == gfx.PointerDown {
		rp.glide.Stop()
	}
	if result := rp.barPointer(event); result.Handled {
		return result
	}
	switch event.Kind {
	case gfx.PointerDown:
		if event.Button != gfx.PointerButtonPrimary || event.Target != refPaneBodyID {
			return gfx.EventResult{}
		}
		rp.reading.Reset()
		rp.caret = nil
		rp.reading.Dragging = true
	case gfx.PointerMove, gfx.PointerUp, gfx.PointerExit:
		if !rp.reading.Dragging {
			return gfx.EventResult{}
		}
		if event.Kind != gfx.PointerMove {
			rp.reading.Dragging = false
		}
		if event.Kind == gfx.PointerExit {
			return gfx.EventResult{Handled: true}
		}
	default:
		return gfx.EventResult{}
	}
	pt := gfx.Point{X: event.X, Y: event.Y}
	if point, ok := rp.preview.selectionPoint(pt, rp.bodyRect, rp.left, rp.bodyRect.Y+referenceTop-rp.scroll); ok {
		if event.Kind == gfx.PointerDown {
			rp.reading.Source = rp.Source
			rp.reading.Selection.Select(point, point)
			if event.ClickCount >= 2 {
				rp.selectSpan(point, event.ClickCount)
				rp.reading.Dragging = false
			}
		} else {
			rp.reading.Selection.Select(rp.reading.Selection.Anchor, point)
		}
	}
	return gfx.EventResult{Handled: true, Repaint: true, Focus: refPaneBodyID}
}

func (rp *referencePaneState) trackMain(s *model, bounds ui.Rect) {
	if s.mode == splitMode && s.session.Current() != nil {
		a := s.currentReferenceAnchor()
		rp.highlightByte = a.Byte
	}
	cur := s.session.Current()
	if rp.mainID == cur.ID && rp.mainTarget == nil && rp.mainBounds.Width != bounds.Width && s.mode != editMode && s.viewport.PendingAnchor < 0 && !s.historyReveal {
		p := s.currentReferenceAnchor()
		rp.mainTarget = &p
	}
	if rp.mainID != cur.ID {
		rp.mainTarget = nil
	}
	rp.mainBounds = bounds
	rp.mainID = cur.ID
}

func (rp *referencePaneState) restoreMain(s *model, c *gfx.Canvas, bounds ui.Rect) {
	if rp.mainTarget == nil || rp.mainID != s.session.Current().ID {
		return
	}
	target := *rp.mainTarget
	rp.mainTarget = nil
	if s.viewport.PendingAnchor >= 0 {
		return
	}
	s.previewScroll = s.preview.referenceScroll(&s.parsed, target)
	s.preview.ensureVisibleLaidOut(c, s.previewScroll, bounds.Height)
	s.previewScroll = s.preview.referenceScroll(&s.parsed, target)
}

func (p paletteController) openReference() {
	s := p.state
	rp := &s.panels.refPane
	if !rp.open || !s.pendingCompositionFocus().IsZero() {
		return
	}
	dismissOtherPopoversForFileContext(s)
	s.palette = commandPalette{query: text.NewEditor(rp.query), mode: paletteModeReference, returnFocus: refPaneBodyID}
	s.palette.query.SetSelection(text.Range{Start: 0, End: s.palette.query.RuneCount()})
	s.focusRequest = paletteInputID
	s.invalidator.Invalidate()
}

func (p paletteController) filterReference() {
	panel, rp := &p.state.palette, &p.state.panels.refPane
	source := rp.Source
	query := panel.query.String()
	if panel.results != nil && panel.lastQuery == query && panel.referenceSource == rp.Source {
		return
	}
	panel.referenceSource = rp.Source
	rp.query = query
	panel.lastQuery = query
	panel.selected, panel.first, panel.scroll = 0, 0, 0
	panel.entries = nil
	panel.results = []int{}
	add := func(offset int, caption, detail string) {
		panel.results = append(panel.results, len(panel.entries))
		panel.entries = append(panel.entries, paletteEntry{zh: caption, en: caption, category: paletteCatOutline, icon: icons.ReferencePage, detail: detail, run: func() {
			if !rp.open || source != rp.Source {
				return
			}
			prev := rp.position()
			rp.back = &prev
			rp.stopInput()
			rp.target = &chromestate.ReferenceAnchor{Byte: offset}
			rp.reading = chromestate.ReadingSelection{}
			rp.caret = nil
			p.state.invalidator.Invalidate()
		}})
	}
	if query == "" {
		for _, heading := range rp.headings {
			add(heading.Start, heading.Title, "")
		}
		return
	}
	hits, err := docfind.FindRanges(rp.Source, query, false, false, false)
	if err != nil {
		p.state.showToast("匹配过多，请缩小查找范围", "Too many matches. Refine the query.")
		return
	}
	line, from := 1, 0
	for _, hit := range hits {
		line += strings.Count(rp.Source[from:hit[0]], "\n")
		from = hit[0]
		a, b := max(0, from-58), min(len(rp.Source), from+124)
		if k := strings.LastIndexByte(rp.Source[a:from], '\n'); k >= 0 {
			a += k + 1
		}
		if k := strings.IndexByte(rp.Source[from:b], '\n'); k >= 0 {
			b = from + k
		}
		for a < from && !utf8.RuneStart(rp.Source[a]) {
			a++
		}
		for b > from && b < len(rp.Source) && !utf8.RuneStart(rp.Source[b]) {
			b--
		}
		add(from, strings.TrimSpace(rp.Source[a:b]), "L"+strconv.Itoa(line))
	}
}

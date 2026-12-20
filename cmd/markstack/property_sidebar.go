package main

import (
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"markstack/internal/icons"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"markstack/internal/markdownsyntax"
	"markstack/internal/session"
)

var (
	propertyScope    = controlTree.ID(page, "properties-scope")
	propertyBackdrop = controlTree.ID(page, "properties-backdrop")
	propertyDiscard  = controlTree.ID(page, "properties-discard")
)

type propertyEditor struct {
	block   markdownedit.Block
	warning string
}

func propertySidebar(state *model) *sourceLocation {
	if loc := state.sourceLocation; loc != nil && loc.properties != nil {
		return loc
	}
	return nil
}

func openPropertySidebar(s *model) {
	doc := s.session.Current()
	if !s.canFormatMarkdown() || s.sourceLocation != nil && s.sourceLocation.hasDraft() || !s.prepareDocumentNavigation() {
		return
	}
	source := doc.Text()
	meta, ok := markdownsyntax.Metadata(source)
	if !ok {
		return
	}
	blocks := markdownedit.Parse([]byte(source))
	if len(blocks) == 0 || blocks[0].Kind != markdownedit.FrontMatter {
		return
	}
	block := blocks[0]
	if !(activeSurfaceController{state: s}).ActivateExclusive(surfaceSourceLocation) {
		return
	}
	s.sourceLocation = &sourceLocation{
		documentID: doc.ID, source: source,
		blockStart: meta.BodyStart, blockEnd: trimTrailingLineBreak(source, meta.BodyStart, meta.BodyEnd),
		editor: text.NewEditor(block.Visible), properties: &propertyEditor{block: block},
	}
	s.invalidator.Invalidate()
}

func (loc *sourceLocation) applyProperties(s *model) bool {
	d := s.session.Current()
	if !s.canFormatMarkdown() || loc != propertySidebar(s) || d.ID != loc.documentID || d.Text() != loc.source {
		return false
	}
	next, err := markdownedit.Replace([]byte(loc.source), loc.properties.block, strings.ReplaceAll(loc.editor.CommittedString(), "\r\n", "\n"))
	if err != nil {
		loc.properties.warning = s.local("请检查 YAML 属性格式", "Check the YAML properties")
		return false
	}
	for _, p := range command.Diff([]byte(loc.source), next) {
		sel := d.Editor.Selection()
		from, to := d.Editor.RuneIndex(p.Start), d.Editor.RuneIndex(p.End)
		length := utf8.RuneCountInString(p.Text)
		move := func(pos int) int {
			if pos <= from {
				return pos
			}
			if pos < to {
				return from + length
			}
			return pos + length - (to - from)
		}
		after := text.Range{Start: move(sel.Start), End: move(sel.End)}
		if err := d.EditRange(p.Start, p.End, p.Text, session.RangeEditSelection{Before: sel, After: after}); err != nil {
			loc.properties.warning = err.Error()
			return false
		}
	}
	loc.closeProperties(s)
	return true
}

func (loc *sourceLocation) closeProperties(s *model) {
	s.sourceLocation = nil
	s.preview.layoutKey = previewLayoutKey{}
	switch s.mode {
	case readMode:
		s.focusRequest = readModeID
	case renderedMode:
		s.focusRequest = renderedModeID
	default:
		s.deferEditingFocus()
	}
	s.invalidator.Invalidate()
}

func (loc *sourceLocation) dismissProperties(s *model) bool {
	if loc.hasDraft() {
		loc.properties.warning = s.local("请先应用或放弃属性修改", "Apply or discard changes first")
		s.invalidator.Invalidate()
		return false
	}
	loc.closeProperties(s)
	return true
}

func (loc *sourceLocation) paintProperties(s *model, c *gfx.Canvas, pal colors, viewport ui.Rect) {
	c.PushLayer(layerManuscriptBinder)
	c.PushFocusScope(propertyScope)
	defer func() {
		if s.sourceLocation == loc {
			c.TrapFocus(propertyScope)
		}
		c.PopFocusScope()
		c.PopLayer()
	}()
	closeLabel := s.local("关闭", "Close")
	c.Fill(viewport, pal.backdrop)
	c.HitWithOptions(propertyBackdrop, viewport, closeLabel, gfx.HitOptions{Role: gfx.RoleButton, Backdrop: true, SkipFocus: true})
	if c.Clicked(propertyBackdrop) && loc.dismissProperties(s) {
		return
	}
	w := min(450, viewport.Width*.47)
	panel := ui.Rect{X: viewport.Right() - w - 8, Y: viewport.Y + 12, Width: w, Height: viewport.Height - 24}
	loc.rect = panel
	paintPopoverSurface(c, pal, panel)
	c.Label(s.local("文档属性", "Properties"), ui.Rect{X: panel.X + 16, Y: panel.Y + 10, Width: w - 64, Height: 30}, gfx.TextStyle{Size: pal.textSize(15), Weight: gfx.WeightSemibold, Color: pal.ink})
	iconButton(c, sourceLocationCloseID, icons.X, "", closeLabel, ui.Rect{X: panel.Right() - 40, Y: panel.Y + 9, Width: 28, Height: 28}, false, false, pal, func() { loc.dismissProperties(s) })
	if s.sourceLocation == nil {
		return
	}
	cur := s.session.Current()
	conflict := !s.canFormatMarkdown() || cur.ID != loc.documentID || cur.Text() != loc.source
	loc.paintInput(s, c, pal, ui.Rect{X: panel.X + 14, Y: panel.Y + 50, Width: w - 28, Height: panel.Height - 138}, loc.editor.String(), conflict || cur == nil || cur.ReadOnly())
	_, composing := loc.editor.Composition()
	if conflict {
		loc.properties.warning = s.local("原文已更改，请先复制草稿", "Document changed. Copy your draft first.")
	}
	line := ui.Rect{X: panel.X + 14, Y: panel.Bottom() - 82, Width: w - 28, Height: 24}
	c.Label(ellipsize(c, loc.properties.warning, line.Width, 12), line, gfx.TextStyle{Size: 12, Color: pal.warning})
	changed := loc.hasDraft()
	paintStyledButton(c, sourceLocationApplyID, s.local("应用修改", "Apply"), "", gfx.Icon{}, ui.Rect{X: panel.Right() - 114, Y: panel.Bottom() - 46, Width: 100, Height: 32}, btnPrimary, false, !changed || composing || conflict, pal, func() { s.applyBlockSourceDrawer() })
	if changed {
		paintStyledButton(c, propertyDiscard, s.local("放弃修改", "Discard changes"), "", gfx.Icon{}, ui.Rect{X: panel.X + 14, Y: panel.Bottom() - 46, Width: 130, Height: 32}, btnDangerSubtle, false, composing, pal, func() { loc.closeProperties(s) })
	}
	c.SetInitialFocus(blockDrawerInputID)
}

func (d overlayDispatcher) handlePropertyKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	loc := propertySidebar(d.state)
	if loc == nil {
		return gfx.EventResult{}, false
	}
	if !event.Release && event.Key == gfx.KeyEscape {
		if _, composing := loc.editor.Composition(); composing {
			return gfx.EventResult{}, true
		}
		loc.dismissProperties(d.state)
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	return gfx.EventResult{}, true
}

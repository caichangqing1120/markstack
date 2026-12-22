package main

import (
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/editorcore"
	"markstack/internal/icons"
	"markstack/internal/markdownsyntax"
	"markstack/internal/session"
)

type propertyDisplay uint8

const (
	propertiesCompact propertyDisplay = iota
	propertiesExpanded
	propertiesHidden
)

var (
	propertyExpandID  = controlTree.ID(page, "properties-expand")
	propertyHideID    = controlTree.ID(page, "properties-hide")
	propertySidebarID = controlTree.ID(page, "properties-sidebar")
	propertyRestoreID = controlTree.ID(page, "properties-restore")
)

type propertySummary struct {
	title  string
	tags   []string
	toggle editorcore.FrontMatterRow
	line   int
}

func summarizeProperties(body string) propertySummary {
	var summary propertySummary
	line := 0
	for raw := range strings.SplitSeq(body, "\n") {
		prop, ok := editorcore.ParseFrontMatterRow(raw)
		switch {
		case ok && strings.EqualFold(prop.Key, "title"):
			summary.title = prop.Scalar
		case ok && (strings.EqualFold(prop.Key, "tags") || strings.EqualFold(prop.Key, "tag")):
			summary.tags = prop.Pills
		case ok && prop.IsBool && !summary.toggle.IsBool:
			summary.toggle, summary.line = prop, line
		}
		line++
	}
	return summary
}

func bindPropertyControls(s *model, canvas *gfx.Canvas, doc *session.Document, bounds ui.Rect, pal colors) {
	hooks := &s.preview.hooks
	hooks.propertyDisplay = s.cards.metadata[doc.ID]
	hooks.onPropertyDisplay = func(mode propertyDisplay) {
		if s.session.Current() != doc || !s.pendingCompositionFocus().IsZero() || !s.flushCardDraft() {
			return
		}
		if s.cards.metadata == nil {
			s.cards.metadata = make(map[int]propertyDisplay)
		}
		if mode == propertiesCompact {
			delete(s.cards.metadata, doc.ID)
		} else {
			s.cards.metadata[doc.ID] = mode
		}
		if s.mode == readMode {
			s.focusRequest = readModeID
		}
		s.preview.layoutKey = previewLayoutKey{}
		s.invalidator.Invalidate()
	}
	hooks.onEditProperties = nil
	if s.canFormatMarkdown() {
		hooks.onEditProperties = func() {
			if s.session.Current() == doc {
				openPropertySidebar(s)
			}
		}
	}
	if hooks.propertyDisplay != propertiesHidden {
		return
	}
	if _, ok := markdownsyntax.Metadata(doc.Text()); !ok {
		return
	}
	canvas.PushLayer(layerChromeSurface)
	defer canvas.PopLayer()
	r := ui.Rect{X: bounds.Right() - 36, Y: bounds.Y + 2, Width: 24, Height: 24}
	iconButton(canvas, propertyRestoreID, icons.FileText, "", s.local("显示文档属性", "Show document properties"), r, false, false, pal, func() {
		canvas.AfterPaint(func() { hooks.onPropertyDisplay(propertiesCompact) })
	})
}

func (card *markdownCardLayout) paintPropertyHeader(c *gfx.Canvas, view *previewView, box ui.Rect, pal colors) {
	c.PushLayer(layerChromeSurface)
	defer c.PopLayer()
	btn := func(x float32) ui.Rect { return ui.Rect{X: x, Y: box.Y + 4, Width: 26, Height: 26} }
	next, chevron, label := propertiesExpanded, icons.ChevronRight, view.localText("展开文档属性", "Expand document properties")
	if card.propertyDisplay == propertiesExpanded {
		next, chevron, label = propertiesCompact, icons.ChevronDown, view.localText("收起文档属性", "Collapse document properties")
	}
	iconButton(c, propertyExpandID, chevron, "", label, btn(box.X+5), false, false, pal, func() {
		c.AfterPaint(func() { view.hooks.onPropertyDisplay(next) })
	})
	right := box.Right() - 32
	iconButton(c, propertyHideID, icons.X, "", view.localText("隐藏文档属性", "Hide document properties"), btn(right), false, false, pal, func() {
		c.AfterPaint(func() { view.hooks.onPropertyDisplay(propertiesHidden) })
	})
	if view.hooks.onEditProperties != nil {
		right -= 28
		iconButton(c, propertySidebarID, icons.PanelRight, "", view.localText("在侧栏编辑文档属性", "Edit document properties in sidebar"), btn(right), false, false, pal, func() { c.AfterPaint(view.hooks.onEditProperties) })
	}
	start := box.X + 34
	title := card.label
	if right-start < 244 {
		title = view.localText("文档属性", "Properties")
	}
	size := float32(12)
	nameWidth := min(max(0, right-start-4), c.TextWidthWeight(title, size, gfx.WeightSemibold)+4)
	c.Label(ellipsizeWeight(c, title, nameWidth, size, gfx.WeightSemibold), ui.Rect{X: start, Y: box.Y, Width: nameWidth, Height: markdownCardHeader}, gfx.TextStyle{Color: pal.inkSecondary, Size: size, Weight: gfx.WeightSemibold})
	if card.propertyDisplay != propertiesCompact {
		return
	}
	start += nameWidth + 10
	summary := card.propertySummary
	if prop := summary.toggle; prop.IsBool && right-start > 76 {
		val := "false"
		if prop.BoolVal {
			val = "true"
		}
		key := ellipsize(c, prop.Key, min(92, right-start-62), size)
		content := key + " · " + val
		width := min(right-start-3, c.TextWidth(content, size)+15)
		r := ui.Rect{X: right - width - 3, Y: box.Y + 6, Width: width, Height: 22}
		id := frontmatterBoolIDs.At(summary.line)
		ink, fill := pal.muted, pal.well
		if prop.BoolVal || c.Hovered() == id {
			ink, fill = pal.accent, pal.selected
		}
		c.Rounded(r, 10, fill)
		c.LabelCenter(content, r, gfx.TextStyle{Size: size, Color: ink})
		if view.hooks.onToggleFrontBool != nil {
			c.HitWithOptions(id, r, view.localText("切换属性 ", "Toggle property ")+prop.Key, gfx.HitOptions{Role: gfx.RoleCheckbox, Checked: prop.BoolVal})
			if c.FocusVisible() == id {
				c.RoundedBorder(r, 10, 1.5, pal.accent, ui.Color{})
			}
			if c.Clicked(id) {
				c.AfterPaint(func() { view.hooks.onToggleFrontBool(summary.line, prop.Key, !prop.BoolVal) })
			}
		}
		right = r.X - 6
	}
	for _, tag := range summary.tags {
		tag = "#" + strings.TrimPrefix(tag, "#")
		width := c.TextWidth(tag, size) + 12
		if start+width > right {
			break
		}
		rect := ui.Rect{X: start, Y: box.Y + 6, Width: width, Height: 22}
		c.Rounded(rect, 10, pal.selected)
		c.LabelCenter(tag, rect, gfx.TextStyle{Color: pal.accent, Size: size})
		start += width + 5
	}
	if right-start > 30 && summary.title != "" {
		c.Label(ellipsize(c, summary.title, right-start, size), ui.Rect{X: start, Y: box.Y, Width: right - start, Height: markdownCardHeader}, gfx.TextStyle{Color: pal.muted, Size: size})
	}
}

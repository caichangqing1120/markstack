package main

import (
	"context"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/structureview"
	"markstack/internal/chromestate"
	"markstack/internal/docmap"
	"markstack/internal/icons"
	"markstack/internal/imagecodec"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownmedia"
	"markstack/internal/markdownview"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

var (
	refPaneMenuToggleID = controlTree.ID(page, "reference-menu-toggle")
	refPaneMenuID       = controlTree.ID(page, "reference-menu")
	refPaneFindMatchID  = controlTree.ID(page, "reference-find-match")
	refOutlineButtons   = controlTree.Sub(page, controlTree.Name("reference-outline"))
	refSearchButtons    = controlTree.Sub(page, controlTree.Name("reference-workspace-result"))
	refPaletteButtons   = controlTree.Sub(page, controlTree.Name("reference-palette"))
)

func (s *model) showReference(note session.Reference, anchor chromestate.ReferenceAnchor) bool {
	rp := &s.panels.refPane
	if anchor.Byte < 0 || anchor.Byte > len(note.Source) || anchor.Byte < len(note.Source) && !utf8.RuneStart(note.Source[anchor.Byte]) || !rp.begin(s) {
		return false
	}
	rp.show(note, anchor)
	s.invalidator.Invalidate()
	return true
}

func (s *model) referenceDocument(doc *session.Document, at int) bool {
	if doc == nil || doc.Kind != workspace.MarkdownKind || !slices.Contains(s.session.Tabs, doc) {
		return false
	}
	a := chromestate.ReferenceAnchor{Byte: max(0, at)}
	if at < 0 && doc == s.session.Current() {
		a = s.currentReferenceAnchor()
	}
	return s.showReference(session.ReferenceFor(doc), a)
}

func (s *model) referenceLink(link string) bool {
	note, at, err := s.session.ReferenceLink(link)
	if err != nil {
		s.message = s.local("无法在旁边打开该文档或章节", "Cannot open that document or heading alongside")
		s.showToast(s.message, s.message)
		return false
	}
	return s.showReference(note, chromestate.ReferenceAnchor{Byte: at})
}

func (s *model) referenceWorkspaceResult(hit workspace.SearchHit) bool {
	note, at, err := s.session.ReferenceSearchHit(hit)
	if err != nil {
		s.message = s.local("搜索结果已过期，请重新搜索", "Search result is stale; please search again")
		s.showToast(s.message, s.message)
		return false
	}
	return s.showReference(note, chromestate.ReferenceAnchor{Byte: at})
}

func (s *model) referenceFindMatch() bool {
	f := &s.find
	d := s.session.Current()
	if !f.open || d == nil || d.Kind != workspace.MarkdownKind || !f.compositionFocus().IsZero() || !s.pendingCompositionFocus().IsZero() {
		return false
	}
	syncDocumentFind(s)
	if f.index < 0 || f.index >= len(f.matches) || f.engine.Document != d.ID || f.engine.Source != d.CommittedText() {
		return false
	}
	if !s.referenceDocument(d, f.matches[f.index]) {
		return false
	}
	// The normal close action moves the insertion point to the match. Here the
	// match belongs to the reference, so the primary resumes its original view.
	f.open = false
	f.matches, f.visual = nil, nil
	s.sourceLocation.clearIfClean(&s.sourceLocation)
	s.viewport.PendingAnchor = -1
	s.anchor = scrollMotion{}
	if s.mode == editMode {
		d.Editor.SetSelection(f.originSelection)
		s.source.SetScrollY(f.originScroll)
	} else {
		rp := &s.panels.refPane
		anchor := f.origin
		rp.mainTarget, rp.mainID = &anchor, d.ID
	}
	return true
}

func (rp *referencePaneState) menuEntry(s *model, doc *session.Document, path string) fileMenuEntry {
	return fileMenuEntry{option: components.DropdownMenuItem{ID: refPaneMenuID, Label: s.local("在旁边打开", "Open to the Side"), Icon: icons.OpenBeside}, action: func() {
		if doc != nil {
			s.referenceDocument(doc, -1)
		} else {
			s.openPathInReferencePane(path)
		}
	}}
}

// Keep a stable action slot: moving onto the button must not move the row.
func paintSideAction(c *gfx.Canvas, p colors, id gfx.ID, row ui.Rect, hint string, enabled bool, open func()) {
	if row.Width < 16 || row.Height < 16 {
		return
	}
	size := min(float32(22), row.Width, row.Height)
	box := ui.Rect{X: row.Right() - size, Y: row.Y + (row.Height-size)/2, Width: size, Height: size}
	ink := p.muted
	if c.Hovered() == id || c.FocusVisible() == id {
		c.Rounded(box, radiusSM, p.selected)
		ink = p.accent
	}
	if !enabled {
		ink = p.inkDisabled
	}
	c.DrawIcon(icons.OpenBeside, box.Inset(gfx.All((size-14)/2)), ink)
	c.HitWithOptions(id, box, hint, gfx.HitOptions{Role: gfx.RoleButton, Hint: hint, Disabled: !enabled})
	if enabled && c.Clicked(id) {
		c.AfterPaint(open)
	}
}

func (p paletteController) finishBeside(index int) gfx.EventResult {
	panel := p.state.palette
	if index < 0 || index >= len(panel.results) || panel.entries[panel.results[index]].beside == nil {
		return gfx.EventResult{Handled: true}
	}
	res := p.finish(-1)
	panel.entries[panel.results[index]].beside()
	return res
}

// Async work sees an immutable access snapshot, never the primary editor's
// path or its image map. Moving a reference to a new root cancels old work.
func (rp *referencePaneState) syncImages(s *model, source string) bool {
	roots := s.imageHost.cfg.Local.AuthorizedRoots
	old := rp.imageAccess
	changed := old.Path != rp.Path || old.Root != s.session.Root || old.Saved != rp.Saved || !slices.Equal(old.Roots, roots)
	if changed || rp.preview.source != source || rp.preview.layoutKey.width == 0 {
		rp.imageRefs = nil
		var destinations []string
		if markdownmedia.ContainsImageSyntax(source) {
			rp.imageRefs = markdownmedia.ImageReferences([]byte(source))
			seen := map[string]bool{}
			for _, item := range rp.imageRefs {
				dest := item.Destination
				if dest == "" || seen[dest] || markdownmedia.IsRemoteImage(dest) {
					continue
				}
				seen[dest] = true
				destinations = append(destinations, dest)
				if len(destinations) >= maxCachedImageTargets {
					break
				}
			}
		}
		if changed || !slices.Equal(destinations, rp.imageDestinations) {
			rp.imageScan.stop()
			rp.imageCache = nil
			rp.imageDestinations = destinations
			access := markdownmedia.Access{Root: s.session.Root, Path: rp.Path, Saved: rp.Saved, Roots: slices.Clone(roots)}
			rp.imageAccess = access
			if len(destinations) > 0 && access.Path != "" {
				rp.imageScan.start(s.invalidator.Invalidate, func(ctx context.Context) (map[string]imagecodec.Preview, error) {
					return access.ReferenceImages(ctx, destinations, maxCachedDecodedImageBytes), nil
				})
			}
		}
	}
	if result, ready := rp.imageScan.receive(); ready {
		rp.imageCache = result.data
		for _, img := range rp.imageCache {
			rp.preview.asyncImage.player.Bind(img.ID, img.Animation)
		}
		return true
	}
	return changed
}

func (rp *referencePaneState) bitmap(destination string) (gfx.Bitmap, bool) {
	image, ok := rp.imageCache[destination]
	return previewBitmap(image), ok
}

// Retain an editing caret only while its owner block still has the same
// source text. A separately edited section can move the block, never its
// local input selection. Revalidate against the editor's parse at handoff.
func (rp *referencePaneState) rebaseCaret(before string) {
	t := rp.caret
	if t == nil {
		return
	}
	rp.caret = nil
	if t.Index < 0 || t.Index >= len(rp.parsed.Blocks) || t.CrossBlock || t.Virtual != nil || t.Cell >= 0 || t.Selection.Card >= 0 || len(rp.preview.embeds) != 0 {
		return
	}
	block := rp.parsed.Blocks[t.Index]
	if block.Start < 0 || block.End > len(before) || block.End < block.Start {
		return
	}
	pos := chromestate.ReferenceAnchor{Byte: block.Start}
	if pos.Rebase(before, rp.Source) || !strings.HasPrefix(rp.Source[pos.Byte:], before[block.Start:block.End]) {
		return
	}
	delta := pos.Byte - block.Start
	t.Selection.Anchor += delta
	t.Selection.Head += delta
	if t.LinkSourceEnd > 0 {
		t.LinkSourceEnd += delta
	}
	if t.InlineExit > 0 {
		t.InlineExit += delta
	}
	if t.Selection.Validate(rp.Source) == nil {
		rp.caret = t
	}
}

func (rp *referencePaneState) editAt(s *model, doc *session.Document, to chromestate.ReferenceAnchor, target *session.ViewTarget, point *chromestate.TextPoint) {
	s.parseEditableMarkdown(doc.CommittedText())
	blocks := s.parsed.Blocks
	if point != nil && point.Surface < len(blocks) {
		i := point.Surface
		visible := markdownview.Plain(&s.parsed, i)
		if point.Offset <= len(visible) && utf8.ValidString(visible[:point.Offset]) {
			s.focusRequest = s.activateRendered(i).Focus
			if s.rich.active && s.rich.index == i && s.rich.input.String() == visible {
				s.rich.input.MoveTo(utf8.RuneCountInString(visible[:point.Offset]), false)
			}
			return
		}
	}
	if target != nil {
		if target.Virtual == nil && !target.CrossBlock && target.Cell < 0 && target.Selection.Card < 0 {
			target.Index = sort.Search(len(blocks), func(i int) bool { return blocks[i].End >= target.Selection.Head })
		}
		if target.Index < len(blocks) && s.restoreViewTarget(*target) {
			return
		}
	}
	if to.Inside != 0 {
		return
	}
	idx := sort.Search(len(blocks), func(i int) bool { return blocks[i].End > to.Byte })
	if idx >= len(blocks) {
		return
	}
	switch blocks[idx].Kind {
	case markdown.Paragraph, markdown.Heading, markdown.Item:
		s.focusRequest = s.activateRendered(idx).Focus
	}
}

// Restore a selection only if both ends are still on the page. The user may
// have scrolled the reference to a different section since leaving the editor.
func (rp *referencePaneState) visibleCaret() *session.ViewTarget {
	t := rp.caret
	if t == nil || rp.target != nil || len(rp.preview.blocks) == 0 || rp.bodyRect.Height <= 0 {
		return nil
	}
	for _, at := range []int{t.Selection.Anchor, t.Selection.Head} {
		offset := rp.preview.embeds.PreviewOffset(at)
		index := sort.Search(len(rp.parsed.Blocks), func(i int) bool { return rp.parsed.Blocks[i].End >= offset })
		if index >= len(rp.preview.blocks) {
			return nil
		}
		b := &rp.preview.blocks[index]
		y := referenceTop + b.top - rp.scroll
		if b.folded || b.lazyPending || y >= rp.bodyRect.Height || y+b.height <= 0 {
			return nil
		}
		if y < 0 || y+b.height > rp.bodyRect.Height {
			if t.Virtual != nil || t.Cell >= 0 || t.CrossBlock {
				return nil
			}
			value := markdownview.Plain(&rp.parsed, index)
			for _, pos := range []int{t.InputSelection.Start, t.InputSelection.End} {
				caret, ok := b.view.CaretAt(byteOffsetOfRune(value, pos))
				if !ok || caret.Y < rp.bodyRect.Y || caret.Y >= rp.bodyRect.Bottom() {
					return nil
				}
			}
		}
	}
	return t
}

var mapControls = controlTree.Sub(page, controlTree.Name("document-map"))
var outlineMapID = controlTree.ID(page, "outline-document-map")

func (rp *referencePaneState) toggleMap(s *model) {
	if rp.chart != nil {
		s.closeReferencePane()
		return
	}
	if !s.labEnabled(labDocumentMap) || !rp.begin(s) {
		return
	}
	rp.stopInput()
	rp.chart = &mapPanel{Panel: structureview.Panel{BodyID: refPaneBodyID, Controls: mapControls}, prior: rp.layout, resume: rp.open}
	rp.layout = chromestate.ReferenceLayout{Leading: true, Horizontal: .43}
	rp.open = true
	s.invalidator.Invalidate()
}

func (rp *referencePaneState) restoreReference() bool {
	if rp.chart == nil {
		return false
	}
	resume := rp.chart.resume
	rp.layout, rp.chart = rp.chart.prior, nil
	return resume
}

func (rp *referencePaneState) paintMap(s *model, c *gfx.Canvas, p colors, bounds ui.Rect) {
	chart, d, owner := rp.chart, s.session.Current(), syncLongDocument(s)
	if owner == nil || !s.labEnabled(labDocumentMap) {
		s.closeReferencePane()
		return
	}
	if owner.mapView == nil {
		owner.mapView = &docmap.View{}
	}
	if chart.owner != d.ID || chart.View != owner.mapView {
		chart.Cancel()
		chart.owner, chart.View = d.ID, owner.mapView
	}
	chart.Layout(bounds)
	rp.bodyRect = chart.Body
	v, src := chart.View, d.CommittedText()
	var headings []markdownview.Entry
	var blocks []markdownedit.Block
	if v.Needs(src, d.Title) {
		panel := &s.outlinePanel
		panel.indexParsed(d.ID, src, s.preview.outlineDocument(d.ID, src, s.mode, &s.parsed))
		headings = panel.Entries
		if v.Lists {
			if s.preview.source == src && s.preview.sourceBlocks != nil {
				blocks = s.preview.sourceBlocks
			} else {
				blocks = markdownedit.Parse([]byte(src))
			}
		}
	}
	v.Sync(src, d.Title, headings, blocks, s.outlinePosition(), chart.Body.Width, chart.Body.Height)
	chart.Paint(c, structureview.Look{Paper: p.background, Bar: p.bar, Ink: p.ink, Muted: p.muted, Line: p.border, Accent: p.accent, Hover: p.hover, Dark: s.dark}, s.effectiveLocale())
	// Accessibility presses arrive directly in the click pass, without a
	// pointer pair. Ignore pointer clicks already handled by Panel.Pointer.
	if id, ok := c.ClickedIn(mapControls); ok && c.ClickedByKey(mapControls.At(id)) {
		c.AfterPaint(func() {
			if rp.chart != chart || chart.View != v || s.session.Current() != d || d.CommittedText() != src || !s.pendingCompositionFocus().IsZero() {
				return
			}
			result := rp.mapAction(s, chart.Activate(id))
			if !result.Focus.IsZero() {
				s.focusRequest = result.Focus
			}
			s.invalidator.Invalidate()
		})
	}

}

func (rp *referencePaneState) mapAction(s *model, a structureview.Action) gfx.EventResult {
	if a.Kind == structureview.Ignore {
		return gfx.EventResult{}
	}
	if focus := s.pendingCompositionFocus(); !focus.IsZero() {
		return gfx.EventResult{Handled: true, Focus: focus}
	}
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: refPaneBodyID}
	chart, doc := rp.chart, s.session.Current()
	if chart == nil || doc == nil || doc.ID != chart.owner || chart.View.Source != doc.CommittedText() {
		return result
	}
	switch a.Kind {
	case structureview.Close:
		s.closeReferencePane()
		result.Focus = s.focusRequest
	case structureview.Resume:
		result.Focus = (eventRouter{state: s}).activeEditorFocus()
	case structureview.Jump, structureview.Back:
		from := longDocumentCaret(s, doc)
		if a.Kind == structureview.Jump {
			a.Offset = chart.View.WritingPosition(a.Offset)
		}
		if a.Kind == structureview.Back {
			at, ok := chart.View.Back()
			if !ok {
				return result
			}
			a.Offset = at
		}
		if revealExperienceOffset(s, a.Offset) {
			if a.Kind == structureview.Jump {
				chart.View.Remember(from, a.Offset)
			}
			result.Focus = s.focusRequest
		}
	}
	return result
}

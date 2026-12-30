package main

import (
	"sort"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"

	"markstack/internal/chromestate"
	"markstack/internal/imagecodec"
	"markstack/internal/markdownmedia"
	"markstack/internal/markdownview"
	"markstack/internal/session"
	"markstack/internal/viewportmotion"
	"markstack/internal/workspace"
)

var (
	refPaneOpenTabID = controlTree.ID(page, "ref-pane-open-tab")
	refPaneCloseID   = controlTree.ID(page, "ref-pane-close")
	refPaneLinks     = controlTree.Sub(page, controlTree.Name("ref-pane-links"))
)

type referencePaneState struct {
	chart *mapPanel
	open  bool
	session.Reference
	root               string
	imageScan          panelScan[map[string]imagecodec.Preview]
	imageAccess        markdownmedia.Access
	imageDestinations  []string
	imageCache         map[string]imagecodec.Preview
	imageRefs          []markdownmedia.ImageReference
	layout             chromestate.ReferenceLayout
	target             *chromestate.ReferenceAnchor
	back               *chromestate.ReferenceAnchor
	left               float32
	landing            *chromestate.ReferenceAnchor
	dropActive         bool
	geometry           chromestate.ReferenceGeometry
	bounds, mainBounds ui.Rect
	windowWidth        float32
	mainTarget         *chromestate.ReferenceAnchor
	highlightByte      int
	mainID             int
	restoreSplit       bool
	reading            chromestate.ReadingSelection
	glide              viewportmotion.Controller
	bar                components.ScrollAreaGeometry
	grab               *float32
	caret              *session.ViewTarget
	query              string
	headings           []markdownview.Entry
	scroll             float32
	extent             float32
	rect               ui.Rect
	bodyRect           ui.Rect
	parsed             markdown.Document
	preview            previewView
}

// A block and its relative screen position survive a width change, unlike
// an absolute scroll pixel or a ratio of the complete document height.
func (v *previewView) referenceAnchor(parsed *markdown.Document, y float32) chromestate.ReferenceAnchor {
	n := min(len(v.blocks), len(parsed.Blocks))
	if n == 0 {
		return chromestate.ReferenceAnchor{}
	}
	i := max(0, sort.Search(n, func(i int) bool { return v.blocks[i].top > y })-1)
	b := &v.blocks[i]
	offset, exact := v.embeds.SourceOffset(parsed.Blocks[i].Start)
	inside := 0
	if !exact && offset >= 0 {
		inside = parsed.Blocks[i].Start - v.embeds.PreviewOffset(offset)
	}
	return chromestate.ReferenceAnchor{Byte: max(0, offset), Inside: inside, Fraction: (y - b.top) / max(1, b.height)}
}
func (v *previewView) referenceScroll(parsed *markdown.Document, a chromestate.ReferenceAnchor) float32 {
	n := min(len(v.blocks), len(parsed.Blocks))
	if n == 0 {
		return 0
	}
	offset := v.embeds.PreviewOffset(a.Byte)
	if a.Inside > 0 {
		if raw, exact := v.embeds.SourceOffset(offset + a.Inside); !exact && raw == a.Byte {
			offset += a.Inside
		}
	}
	i := sort.Search(n, func(i int) bool { return parsed.Blocks[i].End > offset })
	if i == n {
		i--
	}
	b := &v.blocks[i]
	if a.Fraction == 0 && offset > parsed.Blocks[i].Start && b.height > 2*b.lineHeight {
		a.Fraction = min(1, float32(offset-parsed.Blocks[i].Start)/float32(max(1, parsed.Blocks[i].End-parsed.Blocks[i].Start)))
	}
	return b.top + a.Fraction*max(1, b.height)
}
func (state *model) currentReferenceAnchor() chromestate.ReferenceAnchor {
	if state.mode == editMode {
		if at, ok := state.source.OffsetAtY(state.source.ScrollY()); ok {
			return chromestate.ReferenceAnchor{Byte: at}
		}
	}
	return state.preview.referenceAnchor(&state.parsed, state.previewScroll)
}
func (rp *referencePaneState) position() chromestate.ReferenceAnchor {
	if rp.target != nil {
		return *rp.target
	}
	// The final section may be too short to reach the top of the viewport.
	// Preserve its exact destination for Edit here and for subsequent reflow.
	if rp.landing != nil && rp.scroll == rp.extent {
		return *rp.landing
	}
	return rp.preview.referenceAnchor(&rp.parsed, rp.scroll)
}
func (rp *referencePaneState) show(note session.Reference, where chromestate.ReferenceAnchor) {
	rp.restoreReference()
	same := rp.Document == note.Document && (note.Document != nil || rp.Path == note.Path)
	if rp.open && same {
		prev := rp.position()
		rp.back = &prev
	} else {
		rp.back = nil
	}
	if !same {
		rp.preview.layoutKey = previewLayoutKey{}
	}
	rp.open = true
	rp.stopInput()
	rp.reading = chromestate.ReadingSelection{}
	rp.caret = nil
	if !same {
		rp.query = ""
	}
	rp.Reference = note
	rp.target = &where
}
func (rp *referencePaneState) begin(s *model) bool {
	cur := s.session.Current()
	if cur == nil || s.session.Pending() != nil || !s.pendingCompositionFocus().IsZero() {
		return false
	}
	if s.mode == splitMode {
		if !s.prepareDocumentNavigation() {
			return false
		}
		s.cmdReg().setViewMode(renderedMode)
		if s.mode != renderedMode {
			return false
		}
		rp.restoreSplit = true
	}
	rp.root = s.session.Root
	if !rp.open && s.mode != editMode && s.preview.documentID == cur.ID && len(s.preview.blocks) > 0 {
		anchor := s.currentReferenceAnchor()
		rp.mainID, rp.mainTarget = cur.ID, &anchor
	}
	if focus := (eventRouter{state: s}).activeEditorFocus(); !focus.IsZero() {
		s.focusRequest = focus
		s.focusReset = false
	}
	return true
}

func (state *model) toggleReferencePane() {
	rp := &state.panels.refPane
	if rp.open {
		state.closeReferencePane()
		return
	}
	if rp.Document != nil || rp.Path != "" {
		refreshed, err := rp.Reference.Reopen(state.session)
		if err != nil {
			state.message = err.Error()
			state.showToast(state.message, state.message)
			return
		}
		if !rp.begin(state) {
			return
		}
		anchor := rp.position()
		anchor.Rebase(rp.Source, refreshed.Source)
		rp.show(refreshed, anchor)
		state.invalidator.Invalidate()
		return
	}
	state.pinCurrentToReferencePane()
}

func (rp *referencePaneState) clear() {
	rp.restoreReference()
	rp.imageScan.stop()
	*rp = referencePaneState{layout: rp.layout}
}

func (state *model) pinCurrentToReferencePane() {
	rp := &state.panels.refPane
	if !rp.begin(state) {
		return
	}
	cur := state.session.Current()
	if rp.Document == cur {
		if rp.open {
			state.closeReferencePane()
			return
		}
		rp.open = true
	} else {
		rp.show(session.ReferenceFor(cur), state.currentReferenceAnchor())
	}
	state.invalidator.Invalidate()
}

func (state *model) openPathInReferencePane(absPath string) bool {
	note, err := state.session.ReadReference(absPath, state.session.Root)
	if err != nil {
		state.message = err.Error()
		return false
	}
	return state.showReference(note, chromestate.ReferenceAnchor{})
}

func (state *model) closeReferencePane() {
	rp := &state.panels.refPane
	if !rp.open || !state.pendingCompositionFocus().IsZero() {
		return
	}
	if rp.restoreReference() {
		state.focusRequest = (eventRouter{state: state}).activeEditorFocus()
		state.invalidator.Invalidate()
		return
	}
	rp.open = false
	rp.dropActive = false
	rp.stopInput()
	rp.imageScan.stop()
	rp.imageDestinations = nil
	rp.imageCache = nil
	rp.imageRefs = nil
	anchor := rp.position()
	rp.target = &anchor
	rp.headings = nil
	rp.preview = previewView{}
	rp.parsed = markdown.Document{}
	if focus := (eventRouter{state: state}).activeEditorFocus(); !focus.IsZero() {
		state.focusRequest = focus
		state.focusReset = false
	}
	rp.reading = chromestate.ReadingSelection{}
	rp.rect, rp.bodyRect = ui.Rect{}, ui.Rect{}
	if rp.restoreSplit {
		rp.restoreSplit = false
		if state.mode == renderedMode {
			state.cmdReg().setViewMode(splitMode)
		}
	}
	state.invalidator.Invalidate()
}

func (state *model) activateReferencePaneTab() {
	rp := &state.panels.refPane
	current := state.session.Current()
	if !rp.open || current == nil || current.Kind != workspace.MarkdownKind || current.ReadOnly() || !state.prepareDocumentNavigation() {
		return
	}
	from, to := state.currentReferenceAnchor(), rp.position()
	prior := session.ReferenceFor(current)
	var remembered *session.ViewTarget
	if state.mode == renderedMode {
		target := state.captureViewTarget(current)
		if target.Index >= 0 {
			remembered = &target
		}
	}
	if err := state.session.ActivateReference(rp.Reference); err != nil {
		state.message = state.local("参考文档已变化或不可编辑，请重新打开", "Reference changed or cannot be edited. Reopen it.")
		state.showToast(state.message, state.message)
		return
	}
	next := state.session.Current()
	target := rp.visibleCaret()
	point := rp.editPoint()
	if next.CommittedText() != rp.Source {
		to.Rebase(rp.Source, next.CommittedText())
		target, point = nil, nil
	}
	if next != current {
		state.retainSingleDocumentTabs()
		state.resetDocumentView()
		if state.preferences.SingleDocumentMode && !prior.Refresh(state.session) {
			if prior.Path == "" {
				state.closeReferencePane()
				return
			}
			prior = prior.Detached(state.session.Root)
		}
	} else {
		(activeSurfaceController{state: state}).DeactivateAll()
		state.reading = chromestate.ReadingSelection{}
	}
	if state.mode == editMode && !next.ReadOnly() {
		state.cmdReg().setViewMode(renderedMode)
	}
	state.viewport.Stop()
	state.viewport.PendingAnchor = -1
	state.anchor = scrollMotion{}
	state.writing = writingMotion{}
	state.historyReveal = false
	rp.show(prior, from)
	rp.back = nil
	rp.layout.Leading = !rp.layout.Leading
	rp.caret = remembered
	rp.mainTarget, rp.mainID = &to, next.ID
	if state.mode == renderedMode {
		rp.editAt(state, next, to, target, point)
	}
	state.invalidator.Invalidate()
}

func (rp *referencePaneState) paintCurrentHighlight(c *gfx.Canvas, body, clip ui.Rect, left float32, pal colors) {
	if !rp.open || rp.target != nil {
		return
	}
	at := rp.position().Byte
	for i, b := range rp.parsed.Blocks {
		if i < len(rp.preview.blocks) && b.Start <= at && at <= b.End {
			r := ui.Rect{X: left + 4, Y: body.Y + referenceTop - rp.scroll + rp.preview.blocks[i].top, Width: max(0, body.Width-8), Height: rp.preview.blocks[i].height}
			if r.Y+r.Height > clip.Y && r.Y < clip.Bottom() {
				c.Rounded(r.Inset(gfx.All(2)), 4, pal.accent.WithAlpha(.08))
			}
			return
		}
	}
}
func (state *model) paintReferencePane(canvas *gfx.Canvas, theme ui.Theme, palette colors, bounds ui.Rect) {
	rp := &state.panels.refPane
	rp.rect = bounds
	if rp.chart != nil {
		rp.paintMap(state, canvas, palette, bounds)
		return
	}
	rp.advance(canvas, state.viewport.Enabled)
	anchor := rp.position()
	before := rp.Source
	if !rp.Refresh(state.session) {
		rp.clear()
		state.invalidator.Invalidate()
		return
	}
	if before != rp.Source {
		rp.stopInput()
		rp.reading = chromestate.ReadingSelection{}
		rp.rebaseCaret(before)
		if anchor.Rebase(before, rp.Source) {
			state.showToast("原段落已变动，已定位到附近正文", "The paragraph changed. Showing nearby text.")
		}
		if rp.back != nil {
			rp.back.Rebase(before, rp.Source)
		}
	}

	appearance := state.markdownAppearance(palette)
	rp.preview.appearance = appearance
	pagePal := appearance.palette
	canvas.Fill(bounds, pagePal.background)

	body := bounds
	body.Y += referenceHeader
	body.Height -= referenceHeader
	if rp.bodyRect != body {
		rp.stopInput()
	}
	rp.bodyRect = body
	if body.Width < 60 || body.Height < 40 {
		return
	}
	left, colW := state.markdownColumn(body)
	rp.left = left
	readSize := float32(state.preferences.ReadingSize)
	lineH := state.preferences.BodyLineHeight(readSize)
	expandedSrc := rp.Source
	rp.preview.embeds = nil
	if state.session.Root != "" && strings.Contains(rp.Source, "![[") {
		root, rel := workspace.DocumentReferenceRoot(state.session.Root, rp.Path)
		expanded, mapping := workspace.ExpandTransclusionsMapped(root, rel, []byte(rp.Source), 3)
		expandedSrc = string(expanded)
		rp.preview.embeds = mapping
	}
	id := 0
	if rp.Document != nil {
		id = rp.Document.ID
	}
	key := rp.preview.typographyKey(state, canvas, id, rp.Path, expandedSrc, colW, readSize, readMode, -1, false)
	imagesChanged := rp.syncImages(state, expandedSrc)
	if imagesChanged || rp.preview.layoutKey != key {
		if rp.preview.source != expandedSrc || rp.preview.layoutKey.width == 0 {
			rp.reading.Reset()
			rp.preview.formulas, rp.preview.displayMath = markdownview.Parse(&rp.parsed, expandedSrc, true)
			rp.preview.centeredHeadings = markdownview.CenteredHeadings(&rp.parsed, expandedSrc)
			var headings markdownview.Outline
			if expandedSrc == rp.Source {
				headings.Rebuild(rp.Source, &rp.parsed)
			} else {
				headings.Rebuild(rp.Source, nil)
			}
			rp.headings = headings.Entries
		}
		rp.preview.documentID = id
		rp.preview.night = state.dark
		rp.preview.readingTheme = state.preferences.ReadingTheme
		rp.preview.mode = readMode
		rp.preview.passiveImages = true
		rp.preview.editingInline = -1 // Read-only preview has no active editor, including the first block.
		rp.preview.source = expandedSrc
		if rp.Document != nil && expandedSrc == rp.Document.Text() {
			rp.preview.lists.Bind(&rp.parsed, rp.Document.ListView(state.settingsStore, state.preferences, nil))
		} else {
			rp.preview.lists.Bind(&rp.parsed, nil)
		}
		rp.preview.topOffset = 0
		rp.preview.hooks.local, rp.preview.hooks.locale = state.local, string(state.effectiveLocale())
		var images map[int]markdownPreviewImage
		var mixed map[int][]inlinePreviewPart
		if len(rp.imageRefs) != 0 {
			images = make(map[int]markdownPreviewImage)
			mixed = make(map[int][]inlinePreviewPart)
			state.mapPreviewImages(&rp.parsed, expandedSrc, rp.imageRefs, rp.bitmap, false, images, mixed)
		}
		rp.preview.Layout(canvas, state.markdownStyle(readSize, lineH), &rp.parsed, colW, images, mixed, nil)
		rp.preview.layoutKey = key
	}

	rp.scroll = rp.preview.referenceScroll(&rp.parsed, anchor)
	if rp.target != nil || rp.landing != nil {
		rp.landing = nil
		if anchor.Byte > 0 && anchor.Fraction == 0 {
			rp.landing = &anchor
		}
	}
	rp.target = nil
	rp.preview.ensureVisibleLaidOut(canvas, rp.scroll, body.Height)
	rp.extent = max(0, rp.preview.Height()+referenceTop+18-body.Height)
	rp.scroll = max(0, min(rp.preview.referenceScroll(&rp.parsed, anchor), rp.extent))
	rp.paintHeader(state, canvas, palette, bounds, true)
	clip := rp.inputBounds()
	// Keep the row before a directly requested chapter out of its top margin.
	if rp.landing != nil && rp.scroll > 0 && rp.scroll < rp.extent && body.Height > referenceTop*3 {
		clip.Y += referenceTop - 2
		clip.Height -= referenceTop - 2
	}
	canvas.Clip(clip)
	look := components.MarkdownLookFor(theme)
	look.Text = pagePal.ink
	look.Muted = pagePal.muted
	look.Link = appearance.link
	look.CodeFill = appearance.codeFill
	look.InlineCodeFill = appearance.inlineCodeBackground
	look.Line = pagePal.border
	appearance.applyCodeLook(&look, state.dark)
	rp.preview.reuse.readingCanvas = canvas
	paint := components.MarkdownPaint{X: left, Y: body.Y + referenceTop - rp.scroll, Clip: clip, Look: look, Links: refPaneLinks}
	hit := clip
	if rp.extent > 0 {
		hit.Width -= referenceTrackWidth
	}
	canvas.HitWithOptions(refPaneBodyID, hit, state.local("参考正文，只读", "Reference text, read-only"), gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorText})
	rp.paintCurrentHighlight(canvas, body, clip, left, pagePal)
	if !rp.reading.Selection.Empty() {
		paint.Look.Selection = palette.accent.WithAlpha(0.25)
		selection := readingHighlight(&rp.reading)
		rp.preview.PaintSelectionRange(canvas, paint, &selection)
	} else {
		rp.preview.Paint(canvas, paint)
	}
	canvas.Unclip()
	rp.paintScrollbar(canvas, theme, state.local("滚动参考栏", "Scroll reference"))
	if rp.dropActive {
		hint := state.local("拖入一份 Markdown，在此查阅", "Drop one Markdown file to read here")
		canvas.PushLayer(layerChromeSurface)
		canvas.RoundedBorder(body.Inset(gfx.All(4)), radiusCard, 1.5, palette.accent, palette.selected.WithAlpha(.92))
		canvas.LabelCenter(ellipsize(canvas, hint, body.Width-24, 13), body, gfx.TextStyle{Size: 13, Weight: gfx.WeightMedium, Color: palette.accent})
		canvas.PopLayer()
	}
}

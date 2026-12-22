package main

import (
	"os"
	"path/filepath"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/markdownview"
	"markstack/internal/workspace"
)

var (
	refPaneOpenTabID = controlTree.ID(page, "ref-pane-open-tab")
	refPaneCloseID   = controlTree.ID(page, "ref-pane-close")
	refPaneLinks     = controlTree.Sub(page, controlTree.Name("ref-pane-links"))
)

type referencePaneState struct {
	open        bool
	path        string
	title       string
	source      string
	scroll      float32
	extent      float32
	rect        ui.Rect
	bodyRect    ui.Rect
	parsed      markdown.Document
	preview     previewView
	layoutHash  string
	layoutW     float32
	layoutSize  float32
	layoutDark  bool
	layoutFont  string
	layoutThm   string
	layoutFonts fontLayoutIdentity
}

func (state *model) pinCurrentToReferencePane() {
	cur := state.session.Current()
	if cur == nil {
		return
	}
	rp := &state.panels.refPane
	title := cur.Title
	if title == "" && cur.Path != "" {
		title = filepath.Base(cur.Path)
	}
	if title == "" {
		title = state.local("未命名参考", "Untitled Reference")
	}
	samePinned := rp.open && ((cur.Path != "" && rp.path == cur.Path) || (cur.Path == "" && rp.path == "" && rp.title == title))
	if samePinned {
		rp.open = false
		rp.path = ""
		rp.title = ""
		rp.source = ""
		msg := state.local("已关闭左侧对照栏", "Closed Reference Split")
		state.message = msg
		state.showToast(msg, msg)
		state.invalidator.Invalidate()
		return
	}
	rp.open = true
	rp.path = cur.Path
	rp.title = title
	rp.source = cur.Text()
	rp.scroll = 0
	rp.layoutHash = ""
	msg := state.local("已固定到左侧对照栏：", "Pinned to Reference Split: ") + rp.title
	state.message = msg
	state.showToast(msg, msg)
	state.invalidator.Invalidate()
}

func (state *model) openPathInReferencePane(absPath string) bool {
	if absPath == "" {
		return false
	}
	clean := workspace.CleanResolvedPath(absPath)
	for _, tab := range state.session.Tabs {
		if tab.Path != "" && workspace.CleanResolvedPath(tab.Path) == clean {
			rp := &state.panels.refPane
			rp.open = true
			rp.path = clean
			rp.title = filepath.Base(clean)
			rp.source = tab.Text()
			rp.scroll = 0
			rp.layoutHash = ""
			state.invalidator.Invalidate()
			return true
		}
	}
	raw, err := os.ReadFile(clean)
	if err != nil || len(raw) > 8<<20 || !utf8.Valid(raw) {
		return false
	}
	rp := &state.panels.refPane
	rp.open = true
	rp.path = clean
	rp.title = filepath.Base(clean)
	rp.source = string(raw)
	rp.scroll = 0
	rp.layoutHash = ""
	state.invalidator.Invalidate()
	return true
}

func (state *model) closeReferencePane() {
	state.panels.refPane.open = false
	state.panels.refPane.rect = ui.Rect{}
	state.panels.refPane.bodyRect = ui.Rect{}
	state.invalidator.Invalidate()
}

func (state *model) activateReferencePaneTab() {
	if state.panels.refPane.path == "" {
		return
	}
	if state.prepareDocumentNavigation() && state.openFile(state.panels.refPane.path) {
		state.deferEditingFocus()
	}
}

func (state *studioPanelsState) onReferencePaneScroll(event gfx.ScrollEvent) gfx.EventResult {
	rp := &state.refPane
	if !rp.open {
		return gfx.EventResult{}
	}
	pt := ui.Point{X: event.X, Y: event.Y}
	if !contains(rp.rect, pt) {
		return gfx.EventResult{}
	}
	if rp.extent <= 0 {
		return gfx.EventResult{Handled: true}
	}
	next := max(0, min(rp.extent, rp.scroll+event.StepY(28)))
	changed := next != rp.scroll
	rp.scroll = next
	return gfx.EventResult{Handled: true, Repaint: changed}
}

func (state *model) paintReferencePane(canvas *gfx.Canvas, theme ui.Theme, palette colors, bounds ui.Rect) {
	rp := &state.panels.refPane
	rp.rect = bounds
	local := state.local

	// Live-sync source if the referenced file is currently open in a tab.
	if rp.path != "" {
		for _, tab := range state.session.Tabs {
			if tab.Path != "" && workspace.CleanResolvedPath(tab.Path) == rp.path {
				rp.source = tab.Text()
				break
			}
		}
	}

	appearance := state.markdownAppearance(palette)
	rp.preview.appearance = appearance
	pagePal := appearance.palette
	canvas.Fill(bounds, pagePal.background)

	headerH := float32(34)
	header := ui.Rect{X: bounds.X, Y: bounds.Y, Width: bounds.Width, Height: headerH}
	canvas.Fill(header, palette.bar)
	canvas.Fill(ui.Rect{X: bounds.X, Y: bounds.Y + headerH, Width: bounds.Width, Height: 1}, palette.border)

	canvas.DrawIcon(icons.BookOpen, ui.Rect{X: header.X + 12, Y: header.Y + 9, Width: 15, Height: 15}, palette.accent)
	closeRect := ui.Rect{X: header.Right() - 32, Y: header.Y + 5, Width: 24, Height: 24}
	iconButton(canvas, refPaneCloseID, icons.X, "", local("关闭对照栏", "Close reference pane"), closeRect, false, false, palette, state.closeReferencePane)

	openBtnW := float32(0)
	if rp.path != "" && workspace.KindOf(rp.path) != workspace.UnsupportedKind {
		openBtnW = 68
		openRect := ui.Rect{X: closeRect.X - openBtnW - 6, Y: header.Y + 5, Width: openBtnW, Height: 24}
		paintStyledButton(canvas, refPaneOpenTabID, local("打开编辑", "Edit"), local("在右侧编辑器打开此参考文档", "Open reference note in main editor"), gfx.Icon{}, openRect, btnSecondary, false, false, palette, state.activateReferencePaneTab)
	}

	titleW := max(24, closeRect.X-openBtnW-12-(header.X+33))
	badgeTitle := local("对照 · ", "Ref · ") + rp.title
	canvas.Label(ellipsizeWeight(canvas, badgeTitle, titleW, palette.textSize(12), gfx.WeightSemibold), ui.Rect{
		X: header.X + 33, Y: header.Y + 7, Width: titleW, Height: 20,
	}, gfx.TextStyle{Size: palette.textSize(12), Weight: gfx.WeightSemibold, Color: palette.ink})

	body := ui.Rect{X: bounds.X, Y: bounds.Y + headerH + 1, Width: bounds.Width, Height: max(0, bounds.Height-headerH-1)}
	rp.bodyRect = body
	if body.Width < 60 || body.Height < 40 {
		return
	}

	padX := float32(24)
	colW := max(80, body.Width-2*padX)
	readSize := float32(state.preferences.ReadingSize)
	lineH := state.preferences.BodyLineHeight(readSize)
	expandedSrc := state.session.ExpandPathTransclusions(rp.path, rp.source)
	fonts := state.fontLayoutIdentity(canvas)
	if rp.layoutHash != expandedSrc || rp.layoutW != colW || rp.layoutSize != readSize || rp.layoutDark != state.dark || rp.layoutFont != state.preferences.BodyFont || rp.layoutThm != state.preferences.ReadingTheme || rp.layoutFonts != fonts || rp.preview.hooks.locale != string(state.effectiveLocale()) {
		rp.preview.formulas, rp.preview.displayMath = markdownview.Parse(&rp.parsed, expandedSrc, true)
		rp.preview.night = state.dark
		rp.preview.readingTheme = state.preferences.ReadingTheme
		rp.preview.mode = readMode
		rp.preview.source = expandedSrc
		rp.preview.topOffset = 0
		rp.preview.hooks.local, rp.preview.hooks.locale = state.local, string(state.effectiveLocale())
		rp.preview.Layout(canvas, state.markdownStyle(readSize, lineH), &rp.parsed, colW, nil, nil, nil)
		rp.layoutHash = expandedSrc
		rp.layoutW = colW
		rp.layoutSize = readSize
		rp.layoutDark = state.dark
		rp.layoutFont = state.preferences.BodyFont
		rp.layoutThm = state.preferences.ReadingTheme
		rp.layoutFonts = fonts
	}

	totalH := rp.preview.Height() + 36
	rp.extent = max(0, totalH-body.Height)
	rp.scroll = min(rp.scroll, rp.extent)

	canvas.Clip(body)
	defer canvas.Unclip()
	rp.preview.ensureVisibleLaidOut(canvas, rp.scroll, body.Height)
	look := components.MarkdownLookFor(theme)
	look.Text = pagePal.ink
	look.Muted = pagePal.muted
	look.Link = appearance.link
	look.CodeFill = appearance.codeFill
	look.InlineCodeFill = appearance.inlineCodeBackground
	look.Line = pagePal.border
	appearance.applyCodeLook(&look, state.dark)
	rp.preview.Paint(canvas, components.MarkdownPaint{
		X: body.X + padX, Y: body.Y + 18 - rp.scroll, Clip: body, Look: look, Links: refPaneLinks,
	})
}

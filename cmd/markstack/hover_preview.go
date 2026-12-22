package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/markdownsyntax"
	"markstack/internal/markdownview"
	"markstack/internal/workspace"
)

var (
	hoverPreviewSplitID = controlTree.ID(page, "hover-preview-split")
	hoverPreviewOpenID  = controlTree.ID(page, "hover-preview-open")
	hoverPreviewCloseID = controlTree.ID(page, "hover-preview-close")
	hoverPreviewLinks   = controlTree.Sub(page, controlTree.Name("hover-preview-links"))
)

type hoverPreviewState struct {
	open           bool
	destination    string
	absPath        string
	title          string
	excerpt        string
	anchorRect     ui.Rect
	cardRect       ui.Rect
	scroll         float32
	extent         float32
	parsed         markdown.Document
	preview        previewView
	layoutHash     string
	layoutW        float32
	layoutSize     float32
	layoutFonts    fontLayoutIdentity
	layoutDark     bool
	lastFailedDest string
	lastFailedRoot string
	lastFailedDoc  string
	lastFailedAt   time.Time
}

func (state *model) closeHoverPreview() {
	if !state.panels.hoverPreview.open {
		return
	}
	state.panels.hoverPreview.open = false
	state.panels.hoverPreview.destination = ""
	state.panels.hoverPreview.cardRect = ui.Rect{}
	state.invalidator.Invalidate()
}

func (state *model) showHoverPreviewForLink(destination string, anchor ui.Rect) bool {
	if strings.TrimSpace(destination) == "" {
		return false
	}
	hp := &state.panels.hoverPreview
	if hp.open && hp.destination == destination && hp.anchorRect == anchor {
		return true
	}
	curPath := ""
	if cur := state.session.Current(); cur != nil {
		curPath = cur.Path
	}
	isSameDocFragment := strings.HasPrefix(destination, "#")
	if !isSameDocFragment && hp.lastFailedDest == destination && hp.lastFailedRoot == state.session.Root &&
		hp.lastFailedDoc == curPath && time.Since(hp.lastFailedAt) < 2*time.Second {
		return false
	}
	title, excerpt, absPath, ok := state.resolveLinkPreviewContent(destination)
	if !ok || strings.TrimSpace(excerpt) == "" {
		if !isSameDocFragment {
			hp.lastFailedDest = destination
			hp.lastFailedRoot = state.session.Root
			hp.lastFailedDoc = curPath
			hp.lastFailedAt = time.Now()
		}
		return false
	}
	hp.lastFailedDest = ""
	hp.open = true
	hp.destination = destination
	hp.absPath = absPath
	hp.title = title
	hp.excerpt = excerpt
	hp.anchorRect = anchor
	hp.scroll = 0
	hp.layoutHash = ""
	state.invalidator.Invalidate()
	return true
}

func (state *model) resolveLinkPreviewContent(destination string) (title, excerpt, absPath string, ok bool) {
	cur := state.session.Current()
	if cur == nil || cur.Kind != workspace.MarkdownKind {
		return "", "", "", false
	}
	parsed, local := workspace.MarkdownLinkURL(destination)
	if !local || parsed == nil {
		return "", "", "", false
	}

	// Same-document footnote or heading fragment
	if parsed.Path == "" && parsed.Fragment != "" {
		src := cur.Text()
		if fnBody, fnTitle, found := extractFootnoteExcerpt(src, parsed.Fragment); found {
			return fnTitle, fnBody, cur.Path, true
		}
		if sec, found := workspace.ExtractMarkdownSection(src, parsed.Fragment); found {
			return "#" + parsed.Fragment, trimPreviewLines(sec, 18), cur.Path, true
		}
		return "", "", "", false
	}

	if state.session.Root == "" {
		return "", "", "", false
	}
	var relPath string
	if strings.HasPrefix(destination, workspace.WikiLinkSchemePrefix) {
		fromRel := ""
		if cur.Path != "" {
			if r, err := filepath.Rel(workspace.CleanResolvedPath(state.session.Root), workspace.CleanResolvedPath(cur.Path)); err == nil && filepath.IsLocal(r) {
				fromRel = filepath.ToSlash(r)
			}
		}
		resolved, found := workspace.ResolveWikiLinkTarget(state.session.Root, fromRel, parsed.Path)
		if !found {
			return "", "", "", false
		}
		relPath = filepath.FromSlash(resolved)
	} else {
		r, err := workspace.RelativeMarkdownPath(state.session.Root, cur.Path, parsed.Path)
		if err != nil {
			return "", "", "", false
		}
		relPath = r
	}

	fullPath := filepath.Join(state.session.Root, relPath)
	var body string
	for _, tab := range state.session.Tabs {
		if tab.Path != "" && workspace.CleanResolvedPath(tab.Path) == workspace.CleanResolvedPath(fullPath) {
			body = tab.Text()
			break
		}
	}
	if body == "" {
		info, statErr := os.Stat(fullPath)
		if statErr != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
			return "", "", "", false
		}
		raw, err := os.ReadFile(fullPath)
		if err != nil || len(raw) > 1<<20 || !utf8.Valid(raw) {
			return "", "", "", false
		}
		body = string(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")))
	}

	clean := strings.TrimSpace(string(markdownsyntax.StripMetadata([]byte(body))))
	noteName := strings.TrimSuffix(filepath.Base(fullPath), filepath.Ext(fullPath))
	if parsed.Fragment != "" {
		if fnBody, fnTitle, found := extractFootnoteExcerpt(clean, parsed.Fragment); found {
			return noteName + " · " + fnTitle, fnBody, fullPath, true
		}
		if sec, found := workspace.ExtractMarkdownSection(clean, parsed.Fragment); found {
			return noteName + " § " + parsed.Fragment, trimPreviewLines(sec, 18), fullPath, true
		}
	}
	if clean == "" {
		clean = state.local("（空白笔记）", "(Empty note)")
	}
	return noteName, trimPreviewLines(clean, 18), fullPath, true
}

func extractFootnoteExcerpt(src, fragment string) (body, title string, ok bool) {
	label := strings.TrimSpace(fragment)
	label = strings.TrimPrefix(label, "fn:")
	label = strings.TrimPrefix(label, "fn-")
	label = strings.TrimPrefix(label, "^")
	if label == "" {
		return "", "", false
	}
	prefix := "[^" + label + "]:"
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(strings.ToLower(trimmed), strings.ToLower(prefix)) {
			var out []string
			first := strings.TrimSpace(trimmed[len(prefix):])
			if first != "" {
				out = append(out, first)
			}
			for j := i + 1; j < len(lines); j++ {
				next := lines[j]
				if strings.HasPrefix(next, "    ") || strings.HasPrefix(next, "\t") {
					out = append(out, strings.TrimSpace(next))
				} else {
					break
				}
			}
			return strings.Join(out, "\n"), "[^" + label + "]", len(out) > 0
		}
	}
	return "", "", false
}

func trimPreviewLines(s string, maxLines int) string {
	lines := strings.Split(strings.ReplaceAll(strings.TrimSpace(s), "\r\n", "\n"), "\n")
	if len(lines) <= maxLines {
		return strings.Join(lines, "\n")
	}
	return strings.Join(lines[:maxLines], "\n") + "\n\n…"
}

func (state *model) onHoverPreviewPointer(event gfx.PointerEvent) gfx.EventResult {
	if event.Kind != gfx.PointerMove {
		return gfx.EventResult{}
	}
	pt := ui.Point{X: event.X, Y: event.Y}
	hp := &state.panels.hoverPreview
	if hp.open {
		if contains(hp.cardRect.Inset(gfx.All(-6)), pt) || contains(hp.anchorRect.Inset(gfx.All(-6)), pt) {
			return gfx.EventResult{}
		}
	}
	if event.Modifiers&primaryModifier() != 0 && !state.settingsOpen && !state.panels.vaultGraph.open && !state.panels.presentation.open && state.palette.query == nil {
		for _, hit := range state.previewLinkHits {
			if contains(hit.bounds, pt) {
				if state.showHoverPreviewForLink(hit.destination, hit.bounds) {
					return gfx.EventResult{Repaint: true}
				}
			}
		}
		if dest := state.markdownLinkAt(event); dest != "" {
			anchor := ui.Rect{X: event.X - 16, Y: event.Y - 10, Width: 32, Height: 20}
			if state.showHoverPreviewForLink(dest, anchor) {
				return gfx.EventResult{Repaint: true}
			}
		}
	}
	if hp.open {
		state.closeHoverPreview()
		return gfx.EventResult{Repaint: true}
	}
	return gfx.EventResult{}
}

func (state *studioPanelsState) onHoverPreviewScroll(event gfx.ScrollEvent) gfx.EventResult {
	hp := &state.hoverPreview
	if !hp.open || !contains(hp.cardRect, ui.Point{X: event.X, Y: event.Y}) {
		return gfx.EventResult{}
	}
	if hp.extent <= 0 {
		return gfx.EventResult{Handled: true}
	}
	next := max(0, min(hp.extent, hp.scroll+event.StepY(24)))
	changed := next != hp.scroll
	hp.scroll = next
	return gfx.EventResult{Handled: true, Repaint: changed}
}

func (state *model) paintHoverPagePreview(canvas *gfx.Canvas, theme ui.Theme, palette colors, viewport ui.Rect) {
	hp := &state.panels.hoverPreview
	if !hp.open {
		hp.cardRect = ui.Rect{}
		return
	}
	local := state.local
	canvas.PushLayer(layerHoverPreview)
	defer canvas.PopLayer()

	w := min(float32(390), max(float32(250), viewport.Width-28))
	h := min(float32(250), max(float32(160), viewport.Height-40))
	x := max(viewport.X+12, min(hp.anchorRect.X, viewport.Right()-w-12))
	y := hp.anchorRect.Bottom() + 6
	if y+h > viewport.Bottom()-12 {
		y = max(viewport.Y+12, hp.anchorRect.Y-h-6)
	}
	card := ui.Rect{X: x, Y: y, Width: w, Height: h}
	hp.cardRect = card

	paintPopoverSurface(canvas, palette, card)

	headerH := float32(32)
	header := ui.Rect{X: card.X, Y: card.Y, Width: card.Width, Height: headerH}
	canvas.DrawIcon(icons.BookOpen, ui.Rect{X: header.X + 10, Y: header.Y + 9, Width: 14, Height: 14}, palette.accent)

	closeRect := ui.Rect{X: header.Right() - 28, Y: header.Y + 4, Width: 24, Height: 24}
	iconButton(canvas, hoverPreviewCloseID, icons.X, "", local("关闭预览", "Close preview"), closeRect, false, false, palette, state.closeHoverPreview)

	rightEdge := closeRect.X - 4
	if hp.absPath != "" {
		openCaption, splitCaption := local("打开", "Open"), local("对照", "Split")
		openWidth := max(float32(44), canvas.TextWidthWeight(openCaption, palette.textSize(12), gfx.WeightMedium)+20)
		splitWidth := max(float32(44), canvas.TextWidthWeight(splitCaption, palette.textSize(12), gfx.WeightMedium)+20)
		openRect := ui.Rect{X: rightEdge - openWidth, Y: header.Y + 5, Width: openWidth, Height: 22}
		splitRect := ui.Rect{X: openRect.X - splitWidth - 4, Y: header.Y + 5, Width: splitWidth, Height: 22}
		dest := hp.destination
		absTarget := hp.absPath
		button(canvas, hoverPreviewOpenID, openCaption, openRect, false, palette, func() {
			state.closeHoverPreview()
			state.followMarkdownLink(dest)
		})
		button(canvas, hoverPreviewSplitID, splitCaption, splitRect, false, palette, func() {
			state.closeHoverPreview()
			state.openPathInReferencePane(absTarget)
		})
		rightEdge = splitRect.X - 6
	}

	titleW := max(40, rightEdge-(header.X+28))
	canvas.Label(ellipsizeWeight(canvas, hp.title, titleW, 12, gfx.WeightSemibold), ui.Rect{
		X: header.X + 28, Y: header.Y + 6, Width: titleW, Height: 20,
	}, gfx.TextStyle{Size: 12, Weight: gfx.WeightSemibold, Color: palette.ink})
	canvas.Fill(ui.Rect{X: card.X, Y: header.Bottom(), Width: card.Width, Height: 1}, palette.border)

	body := ui.Rect{X: card.X + 12, Y: header.Bottom() + 6, Width: card.Width - 24, Height: max(20, card.Height-headerH-12)}
	readSize := float32(13.5)
	lineH := float32(21)
	dark := effectiveDarkMode(state)
	fonts := state.fontLayoutIdentity(canvas)
	if hp.layoutHash != hp.excerpt || hp.layoutW != body.Width || hp.layoutSize != readSize || hp.layoutDark != dark || hp.layoutFonts != fonts || hp.preview.hooks.locale != string(state.effectiveLocale()) {
		appearance := state.markdownAppearance(palette)
		hp.preview.appearance = appearance
		hp.preview.formulas, hp.preview.displayMath = markdownview.Parse(&hp.parsed, hp.excerpt, true)
		hp.preview.night = dark
		hp.preview.readingTheme = state.preferences.ReadingTheme
		hp.preview.mode = readMode
		hp.preview.source = hp.excerpt
		hp.preview.topOffset = 0
		hp.preview.hooks.local, hp.preview.hooks.locale = state.local, string(state.effectiveLocale())
		hp.preview.Layout(canvas, state.markdownStyle(readSize, lineH), &hp.parsed, body.Width, nil, nil, nil)
		hp.layoutHash = hp.excerpt
		hp.layoutW = body.Width
		hp.layoutSize = readSize
		hp.layoutDark = dark
		hp.layoutFonts = fonts
	}
	hp.extent = max(0, hp.preview.Height()+8-body.Height)
	hp.scroll = min(hp.scroll, hp.extent)

	canvas.Clip(body)
	defer canvas.Unclip()
	hp.preview.ensureVisibleLaidOut(canvas, hp.scroll, body.Height)
	appearance := state.markdownAppearance(palette)
	look := components.MarkdownLookFor(theme)
	look.Text = palette.ink
	look.Muted = palette.muted
	look.Link = appearance.link
	look.CodeFill = appearance.codeFill
	look.InlineCodeFill = appearance.inlineCodeBackground
	look.Line = palette.border
	appearance.applyCodeLook(&look, dark)
	hp.preview.Paint(canvas, components.MarkdownPaint{
		X: body.X, Y: body.Y - hp.scroll, Clip: body, Look: look, Links: hoverPreviewLinks,
	})
}

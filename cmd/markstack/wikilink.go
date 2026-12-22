package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"

	"markstack/cmd/markstack/editoradapter"
	"markstack/internal/editing"
	"markstack/internal/editorcore"
	"markstack/internal/icons"
	"markstack/internal/markdownedit/command"
	"markstack/internal/workspace"
)

var (
	wikiLinkPopupScope = controlTree.ID(page, "wikilink-popup-scope")
	wikiLinkBackdropID = controlTree.ID(page, "wikilink-backdrop")
	wikiLinkRows       = controlTree.Sub(page, controlTree.Name("wikilink-row"))
)

type wikiLinkState struct {
	open       bool
	docID      int
	targetMode string // "rich", "source", or "table"
	query      string
	matches    []workspace.WikilinkCandidate
	selected   int
}

func (state *model) activeWikiLinkInput() (*text.Editor, string) {
	cur := state.session.Current()
	if cur == nil || cur.Kind != workspace.MarkdownKind || cur.ReadOnly() {
		return nil, ""
	}
	if state.mode == renderedMode {
		if state.table.active && state.table.input != nil {
			return state.table.input, "table"
		}
		if state.rich.active && state.rich.input != nil {
			return state.rich.input, "rich"
		}
	}
	if state.mode == editMode || state.mode == splitMode {
		return editoradapter.Native(cur.Editor), "source"
	}
	return nil, ""
}

func (state *model) closeWikiLink() {
	state.wikiLink = wikiLinkState{}
}

func (state *model) openWikiLinkPicker() {
	state.updateWikiLinkMatches("")
	state.wikiLink.open = len(state.wikiLink.matches) > 0
	if cur := state.session.Current(); cur != nil {
		state.wikiLink.docID = cur.ID
	}
	state.invalidator.Invalidate()
}

func (state *model) checkWikiLinkTrigger() {
	cur := state.session.Current()
	ed, targetMode := state.activeWikiLinkInput()
	if cur == nil || ed == nil {
		if state.wikiLink.open {
			state.closeWikiLink()
		}
		return
	}
	if _, composing := ed.Composition(); composing {
		return
	}
	val := ed.CommittedString()
	sel := ed.Selection()
	caretRune := min(sel.Start, sel.End)
	caretByte := ed.ByteOffset(caretRune)
	query, _, _, ok := editorcore.ParseWikilinkLineTrigger(val, caretByte)
	if !ok {
		if state.wikiLink.open {
			state.closeWikiLink()
		}
		return
	}
	state.wikiLink.docID = cur.ID
	state.wikiLink.targetMode = targetMode
	state.updateWikiLinkMatches(query)
	state.wikiLink.open = len(state.wikiLink.matches) > 0
}

func (state *model) updateWikiLinkMatches(query string) {
	var matches []workspace.WikilinkCandidate
	if state.session.Root != "" {
		if daemon := workspace.PeekVaultDaemon(state.session.Root); daemon != nil {
			if snap := daemon.Snapshot(); snap != nil && snap.Ready {
				matches = snap.MatchWikilinks(query, 12)
			}
		}
	}
	if matches == nil {
		all := state.workspaceMarkdownRelatives()
		readFile := func(rel string) ([]byte, error) {
			if state.session.Root == "" {
				return nil, os.ErrNotExist
			}
			return os.ReadFile(filepath.Join(state.session.Root, filepath.FromSlash(rel)))
		}
		matches = workspace.MatchWikilinkCandidates(all, query, readFile, 12)
	}
	state.wikiLink.query = query
	state.wikiLink.matches = matches
	if state.wikiLink.selected >= len(matches) {
		state.wikiLink.selected = max(0, len(matches)-1)
	}
}

func (state *model) workspaceMarkdownRelatives() []string {
	if state.session.Root == "" {
		return nil
	}
	if daemon := workspace.PeekVaultDaemon(state.session.Root); daemon != nil {
		if snap := daemon.Snapshot(); snap != nil && snap.Ready {
			out := snap.NoteRelatives()
			if len(state.session.Nodes) > 0 {
				var seenExtra map[string]struct{}
				added := false
				for _, node := range state.session.Nodes {
					if node.Dir || !workspace.IsMarkdown(node.Path) {
						continue
					}
					rel, err := filepath.Rel(state.session.Root, node.Path)
					if err != nil || !filepath.IsLocal(rel) {
						continue
					}
					relSlash := filepath.ToSlash(rel)
					if _, ok := snap.Notes[relSlash]; ok {
						continue
					}
					if seenExtra == nil {
						seenExtra = make(map[string]struct{}, 4)
					}
					if _, dup := seenExtra[relSlash]; dup {
						continue
					}
					seenExtra[relSlash] = struct{}{}
					out = append(out, relSlash)
					added = true
				}
				if added {
					sort.Strings(out)
				}
			}
			return out
		}
	}
	var out []string
	for _, node := range state.session.Nodes {
		if node.Dir {
			continue
		}
		if workspace.IsMarkdown(node.Path) {
			if rel, err := filepath.Rel(state.session.Root, node.Path); err == nil && filepath.IsLocal(rel) {
				out = append(out, filepath.ToSlash(rel))
			}
		}
	}
	sort.Strings(out)
	return out
}

func (state *model) applyWikiLinkSelection(index int) bool {
	if index < 0 || index >= len(state.wikiLink.matches) {
		state.closeWikiLink()
		return false
	}
	candidate := state.wikiLink.matches[index]
	targetRel := candidate.RelPath
	cur := state.session.Current()
	ed, targetMode := state.activeWikiLinkInput()
	if cur == nil || ed == nil {
		state.closeWikiLink()
		return false
	}

	if candidate.CreateNew && state.session.Root != "" {
		newAbs := filepath.Join(evalPathClean(state.session.Root), filepath.FromSlash(targetRel))
		if dir := filepath.Dir(newAbs); dir != "." {
			_ = os.MkdirAll(dir, 0750)
		}
		title := strings.TrimSuffix(filepath.Base(targetRel), filepath.Ext(targetRel))
		if _, err := os.Stat(newAbs); os.IsNotExist(err) {
			_ = os.WriteFile(newAbs, []byte("# "+title+cur.Newline()+cur.Newline()), 0640)
			state.refresh()
		}
	}

	linkDest := targetRel
	if cur.Path != "" && state.session.Root != "" {
		curDir := evalPathClean(filepath.Dir(cur.Path))
		rootClean := evalPathClean(state.session.Root)
		targetAbs := filepath.Join(rootClean, filepath.FromSlash(targetRel))
		if rel, err := filepath.Rel(curDir, targetAbs); err == nil {
			linkDest = filepath.ToSlash(rel)
		}
	}
	title := strings.TrimSuffix(filepath.Base(targetRel), filepath.Ext(targetRel))
	mdLink := ""
	if state.preferences.WikiLinkStyle == "wikilink" {
		targetNoExt := strings.TrimSuffix(filepath.ToSlash(targetRel), filepath.Ext(targetRel))
		shortOK := false
		if state.session.Root != "" {
			if resolved, ok := workspace.ResolveWikiLinkTarget(state.session.Root, "", title); ok && resolved == filepath.ToSlash(targetRel) {
				shortOK = true
			}
		}
		wlCore := targetNoExt
		if shortOK {
			wlCore = title
		}
		if candidate.Heading != "" {
			wlCore += "#" + candidate.Heading
		}
		mdLink = "[[" + wlCore + "]]"
	} else {
		linkDest = escapeMarkdownRelPath(filepath.ToSlash(linkDest))
		if candidate.Heading != "" {
			linkDest += "#" + workspace.HeadingAnchor(candidate.Heading)
			title += " › " + candidate.Heading
		}
		mdLink = "[" + title + "](" + linkDest + ")"
	}

	val := ed.String()
	selInput := ed.Selection()
	caretRune := min(selInput.Start, selInput.End)
	if targetMode == "source" {
		_, startByte, caretByte, trigOK := workspace.ParseWikilinkTrigger(val, caretRune)
		if !trigOK {
			startByte = byteOffsetOfRune(val, caretRune)
			caretByte = startByte
		}
		_ = cur.EditRange(startByte, caretByte, mdLink)
		state.closeWikiLink()
		return true
	}
	if targetMode == "table" {
		_, startByte, caretByte, trigOK := workspace.ParseWikilinkTrigger(val, caretRune)
		if !trigOK {
			startByte = byteOffsetOfRune(val, caretRune)
			caretByte = startByte
		}
		startR := utf8.RuneCountInString(val[:startByte])
		endR := utf8.RuneCountInString(val[:caretByte])
		ed.SetSelection(text.Range{Start: startR, End: endR})
		ed.Insert(mdLink)
		syncTableCell(state, cur)
		state.closeWikiLink()
		return true
	}
	srcSel, ok := state.markdownCommandSelection(vivaapp.TextEvent{})
	if !ok {
		state.closeWikiLink()
		return false
	}
	startOffset := srcSel.Head
	if _, startByte, caretByte, trigOK := workspace.ParseWikilinkTrigger(val, caretRune); trigOK {
		triggerLen := caretByte - startByte
		startOffset = max(state.rich.block.Start, srcSel.Head-triggerLen)
	}
	replaceSel := editing.TextSelection(startOffset, srcSel.Head)
	r := command.InsertText([]byte(cur.Text()), replaceSel, mdLink, cur.Newline())
	applyMarkdownCommandWithSelection(state, replaceSel, r, false)
	state.closeWikiLink()
	return true
}

func (state *wikiLinkState) wikiLinkReturnFocus() gfx.ID {
	switch state.targetMode {
	case "source":
		return sourceID
	case "table":
		return tableInputID
	default:
		return richInputID
	}
}

func (state *model) onWikiLinkKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if !state.wikiLink.open || event.Release {
		return gfx.EventResult{}, false
	}
	retFocus := state.wikiLink.wikiLinkReturnFocus()
	switch event.Key {
	case gfx.KeyEscape:
		state.closeWikiLink()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: retFocus}, true
	case gfx.KeyUp:
		if state.wikiLink.selected > 0 {
			state.wikiLink.selected--
		}
		return gfx.EventResult{Handled: true, Repaint: true, Focus: retFocus}, true
	case gfx.KeyDown:
		if state.wikiLink.selected+1 < len(state.wikiLink.matches) {
			state.wikiLink.selected++
		}
		return gfx.EventResult{Handled: true, Repaint: true, Focus: retFocus}, true
	case gfx.KeyEnter, gfx.KeyTab:
		state.applyWikiLinkSelection(state.wikiLink.selected)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: retFocus}, true
	}
	return gfx.EventResult{}, false
}

func (state *model) paintWikiLinkPopup(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	w := &state.wikiLink
	if !w.open || len(w.matches) == 0 || state.mode == readMode {
		return
	}
	cur := state.session.Current()
	if cur == nil || cur.ID != w.docID {
		state.closeWikiLink()
		return
	}
	const rowH = float32(28)
	const pad = float32(6)
	maxShow := min(len(w.matches), 8)
	surfaceW := state.previewRect.Width
	anchorX := state.previewRect.X + 44
	anchorY := state.previewRect.Y + 120
	if w.targetMode == "source" && state.sourceRect.Width > 0 {
		surfaceW = state.sourceRect.Width
		anchorX = state.sourceRect.X + 32
		anchorY = state.sourceRect.Y + 80
		if caret, ok := state.source.CaretBounds(); ok && caret.Width >= 0 {
			anchorX = caret.X
			anchorY = caret.Y + caret.Height + 6
		}
	} else if w.targetMode == "table" && state.table.active {
		if caret, ok := state.table.CaretBounds(); ok && caret.Width >= 0 {
			anchorX = caret.X
			anchorY = caret.Y + caret.Height + 6
		}
	} else if caret, ok := state.rich.CaretBounds(); ok && caret.Width >= 0 {
		anchorX = caret.X
		anchorY = caret.Y + caret.Height + 6
	}
	boxW := min(float32(360), max(200, surfaceW-48))
	boxH := float32(maxShow)*rowH + 2*pad
	x := max(viewport.X+12, min(anchorX, viewport.X+viewport.Width-boxW-12))
	y := anchorY
	if y+boxH > viewport.Y+viewport.Height-28 {
		if caret, ok := state.rich.CaretBounds(); ok && caret.Y-6-boxH >= viewport.Y+topBarHeight {
			y = caret.Y - 6 - boxH
		} else {
			y = max(viewport.Y+topBarHeight+12, viewport.Y+viewport.Height-boxH-28)
		}
	}
	box := ui.Rect{X: x, Y: y, Width: boxW, Height: boxH}

	canvas.PushLayer(layerWikiLinkPopup)
	canvas.PushFocusScope(wikiLinkPopupScope)
	defer func() {
		canvas.PopFocusScope()
		canvas.PopLayer()
	}()
	canvas.HitWithOptions(wikiLinkBackdropID, viewport, state.local("关闭双链菜单", "Close link menu"), gfx.HitOptions{Role: gfx.RoleButton, Backdrop: true, SkipFocus: true})
	if canvas.Clicked(wikiLinkBackdropID) {
		state.closeWikiLink()
		return
	}
	paintPopoverSurface(canvas, palette, box)
	for i := 0; i < maxShow; i++ {
		cand := w.matches[i]
		row := ui.Rect{X: box.X + pad, Y: box.Y + pad + float32(i)*rowH, Width: box.Width - 2*pad, Height: rowH - 2}
		id := wikiLinkRows.At(i)
		labelColor := palette.ink
		icon := icons.FileText
		iconColor := palette.muted
		if cand.CreateNew {
			icon = icons.FilePlus2
		}
		if i == w.selected || canvas.Hovered() == id {
			canvas.Rounded(row, radiusSM, palette.selected)
			labelColor = palette.accent
			iconColor = palette.accent
		}
		text := cand.Display
		if cand.CreateNew {
			text = state.local("新建并链接 ", "Create & link ") + cand.Display
		}
		canvas.DrawIcon(icon, ui.Rect{X: row.X + 8, Y: row.Y + 6, Width: 14, Height: 14}, iconColor)
		canvas.Label(ellipsize(canvas, text, row.Width-34, state.preferences.UISize(12)), ui.Rect{X: row.X + 28, Y: row.Y, Width: row.Width - 34, Height: row.Height}, gfx.TextStyle{Size: state.preferences.UISize(12), Color: labelColor})
		canvas.HitWithOptions(id, row, text, gfx.HitOptions{Role: gfx.RoleButton, Selected: i == w.selected})
		if canvas.Clicked(id) {
			idx := i
			canvas.AfterPaint(func() { state.applyWikiLinkSelection(idx) })
		}
	}
}

func evalPathClean(p string) string {
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return filepath.Clean(resolved)
	}
	return filepath.Clean(p)
}

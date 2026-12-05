package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/editing"
	"markstack/internal/icons"
	"markstack/internal/markdownedit/command"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

var (
	wikiLinkPopupScope = controlTree.ID(page, "wikilink-popup-scope")
	wikiLinkBackdropID = controlTree.ID(page, "wikilink-backdrop")
	wikiLinkRows       = controlTree.Sub(page, controlTree.Name("wikilink-row"))
)

type wikiLinkState struct {
	open     bool
	docID    int
	query    string
	matches  []workspace.WikilinkCandidate
	selected int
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
	if cur == nil || cur.Kind != workspace.MarkdownKind || cur.ReadOnly() || state.mode != renderedMode || !state.rich.active || state.rich.input == nil {
		return
	}
	if _, composing := state.rich.input.Composition(); composing {
		return
	}
	val := state.rich.input.String()
	sel := state.rich.input.Selection()
	caretRune := min(sel.Start, sel.End)
	query, _, _, ok := workspace.ParseWikilinkTrigger(val, caretRune)
	if !ok {
		if state.wikiLink.open {
			state.closeWikiLink()
		}
		return
	}
	state.wikiLink.docID = cur.ID
	state.updateWikiLinkMatches(query)
	state.wikiLink.open = len(state.wikiLink.matches) > 0
}

func (state *model) updateWikiLinkMatches(query string) {
	all := state.workspaceMarkdownRelatives()
	readFile := func(rel string) ([]byte, error) {
		if state.session.Root == "" {
			return nil, os.ErrNotExist
		}
		return os.ReadFile(filepath.Join(state.session.Root, filepath.FromSlash(rel)))
	}
	matches := workspace.MatchWikilinkCandidates(all, query, readFile, 12)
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
	var out []string
	for _, node := range state.session.Nodes {
		if len(out) >= 400 {
			break
		}
		if node.Dir {
			continue
		}
		if workspace.IsMarkdown(node.Path) {
			if rel, err := filepath.Rel(state.session.Root, node.Path); err == nil && filepath.IsLocal(rel) {
				out = append(out, filepath.ToSlash(rel))
			}
		}
	}
	if len(out) == 0 {
		_ = filepath.WalkDir(state.session.Root, func(path string, d os.DirEntry, err error) error {
			if err != nil || len(out) >= 400 {
				return nil
			}
			if d.IsDir() {
				if strings.HasPrefix(d.Name(), ".") && path != state.session.Root {
					return filepath.SkipDir
				}
				return nil
			}
			if workspace.IsMarkdown(path) {
				if rel, err := filepath.Rel(state.session.Root, path); err == nil && filepath.IsLocal(rel) {
					out = append(out, filepath.ToSlash(rel))
				}
			}
			return nil
		})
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
	if cur == nil || cur.ReadOnly() || state.mode != renderedMode || !state.rich.active || state.rich.input == nil {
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
		if candidate.Heading != "" {
			linkDest += "#" + workspace.HeadingAnchor(candidate.Heading)
			title += " › " + candidate.Heading
		}
		mdLink = "[" + title + "](" + linkDest + ")"
	}

	val := state.rich.input.String()
	selInput := state.rich.input.Selection()
	caretRune := min(selInput.Start, selInput.End)
	srcSel, ok := state.markdownCommandSelection(app.TextEvent{})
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
	state.applyMarkdownCommand(replaceSel, r, true)
	state.closeWikiLink()
	return true
}

func (state *model) onWikiLinkKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if !state.wikiLink.open || event.Release {
		return gfx.EventResult{}, false
	}
	switch event.Key {
	case gfx.KeyEscape:
		state.closeWikiLink()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}, true
	case gfx.KeyUp:
		if state.wikiLink.selected > 0 {
			state.wikiLink.selected--
		}
		return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}, true
	case gfx.KeyDown:
		if state.wikiLink.selected+1 < len(state.wikiLink.matches) {
			state.wikiLink.selected++
		}
		return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}, true
	case gfx.KeyEnter, gfx.KeyTab:
		state.applyWikiLinkSelection(state.wikiLink.selected)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}, true
	}
	return gfx.EventResult{}, false
}

func (state *model) paintWikiLinkPopup(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	w := &state.wikiLink
	if !w.open || len(w.matches) == 0 || state.mode != renderedMode {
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
	boxW := min(float32(360), max(200, state.previewRect.Width-48))
	boxH := float32(maxShow)*rowH + 2*pad

	anchorX := state.previewRect.X + 44
	anchorY := state.previewRect.Y + 120
	if caret, ok := state.rich.CaretBounds(); ok && caret.Width >= 0 {
		anchorX = caret.X
		anchorY = caret.Y + caret.Height + 6
	}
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

	canvas.PushLayer(11)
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
		canvas.Label(ellipsize(canvas, text, row.Width-34, state.uiSize(12)), ui.Rect{X: row.X + 28, Y: row.Y, Width: row.Width - 34, Height: row.Height}, gfx.TextStyle{Size: state.uiSize(12), Color: labelColor})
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

// rewriteWorkspaceMarkdownLinks updates relative Markdown links across the
// workspace whenever a Markdown file is renamed inside state.session.Root.
func (state *model) rewriteWorkspaceMarkdownLinks(oldAbsPath, newAbsPath string) {
	root := evalPathClean(state.session.Root)
	if root == "" || !workspace.IsMarkdown(oldAbsPath) || !workspace.IsMarkdown(newAbsPath) {
		return
	}
	files := state.workspaceMarkdownRelatives()
	oldClean := evalPathClean(oldAbsPath)
	newClean := evalPathClean(newAbsPath)

	openByPath := make(map[string]int, len(state.session.Tabs))
	for i, tab := range state.session.Tabs {
		if tab.Path != "" {
			openByPath[evalPathClean(tab.Path)] = i
		}
	}

	for _, rel := range files {
		docAbs := filepath.Clean(filepath.Join(root, filepath.FromSlash(rel)))
		var content string
		openIdx, isOpen := openByPath[docAbs]
		if isOpen {
			content = state.session.Tabs[openIdx].Text()
		} else {
			raw, err := os.ReadFile(docAbs)
			if err != nil || len(raw) > 2<<20 || !utf8.Valid(raw) {
				continue
			}
			content = string(raw)
		}
		if !hasLocalMarkdownLinkCandidate(content) {
			continue
		}
		var parsedLinks localMarkdownLinks
		parsedLinks.update(content)
		var patches []session.Patch
		docDir := filepath.Dir(docAbs)
		for _, lnk := range parsedLinks.links {
			parsed, local := markdownLinkURL(lnk.destination)
			if !local || parsed.Path == "" {
				continue
			}
			resolved := filepath.Clean(filepath.Join(docDir, filepath.FromSlash(parsed.Path)))
			if resolved != oldClean {
				continue
			}
			nextRel, err := filepath.Rel(docDir, newClean)
			if err != nil {
				continue
			}
			nextDest := filepath.ToSlash(nextRel)
			if parsed.Fragment != "" {
				nextDest += "#" + parsed.Fragment
			}
			if nextDest == lnk.destination {
				continue
			}
			// Find destination slice right after "](" inside [lnk.closing : lnk.end]
			if strings.HasPrefix(lnk.destination, wikiLinkSchemePrefix) {
				continue
			}
			sub := content[lnk.closing:lnk.end]
			pos := strings.Index(sub, lnk.destination)
			if pos < 0 {
				continue
			}
			dStart := lnk.closing + pos
			patches = append(patches, session.Patch{
				Start: dStart,
				End:   dStart + len(lnk.destination),
				Text:  nextDest,
			})
		}
		// Also rewrite literal [[WikiLink]] tokens referencing oldClean!
		oldRelToRoot, oldRelErr := filepath.Rel(root, oldClean)
		newRelToRoot, newRelErr := filepath.Rel(root, newClean)
		if oldRelErr == nil && newRelErr == nil {
			oldRelSlash := filepath.ToSlash(oldRelToRoot)
			newRelSlash := filepath.ToSlash(newRelToRoot)
			oldBase := strings.TrimSuffix(filepath.Base(oldRelSlash), filepath.Ext(oldRelSlash))
			newBase := strings.TrimSuffix(filepath.Base(newRelSlash), filepath.Ext(newRelSlash))
			newNoExt := strings.TrimSuffix(newRelSlash, filepath.Ext(newRelSlash))
			for _, wl := range workspace.ParseWikiLinks([]byte(content)) {
				if wl.Target == "" || wl.TargetStart >= wl.TargetEnd {
					continue
				}
				matchesOld := false
				if resolved, ok := workspace.ResolveWikiLinkTarget(root, rel, wl.Target); ok && resolved == oldRelSlash {
					matchesOld = true
				} else if !strings.ContainsRune(wl.Target, '/') && strings.EqualFold(strings.TrimSuffix(wl.Target, filepath.Ext(wl.Target)), oldBase) {
					matchesOld = true
				} else if strings.EqualFold(strings.TrimSuffix(wl.Target, filepath.Ext(wl.Target)), strings.TrimSuffix(oldRelSlash, filepath.Ext(oldRelSlash))) {
					matchesOld = true
				}
				if !matchesOld {
					continue
				}
				replacementTarget := newNoExt
				if !strings.ContainsRune(wl.Target, '/') && filepath.Dir(oldRelSlash) == filepath.Dir(newRelSlash) {
					replacementTarget = newBase
				}
				if filepath.Ext(wl.Target) != "" {
					replacementTarget += filepath.Ext(newRelSlash)
				}
				if replacementTarget != wl.Target {
					patches = append(patches, session.Patch{
						Start: wl.TargetStart,
						End:   wl.TargetEnd,
						Text:  replacementTarget,
					})
				}
			}
		}
		if len(patches) == 0 {
			continue
		}
		if isOpen {
			doc := state.session.Tabs[openIdx]
			if !doc.ReadOnly() && !state.documentComposing(doc) {
				sort.Slice(patches, func(i, j int) bool { return patches[i].Start < patches[j].Start })
				wasClean := !doc.Dirty()
				beforeSel := doc.Editor.Selection()
				_ = doc.ApplyPatches(patches, beforeSel, text.Range{})
				if wasClean {
					_ = state.session.Save(openIdx, "")
				}
			}
			continue
		}
		sort.Slice(patches, func(i, j int) bool { return patches[i].Start > patches[j].Start })
		updated := content
		for _, p := range patches {
			if p.Start >= 0 && p.End <= len(updated) && p.Start <= p.End {
				updated = updated[:p.Start] + p.Text + updated[p.End:]
			}
		}
		_ = os.WriteFile(docAbs, []byte(updated), 0600)
	}
}

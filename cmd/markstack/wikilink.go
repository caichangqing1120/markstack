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
	wikiLinkRows       = controlTree.Sub(page, controlTree.Name("wikilink-row"))
)

type wikiLinkState struct {
	open     bool
	docID    int
	query    string
	matches  []string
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
	caret := min(sel.Start, sel.End)
	if caret < 0 || caret > len(val) {
		return
	}
	before := val[:caret]
	idx := strings.LastIndex(before, "[[")
	if idx < 0 || strings.ContainsAny(before[idx+2:], "]\n\r") {
		if state.wikiLink.open {
			state.closeWikiLink()
		}
		return
	}
	query := before[idx+2:]
	state.wikiLink.docID = cur.ID
	state.updateWikiLinkMatches(query)
	state.wikiLink.open = len(state.wikiLink.matches) > 0
}

func (state *model) updateWikiLinkMatches(query string) {
	all := state.workspaceMarkdownRelatives()
	q := strings.ToLower(strings.TrimSpace(query))
	var matches []string
	for _, rel := range all {
		if q == "" || strings.Contains(strings.ToLower(rel), q) {
			matches = append(matches, rel)
			if len(matches) >= 12 {
				break
			}
		}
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
	targetRel := state.wikiLink.matches[index]
	cur := state.session.Current()
	if cur == nil || cur.ReadOnly() || state.mode != renderedMode || !state.rich.active || state.rich.input == nil {
		state.closeWikiLink()
		return false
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
	mdLink := "[" + title + "](" + linkDest + ")"

	val := state.rich.input.String()
	selInput := state.rich.input.Selection()
	caret := min(selInput.Start, selInput.End)
	srcSel, ok := state.markdownCommandSelection(app.TextEvent{})
	if !ok {
		state.closeWikiLink()
		return false
	}
	startOffset := srcSel.Head
	if caret >= 0 && caret <= len(val) {
		if idx := strings.LastIndex(val[:caret], "[["); idx >= 0 && !strings.ContainsAny(val[idx+2:caret], "]\n\r") {
			triggerLen := len(val[idx:caret])
			startOffset = max(state.rich.block.Start, srcSel.Head-triggerLen)
		}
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
	rowH := float32(28)
	boxW := min(float32(340), max(180, state.previewRect.Width-48))
	boxH := float32(len(w.matches))*rowH + 12
	x := max(viewport.X+16, state.previewRect.X+44)
	y := min(viewport.Y+viewport.Height-boxH-32, max(viewport.Y+topBarHeight+20, state.previewRect.Y+120))
	box := ui.Rect{X: x, Y: y, Width: boxW, Height: boxH}

	canvas.PushLayer(11)
	canvas.PushFocusScope(wikiLinkPopupScope)
	canvas.RoundedBorder(box, radiusMD, 1, palette.borderControl, palette.elevated)
	for i, rel := range w.matches {
		row := ui.Rect{X: box.X + 6, Y: box.Y + 6 + float32(i)*rowH, Width: box.Width - 12, Height: rowH - 2}
		id := wikiLinkRows.At(i)
		if i == w.selected || canvas.Hovered() == id {
			canvas.Rounded(row, radiusSM, palette.selected)
		}
		canvas.DrawIcon(icons.FileText, ui.Rect{X: row.X + 8, Y: row.Y + 6, Width: 14, Height: 14}, palette.accent)
		canvas.Label(ellipsize(canvas, rel, row.Width-34, state.uiSize(12)), ui.Rect{X: row.X + 28, Y: row.Y, Width: row.Width - 34, Height: row.Height}, gfx.TextStyle{Size: state.uiSize(12), Color: palette.ink})
		canvas.HitWithOptions(id, row, rel, gfx.HitOptions{Role: gfx.RoleButton, Selected: i == w.selected})
		if canvas.Clicked(id) {
			idx := i
			canvas.AfterPaint(func() { state.applyWikiLinkSelection(idx) })
		}
	}
	canvas.PopFocusScope()
	canvas.PopLayer()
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
		if len(patches) == 0 {
			continue
		}
		if isOpen {
			doc := state.session.Tabs[openIdx]
			if !doc.ReadOnly() && !state.documentComposing(doc) {
				beforeSel := doc.Editor.Selection()
				_ = doc.ApplyPatches(patches, beforeSel, text.Range{})
				if !doc.Dirty() {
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

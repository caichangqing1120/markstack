package main

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"markstack/internal/aicontext"
	"markstack/internal/workspace"
)

const maxAIVaultCapsules = 5

var (
	aiMentionRowIDs   = controlTree.Sub(page, controlTree.Name("ai-mention-rows"))
	aiBarVaultChipIDs = controlTree.Sub(page, controlTree.Name("ai-bar-vault-chips"))
)

var inlineAtMentionPattern = regexp.MustCompile(`@\[\[([^\]\r\n]+)\]\]`)

type aiVaultCapsule struct {
	DocumentID int
	Path       string
	Relative   string
	Heading    string
	Label      string
}

type aiMentionCandidate struct {
	Capsule  aiVaultCapsule
	SubLabel string
	IsMCP    bool
}

type aiMentionState struct {
	open      bool
	target    gfx.ID
	bar       *aiPromptBar
	startRune int
	endRune   int
	query     string
	items     []aiMentionCandidate
	selected  int
	rect      ui.Rect
}

func (state *aiWorkspaceState) closeAIMention() {
	state.mention = aiMentionState{}
}

func (ctrl aiController) syncAIMentionFromEditor(target gfx.ID, bar *aiPromptBar, editor *text.Editor) {
	if ctrl.state.session.Root == "" && target != aiChatInputID || editor == nil {
		ctrl.state.ai.closeAIMention()
		return
	}
	if _, composing := editor.Composition(); composing {
		ctrl.state.ai.closeAIMention()
		return
	}
	value := editor.CommittedString()
	caret := editor.Caret()
	offset := byteOffsetOfRune(value, caret)
	if offset <= 0 || offset > len(value) {
		ctrl.state.ai.closeAIMention()
		return
	}
	atByte := -1
	for i := offset - 1; i >= 0; i-- {
		ch := value[i]
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
			break
		}
		if ch == '@' {
			if i == 0 || value[i-1] == ' ' || value[i-1] == '\t' || value[i-1] == '\r' || value[i-1] == '\n' {
				atByte = i
			}
			break
		}
	}
	if atByte < 0 {
		ctrl.state.ai.closeAIMention()
		return
	}
	rawQuery := value[atByte+1 : offset]
	if len(rawQuery) > 80 || strings.HasPrefix(rawQuery, "[[") {
		ctrl.state.ai.closeAIMention()
		return
	}
	items := ctrl.aiMentionCandidates(rawQuery, target)
	if len(items) == 0 {
		ctrl.state.ai.closeAIMention()
		return
	}
	sel := ctrl.state.ai.mention.selected
	if !ctrl.state.ai.mention.open || ctrl.state.ai.mention.query != rawQuery {
		sel = 0
	}
	sel = max(0, min(sel, len(items)-1))
	ctrl.state.ai.mention = aiMentionState{
		open: true, target: target, bar: bar, startRune: utf8.RuneCountInString(value[:atByte]), endRune: caret, query: rawQuery, items: items, selected: sel,
	}
}

func (ctrl aiController) aiMentionCandidates(query string, target gfx.ID) []aiMentionCandidate {
	var items []aiMentionCandidate
	if target == aiChatInputID {
		for _, document := range ctrl.state.session.Tabs {
			if !strings.Contains(strings.ToLower(document.Title), strings.ToLower(query)) {
				continue
			}
			subtitle := ctrl.state.local("已开标签", "Open tab")
			if document.Path == "" {
				subtitle = ctrl.state.local("未保存标签", "Unsaved tab")
			}
			items = append(items, aiMentionCandidate{Capsule: aiVaultCapsule{DocumentID: document.ID, Label: "@" + document.Title}, SubLabel: subtitle})
			if len(items) >= 7 {
				break
			}
		}
	}
	var matches []workspace.WikilinkCandidate
	if ctrl.state.session.Root != "" {
		if daemon, err := workspace.GetVaultDaemon(ctrl.state.session.Root); err == nil && daemon != nil {
			matches = daemon.MatchWikilinks(query, 8)
		}
	}
	for _, cand := range matches {
		if len(items) >= 7 {
			break
		}
		if cand.CreateNew || cand.RelPath == "" {
			continue
		}
		absPath := filepath.Join(ctrl.state.session.Root, filepath.FromSlash(cand.RelPath))
		short := strings.TrimSuffix(filepath.Base(cand.RelPath), filepath.Ext(cand.RelPath))
		lbl := "@" + short
		if cand.Heading != "" {
			lbl += "#" + cand.Heading
		}
		items = append(items, aiMentionCandidate{
			Capsule: aiVaultCapsule{
				Path:     absPath,
				Relative: cand.RelPath,
				Heading:  cand.Heading,
				Label:    lbl,
			},
			SubLabel: cand.RelPath,
		})
		if len(items) >= 7 {
			break
		}
	}
	if query == "" && ctrl.state.mcpCoord().resourcesEnabled() {
		items = append(items, aiMentionCandidate{
			Capsule:  aiVaultCapsule{Label: ctrl.state.local("外部 MCP 资源…", "External MCP resources…")},
			SubLabel: "MCP",
			IsMCP:    true,
		})
	}
	return items
}

func (ctrl aiController) openAIChatAttachmentPicker() {
	if ctrl.state.aiChat.aiChatComposing() {
		return
	}
	editor := ctrl.state.aiChat.editor
	if editor.Caret() > 0 {
		value := editor.CommittedString()
		offset := byteOffsetOfRune(value, editor.Caret())
		if offset > 0 && !strings.ContainsAny(value[offset-1:offset], " \t\r\n") {
			editor.Insert(" ")
		}
	}
	editor.Insert("@")
	ctrl.syncAIMentionFromEditor(aiChatInputID, nil, editor)
	ctrl.state.focusRequest = aiChatInputID
	ctrl.state.invalidator.Invalidate()
}

func (ctrl aiController) acceptAIMention(index int) bool {
	if !ctrl.state.ai.mention.open || index < 0 || index >= len(ctrl.state.ai.mention.items) {
		return false
	}
	m := ctrl.state.ai.mention
	cand := m.items[index]
	var editor *text.Editor
	var targetRefs *[]aiVaultCapsule
	switch m.target {
	case aiInputID:
		if m.bar != nil && ctrl.visibleAIBar() == m.bar {
			editor = m.bar.editor
			targetRefs = &m.bar.vaultRefs
		}
	case aiChatInputID:
		if ctrl.aiChatVisible() {
			editor = ctrl.state.aiChat.editor
			targetRefs = &ctrl.state.aiChat.vaultRefs
		}
	}
	if editor == nil {
		ctrl.state.ai.closeAIMention()
		return false
	}
	if _, composing := editor.Composition(); composing {
		ctrl.state.ai.closeAIMention()
		return false
	}
	totalRunes := editor.RuneCount()
	start := max(0, min(m.startRune, totalRunes))
	end := max(start, min(m.endRune, totalRunes))
	editor.SetSelection(text.Range{Start: start, End: end})
	editor.Insert("")
	ctrl.state.ai.closeAIMention()

	if cand.IsMCP {
		if m.target == aiInputID && m.bar != nil {
			ctrl.state.mcpCoord().openReferencePicker(m.bar)
		} else if m.target == aiChatInputID {
			ctrl.state.mcpCoord().openAIChatPicker()
		}
		return true
	}

	if targetRefs != nil {
		exists := slices.ContainsFunc(*targetRefs, func(c aiVaultCapsule) bool {
			if cand.Capsule.DocumentID != 0 {
				return c.DocumentID == cand.Capsule.DocumentID
			}
			return c.Path == cand.Capsule.Path && c.Heading == cand.Capsule.Heading
		})
		if !exists {
			limit := maxAIVaultCapsules
			if m.target == aiChatInputID {
				limit = maxAIChatAttachments - len(ctrl.state.aiChat.resources)
				if ctrl.state.aiChat.includeDoc {
					limit--
				}
				if ctrl.state.aiChat.includeSelection {
					limit--
				}
			}
			if len(*targetRefs) >= limit && m.target == aiChatInputID {
				ctrl.state.showToast("最多附加 16 项引用", "Attach up to 16 references")
			} else if len(*targetRefs) >= limit {
				ctrl.state.showToast("最多附加 5 个笔记上下文胶囊", "Up to 5 context capsules can be attached")
			} else {
				*targetRefs = append(*targetRefs, cand.Capsule)
			}
		}
	}
	ctrl.state.focusRequest = m.target
	ctrl.state.invalidator.Invalidate()
	return true
}

func (ctrl aiController) onAIMentionKey(event gfx.KeyEvent) gfx.EventResult {
	if !ctrl.state.ai.mention.open || event.Release || event.Modifiers != 0 {
		return gfx.EventResult{}
	}
	editor := ctrl.state.aiChat.editor
	if mention := ctrl.state.ai.mention; mention.target == aiInputID {
		editor = nil
		if mention.bar != nil {
			editor = mention.bar.editor
		}
	}
	if editor != nil {
		if _, composing := editor.Composition(); composing {
			ctrl.state.ai.closeAIMention()
			return gfx.EventResult{}
		}
	}
	if event.Target != ctrl.state.ai.mention.target {
		return gfx.EventResult{}
	}
	switch event.Key {
	case gfx.KeyEscape:
		target := ctrl.state.ai.mention.target
		ctrl.state.ai.closeAIMention()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: target}
	case gfx.KeyUp:
		ctrl.state.ai.mention.selected = max(0, ctrl.state.ai.mention.selected-1)
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.KeyDown:
		ctrl.state.ai.mention.selected = min(len(ctrl.state.ai.mention.items)-1, ctrl.state.ai.mention.selected+1)
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.KeyEnter, gfx.KeyTab:
		target := ctrl.state.ai.mention.target
		if ctrl.acceptAIMention(ctrl.state.ai.mention.selected) {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: target}
		}
	}
	return gfx.EventResult{}
}

func (ctrl aiController) paintAIMentionPopup(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	if !ctrl.state.ai.mention.open || len(ctrl.state.ai.mention.items) == 0 {
		ctrl.state.ai.mention.rect = ui.Rect{}
		return
	}
	if ctrl.state.ai.mention.target == aiInputID && ctrl.visibleAIBar() == nil {
		ctrl.state.ai.closeAIMention()
		return
	}
	if ctrl.state.ai.mention.target == aiChatInputID && !ctrl.aiChatVisible() {
		ctrl.state.ai.closeAIMention()
		return
	}
	const rowH = float32(28)
	const headerH = float32(24)
	count := len(ctrl.state.ai.mention.items)
	boxW := min(float32(340), viewport.Width-24)
	boxH := headerH + float32(count)*rowH + 10
	anchor := ctrl.aiMentionAnchorRect(viewport, boxW, boxH)
	ctrl.state.ai.mention.rect = anchor

	canvas.PushLayer(layerAIMentionPopup)
	defer canvas.PopLayer()
	canvas.Block(anchor)
	paintPopoverSurface(canvas, palette, anchor)

	headerTitle := ctrl.state.local("@ 引用知识库笔记或 #章节", "@ Mention note or #section")
	canvas.Label(headerTitle, ui.Rect{X: anchor.X + 10, Y: anchor.Y + 4, Width: anchor.Width - 20, Height: headerH - 4}, gfx.TextStyle{
		Size: palette.textSize(10.5), Weight: gfx.WeightSemibold, Color: palette.muted,
	})

	for i, item := range ctrl.state.ai.mention.items {
		ry := anchor.Y + headerH + 2 + float32(i)*rowH
		rowRect := ui.Rect{X: anchor.X + 6, Y: ry, Width: anchor.Width - 12, Height: rowH - 2}
		id := aiMentionRowIDs.At(i)
		selected := i == ctrl.state.ai.mention.selected
		if selected {
			canvas.Rounded(rowRect, radiusSM, palette.selected)
		} else if canvas.Hovered() == id {
			canvas.Rounded(rowRect, radiusSM, palette.hover)
		}
		mainInk := palette.ink
		if selected {
			mainInk = palette.accent
		}
		subW := min(rowRect.Width*0.42, canvas.TextWidth(item.SubLabel, palette.textSize(10.5))+8)
		mainW := max(40, rowRect.Width-subW-18)
		canvas.Label(ellipsize(canvas, item.Capsule.Label, mainW, palette.textSize(11.5)), ui.Rect{
			X: rowRect.X + 8, Y: rowRect.Y, Width: mainW, Height: rowRect.Height,
		}, gfx.TextStyle{Size: palette.textSize(11.5), Weight: gfx.WeightMedium, Color: mainInk})
		if item.SubLabel != "" && subW > 16 {
			canvas.Label(ellipsize(canvas, item.SubLabel, subW, palette.textSize(10)), ui.Rect{
				X: rowRect.X + rowRect.Width - subW - 6, Y: rowRect.Y, Width: subW, Height: rowRect.Height,
			}, gfx.TextStyle{Size: palette.textSize(10), Color: palette.muted})
		}
		canvas.HitWithOptions(id, rowRect, item.Capsule.Label, gfx.HitOptions{Role: gfx.RoleButton, Selected: selected, SkipFocus: true})
		if canvas.Clicked(id) {
			idx := i
			canvas.AfterPaint(func() { ctrl.acceptAIMention(idx) })
		}
	}
}

func (ctrl aiController) aiMentionAnchorRect(viewport ui.Rect, width, height float32) ui.Rect {
	if ctrl.state.ai.mention.target == aiChatInputID && ctrl.state.aiChat.messagesRect.Width > 0 {
		mr := ctrl.state.aiChat.messagesRect
		x := max(8, min(mr.X, viewport.Width-width-8))
		y := max(topBarHeight+6, mr.Y+mr.Height-height-4)
		return ui.Rect{X: x, Y: y, Width: min(width, max(160, mr.Width)), Height: height}
	}
	centerArea := viewport
	if ctrl.state.previewRect.Width > 160 {
		centerArea = ctrl.state.previewRect
	} else if ctrl.state.sourceRect.Width > 160 {
		centerArea = ctrl.state.sourceRect
	}
	x := max(8, centerArea.X+(centerArea.Width-width)/2)
	x = min(x, viewport.Width-width-8)
	y := max(topBarHeight+8, viewport.Height-190-height)
	return ui.Rect{X: x, Y: y, Width: width, Height: height}
}

func vaultCapsulesForPrompt(root string, capsules []aiVaultCapsule, rawPrompt string, limit int) []aiVaultCapsule {
	merged := slices.Clone(capsules)
	if root == "" {
		return merged
	}
	daemon, err := workspace.GetVaultDaemon(root)
	if err == nil && daemon != nil {
		for _, m := range inlineAtMentionPattern.FindAllStringSubmatch(rawPrompt, limit) {
			if len(m) < 2 {
				continue
			}
			target, heading, _ := strings.Cut(strings.TrimSpace(m[1]), "#")
			notes := daemon.MatchWikilinks(target, 2)
			var chosen *workspace.WikilinkCandidate
			for i := range notes {
				if !notes[i].CreateNew && notes[i].RelPath != "" {
					chosen = &notes[i]
					break
				}
			}
			if chosen == nil {
				continue
			}
			absPath := filepath.Join(root, filepath.FromSlash(chosen.RelPath))
			short := strings.TrimSuffix(filepath.Base(chosen.RelPath), filepath.Ext(chosen.RelPath))
			lbl := "@" + short
			if heading != "" {
				lbl += "#" + heading
			}
			if !slices.ContainsFunc(merged, func(c aiVaultCapsule) bool { return c.Path == absPath && c.Heading == heading }) {
				merged = append(merged, aiVaultCapsule{Path: absPath, Relative: chosen.RelPath, Heading: heading, Label: lbl})
			}
		}
	}
	return merged
}

func resolveVaultCapsulesForPrompt(root string, capsules []aiVaultCapsule, rawPrompt string) (string, []workspace.NoteSnippet) {
	if root == "" {
		return "", nil
	}
	merged := vaultCapsulesForPrompt(root, capsules, rawPrompt, maxAIVaultCapsules)
	if len(merged) == 0 {
		return "", nil
	}
	var buf strings.Builder
	var snippets []workspace.NoteSnippet
	for _, cap := range merged[:min(len(merged), maxAIVaultCapsules)] {
		snapshot, err := workspace.LoadWorkspaceMarkdown(root, filepath.FromSlash(cap.Relative))
		if err != nil {
			continue
		}
		textBody := strings.ReplaceAll(snapshot.Text, "\r\n", "\n")
		if cap.Heading != "" {
			if sec := extractMarkdownSectionByHeading(textBody, cap.Heading); sec != "" {
				textBody = sec
			}
		}
		textBody = aicontext.BoundedUTF8Slice(strings.TrimSpace(textBody), 12<<10)
		if textBody == "" {
			continue
		}
		buf.WriteString("[[")
		buf.WriteString(cap.Relative)
		if cap.Heading != "" {
			buf.WriteByte('#')
			buf.WriteString(cap.Heading)
		}
		buf.WriteString("]]\n")
		buf.WriteString(textBody)
		buf.WriteString("\n\n")
		snippets = append(snippets, workspace.NoteSnippet{
			Path:     cap.Path,
			Relative: cap.Relative,
			Heading:  cap.Heading,
			Snippet:  aicontext.BoundedUTF8Slice(textBody, 360),
		})
	}
	return strings.TrimSpace(buf.String()), snippets
}

func extractMarkdownSectionByHeading(source, targetHeading string) string {
	headings := aicontext.ExtractHeadings(source)
	want := strings.ToLower(strings.TrimSpace(targetHeading))
	for i, h := range headings {
		if strings.ToLower(strings.TrimSpace(h.Title)) != want {
			continue
		}
		secEnd := len(source)
		for j := i + 1; j < len(headings); j++ {
			if headings[j].Level <= h.Level {
				secEnd = headings[j].Start
				break
			}
		}
		return source[h.Start:secEnd]
	}
	return ""
}

package main

import (
	"regexp"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"github.com/yuin/goldmark/util"

	"markstack/cmd/markstack/vivaapp"

	"markstack/internal/editing"
	"markstack/internal/icons"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"markstack/internal/workspace"
)

var (
	linkFollowID = controlTree.ID(page, "link-follow")
	linkCopyID   = controlTree.ID(page, "link-copy-url")
	linkChangeID = controlTree.ID(page, "link-edit")
	linkUnlinkID = controlTree.ID(page, "link-unlink")
	linkLabelID  = controlTree.ID(page, "link-label")
)

type inlineLink struct {
	span     markdownedit.InlineSpan
	address  string // resolved for the UI, distinct from the raw source spelling
	label    string
	from, to int // byte offsets in Block.Visible
}

type linkEdit struct {
	link  inlineLink
	input vivaapp.TextInput
}

func resolvedInlineLinkAddress(in markdownedit.InlineSpan) string {
	if in.Span == in.Content {
		return in.Destination
	}
	return string(util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations([]byte(in.Destination)))))
}

func activeInlineLink(state *model) (inlineLink, bool) {
	rich, doc := &state.rich, state.session.Current()
	if doc == nil || doc.Kind != workspace.MarkdownKind || state.mode != renderedMode || !rich.active || rich.input == nil || rich.virtual || rich.revealState.active != nil ||
		rich.documentID != doc.ID || rich.source != doc.Text() || rich.richComposing() || rich.linkTail.outside || rich.atInlineExit() {
		return inlineLink{}, false
	}
	if draft := rich.revealState.live; draft != nil {
		if draft.Span.Kind != "link" || draft.Span.Destination == "" {
			return inlineLink{}, false
		}
		from, to := draft.LabelFrom, draft.LabelTo
		if from < 0 || to <= from || to > len(rich.block.Visible) {
			return inlineLink{}, false
		}
		address := draft.LinkAddress
		if address == "" {
			address = resolvedInlineLinkAddress(draft.Span)
		}
		return inlineLink{span: draft.Span, address: address, label: rich.block.Visible[from:to], from: from, to: to}, true
	}
	if rich.input.String() != rich.block.Visible {
		return inlineLink{}, false
	}
	sel := rich.input.Selection()
	if sel.Start != sel.End || !rich.block.Styled() && !strings.Contains(rich.block.Visible, "://") && !strings.Contains(rich.block.Visible, "www.") && !strings.Contains(rich.block.Visible, "@") {
		return inlineLink{}, false
	}
	var locator *markdownedit.Locator
	var i int
	var spans []markdownedit.InlineSpan
	if m := rich.markers; m != nil && m.base == rich.block.Visible {
		locator, i, spans = m.locator, m.owner, m.inlines
	} else {
		locator, i, spans = state.rich.inlineMarkerData()
		if i < 0 || locator.Blocks[i].Visible != rich.block.Visible {
			return inlineLink{}, false
		}
	}
	caret := rich.input.ByteOffset(sel.End)
	for _, in := range spans {
		if in.Kind != "link" || in.Destination == "" || in.Span.Start < rich.block.Start || in.Span.End > rich.block.End {
			continue
		}
		from, to := locator.SourceToVisible(i, in.Content.Start), locator.SourceToVisible(i, in.Content.End)
		if from < 0 || to <= from || to > len(rich.block.Visible) || caret < from || caret > to {
			continue
		}
		address := in.Destination
		if in.Span != in.Content {
			address = string(util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations([]byte(in.Destination)))))
		}
		return inlineLink{span: in, address: address, label: rich.block.Visible[from:to], from: from, to: to}, true
	}
	return inlineLink{}, false
}

func paintInlineLinkBar(state *model, canvas *gfx.Canvas, palette colors, bounds ui.Rect) {
	if canvas.Focused() != richInputID && !isLinkAction(canvas.Focused()) || hasBlockingOverlay(state) || state.find.open || state.renderedContext.open || state.selection.active || state.slash.documentID != 0 || state.wikiLink.open {
		return
	}
	link, ok := activeInlineLink(state)
	if !ok {
		return
	}
	caret, ok := state.rich.CaretBounds()
	if !ok || !contains(bounds, ui.Point{X: caret.X, Y: caret.Y}) {
		return
	}
	const height = float32(38)
	width := min(float32(328), bounds.Width-16)
	if width < 140 {
		return
	}
	x := max(bounds.X+8, min(caret.X-width/2, bounds.Right()-width-8))
	y := caret.Y - height - 6
	if prev := state.rich.index - 1; prev >= 0 && prev < len(state.preview.blocks) && state.preview.blocks[prev].heading != 0 {
		heading := &state.preview.blocks[prev]
		top := state.previewRect.Y + previewTopInset + heading.top - state.previewScroll
		if y < top+heading.height && y+height > top {
			if end, found := heading.view.CaretAt(heading.view.TextLen()); found && end.Right()+width+16 < bounds.Right() {
				x = max(x, end.Right()+8)
			} else {
				y = top - height - 6
			}
		}
	}
	if y < bounds.Y+4 {
		y = caret.Bottom() + 6
	}
	if y+height > bounds.Bottom() {
		return
	}
	box := ui.Rect{X: x, Y: y, Width: width, Height: height}
	canvas.PushLayer(layerSelectionToolbar)
	defer canvas.PopLayer()
	paintSelectionCapsuleSurface(canvas, palette, box)
	btn := ui.Rect{X: x + 5, Y: y + 4, Width: width - 106, Height: 30}
	add := func(id gfx.ID, icon gfx.Icon, caption, label string, disabled bool) {
		iconButton(canvas, id, icon, caption, label, btn, false, disabled, palette, nil)
		btn.X = btn.Right() + 2
		btn.Width = 30
	}
	_, local := workspace.MarkdownLinkURL(link.address)
	readOnly := state.session.Current().ReadOnly()
	add(linkFollowID, icons.ExternalLink, link.address, state.local("打开链接", "Open link"), !local && !markdownedit.SafeLinkURL(link.address) && markdownedit.PastedWebAddress(link.address) == "")
	paintCopyIcon(canvas, palette, linkCopyID, state.local("复制链接地址", "Copy link address"), btn, wasCopied(state, canvas, linkCopyID, link.span.Span.Start))
	btn.X = btn.Right() + 2
	add(linkChangeID, icons.Pencil, "", state.local("编辑链接", "Edit link"), readOnly)
	add(linkUnlinkID, icons.Eraser, "", state.local("移除链接", "Remove link"), readOnly)
}

func isLinkAction(id gfx.ID) bool {
	return id == linkFollowID || id == linkCopyID || id == linkChangeID || id == linkUnlinkID
}

func runInlineLinkAction(state *model, id gfx.ID) {
	target, ok := activeInlineLink(state)
	if !ok || !state.pendingFormatCompositionFocus().IsZero() {
		return
	}
	doc := state.session.Current()
	state.focusRequest = richInputID
	switch id {
	case linkFollowID:
		address := target.address
		if escaped := markdownedit.PastedWebAddress(address); escaped != "" {
			address = escaped
		}
		state.followMarkdownLink(address)
	case linkCopyID:
		copyWithFeedback(state, linkCopyID, target.span.Span.Start, target.address)
	case linkChangeID:
		if doc.ReadOnly() {
			return
		}
		state.openLinkEditor()
		edit := &linkEdit{link: target}
		edit.input.Editor = text.NewEditor(target.label)
		state.sourceLink = sourceLinkSelection{document: doc, source: doc.Text(), inline: edit}
		state.chrome.linkInput.Editor = text.NewEditor(target.address)
		state.chrome.linkInput.Editor.SetSelection(text.Range{End: state.chrome.linkInput.Editor.RuneCount()})
	case linkUnlinkID:
		if doc.ReadOnly() {
			return
		}
		label := doc.Text()[target.span.Content.Start:target.span.Content.End]
		label = unlinkedLabel(label)
		if target.from == 0 {
			if marker := linkBlockPrefix.FindStringIndex(label); marker != nil {
				at := marker[1] - 2
				label = label[:at] + "\\" + label[at:]
			}
		}
		replaceInlineLink(state, target, label, target.label)
	}
	state.invalidator.Invalidate()
}

var linkBlockPrefix = regexp.MustCompile("^(#{1,6}|[-+*>]|[0-9]{1,9}[.)])[ \\t]")

// Keep emphasis and code markers intact. Escape only the punctuation that
// would turn the label back into a GFM autolink after removing the brackets.
func unlinkedLabel(label string) string {
	var out strings.Builder
	last := 0
	for _, in := range markdownedit.ParseInlines([]byte(label)) {
		if in.Kind != "link" || in.Span != in.Content || in.Span.Start < last {
			continue
		}
		part := label[in.Span.Start:in.Span.End]
		at := strings.Index(part, "://")
		if at < 0 {
			at = strings.IndexByte(part, '@')
		}
		if at < 0 {
			at = strings.IndexByte(part, '.')
		}
		if at < 0 {
			continue
		}
		at += in.Span.Start
		out.WriteString(label[last:at])
		out.WriteByte('\\')
		last = at
	}
	if last == 0 {
		return label
	}
	out.WriteString(label[last:])
	return out.String()
}

func applyInlineLinkEdit(state *model, edit *linkEdit, destination string) {
	current := state.session.Current()
	target := edit.link
	if current == nil || current != state.sourceLink.document || state.sourceLink.source != current.Text() || state.mode != renderedMode || current.ReadOnly() {
		state.message = state.local("链接目标已变化；原文未修改", "Link target changed; source is unchanged")
		state.dismissLinkEditor()
		return
	}
	label := edit.input.Editor.String()
	if strings.TrimSpace(label) == "" || strings.ContainsAny(label, "\r\n\x00") {
		state.message = state.local("请输入单行显示文字", "Enter display text on one line")
		return
	}
	in := target.span
	changed := destination != target.address
	if !changed && label == target.label {
		state.dismissLinkEditor()
		return
	}
	if changed {
		if url := markdownedit.PastedWebAddress(destination); url != "" {
			destination = url
		} else if _, local := workspace.MarkdownLinkURL(destination); local {
			destination = markdownedit.EscapeLinkTarget(destination)
		} else if !markdownedit.SafeLinkURL(destination) {
			state.message = state.local("仅支持安全的 http(s) 或 mailto 链接", "Only safe http(s) or mailto links are supported")
			return
		}
	} else {
		destination = in.Destination
	}
	raw := current.Text()[in.Content.Start:in.Content.End]
	if label != target.label {
		raw = markdownedit.LiteralMarkdown(label)
	}
	close := current.Text()[in.MarkerClose.Start:in.MarkerClose.End]
	// Retain title, whitespace and angle brackets when changing a destination.
	if strings.HasPrefix(close, "](") {
		at := len(close) - len(strings.TrimLeft(close[2:], " \t\r\n"))
		if strings.HasPrefix(close[at:], "<") {
			at++
		}
		if !strings.HasPrefix(close[at:], in.Destination) {
			state.message = command.ErrorText(state.effectiveLocale(), command.ErrInlineBoundary)
			return
		}
		close = close[:at] + destination + close[at+len(in.Destination):]
	} else if changed || !strings.HasPrefix(close, "][") || len(close) <= 3 {
		close = "](" + destination + ")"
	}
	if replaceInlineLink(state, target, "["+raw+close, label) {
		state.dismissLinkEditor()
	}
}

func replaceInlineLink(state *model, target inlineLink, replacement, display string) bool {
	doc, rich := state.session.Current(), &state.rich
	if rich.revealState.live != nil {
		(activeSurfaceController{state: state}).exitLiveSpan(true)
	}
	span := target.span.Span
	if !rich.active || rich.documentID != doc.ID || rich.source != doc.Text() || span.Start < rich.block.Start || span.End > rich.block.End || target.to > len(rich.block.Visible) {
		return false
	}
	before := editing.TextSelection(span.Start, span.End)
	r := command.InsertMarkdown([]byte(rich.source), before, replacement, doc.Newline())
	expected := rich.block.Visible[:target.from] + display + rich.block.Visible[target.to:]
	r = rich.validateRenderedReplacement(r, expected)
	old := rich.source
	applyMarkdownCommandWithSelection(state, before, r, false)
	return doc.Text() != old
}

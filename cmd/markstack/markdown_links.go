package main

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownsyntax"
	"markstack/internal/session"
	"markstack/internal/viewportmotion"
	"markstack/internal/workspace"
)

func projectMarkdownLinks(links *workspace.LinkIndex, document *markdown.Document) {
	if len(links.Links) == 0 {
		return
	}
	marker := "https://markstack.invalid/0/"
	for strings.Contains(links.Source, marker) {
		marker += "0"
	}
	var source strings.Builder
	position := 0
	for index, link := range links.Links {
		if link.Closing < position || link.End > len(links.Source) || !strings.HasPrefix(links.Source[link.Closing:link.End], "](") || strings.ContainsAny(links.Source[link.Closing:link.End], "\r\n") {
			continue
		}
		source.WriteString(links.Source[position : link.Closing+2])
		source.WriteString(marker)
		source.WriteString(strconv.Itoa(index))
		source.WriteByte(')')
		position = link.End
	}
	if position == 0 {
		return
	}
	source.WriteString(links.Source[position:])
	var projected markdown.Document
	projection := maskCenteredHeadingMarkers(source.String())
	projected.Parse(projection)
	restoreHeadingLeadingSpaces(&projected, projection)
	if len(projected.Blocks) != len(document.Blocks) {
		return
	}
	merge := func(original, changed []markdown.Span) {
		if len(original) != len(changed) {
			return
		}
		for index := range original {
			if original[index].Text != changed[index].Text || original[index].Style != changed[index].Style || original[index].Image != changed[index].Image {
				return
			}
		}
		for index, span := range changed {
			if token, ok := strings.CutPrefix(span.Link, marker); ok && original[index].Link == "" {
				if target, err := strconv.Atoi(token); err == nil && target >= 0 && target < len(links.Links) {
					original[index].Link = links.Links[target].Destination
				}
			}
		}
	}
	for index := range document.Blocks {
		original, changed := &document.Blocks[index], &projected.Blocks[index]
		if original.Kind != changed.Kind {
			continue
		}
		if original.Kind == markdown.Table {
			cells, projectedCells := document.Cells(original), projected.Cells(changed)
			if len(cells) == len(projectedCells) {
				for index, cell := range cells {
					merge(document.CellSpans(cell), projected.CellSpans(projectedCells[index]))
				}
			}
		} else {
			merge(document.Spans(original), projected.Spans(changed))
		}
	}
}

func (state *model) followMarkdownLink(destination string) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true}
	if focus := state.pendingCompositionFocus(); !focus.IsZero() {
		result.Focus = focus
		return result
	}
	parsed, local := workspace.MarkdownLinkURL(destination)
	if !local {
		if markdownedit.SafeLinkURL(destination) {
			if err := vivaapp.OpenURL(destination); err != nil {
				state.message = err.Error()
			}
		}
		return result
	}
	state.recordNavPoint()
	current := state.session.Current()
	isWikiLink := strings.HasPrefix(destination, workspace.WikiLinkSchemePrefix)
	if parsed.Path != "" {
		var relative string
		var err error
		root, fromRel := workspace.DocumentReferenceRoot(state.session.Root, current.Path)
		if isWikiLink {
			if resolved, ok := workspace.ResolveWikiLinkTarget(root, fromRel, parsed.Path); ok {
				relative = filepath.FromSlash(resolved)
			} else {
				err = os.ErrNotExist
			}
		} else {
			relative, err = workspace.RelativeMarkdownPath(root, current.Path, parsed.Path)
		}
		if err == nil {
			if !state.prepareDocumentNavigation() {
				return result
			}
			var next *session.Document
			next, err = state.session.OpenLinkedMarkdown(relative)
			if err == nil && next != current {
				state.resetDocumentView()
				state.recordRecentFiles([]string{next.Path})
				current = next
			}
		}
		if err != nil {
			switch {
			case errors.Is(err, os.ErrNotExist):
				state.message = state.local("找不到 Markdown 文件：", "Markdown file not found: ") + parsed.Path
			case errors.Is(err, workspace.ErrOutsideWorkspace):
				state.message = state.local("链接指向工作区外或不安全的路径：", "The link points outside the workspace or to an unsafe path: ") + parsed.Path
			default:
				state.message = state.local("无法打开链接：", "Could not open link: ") + err.Error()
			}
			return result
		}
		if state.mode == editMode || state.mode == splitMode {
			result.Focus = sourceID
		}
	}
	state.message = ""
	if parsed.Fragment != "" {
		if targetByte, ok := markdownsyntax.ResolveFootnoteFragmentOffset(current.Text(), parsed.Fragment); ok {
			if state.mode == editMode || state.mode == splitMode {
				state.viewport.SourceAnchor = viewportmotion.Motion{}
				state.viewport.PendingSourceAnchor = markdownsyntax.ByteOffsetToRune(current.Text(), targetByte)
				result.Focus = sourceID
			}
			if state.mode != editMode {
				state.viewport.PendingAnchor = targetByte
				state.anchor = scrollMotion{}
				state.writing = writingMotion{}
			}
			return result
		}
		panel := &state.outlinePanel
		panel.index(current.ID, current.Editor.CommittedString())
		index, found := panel.anchors[strings.ToLower(parsed.Fragment)]
		if !found {
			index, found = panel.anchors[headingSlug(parsed.Fragment)]
		}
		if !found {
			state.message = state.local("找不到标题：", "Heading not found: ") + parsed.Fragment
			return result
		}
		entry := panel.entries[index]
		if state.mode == editMode || state.mode == splitMode {
			state.viewport.SourceAnchor = viewportmotion.Motion{}
			state.viewport.PendingSourceAnchor = entry.Rune
			result.Focus = sourceID
		}
		if state.mode != editMode {
			state.viewport.PendingAnchor = entry.start
			state.anchor = scrollMotion{}
			state.writing = writingMotion{}
		}
	}
	return result
}

func (state *model) paintSourceAnchor(canvas *gfx.Canvas, snapshotCaret int) bool {
	if state.viewport.PendingSourceAnchor < 0 {
		return false
	}
	state.writing.tracking = false
	position := state.stats.ByteAt(state.viewport.PendingSourceAnchor)
	target, ok := state.source.YAtOffset(position)
	if !ok {
		return true
	}
	inset := float32(8)
	if state.preferences.TypewriterMode {
		inset = state.sourceRect.Height/2 - float32(state.preferences.SourceSize)/2
	}
	target -= inset
	if !state.preferences.TypewriterMode {
		target = max(0, min(target, state.source.MaxScrollY()))
	}
	previous := state.sourceWritingScroll()
	state.setSourceWritingScroll(state.viewport.SourceAnchor.Step(canvas.Now(), canvas.RequestFrameIn, previous, target))
	if state.sourceWritingScroll() != previous {
		canvas.RequestFrame()
	}
	if !state.viewport.SourceAnchor.Active {
		if current := state.session.Current(); !current.Composing() && snapshotCaret != position {
			current.Editor.MoveTo(state.viewport.PendingSourceAnchor, false)
			canvas.RequestFrame()
		}
		state.viewport.PendingSourceAnchor = -1
	}
	return true
}

func (state *model) previewAnchor(canvas *gfx.Canvas, bounds ui.Rect) {
	if state.viewport.PendingAnchor >= 0 {
		start := state.preview.embeds.PreviewOffset(state.viewport.PendingAnchor)
		state.viewport.PendingAnchor = -1
		index := sort.Search(len(state.parsed.Blocks), func(index int) bool { return state.parsed.Blocks[index].Start > start }) - 1
		if index >= 0 && index < len(state.preview.blocks) {
			if state.mode == renderedMode && state.sourceLocation == nil && !(state.rich.active && state.rich.index == index) && !(state.codeBlock.active && state.codeBlock.renderedIndex == index) && !(state.table.active && state.table.renderedIndex == index) {
				result := state.activateRendered(index)
				state.focusRequest = result.Focus
				state.invalidator.Invalidate()
			}
			minimum, maximum := state.previewLimits(bounds)
			target := max(minimum, min(state.preview.blocks[index].top-8, maximum))
			state.previewScroll = state.anchor.step(canvas, state.previewScroll, target)
		}
	} else if state.anchor.Active {
		state.previewScroll = state.anchor.step(canvas, state.previewScroll, state.anchor.Target)
	}
}

func (state *model) markdownLinkAt(event gfx.PointerEvent) string {
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind {
		return ""
	}
	point := ui.Point{X: event.X, Y: event.Y}
	primary := event.Modifiers&primaryModifier() != 0
	if primary && event.Target == sourceID && contains(state.sourceRect, point) {
		if offset, ok := state.source.OffsetAt(point); ok {
			source := current.Text()
			state.localLinks.Update(source)
			if dest := state.localLinks.At(offset); dest != "" {
				return dest
			}
			return markdownsyntax.FootnoteDestinationAt(source, offset)
		}
	}
	if !contains(state.previewRect, point) {
		return ""
	}
	rowIdx, rowHit := event.Target.In(renderedRows)
	_, previewHit := event.Target.In(previewLinks)
	_, cellHit := event.Target.In(renderedTableCells)
	if !previewHit && !rowHit && !cellHit && event.Target != richInputID && state.mode != readMode {
		return ""
	}
	for _, hit := range state.previewLinkHits {
		if contains(hit.bounds, point) {
			if _, local := workspace.MarkdownLinkURL(hit.destination); primary || state.mode == readMode || !local && state.mode == splitMode {
				return hit.destination
			}
		}
	}
	if primary && event.Target == richInputID && state.rich.active && state.rich.index < len(state.parsed.Blocks) {
		if offset, ok := state.rich.offsetAt(point); ok {
			if wlDest := workspace.WikiLinkAt(state.rich.input.String(), offset); wlDest != "" {
				return wlDest
			}
			for _, span := range state.parsed.Spans(&state.parsed.Blocks[state.rich.index]) {
				if offset < len(span.Text) {
					return span.Link
				}
				offset -= len(span.Text)
			}
		}
	}
	if (primary || state.mode == readMode) && rowHit && rowIdx >= 0 && rowIdx < len(state.preview.blocks) && rowIdx < len(state.parsed.Blocks) {
		if offset, ok := state.preview.blocks[rowIdx].view.OffsetAt(point); ok {
			if wlDest := workspace.WikiLinkAt(renderedPlain(&state.parsed, rowIdx), offset); wlDest != "" {
				return wlDest
			}
		}
	}
	if state.mode == readMode {
		if pt, ok := state.readingSelectionPoint(gfx.Point{X: point.X, Y: point.Y}); ok && pt.Surface >= 0 && pt.Surface < len(state.parsed.Blocks) {
			if wlDest := workspace.WikiLinkAt(renderedPlain(&state.parsed, pt.Surface), pt.Offset); wlDest != "" {
				return wlDest
			}
		}
	}
	return ""
}

type markdownLinkHit struct {
	bounds      ui.Rect
	destination string
}

func (state *model) onMarkdownLinkPointer(event gfx.PointerEvent) gfx.EventResult {
	switch event.Kind {
	case gfx.PointerDown:
		state.linkPress = state.markdownLinkAt(event)
		return gfx.EventResult{Handled: state.linkPress != ""}
	case gfx.PointerUp:
		pressed := state.linkPress
		state.linkPress = ""
		if pressed != "" {
			if pressed == state.markdownLinkAt(event) {
				return state.followMarkdownLink(pressed)
			}
			return gfx.EventResult{Handled: true}
		}
	}
	return gfx.EventResult{}
}

func (state *model) captureMarkdownLinkHits(canvas *gfx.Canvas, first int) {
	state.previewLinkHits = state.previewLinkHits[:0]
	for _, hit := range canvas.Hits()[first:] {
		index, ok := hit.ID.In(previewLinks)
		if !ok || index >= state.preview.LinkCount() {
			continue
		}
		destination := state.preview.Link(index)
		state.previewLinkHits = append(state.previewLinkHits, markdownLinkHit{bounds: hit.Bounds, destination: destination})
		if state.mode == readMode && canvas.Clicked(hit.ID) {
			canvas.AfterPaint(func() { state.followMarkdownLink(destination); state.invalidator.Invalidate() })
		}
	}
}

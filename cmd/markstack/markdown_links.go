package main

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	mdtext "github.com/yuin/goldmark/text"

	"markstack/cmd/markstack/vivaapp"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownsyntax"
	"markstack/internal/session"
	"markstack/internal/viewportmotion"
	"markstack/internal/workspace"
)

type localMarkdownLink struct {
	start, closing, end int
	destination         string
}

type localMarkdownLinks struct {
	source string
	links  []localMarkdownLink
}

type localLinkParser struct{ parser.InlineParser }

var localLinkContext = parser.NewContextKey()

var markdownLinkParser = func() parser.Parser {
	inline := parser.DefaultInlineParsers()
	for index := range inline {
		if inline[index].Value == parser.NewLinkParser() {
			inline[index].Value = localLinkParser{parser.NewLinkParser()}
			break
		}
	}
	return goldmark.New(goldmark.WithExtensions(extension.GFM), goldmark.WithParser(parser.NewParser(
		parser.WithBlockParsers(parser.DefaultBlockParsers()...), parser.WithInlineParsers(inline...),
		parser.WithParagraphTransformers(parser.DefaultParagraphTransformers()...),
	))).Parser()
}()

func (wrapper localLinkParser) CloseBlock(parent ast.Node, reader mdtext.Reader, context parser.Context) {
	wrapper.InlineParser.(parser.CloseBlocker).CloseBlock(parent, reader, context)
}

func (wrapper localLinkParser) Parse(parent ast.Node, reader mdtext.Reader, context parser.Context) ast.Node {
	_, before := reader.Position()
	node := wrapper.InlineParser.Parse(parent, reader, context)
	if link, ok := node.(*ast.Link); ok && link.Reference == nil {
		_, after := reader.Position()
		destination := string(link.Destination)
		if _, ok := markdownLinkURL(destination); ok && after.Start > before.Start+2 {
			links := context.Get(localLinkContext).(*[]localMarkdownLink)
			*links = append(*links, localMarkdownLink{start: link.Pos(), closing: before.Start, end: after.Start, destination: destination})
		}
	}
	return node
}

const wikiLinkSchemePrefix = "wikilink:"

func wikiLinkDestString(target, fragment string) string {
	dest := wikiLinkSchemePrefix + target
	if fragment != "" {
		dest += "#" + fragment
	}
	return dest
}

func wikiLinkDestInText(text string, byteOffset int) string {
	if byteOffset < 0 || byteOffset > len(text) || !strings.Contains(text, "[[") {
		return ""
	}
	for _, wl := range workspace.ParseWikiLinks([]byte(text)) {
		if !wl.Embed && byteOffset >= wl.Start && byteOffset <= wl.End {
			return wikiLinkDestString(wl.Target, wl.Fragment)
		}
	}
	return ""
}

func markdownLinkURL(destination string) (*url.URL, bool) {
	if raw, ok := strings.CutPrefix(destination, wikiLinkSchemePrefix); ok {
		target, frag, _ := strings.Cut(raw, "#")
		return &url.URL{Path: target, Fragment: frag}, target != "" || frag != ""
	}
	parsed, err := url.Parse(destination)
	if err != nil || parsed.Scheme != "" || parsed.Host != "" || parsed.User != nil || parsed.Opaque != "" || parsed.RawQuery != "" || parsed.ForceQuery {
		return nil, false
	}
	if parsed.Path == "" {
		return parsed, parsed.Fragment != ""
	}
	return parsed, workspace.IsMarkdown(parsed.Path)
}

func hasLocalMarkdownLinkCandidate(source string) bool {
	if strings.Contains(source, "[[") {
		return true
	}
	position := 0
	for {
		hit := strings.Index(source[position:], "](")
		if hit < 0 {
			return false
		}
		rest := source[position+hit+2:]
		trimmed := strings.TrimLeft(rest, " \t<")
		lower := strings.ToLower(trimmed[:min(len(trimmed), 12)])
		if !strings.HasPrefix(lower, "http://") &&
			!strings.HasPrefix(lower, "https://") &&
			!strings.HasPrefix(lower, "mailto:") &&
			!strings.HasPrefix(lower, "tel:") &&
			!strings.HasPrefix(lower, "data:") {
			return true
		}
		position += hit + 2
	}
}

func (links *localMarkdownLinks) update(source string) {
	if links.source == source {
		return
	}
	links.source = source
	links.links = links.links[:0]
	if !hasLocalMarkdownLinkCandidate(source) {
		return
	}
	context := parser.NewContext()
	context.Set(localLinkContext, &links.links)
	markdownLinkParser.Parse(mdtext.NewReader([]byte(source)), parser.WithContext(context))
	for _, wl := range workspace.ParseWikiLinks([]byte(source)) {
		if wl.Embed {
			continue
		}
		links.links = append(links.links, localMarkdownLink{
			start:       wl.Start,
			closing:     wl.End,
			end:         wl.End,
			destination: wikiLinkDestString(wl.Target, wl.Fragment),
		})
	}
	sort.Slice(links.links, func(i, j int) bool { return links.links[i].start < links.links[j].start })
}

func (links *localMarkdownLinks) spliceBlockLinks(prevSource, nextSource string, oldStart, oldEnd, delta int) bool {
	if links.source != prevSource || oldStart < 0 || oldEnd < oldStart || oldEnd > len(prevSource) || len(nextSource) != len(prevSource)+delta {
		return false
	}
	blockStart := oldStart
	for blockStart > 0 && prevSource[blockStart-1] != '\n' {
		blockStart--
	}
	blockEnd := oldEnd
	for blockEnd < len(prevSource) && prevSource[blockEnd] != '\n' {
		blockEnd++
	}
	newEnd := blockEnd + delta
	if newEnd < blockStart || newEnd > len(nextSource) {
		return false
	}
	if blockStart > 0 && nextSource[blockStart-1] != '\n' {
		return false
	}
	if blockEnd < len(prevSource) {
		if newEnd >= len(nextSource) || nextSource[newEnd] != '\n' {
			return false
		}
	} else if newEnd != len(nextSource) {
		return false
	}
	for _, link := range links.links {
		if link.start < blockStart && link.end > blockStart || link.start < blockEnd && link.end > blockEnd {
			return false
		}
	}
	var local localMarkdownLinks
	local.update(nextSource[blockStart:newEnd])
	for i := range local.links {
		local.links[i].start += blockStart
		local.links[i].closing += blockStart
		local.links[i].end += blockStart
	}
	if len(local.links) == 0 {
		out := links.links[:0]
		for _, link := range links.links {
			switch {
			case link.end <= blockStart:
				out = append(out, link)
			case link.start >= blockEnd:
				link.start += delta
				link.closing += delta
				link.end += delta
				out = append(out, link)
			}
		}
		links.links, links.source = out, nextSource
		return true
	}
	out := make([]localMarkdownLink, 0, len(links.links)+len(local.links))
	inserted := false
	flushLocal := func() {
		if !inserted {
			inserted = true
			out = append(out, local.links...)
		}
	}
	for _, link := range links.links {
		switch {
		case link.end <= blockStart:
			out = append(out, link)
		case link.start >= blockEnd:
			flushLocal()
			link.start += delta
			link.closing += delta
			link.end += delta
			out = append(out, link)
		default:
			flushLocal()
		}
	}
	flushLocal()
	links.links, links.source = out, nextSource
	return true
}

// blockLinks reports whether any indexed link touches [start, end).
func (links *localMarkdownLinks) blockLinks(start, end int) []localMarkdownLink {
	index := sort.Search(len(links.links), func(index int) bool { return links.links[index].end > start })
	var found []localMarkdownLink
	for ; index < len(links.links) && links.links[index].start < end; index++ {
		found = append(found, links.links[index])
	}
	return found
}

// shiftAfterLocalEdit translates every link after a single-point edit when the
// editor could not localize the touched block, and fails closed on straddling.
func (links *localMarkdownLinks) shiftAfterLocalEdit(prevSource, nextSource string, oldEnd, delta int) bool {
	if links.source != prevSource {
		return false
	}
	for index := range links.links {
		link := &links.links[index]
		if link.end > oldEnd {
			if link.start < oldEnd {
				return false
			}
			link.start += delta
			link.closing += delta
			link.end += delta
		}
	}
	links.source = nextSource
	return true
}

func (links *localMarkdownLinks) at(offset int) string {
	index := sort.Search(len(links.links), func(index int) bool { return links.links[index].end > offset })
	if index < len(links.links) && offset >= links.links[index].start {
		return links.links[index].destination
	}
	return ""
}

func (links *localMarkdownLinks) project(document *markdown.Document) {
	if len(links.links) == 0 {
		return
	}
	marker := "https://markstack.invalid/0/"
	for strings.Contains(links.source, marker) {
		marker += "0"
	}
	var source strings.Builder
	position := 0
	for index, link := range links.links {
		if link.closing < position || link.end > len(links.source) || !strings.HasPrefix(links.source[link.closing:link.end], "](") || strings.ContainsAny(links.source[link.closing:link.end], "\r\n") {
			continue
		}
		source.WriteString(links.source[position : link.closing+2])
		source.WriteString(marker)
		source.WriteString(strconv.Itoa(index))
		source.WriteByte(')')
		position = link.end
	}
	if position == 0 {
		return
	}
	source.WriteString(links.source[position:])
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
				if target, err := strconv.Atoi(token); err == nil && target >= 0 && target < len(links.links) {
					original[index].Link = links.links[target].destination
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

func relativeMarkdownPath(root, path, link string) (string, error) {
	if root == "" || path == "" {
		return "", errors.New("请先打开包含当前文件的工作区")
	}
	if !portableMarkdownLinkPath(link) {
		return "", workspace.ErrOutsideWorkspace
	}
	boundary, from := workspace.DocumentReferenceRoot(root, path)
	if boundary != root || !filepath.IsLocal(from) {
		return "", workspace.ErrOutsideWorkspace
	}
	relative := filepath.Join(filepath.Dir(from), filepath.FromSlash(link))
	if !filepath.IsLocal(relative) {
		return "", workspace.ErrOutsideWorkspace
	}
	return relative, nil
}

func portableMarkdownLinkPath(link string) bool {
	if link == "" || strings.HasPrefix(link, "/") || strings.ContainsAny(link, `\:<>"|?*`) || strings.ContainsFunc(link, unicode.IsControl) {
		return false
	}
	for part := range strings.SplitSeq(link, "/") {
		if part != ".." && part != "." && strings.TrimRight(part, ". ") != part {
			return false
		}
	}
	return true
}

func (state *model) followMarkdownLink(destination string) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true}
	if focus := state.pendingCompositionFocus(); !focus.IsZero() {
		result.Focus = focus
		return result
	}
	parsed, local := markdownLinkURL(destination)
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
	isWikiLink := strings.HasPrefix(destination, wikiLinkSchemePrefix)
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
			relative, err = relativeMarkdownPath(root, current.Path, parsed.Path)
		}
		if err == nil {
			if !state.prepareDocumentNavigation() {
				return result
			}
			var next *session.Document
			next, err = state.session.OpenLinkedMarkdown(relative)
			if err == nil && next != current {
				state.resetDocumentView()
				state.recordRecentFile(next.Path)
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
	position := state.stats.byteAt(state.viewport.PendingSourceAnchor)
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
			state.localLinks.update(source)
			if dest := state.localLinks.at(offset); dest != "" {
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
			if _, local := markdownLinkURL(hit.destination); primary || state.mode == readMode || !local && state.mode == splitMode {
				return hit.destination
			}
		}
	}
	if primary && event.Target == richInputID && state.rich.active && state.rich.index < len(state.parsed.Blocks) {
		if offset, ok := state.rich.offsetAt(point); ok {
			if wlDest := wikiLinkDestInText(state.rich.input.String(), offset); wlDest != "" {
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
			if wlDest := wikiLinkDestInText(renderedPlain(&state.parsed, rowIdx), offset); wlDest != "" {
				return wlDest
			}
		}
	}
	if state.mode == readMode {
		if pt, ok := state.readingSelectionPoint(gfx.Point{X: point.X, Y: point.Y}); ok && pt.Surface >= 0 && pt.Surface < len(state.parsed.Blocks) {
			if wlDest := wikiLinkDestInText(renderedPlain(&state.parsed, pt.Surface), pt.Offset); wlDest != "" {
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

package workspace

import (
	"errors"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	mdtext "github.com/yuin/goldmark/text"
)

type IndexedLink struct {
	Start, Closing, End int
	Destination         string
}

type LinkIndex struct {
	Source string
	Links  []IndexedLink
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
		if _, ok := MarkdownLinkURL(destination); ok && after.Start > before.Start+2 {
			links := context.Get(localLinkContext).(*[]IndexedLink)
			*links = append(*links, IndexedLink{Start: link.Pos(), Closing: before.Start, End: after.Start, Destination: destination})
		}
	}
	return node
}

const WikiLinkSchemePrefix = "wikilink:"

func WikiLinkDestination(target, fragment string) string {
	dest := WikiLinkSchemePrefix + target
	if fragment != "" {
		dest += "#" + fragment
	}
	return dest
}

func WikiLinkAt(text string, byteOffset int) string {
	if byteOffset < 0 || byteOffset > len(text) || !strings.Contains(text, "[[") {
		return ""
	}
	for _, wl := range ParseWikiLinks([]byte(text)) {
		if !wl.Embed && byteOffset >= wl.Start && byteOffset <= wl.End {
			return WikiLinkDestination(wl.Target, wl.Fragment)
		}
	}
	return ""
}

func MarkdownLinkURL(destination string) (*url.URL, bool) {
	if raw, ok := strings.CutPrefix(destination, WikiLinkSchemePrefix); ok {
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
	return parsed, IsMarkdown(parsed.Path)
}

func HasLocalMarkdownLinkCandidate(source string) bool {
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

func scanLocalLinks(raw []byte, dst []IndexedLink) []IndexedLink {
	context := parser.NewContext()
	context.Set(localLinkContext, &dst)
	markdownLinkParser.Parse(mdtext.NewReader(raw), parser.WithContext(context))
	return dst
}

func (links *LinkIndex) Update(source string) {
	if links.Source == source {
		return
	}
	links.Source = source
	links.Links = links.Links[:0]
	if !HasLocalMarkdownLinkCandidate(source) {
		return
	}
	raw := []byte(source)
	links.Links = scanLocalLinks(raw, links.Links)
	for _, wl := range ParseWikiLinks(raw) {
		if wl.Embed {
			continue
		}
		links.Links = append(links.Links, IndexedLink{
			Start:       wl.Start,
			Closing:     wl.End,
			End:         wl.End,
			Destination: WikiLinkDestination(wl.Target, wl.Fragment),
		})
	}
	sort.Slice(links.Links, func(i, j int) bool { return links.Links[i].Start < links.Links[j].Start })
}

func (links *LinkIndex) SpliceBlockLinks(prevSource, nextSource string, oldStart, oldEnd, delta int) bool {
	if links.Source != prevSource || oldStart < 0 || oldEnd < oldStart || oldEnd > len(prevSource) || len(nextSource) != len(prevSource)+delta {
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
	for _, link := range links.Links {
		if link.Start < blockStart && link.End > blockStart || link.Start < blockEnd && link.End > blockEnd {
			return false
		}
	}
	var local LinkIndex
	local.Update(nextSource[blockStart:newEnd])
	for i := range local.Links {
		local.Links[i].Start += blockStart
		local.Links[i].Closing += blockStart
		local.Links[i].End += blockStart
	}
	if len(local.Links) == 0 {
		out := links.Links[:0]
		for _, link := range links.Links {
			switch {
			case link.End <= blockStart:
				out = append(out, link)
			case link.Start >= blockEnd:
				link.Start += delta
				link.Closing += delta
				link.End += delta
				out = append(out, link)
			}
		}
		links.Links, links.Source = out, nextSource
		return true
	}
	out := make([]IndexedLink, 0, len(links.Links)+len(local.Links))
	inserted := false
	flushLocal := func() {
		if !inserted {
			inserted = true
			out = append(out, local.Links...)
		}
	}
	for _, link := range links.Links {
		switch {
		case link.End <= blockStart:
			out = append(out, link)
		case link.Start >= blockEnd:
			flushLocal()
			link.Start += delta
			link.Closing += delta
			link.End += delta
			out = append(out, link)
		default:
			flushLocal()
		}
	}
	flushLocal()
	links.Links, links.Source = out, nextSource
	return true
}

// shiftAfterLocalEdit translates every link after a single-point edit when the
// editor could not localize the touched block, and fails closed on straddling.
func (links *LinkIndex) ShiftAfterLocalEdit(prevSource, nextSource string, oldEnd, delta int) bool {
	if links.Source != prevSource {
		return false
	}
	for index := range links.Links {
		link := &links.Links[index]
		if link.End > oldEnd {
			if link.Start < oldEnd {
				return false
			}
			link.Start += delta
			link.Closing += delta
			link.End += delta
		}
	}
	links.Source = nextSource
	return true
}

func (links *LinkIndex) At(offset int) string {
	index := sort.Search(len(links.Links), func(index int) bool { return links.Links[index].End > offset })
	if index < len(links.Links) && offset >= links.Links[index].Start {
		return links.Links[index].Destination
	}
	return ""
}

func RelativeMarkdownPath(root, path, link string) (string, error) {
	if root == "" || path == "" {
		return "", errors.New("请先打开包含当前文件的工作区")
	}
	if !PortableMarkdownLinkPath(link) {
		return "", ErrOutsideWorkspace
	}
	boundary, from := DocumentReferenceRoot(root, path)
	if boundary != root || !filepath.IsLocal(from) {
		return "", ErrOutsideWorkspace
	}
	relative := filepath.Join(filepath.Dir(from), filepath.FromSlash(link))
	if !filepath.IsLocal(relative) {
		return "", ErrOutsideWorkspace
	}
	return relative, nil
}

func PortableMarkdownLinkPath(link string) bool {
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

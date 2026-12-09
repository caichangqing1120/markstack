package exporthtml

import (
	"bytes"
	"errors"
	"html"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/util"
	"markstack/internal/markdownsyntax"
)

type fragmentTOCRenderer struct{}

func (fragmentTOCRenderer) RegisterFuncs(register renderer.NodeRendererFuncRegisterer) {
	register.Register(kindPDFContents, renderPDFContents)
	registerSafeDetailsRenderer(register)
}

var gfmFragment = goldmark.New(
	goldmark.WithExtensions(extension.GFM, extension.Footnote, markdownsyntax.Markdown{}),
	goldmark.WithRendererOptions(renderer.WithNodeRenderers(util.Prioritized(fragmentTOCRenderer{}, 100))),
)

type fragmentBuffer struct {
	bytes.Buffer
}

func (fragment *fragmentBuffer) Write(data []byte) (int, error) {
	if len(data) > 32<<20-fragment.Len() {
		return 0, ErrTooLarge
	}
	return fragment.Buffer.Write(data)
}

func (fragment *fragmentBuffer) WriteString(data string) (int, error) {
	if len(data) > 32<<20-fragment.Len() {
		return 0, ErrTooLarge
	}
	return fragment.Buffer.WriteString(data)
}

func MarkdownFragment(source []byte) ([]byte, error) {
	if !utf8.Valid(source) {
		return nil, errors.New("Markdown export requires UTF-8")
	}
	if len(source) > 16<<20 {
		return nil, ErrTooLarge
	}
	source = bytes.TrimPrefix(source, []byte{0xef, 0xbb, 0xbf})
	source = markdownsyntax.StripMetadata(source)
	source = normalizeWikiSyntaxForExport(source)
	source, root := parseCenteredHeadings(source, gfmFragment.Parser())
	markPDFContents(root, source)
	promoteSafeDetailsBlocks(root, source)
	var fragment fragmentBuffer
	if err := gfmFragment.Renderer().Render(&fragment, source, root); err != nil {
		return nil, err
	}
	if err := appendRawHTMLSection(&fragment, rawHTML(root, source)); err != nil {
		return nil, err
	}
	return fragment.Bytes(), nil
}

// MarkdownFragmentWithVectors renders Markdown into an HTML fragment while
// preserving <markstack-vector data-index="N"></markstack-vector> placeholders
// for Mermaid diagrams and LaTeX math, returning the collected Vector scenes.
func MarkdownFragmentWithVectors(source []byte) ([]byte, []Vector, error) {
	return markdownFragmentWithVectors(source, false)
}

func markdownFragmentWithVectors(source []byte, publishImages bool) ([]byte, []Vector, error) {
	if !utf8.Valid(source) {
		return nil, nil, errors.New("Markdown export requires UTF-8")
	}
	if len(source) > 16<<20 {
		return nil, nil, ErrTooLarge
	}
	source = bytes.TrimPrefix(source, []byte{0xef, 0xbb, 0xbf})
	source = markdownsyntax.StripMetadata(source)
	source = normalizeWikiSyntaxForExport(source)
	source, root := parseCenteredHeadings(source, markdownParser.Parser())
	markPDFContents(root, source)
	promoteSafeDetailsBlocks(root, source)
	if publishImages {
		promotePublishHTMLImages(root, source)
	}
	vectors, err := collectVectors(root, source, 32<<20)
	if err != nil {
		return nil, nil, err
	}
	var fragment fragmentBuffer
	if err := markdownParser.Renderer().Render(&fragment, source, root); err != nil {
		return nil, nil, err
	}
	if err := appendRawHTMLSection(&fragment, rawHTML(root, source)); err != nil {
		return nil, nil, err
	}
	return fragment.Bytes(), vectors, nil
}

func appendRawHTMLSection(fragment *fragmentBuffer, raw []string) error {
	if len(raw) == 0 {
		return nil
	}
	if _, err := fragment.WriteString("<h2>原始 HTML（未执行）</h2><pre>\n"); err != nil {
		return err
	}
	for _, markup := range raw {
		if _, err := fragment.WriteString(html.EscapeString(strings.TrimRight(markup, "\r\n")) + "\n"); err != nil {
			return err
		}
	}
	_, err := fragment.WriteString("</pre>")
	return err
}

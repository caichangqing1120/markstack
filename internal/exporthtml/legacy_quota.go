package exporthtml

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"

	htmlnode "golang.org/x/net/html"
)

// TestHTMLRenderHook, when non-nil, counts htmlnode.Render invocations made by
// legacy HTML serialization paths so regression tests can assert the IR compile
// path never serializes the document body.
var TestHTMLRenderHook func()

// TestLegacyOutputSizeHook, when non-nil, receives the complete legacy output
// size (including legacyDelta) computed by the IR quota check.
var TestLegacyOutputSizeHook func(size int)

func renderHTMLNode(w io.Writer, n *htmlnode.Node) error {
	if TestHTMLRenderHook != nil {
		TestHTMLRenderHook()
	}
	return htmlnode.Render(w, n)
}

type nodeSink interface {
	text(string)
	putByte(byte)
}

type countSink struct{ n int }

func (c *countSink) text(s string) { c.n += len(s) }
func (c *countSink) putByte(byte)  { c.n++ }
func (c *countSink) Write(p []byte) (int, error) {
	c.n += len(p)
	return len(p), nil
}

type bufferSink struct{ buf *bytes.Buffer }

func (b bufferSink) text(s string)  { b.buf.WriteString(s) }
func (b bufferSink) putByte(c byte) { b.buf.WriteByte(c) }

const htmlEscapedChars = "&'<>\"\r"

var errPlaintextAbort = errors.New("html: internal error (plaintext abort)")

var legacyVoidElements = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true,
	"hr": true, "img": true, "input": true, "keygen": true, "link": true,
	"meta": true, "param": true, "source": true, "track": true, "wbr": true,
}

func writeEscapedHTML(s nodeSink, v string) {
	for {
		i := strings.IndexAny(v, htmlEscapedChars)
		if i == -1 {
			if v != "" {
				s.text(v)
			}
			return
		}
		if i > 0 {
			s.text(v[:i])
		}
		switch v[i] {
		case '&':
			s.text("&amp;")
		case '\'':
			s.text("&#39;")
		case '<':
			s.text("&lt;")
		case '>':
			s.text("&gt;")
		case '"':
			s.text("&#34;")
		case '\r':
			s.text("&#13;")
		}
		v = v[i+1:]
	}
}

func writeEscapedComment(s nodeSink, v string) {
	if v == "" {
		return
	}
	start := 0
	for j := 0; j < len(v); j++ {
		escaped := ""
		switch v[j] {
		case '&':
			escaped = "&amp;"
		case '>':
			if j > 0 {
				if prev := v[j-1]; prev != '!' && prev != '-' {
					continue
				}
			}
			escaped = "&gt;"
		default:
			continue
		}
		if start < j {
			s.text(v[start:j])
		}
		s.text(escaped)
		start = j + 1
	}
	if start < len(v) {
		s.text(v[start:])
	}
}

func writeDoctypeQuotedHTML(s nodeSink, v string) error {
	quote := byte('"')
	if strings.Contains(v, `"`) {
		if strings.Contains(v, `'`) {
			return errors.New("doctype contains both quote types, cannot be safely rendered")
		}
		quote = '\''
	}
	s.putByte(quote)
	for {
		i := strings.IndexByte(v, '>')
		if i == -1 {
			s.text(v)
			break
		}
		s.text(v[:i])
		s.text("&gt;")
		v = v[i+1:]
	}
	s.putByte(quote)
	return nil
}

func htmlIntegrationPoint(n *htmlnode.Node) bool {
	if n.Type != htmlnode.ElementNode {
		return false
	}
	switch n.Namespace {
	case "math":
		if n.Data == "annotation-xml" {
			for _, a := range n.Attr {
				if a.Key == "encoding" && (strings.EqualFold(a.Val, "text/html") || strings.EqualFold(a.Val, "application/xhtml+xml")) {
					return true
				}
			}
		}
	case "svg":
		switch n.Data {
		case "desc", "foreignObject", "title":
			return true
		}
	}
	return false
}

func childTextNodesAreLiteralHTML(n *htmlnode.Node) bool {
	if n.Namespace != "" {
		return false
	}
	switch n.Data {
	case "iframe", "noembed", "noframes", "noscript", "plaintext", "script", "style", "xmp":
		for c, p := n, n.Parent; p != nil; c, p = p, p.Parent {
			if p.Namespace != "" && p.Namespace != c.Namespace && !htmlIntegrationPoint(p) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

// renderNodeTo mirrors golang.org/x/net/html.Render byte-for-byte into a sink
// that either counts bytes or buffers them, so the IR quota check never calls
// htmlnode.Render or assembles the serialized document.
func renderNodeTo(s nodeSink, n *htmlnode.Node) error {
	switch n.Type {
	case htmlnode.ErrorNode:
		return errors.New("html: cannot render an ErrorNode node")
	case htmlnode.TextNode:
		writeEscapedHTML(s, n.Data)
		return nil
	case htmlnode.DocumentNode:
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if err := renderNodeTo(s, c); err != nil {
				return err
			}
		}
		return nil
	case htmlnode.ElementNode:
	case htmlnode.CommentNode:
		s.text("<!--")
		writeEscapedComment(s, n.Data)
		s.text("-->")
		return nil
	case htmlnode.DoctypeNode:
		s.text("<!DOCTYPE ")
		writeEscapedHTML(s, n.Data)
		if n.Attr != nil {
			var public, system string
			for _, a := range n.Attr {
				switch a.Key {
				case "public":
					public = a.Val
				case "system":
					system = a.Val
				}
			}
			if public != "" {
				s.text(" PUBLIC ")
				if err := writeDoctypeQuotedHTML(s, public); err != nil {
					return err
				}
				if system != "" {
					s.putByte(' ')
					if err := writeDoctypeQuotedHTML(s, system); err != nil {
						return err
					}
				}
			} else if system != "" {
				s.text(" SYSTEM ")
				if err := writeDoctypeQuotedHTML(s, system); err != nil {
					return err
				}
			}
		}
		s.putByte('>')
		return nil
	case htmlnode.RawNode:
		s.text(n.Data)
		return nil
	default:
		return errors.New("html: unknown node type")
	}

	s.putByte('<')
	s.text(n.Data)
	for _, a := range n.Attr {
		s.putByte(' ')
		if a.Namespace != "" {
			s.text(a.Namespace)
			s.putByte(':')
		}
		s.text(a.Key)
		s.text(`="`)
		writeEscapedHTML(s, a.Val)
		s.putByte('"')
	}
	if legacyVoidElements[n.Data] {
		if n.FirstChild != nil {
			return fmt.Errorf("html: void element <%s> has child nodes", n.Data)
		}
		s.text("/>")
		return nil
	}
	s.putByte('>')
	if c := n.FirstChild; c != nil && c.Type == htmlnode.TextNode && strings.HasPrefix(c.Data, "\n") {
		switch n.Data {
		case "pre", "listing", "textarea":
			s.putByte('\n')
		}
	}
	literal := childTextNodesAreLiteralHTML(n)
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if literal && c.Type == htmlnode.TextNode {
			s.text(c.Data)
			continue
		}
		if err := renderNodeTo(s, c); err != nil {
			return err
		}
	}
	if literal && n.Data == "plaintext" {
		return errPlaintextAbort
	}
	s.text("</")
	s.text(n.Data)
	s.putByte('>')
	return nil
}

func renderHTMLString(n *htmlnode.Node) (string, error) {
	var buf bytes.Buffer
	err := renderNodeTo(bufferSink{buf: &buf}, n)
	if err != nil && !errors.Is(err, errPlaintextAbort) {
		return "", err
	}
	return buf.String(), nil
}

func renderedNodeLen(n *htmlnode.Node) (int, error) {
	counter := &countSink{}
	err := renderNodeTo(counter, n)
	if err != nil && !errors.Is(err, errPlaintextAbort) {
		return 0, err
	}
	return counter.n, nil
}

func htmlStdlibEscapeLen(v string) int {
	n := len(v)
	for i := 0; i < len(v); i++ {
		switch v[i] {
		case '&', '\'', '"':
			n += 4
		case '<', '>':
			n += 3
		}
	}
	return n
}

func legacyHTMLLanguage(opts []Options) string {
	if len(opts) > 0 && opts[0].Language == "en" {
		return "en"
	}
	return "zh-CN"
}

func legacyHeaderLen(headings []htmlHeading, title, templateCSS string, pdf bool, opts []Options) int {
	htmlLang := legacyHTMLLanguage(opts)
	n := len(`<!doctype html><html lang="`) + len(htmlLang) +
		len(`"><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'"><meta name="viewport" content="width=device-width,initial-scale=1"><title>`) +
		htmlStdlibEscapeLen(title) + len(`</title><style>`) + len(documentStyle)
	if len(opts) == 0 || opts[0].Theme == nil {
		n += len(darkDocumentStyle) + len(darkTokenCSSVars())
	} else {
		n += len(opts[0].Theme.css())
	}
	if len(opts) > 0 {
		n += len(bodyFontCSSOverride(opts[0].BodyFont))
		n += len(explicitFontCSS(opts[0].BodyFontFamily, opts[0].CodeFontFamily))
		n += len(cjkTypographyCSS(opts[0].PunctCompression))
	} else {
		n += len(cjkTypographyCSS("all"))
	}
	n += len(templateCSS) + len(printPaperCSS)
	if !pdf && len(headings) > 0 {
		n += len(`</style></head><body class="has-outline">`)
		counter := &countSink{}
		writeHTMLOutlineSidebar(counter, headings, htmlLang)
		n += counter.n
		n += len(`<main>`)
	} else {
		n += len(`</style></head><body><main>`)
	}
	return n
}

// legacyOutputSize reproduces the legacy renderer's complete-output byte size
// without serializing the body DOM or assembling the document CSS.
func legacyOutputSize(clean *htmlnode.Node, raw []string, headings []htmlHeading, title, templateCSS string, pdf bool, opts []Options) (int, error) {
	n := legacyHeaderLen(headings, title, templateCSS, pdf, opts)
	for child := clean.FirstChild; child != nil; child = child.NextSibling {
		size, err := renderedNodeLen(child)
		if err != nil {
			return 0, err
		}
		n += size
	}
	n += len(`</main>`)
	if len(raw) > 0 {
		n += len(`<section class="unsupported"><h2>原始 HTML（未执行）</h2><pre>`)
		for i, segment := range raw {
			if i > 0 {
				n++
			}
			n += htmlStdlibEscapeLen(segment)
		}
		n += len(`</pre></section>`)
	}
	if !pdf && len(headings) > 0 {
		top := "返回顶部"
		if legacyHTMLLanguage(opts) == "en" {
			top = "Back to top"
		}
		n += len(`<a class="markstack-top" href="#top">`) + len(top) + len(`</a>`)
	}
	n += len(`</body></html>`)
	return n, nil
}

// checkLegacyOutputSize reproduces the legacy renderer's complete-output 32 MiB
// quota without serializing HTML. legacyDelta accounts for the data-URI
// attributes the direct-asset DOM replaced.
func checkLegacyOutputSize(clean *htmlnode.Node, raw []string, headings []htmlHeading, title, templateCSS string, pdf bool, opts []Options, legacyDelta int) error {
	size, err := legacyOutputSize(clean, raw, headings, title, templateCSS, pdf, opts)
	if err != nil {
		return err
	}
	total := size + legacyDelta
	if TestLegacyOutputSizeHook != nil {
		TestLegacyOutputSizeHook(total)
	}
	if total > 32<<20 {
		return ErrTooLarge
	}
	return nil
}

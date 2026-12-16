package exporthtml

import (
	"errors"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// PageTemplate holds a snapshot of user-selected local files, never paths.
type PageTemplate struct {
	Layout, CSS, Before, After string
}

var ErrTemplate = errors.New("invalid export template: use one {{content}} placeholder and offline CSS")

func (tpl PageTemplate) Validate() error {
	_, _, err := tpl.apply(&html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div}, "MarkStack")
	return err
}

func ValidateCSS(css string) error {
	// CSS escapes can spell resource-loading tokens such as url or @import.
	if len(css) > 1<<20 || !utf8.ValidString(css) || strings.ContainsAny(css, "<\\\x00") {
		return ErrTemplate
	}
	lower := strings.ToLower(css)
	for _, token := range []string{"@import", "url(", "image-set(", "expression(", "-moz-binding"} {
		if strings.Contains(lower, token) {
			return ErrTemplate
		}
	}
	return nil
}

// A template cannot weaken the document CSP or create a second document.
// Copy only layout nodes, text, classes and safe links from the parsed tree.
type pageBuilder struct {
	title             string
	css               strings.Builder
	body              *html.Node
	slots, titleBytes int
}

func (b *pageBuilder) append(parent, child *html.Node, layout bool) error {
	switch child.Type {
	case html.TextNode:
		value := child.Data
		b.titleBytes += strings.Count(value, "{{title}}") * len(b.title)
		if b.titleBytes > 4<<20 {
			return ErrTooLarge
		}
		if layout && strings.Contains(value, "{{content}}") {
			if strings.TrimSpace(value) != "{{content}}" || b.slots != 0 {
				return ErrTemplate
			}
			b.slots++
			for b.body.FirstChild != nil {
				node := b.body.FirstChild
				b.body.RemoveChild(node)
				parent.AppendChild(node)
			}
		} else {
			parent.AppendChild(&html.Node{Type: html.TextNode, Data: strings.ReplaceAll(value, "{{title}}", b.title)})
		}
		return nil
	case html.ElementNode:
		switch child.DataAtom {
		case atom.Style:
			if layout && child.FirstChild != nil {
				b.css.WriteString(child.FirstChild.Data)
				b.css.WriteByte('\n')
			}
			return nil
		case atom.Html, atom.Head, atom.Body:
		case atom.Title, atom.Script, atom.Iframe, atom.Svg, atom.Math, atom.Object, atom.Form, atom.Template, atom.Img, atom.Link, atom.Meta, atom.Base:
			return nil
		default:
			name := child.Data
			if name == "main" {
				name = "div"
			}
			_, allowed := allowedTags[name]
			switch name {
			case "article", "section", "aside", "header", "footer", "nav", "figure", "figcaption", "address", "div", "span":
				allowed = true
			}
			if allowed && child.Namespace == "" {
				clean := &html.Node{Type: html.ElementNode, Data: name, DataAtom: atom.Lookup([]byte(name))}
				for _, a := range child.Attr {
					if a.Namespace != "" {
						continue
					}
					if a.Key == "class" || a.Key == "id" || a.Key == "lang" || a.Key == "dir" || a.Key == "title" || a.Key == "aria-label" || name == "a" && a.Key == "href" && safeLink(a.Val) {
						clean.Attr = append(clean.Attr, a)
					} else if a.Key == "style" && ValidateCSS(a.Val) == nil {
						clean.Attr = append(clean.Attr, a)
					}
				}
				parent.AppendChild(clean)
				parent = clean
			}
		}
	case html.DocumentNode:
	default:
		return nil
	}
	for c := child.FirstChild; c != nil; c = c.NextSibling {
		if err := b.append(parent, c, layout); err != nil {
			return err
		}
	}
	return nil
}

// ExtraContent is shared by page templates and the native PDF renderer.
func ExtraContent(fragment, title string) (*html.Node, error) {
	root := &html.Node{Type: html.ElementNode, DataAtom: atom.Div, Data: "div"}
	if fragment == "" {
		return root, nil
	}
	if len(fragment) > 1<<20 || !utf8.ValidString(fragment) || strings.IndexByte(fragment, 0) >= 0 {
		return nil, ErrTemplate
	}
	nodes, err := html.ParseFragment(strings.NewReader(fragment), root)
	if err != nil {
		return nil, err
	}
	b := pageBuilder{title: title}
	for _, node := range nodes {
		if err := b.append(root, node, false); err != nil {
			return nil, err
		}
	}
	return root, nil
}

func (tpl PageTemplate) apply(content *html.Node, title string) (*html.Node, string, error) {
	if len(tpl.Layout) > 1<<20 || !utf8.ValidString(tpl.Layout) || strings.IndexByte(tpl.Layout, 0) >= 0 {
		return nil, "", ErrTemplate
	}
	extra, err := ExtraContent(tpl.Before, title)
	if err != nil {
		return nil, "", err
	}
	for extra.LastChild != nil {
		node := extra.LastChild
		extra.RemoveChild(node)
		content.InsertBefore(node, content.FirstChild)
	}
	extra, err = ExtraContent(tpl.After, title)
	if err != nil {
		return nil, "", err
	}
	for extra.FirstChild != nil {
		node := extra.FirstChild
		extra.RemoveChild(node)
		content.AppendChild(node)
	}
	b := pageBuilder{title: title, body: content}
	if tpl.Layout != "" {
		doc, err := html.Parse(strings.NewReader(tpl.Layout))
		if err != nil {
			return nil, "", err
		}
		root := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div}
		if err := b.append(root, doc, true); err != nil {
			return nil, "", err
		}
		if b.slots != 1 {
			return nil, "", ErrTemplate
		}
		content = root
	}
	b.css.WriteString(tpl.CSS)
	if err := ValidateCSS(b.css.String()); err != nil {
		return nil, "", err
	}
	return content, b.css.String(), nil
}

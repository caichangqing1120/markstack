package exportpdf

import (
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"

	"markstack/internal/exporthtml"
)

// PageTemplate is a snapshot of the settings used for every page.
type PageTemplate struct {
	Header, Footer, Author string
	ExtraHTML, CSS         string
	BreakH1                bool
}

func (tpl PageTemplate) Validate() error {
	if err := tpl.validateRunningText("MarkStack"); err != nil {
		return err
	}
	if _, err := exporthtml.ExtraContent(tpl.ExtraHTML, "MarkStack"); err != nil {
		return err
	}
	return new(pageRenderer).applyCSS(tpl.CSS)
}

func (tpl PageTemplate) validateRunningText(title string) error {
	// Repeated fields must stay bounded after substitution on every page.
	for _, pattern := range []string{tpl.Header, tpl.Footer} {
		size := int64(len(pattern))
		size += int64(strings.Count(pattern, "{{author}}")) * int64(len(tpl.Author))
		size += int64(strings.Count(pattern, "{{title}}")) * int64(len(title))
		if size > 1<<20 {
			return ErrTooLarge
		}
	}
	return validatePDFText(tpl.Header + tpl.Footer + tpl.Author)
}

func (t PageTemplate) expand(pattern, title string, page int, total string) string {
	return strings.NewReplacer("{{title}}", title, "{{author}}", t.Author, "{{page}}", strconv.Itoa(page), "{{pages}}", total).Replace(pattern)
}

var cssComments = regexp.MustCompile(`(?s)/\*.*?\*/`)
var errCSS = errors.New("invalid PDF style: use @page, body or h1–h6 with supported CSS values")

type printStyle struct {
	breakH1       bool
	headingSizes  [6]float64
	headingColors [6]*[3]uint8
	paper         *[3]uint8
}

func cssNumber(value string, scale map[string]float64, minimum, maximum float64) (float64, error) {
	for unit, factor := range scale {
		if !strings.HasSuffix(value, unit) {
			continue
		}
		n, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(value, unit)), 64)
		n *= factor
		if err == nil && !math.IsNaN(n) && n >= minimum && n <= maximum {
			return n, nil
		}
	}
	return 0, errCSS
}

func cssRGB(value string) (*[3]uint8, error) {
	if len(value) == 4 && value[0] == '#' {
		value = "#" + strings.Repeat(value[1:2], 2) + strings.Repeat(value[2:3], 2) + strings.Repeat(value[3:], 2)
	}
	r, g, b, ok := vectorFillRGB(value)
	if !ok {
		return nil, errCSS
	}
	return &[3]uint8{uint8(r), uint8(g), uint8(b)}, nil
}

func (p *pageRenderer) applyCSS(css string) error {
	if strings.TrimSpace(css) == "" {
		return nil
	}
	if err := exporthtml.ValidateCSS(css); err != nil {
		return err
	}
	css = strings.ToLower(cssComments.ReplaceAllString(css, ""))
	var matched bool
	var lineHeight float64
	for strings.TrimSpace(css) != "" {
		selectors, rest, ok := strings.Cut(css, "{")
		if !ok {
			return errCSS
		}
		rules, tail, ok := strings.Cut(rest, "}")
		if !ok || strings.Contains(rules, "{") {
			return errCSS
		}
		css = tail
		if strings.Count(selectors, ",") > 32 {
			return errCSS
		}
		for selector := range strings.SplitSeq(selectors, ",") {
			selector = strings.TrimSpace(selector)
			level := -1
			if len(selector) == 2 && selector[0] == 'h' && selector[1] >= '1' && selector[1] <= '6' {
				level = int(selector[1] - '1')
			} else if selector != "body" && selector != "html" && selector != "p" && selector != "@page" {
				continue
			}
			for rule := range strings.SplitSeq(rules, ";") {
				if strings.TrimSpace(rule) == "" {
					continue
				}
				key, value, ok := strings.Cut(rule, ":")
				if !ok {
					return errCSS
				}
				value = strings.TrimSpace(value)
				switch strings.TrimSpace(key) {
				case "margin":
					if selector != "@page" && selector != "body" {
						continue
					}
					n, err := cssNumber(value, map[string]float64{"mm": 1, "cm": 10, "pt": 25.4 / 72, "in": 25.4, "px": 25.4 / 96}, 6, 65)
					if err != nil {
						return err
					}
					p.margin, p.topMargin, p.bottomMargin = n, n, n
				case "font-size":
					n, err := cssNumber(value, map[string]float64{"pt": 1, "px": .75}, 6, 72)
					if err != nil {
						return err
					}
					if level >= 0 {
						p.headingSizes[level] = n
					} else {
						p.bodySize = n
					}
				case "line-height":
					n, err := cssNumber(value, map[string]float64{"": 1, "%": .01}, 1, 3)
					if err != nil {
						return err
					}
					lineHeight = n
				case "color":
					c, err := cssRGB(value)
					if err != nil {
						return err
					}
					if level >= 0 {
						p.headingColors[level] = c
					} else {
						p.baseColor, p.hasBaseColor = *c, true
					}
				case "background-color", "background":
					if selector != "body" && selector != "html" && selector != "@page" {
						continue
					}
					c, err := cssRGB(value)
					if err != nil {
						return err
					}
					p.paper = c
				case "break-before", "page-break-before":
					if level != 0 {
						continue
					}
					p.breakH1 = value == "always" || value == "page"
				default:
					continue
				}
				matched = true
			}
		}
	}
	if !matched {
		return errCSS
	}
	if lineHeight > 0 {
		p.lineScale = p.bodySize * 25.4 / 72 * lineHeight / 6
	}
	return nil
}

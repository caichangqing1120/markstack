package vectorrender

import (
	"fmt"
	"html"
	"strings"
	"unicode/utf8"
)

type Point struct{ X, Y float64 }

type Kind uint8

const (
	Text Kind = iota
	Line
	Rect
	Polygon
)

type Op struct {
	Kind                  Kind
	At                    Point
	Width, Height, Radius float64
	Size                  float64
	Text                  string
	Points                []Point
	Dashed, Mono, Label   bool
	Italic, Bold          bool
	Group, AlignLeft      bool
	Fill                  string
}

type Scene struct {
	Width, Height, Baseline float64
	Ops                     []Op
}

type Measure func(string, float64) float64

// WithBackground gives transparent technical drawings a readable paper plate.
// Geometry and source text stay unchanged, including all glyph contour winding.
func (scene Scene) WithBackground(fill string) Scene {
	ops := make([]Op, 1, len(scene.Ops)+1)
	ops[0] = Op{Kind: Rect, Width: scene.Width, Height: scene.Height, Fill: fill}
	scene.Ops = append(ops, scene.Ops...)
	return scene
}

func Approximate(value string, size float64) float64 {
	var units float64
	for _, character := range value {
		switch {
		case strings.ContainsRune("il.,:;'!|", character):
			units += .32
		case strings.ContainsRune("MWmw@∑∏", character):
			units += .9
		case character >= 0x2e80:
			units++
		default:
			units += .64
		}
	}
	return units * size
}

func ValidLabel(value string) bool {
	if !utf8.ValidString(value) {
		return false
	}
	for _, character := range value {
		if character < ' ' || character >= 0x7f && character <= 0x9f ||
			character >= 0xd800 && character <= 0xdfff || character >= 0xfdd0 && character <= 0xfdef || character&0xfffe == 0xfffe {
			return false
		}
	}
	return true
}

func (scene Scene) SVG(label string, inline bool) string {
	var output strings.Builder
	class, align := "markstack-vector-block", ""
	if inline {
		class = "markstack-vector-inline"
		align = fmt.Sprintf(` style="vertical-align:-%.3fpx"`, scene.Height-scene.Baseline)
	}
	fmt.Fprintf(&output, `<svg xmlns="http://www.w3.org/2000/svg" class="%s" role="img" aria-label="%s" viewBox="0 0 %.3f %.3f" width="%.3f" height="%.3f"%s>`, class, html.EscapeString(label), scene.Width, scene.Height, scene.Width, scene.Height, align)
	for _, op := range scene.Ops {
		switch op.Kind {
		case Text:
			if op.Label {
				fmt.Fprintf(&output, `<rect x="%.3f" y="%.3f" width="%.3f" height="%.3f" rx="3" fill="#fff"/>`, op.At.X-3, op.At.Y-op.Size, op.Width+6, op.Size+4)
			}
			if len(op.Points) > 0 {
				fmt.Fprintf(&output, `<polygon aria-label="%s" fill="#24292f" points="`, html.EscapeString(op.Text))
				for _, point := range op.Points {
					fmt.Fprintf(&output, "%.5f,%.5f ", point.X, point.Y)
				}
				output.WriteString(`"/>`)
				continue
			}
			family := "sans-serif"
			if op.Mono {
				family = "monospace"
			} else if op.Italic {
				family = "Georgia,'Times New Roman',serif"
			}
			var styleAttrs strings.Builder
			if op.Italic {
				styleAttrs.WriteString(` font-style="italic"`)
			}
			if op.Bold {
				styleAttrs.WriteString(` font-weight="600"`)
			}
			fmt.Fprintf(&output, `<text x="%.3f" y="%.3f" font-family="%s" font-size="%.3f"%s fill="#24292f">%s</text>`, op.At.X, op.At.Y, family, op.Size, styleAttrs.String(), html.EscapeString(op.Text))
		case Rect:
			if op.Group {
				fmt.Fprintf(&output, `<rect x="%.3f" y="%.3f" width="%.3f" height="%.3f" rx="%.3f" fill="#f6f8fa" fill-opacity="0.55" stroke="#8b949e" stroke-dasharray="4 3" stroke-width="%.3f"/>`, op.At.X, op.At.Y, op.Width, op.Height, op.Radius, op.Size)
			} else {
				fill := "#f2f6fc"
				if op.Fill != "" {
					fill = html.EscapeString(op.Fill)
				}
				rx := op.Radius
				if rx == 0 {
					rx = 4
				}
				fmt.Fprintf(&output, `<rect x="%.3f" y="%.3f" width="%.3f" height="%.3f" rx="%.3f" fill="%s" stroke="#647991" stroke-width="%.3f"/>`, op.At.X, op.At.Y, op.Width, op.Height, rx, fill, op.Size)
			}
		case Line, Polygon:
			if op.Kind == Polygon {
				fill := "#576d84"
				if op.Size > 0 {
					fill = "#eaf2fa"
				}
				if op.Fill != "" {
					fill = html.EscapeString(op.Fill)
				}
				fmt.Fprintf(&output, `<polygon fill="%s"`, fill)
			} else {
				output.WriteString(`<polyline fill="none"`)
			}
			if op.Dashed {
				output.WriteString(` stroke-dasharray="5 4"`)
			}
			if op.Size > 0 {
				fmt.Fprintf(&output, ` stroke="#576d84" stroke-width="%.3f" stroke-linejoin="round"`, op.Size)
			}
			output.WriteString(` points="`)
			for _, point := range op.Points {
				fmt.Fprintf(&output, "%.3f,%.3f ", point.X, point.Y)
			}
			output.WriteString(`"/>`)
		}
	}
	output.WriteString(`</svg>`)
	return output.String()
}

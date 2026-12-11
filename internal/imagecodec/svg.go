package imagecodec

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/fyne-io/oksvg"
	"github.com/srwiley/rasterx"
	"golang.org/x/image/colornames"
	"markstack/internal/vectorrender"
)

const svgNamespace = "http://www.w3.org/2000/svg"

var svgNumbers = regexp.MustCompile(`[-+]?(?:[0-9]+\.?[0-9]*|\.[0-9]+)(?:[eE][-+]?[0-9]+)?`)

type svgNode struct {
	name     string
	attrs    []xml.Attr
	children []*svgNode
	text     string
}

func decodeSVG(data []byte) (result image.Image, err error) {
	// Both parsing and rasterx drawing consume untrusted SVG geometry.
	defer func() {
		if failure := recover(); failure != nil {
			result, err = nil, fmt.Errorf("%w: %v", ErrUnsupportedSVG, failure)
		}
	}()

	root, err := parseStaticSVG(data)
	if err != nil {
		return nil, err
	}
	box, width, height, err := svgViewport(root)
	if err != nil {
		return nil, err
	}
	bitmap := image.NewNRGBA(image.Rect(0, 0, width, height))
	scanner := rasterx.NewScannerGV(width, height, bitmap, bitmap.Bounds())
	dasher := rasterx.NewDasher(width, height, scanner)
	sx, sy := float64(width)/box[2], float64(height)/box[3]
	if svgAttribute(root, "preserveAspectRatio") != "none" {
		sx, sy = min(sx, sy), min(sx, sy)
	}
	base := rasterx.Matrix2D{A: sx, D: sy, E: (float64(width)-box[2]*sx)/2 - box[0]*sx, F: (float64(height)-box[3]*sy)/2 - box[1]*sy}
	dashBudget := float64(maxSVGDashWork)
	var paint func(*svgNode, []*svgNode) error
	paint = func(node *svgNode, ancestors []*svgNode) error {
		switch node.name {
		case "title", "desc":
			return nil
		case "svg", "g":
			for _, child := range node.children {
				if err := paint(child, append(ancestors, node)); err != nil {
					return err
				}
			}
			return nil
		case "text":
			return paintSVGText(bitmap, node, ancestors, base)
		default:
			icon, err := staticSVGShape(node, ancestors, box, width, height)
			if err != nil {
				return fmt.Errorf("%w: %w", ErrUnsupportedSVG, err)
			}
			work, err := svgDashWork(icon, node, ancestors, base)
			if err != nil {
				return err
			}
			if work > dashBudget {
				return ErrTooLarge
			}
			dashBudget -= work
			for index := range icon.SVGPaths {
				icon.SVGPaths[index].DrawTransformed(dasher, 1, base)
			}
			return nil
		}
	}
	if err := paint(root, nil); err != nil {
		return nil, err
	}
	return bitmap, nil
}

func parseStaticSVG(data []byte) (*svgNode, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var root *svgNode
	var stack []*svgNode
	var nodes, numbers, textRunes int
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrUnsupportedSVG, err)
		}
		switch token := token.(type) {
		case xml.Directive:
			return nil, ErrUnsafeSVG
		case xml.ProcInst:
			if token.Target != "xml" || root != nil {
				return nil, ErrUnsafeSVG
			}
		case xml.StartElement:
			nodes++
			if nodes > 2048 || len(stack) >= 32 {
				return nil, ErrTooLarge
			}
			if token.Name.Space != "" && token.Name.Space != svgNamespace {
				return nil, ErrUnsafeSVG
			}
			name := token.Name.Local
			switch name {
			case "script", "foreignObject", "image", "use", "filter", "animate", "animateMotion", "animateTransform", "set":
				return nil, ErrUnsafeSVG
			case "svg", "g", "path", "rect", "circle", "ellipse", "line", "polyline", "polygon", "text", "title", "desc":
			default:
				return nil, fmt.Errorf("%w: %s", ErrUnsupportedSVG, name)
			}
			if len(stack) == 0 && (root != nil || name != "svg") || len(stack) != 0 && name == "svg" {
				return nil, ErrUnsupportedSVG
			}
			if len(stack) != 0 && stack[len(stack)-1].name != "svg" && stack[len(stack)-1].name != "g" {
				return nil, ErrUnsupportedSVG
			}
			node := &svgNode{name: name, attrs: token.Attr}
			seen := make(map[string]bool)
			for _, attribute := range token.Attr {
				key, value := attribute.Name.Local, attribute.Value
				if seen[key] {
					return nil, ErrUnsupportedSVG
				}
				seen[key] = true
				if attribute.Name.Space != "" && attribute.Name.Space != "xmlns" || strings.HasPrefix(strings.ToLower(key), "on") || key == "href" || strings.Contains(strings.ToLower(value), "url(") {
					return nil, ErrUnsafeSVG
				}
				if !svgAllowedAttribute(key) {
					return nil, fmt.Errorf("%w: attribute %s", ErrUnsupportedSVG, key)
				}
				if key == "style" {
					for _, part := range strings.Split(value, ";") {
						if strings.TrimSpace(part) == "" {
							continue
						}
						property, content, ok := strings.Cut(part, ":")
						if !ok || !svgPresentationAttribute(strings.TrimSpace(property)) {
							return nil, ErrUnsupportedSVG
						}
						if svgNumericAttribute(strings.TrimSpace(property)) {
							if err := validateSVGNumbers(content, &numbers); err != nil {
								return nil, err
							}
						}
					}
				}
				if svgNumericAttribute(key) {
					if err := validateSVGNumbers(value, &numbers); err != nil {
						return nil, err
					}
				}
			}
			if root == nil {
				root = node
			} else {
				parent := stack[len(stack)-1]
				parent.children = append(parent.children, node)
			}
			stack = append(stack, node)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(stack) == 0 {
				if strings.TrimSpace(string(token)) != "" {
					return nil, ErrUnsupportedSVG
				}
				continue
			}
			node := stack[len(stack)-1]
			if node.name == "text" || node.name == "title" || node.name == "desc" {
				textRunes += utf8.RuneCount(token)
				if textRunes > 4096 {
					return nil, ErrTooLarge
				}
				node.text += string(token)
			} else if strings.TrimSpace(string(token)) != "" {
				return nil, ErrUnsupportedSVG
			}
		}
	}
	if root == nil || len(stack) != 0 {
		return nil, ErrUnsupportedSVG
	}
	return root, nil
}

func validateSVGNumbers(value string, count *int) error {
	if len(value) > 1<<20 || strings.Contains(strings.ToLower(value), "nan") || strings.Contains(strings.ToLower(value), "inf") || *count > 65536 {
		return ErrTooLarge
	}
	for _, part := range svgNumbers.FindAllString(value, 65537-*count) {
		*count += 1
		parsed, err := strconv.ParseFloat(part, 64)
		if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) || math.Abs(parsed) > 1<<20 || *count > 65536 {
			return ErrTooLarge
		}
	}
	return nil
}

func svgAllowedAttribute(key string) bool {
	if svgPresentationAttribute(key) || svgNumericAttribute(key) {
		return true
	}
	switch key {
	case "xmlns", "version", "preserveAspectRatio", "id", "role", "aria-label", "style":
		return true
	}
	return false
}

func svgPresentationAttribute(key string) bool {
	switch key {
	case "fill", "stroke", "fill-rule", "fill-opacity", "stroke-opacity", "stroke-width", "stroke-linecap", "stroke-linejoin", "stroke-miterlimit", "stroke-dasharray", "stroke-dashoffset", "opacity", "font-size", "font-family", "font-weight", "font-style", "text-anchor":
		return true
	}
	return false
}

func svgNumericAttribute(key string) bool {
	switch key {
	case "width", "height", "viewBox", "x", "y", "dx", "dy", "cx", "cy", "r", "rx", "ry", "x1", "x2", "y1", "y2", "d", "points", "transform", "font-size", "stroke-width", "stroke-miterlimit", "stroke-dasharray", "stroke-dashoffset", "opacity", "fill-opacity", "stroke-opacity":
		return true
	}
	return false
}

func svgAttribute(node *svgNode, key string) string {
	for _, attribute := range node.attrs {
		if attribute.Name.Local == key {
			return strings.TrimSpace(attribute.Value)
		}
	}
	return ""
}

func svgLength(value string, fallback float64) (float64, error) {
	if value == "" {
		return fallback, nil
	}
	value = strings.TrimSpace(strings.TrimSuffix(value, "px"))
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
		return 0, ErrUnsupportedSVG
	}
	return parsed, nil
}

func svgViewport(root *svgNode) ([4]float64, int, int, error) {
	var box [4]float64
	viewBox := svgAttribute(root, "viewBox")
	if viewBox != "" {
		parts := strings.FieldsFunc(viewBox, func(value rune) bool {
			return value == ',' || value == ' ' || value == '\n' || value == '\t' || value == '\r'
		})
		if len(parts) != 4 {
			return box, 0, 0, ErrUnsupportedSVG
		}
		for index, value := range parts {
			var err error
			box[index], err = svgLength(value, 0)
			if err != nil {
				return box, 0, 0, err
			}
		}
	}
	width, err := svgLength(svgAttribute(root, "width"), box[2])
	if err != nil {
		return box, 0, 0, err
	}
	height, err := svgLength(svgAttribute(root, "height"), box[3])
	if err != nil {
		return box, 0, 0, err
	}
	if box[2] == 0 && viewBox == "" {
		box[2], box[3] = width, height
	}
	if width <= 0 || height <= 0 || width > MaxDimension || height > MaxDimension || box[2] <= 0 || box[3] <= 0 || !ValidDimensions(int(math.Ceil(width)), int(math.Ceil(height))) {
		return box, 0, 0, ErrTooLarge
	}
	if align := svgAttribute(root, "preserveAspectRatio"); align != "" && align != "none" && align != "xMidYMid" && align != "xMidYMid meet" {
		return box, 0, 0, ErrUnsupportedSVG
	}
	for _, scale := range []float64{math.Ceil(width) / box[2], math.Ceil(height) / box[3]} {
		if math.IsNaN(scale) || math.IsInf(scale, 0) || scale > 1<<20 {
			return box, 0, 0, ErrTooLarge
		}
	}
	return box, int(math.Ceil(width)), int(math.Ceil(height)), nil
}

func staticSVGShape(node *svgNode, ancestors []*svgNode, box [4]float64, width, height int) (icon *oksvg.SvgIcon, err error) {
	// oksvg can panic on malformed paint values; keep untrusted input at this boundary.
	defer func() {
		if failure := recover(); failure != nil {
			icon, err = nil, fmt.Errorf("%w: %v", ErrUnsupportedSVG, failure)
		}
	}()
	var source bytes.Buffer
	encoder := xml.NewEncoder(&source)
	var starts []xml.StartElement
	for _, ancestor := range ancestors {
		start := xml.StartElement{Name: xml.Name{Local: ancestor.name}}
		for _, attribute := range ancestor.attrs {
			key := attribute.Name.Local
			if !strings.HasPrefix(key, "font-") && key != "text-anchor" && key != "xmlns" && key != "width" && key != "height" && key != "viewBox" {
				start.Attr = append(start.Attr, attribute)
			}
		}
		if ancestor.name == "svg" {
			start.Attr = append(start.Attr, xml.Attr{Name: xml.Name{Local: "width"}, Value: strconv.Itoa(width)}, xml.Attr{Name: xml.Name{Local: "height"}, Value: strconv.Itoa(height)}, xml.Attr{Name: xml.Name{Local: "viewBox"}, Value: fmt.Sprintf("%g %g %g %g", box[0], box[1], box[2], box[3])})
		}
		starts = append(starts, start)
		encoder.EncodeToken(start)
	}
	shape := xml.StartElement{Name: xml.Name{Local: node.name}, Attr: node.attrs}
	encoder.EncodeToken(shape)
	encoder.EncodeToken(shape.End())
	for index := len(starts) - 1; index >= 0; index-- {
		encoder.EncodeToken(starts[index].End())
	}
	if err := encoder.Flush(); err != nil {
		return nil, err
	}
	icon, err = oksvg.ReadIconStream(bytes.NewReader(source.Bytes()), oksvg.StrictErrorMode)
	if err != nil {
		return nil, err
	}

	return icon, nil
}

func paintSVGText(bitmap *image.NRGBA, node *svgNode, ancestors []*svgNode, base rasterx.Matrix2D) error {
	style := map[string]string{"fill": "black", "font-size": "16", "text-anchor": "start"}
	transform := base
	for _, item := range append(ancestors, node) {
		for _, attribute := range item.attrs {
			if svgPresentationAttribute(attribute.Name.Local) {
				style[attribute.Name.Local] = attribute.Value
			}
			if attribute.Name.Local == "style" {
				for _, declaration := range strings.Split(attribute.Value, ";") {
					key, value, ok := strings.Cut(declaration, ":")
					if ok {
						style[strings.TrimSpace(key)] = strings.TrimSpace(value)
					}
				}
			}
		}
		if svgAttribute(item, "transform") != "" {
			return fmt.Errorf("%w: transformed text", ErrUnsupportedSVG)
		}
	}
	if transform.A != transform.D || style["font-weight"] != "" && style["font-weight"] != "normal" && style["font-weight"] != "400" || style["font-style"] != "" && style["font-style"] != "normal" || style["stroke"] != "" && style["stroke"] != "none" {
		return fmt.Errorf("%w: text style", ErrUnsupportedSVG)
	}
	x, err := svgLength(svgAttribute(node, "x"), 0)
	if err != nil {
		return err
	}
	y, err := svgLength(svgAttribute(node, "y"), 0)
	if err != nil {
		return err
	}
	dx, err := svgLength(svgAttribute(node, "dx"), 0)
	if err != nil {
		return err
	}
	dy, err := svgLength(svgAttribute(node, "dy"), 0)
	if err != nil {
		return err
	}
	x, y = x+dx, y+dy
	size, err := svgLength(style["font-size"], 16)
	if err != nil || size <= 0 || size*transform.A > 512 {
		return ErrTooLarge
	}
	ink, err := svgTextColor(style["fill"])
	if err != nil {
		return err
	}
	for _, key := range []string{"opacity", "fill-opacity"} {
		opacity, err := svgLength(style[key], 1)
		if err != nil || opacity < 0 || opacity > 1 {
			return ErrUnsupportedSVG
		}
		ink.A = uint8(math.Round(float64(ink.A) * opacity))
	}
	x, y = transform.Transform(x, y)
	size *= transform.A
	width := vectorrender.MeasureTextWidth(node.text, size)
	switch style["text-anchor"] {
	case "middle":
		x -= width / 2
	case "end":
		x -= width
	case "start":
	default:
		return ErrUnsupportedSVG
	}
	vectorrender.DrawTextOnImage(bitmap, node.text, x, y, size, ink)
	return nil
}

func svgTextColor(value string) (color.NRGBA, error) {
	value = strings.TrimSpace(value)
	if value == "none" {
		return color.NRGBA{}, nil
	}
	if named, ok := colornames.Map[strings.ToLower(value)]; ok {
		return color.NRGBAModel.Convert(named).(color.NRGBA), nil
	}
	if strings.HasPrefix(value, "#") {
		value = strings.TrimPrefix(value, "#")
		if len(value) == 3 {
			value = string([]byte{value[0], value[0], value[1], value[1], value[2], value[2]})
		}
		if len(value) == 6 {
			parsed, err := strconv.ParseUint(value, 16, 24)
			if err == nil {
				return color.NRGBA{R: uint8(parsed >> 16), G: uint8(parsed >> 8), B: uint8(parsed), A: 255}, nil
			}
		}
	}
	return color.NRGBA{}, fmt.Errorf("%w: text fill", ErrUnsupportedSVG)
}

package imagecodec

import (
	"math"
	"strconv"
	"strings"

	"github.com/fyne-io/oksvg"
	"github.com/srwiley/rasterx"
	"golang.org/x/image/math/fixed"
)

const maxSVGDashWork = 1 << 18

// Count transformed control-polygon length: it bounds the flattened curve
// length without entering rasterx's dash loop or visiting every dash.
func svgDashWork(icon *oksvg.SvgIcon, node *svgNode, ancestors []*svgNode, base rasterx.Matrix2D) (float64, error) {
	matrix := rasterx.Identity
	for _, item := range append(ancestors, node) {
		var err error
		matrix, err = svgDashTransform(matrix, svgAttribute(item, "transform"))
		if err != nil {
			return 0, err
		}
	}
	matrix = base.Mult(matrix)
	work := 0.0
	for _, shape := range icon.SVGPaths {
		smallest := math.Inf(1)
		for _, dash := range shape.Dash {
			if dash < 0 || dash > 0 && dash < 1.0/64 {
				return 0, ErrTooLarge
			}
			if dash > 0 {
				smallest = min(smallest, math.Floor(dash*64)/64)
			}
		}
		measure := svgDashMeasure{matrix: matrix}
		shape.Path.AddTo(&measure)
		if measure.invalid || shape.LineWidth < 0 || shape.LineWidth > MaxDimension {
			return 0, ErrTooLarge
		}
		// Solid curves and round caps/joins also expand inside rasterx.
		work += measure.length + float64(measure.segments)*(1+shape.LineWidth*max(1, shape.MiterLimit))
		if math.IsInf(smallest, 1) {
			if work > maxSVGDashWork {
				return 0, ErrTooLarge
			}
			continue
		}
		// Zero-length entries still cost loop iterations. Every subpath restarts
		// the offset walk, so include both in the whole-image work estimate.
		work += float64(len(shape.Dash)) * (measure.length/smallest + float64(measure.segments) + float64(measure.starts)*(1+math.Abs(shape.DashOffset)/smallest))
		if math.IsNaN(work) || math.IsInf(work, 0) || work > maxSVGDashWork {
			return 0, ErrTooLarge
		}
	}
	return work, nil
}

type svgDashMeasure struct {
	matrix           rasterx.Matrix2D
	invalid          bool
	start, current   fixed.Point26_6
	length           float64
	starts, segments int
}

func (m *svgDashMeasure) transform(point fixed.Point26_6) fixed.Point26_6 {
	x, y := m.matrix.Transform(float64(point.X)/64, float64(point.Y)/64)
	if math.IsNaN(x) || math.IsNaN(y) || math.IsInf(x, 0) || math.IsInf(y, 0) || math.Abs(x) > 1<<20 || math.Abs(y) > 1<<20 {
		m.invalid = true
		return fixed.Point26_6{}
	}
	return m.matrix.TFixed(point)
}
func (m *svgDashMeasure) Start(point fixed.Point26_6) {
	point = m.transform(point)
	m.start, m.current = point, point
	m.starts++
}
func (m *svgDashMeasure) Line(point fixed.Point26_6) { m.line(m.transform(point)) }
func (m *svgDashMeasure) line(point fixed.Point26_6) {
	m.length += math.Hypot(float64(point.X)-float64(m.current.X), float64(point.Y)-float64(m.current.Y)) / 64
	m.current = point
	m.segments++
}
func (m *svgDashMeasure) QuadBezier(control, end fixed.Point26_6) { m.Line(control); m.Line(end) }
func (m *svgDashMeasure) CubeBezier(a, b, end fixed.Point26_6)    { m.Line(a); m.Line(b); m.Line(end) }
func (m *svgDashMeasure) Stop(closed bool) {
	if closed {
		m.line(m.start)
	}
}

// Match oksvg's transform operations, then use rasterx's own fixed-point
// transform for the estimate, including its quantization of control points.
func svgDashTransform(matrix rasterx.Matrix2D, value string) (rasterx.Matrix2D, error) {
	for _, part := range strings.Split(value, ")") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		name, raw, ok := strings.Cut(strings.TrimSpace(part), "(")
		if !ok {
			return matrix, ErrUnsupportedSVG
		}
		tokens := svgNumbers.FindAllString(raw, -1)
		values := make([]float64, len(tokens))
		for i, token := range tokens {
			parsed, err := strconv.ParseFloat(token, 64)
			if err != nil {
				return matrix, ErrUnsupportedSVG
			}
			values[i] = parsed
		}
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "matrix":
			if len(values) != 6 {
				return matrix, ErrUnsupportedSVG
			}
			matrix = matrix.Mult(rasterx.Matrix2D{A: values[0], B: values[1], C: values[2], D: values[3], E: values[4], F: values[5]})
		case "scale", "translate":
			if len(values) < 1 || len(values) > 2 {
				return matrix, ErrUnsupportedSVG
			}
			y := 0.0
			if len(values) == 2 {
				y = values[1]
			}
			if strings.EqualFold(strings.TrimSpace(name), "scale") {
				matrix = matrix.Scale(values[0], y)
			} else {
				matrix = matrix.Translate(values[0], y)
			}
		case "rotate":
			if len(values) != 1 && len(values) != 3 {
				return matrix, ErrUnsupportedSVG
			}
			angle := values[0] * math.Pi / 180
			if len(values) == 3 {
				matrix = matrix.Translate(values[1], values[2]).Rotate(angle).Translate(-values[1], -values[2])
			} else {
				matrix = matrix.Rotate(angle)
			}
		case "skewx", "skewy":
			if len(values) != 1 {
				return matrix, ErrUnsupportedSVG
			}
			if strings.EqualFold(strings.TrimSpace(name), "skewx") {
				matrix = matrix.SkewX(values[0] * math.Pi / 180)
			} else {
				matrix = matrix.SkewY(values[0] * math.Pi / 180)
			}
		default:
			return matrix, ErrUnsupportedSVG
		}
	}
	return matrix, nil
}

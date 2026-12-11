package imagecodec

import (
	"errors"
	"github.com/srwiley/rasterx"
	"strings"
	"testing"
)

func TestSVGInvalidColorReturnsError(t *testing.T) {
	for _, paint := range []string{`fill="hsl(0,,)"`, `style="stroke:hsl(0,%,)"`} {
		if _, _, err := Decode([]byte(`<svg width="16" height="16"><rect width="16" height="16" ` + paint + `/></svg>`)); !errors.Is(err, ErrUnsupportedSVG) {
			t.Fatalf("invalid color accepted: %v", err)
		}
	}
}

func TestSVGRejectsUnboundedDashWorkBeforeDrawing(t *testing.T) {
	for _, attrs := range []string{
		`stroke-dasharray="0.02" stroke-dashoffset="1000000"`,
		`style="stroke-dasharray:0.0001;stroke-dashoffset:1000000"`,
	} {
		if _, _, err := Decode([]byte(`<svg width="16" height="16"><path d="M0 0L16 16" stroke="black" ` + attrs + `/></svg>`)); !errors.Is(err, ErrTooLarge) {
			t.Fatalf("unbounded dashes accepted before drawing: %v", err)
		}
	}
}

func TestSVGLegalZeroAndPositiveDashesStillRender(t *testing.T) {
	for _, dash := range []string{"0,4", "4,2", "0,0"} {
		if _, _, err := Decode([]byte(`<svg width="16" height="16"><path d="M0 0L16 16" stroke="black" stroke-dasharray="` + dash + `"/></svg>`)); err != nil {
			t.Fatalf("dash %s rejected: %v", dash, err)
		}
	}
}

func TestSVGRejectsExcessiveDashedPathLength(t *testing.T) {
	for _, source := range []string{
		`<svg width="16" height="16"><path d="M0 0L1000000 0" stroke="black" stroke-dasharray="0.02"/></svg>`,
		`<svg width="16" height="16"><g transform="scale(100000,1)"><path d="M0 0L16 0" stroke="black" stroke-dasharray="0.02"/></g></svg>`,
		`<svg width="16" height="16">` + strings.Repeat(`<path d="M0 0L1000 0" stroke="black" stroke-dasharray="0.02"/>`, 5) + `</svg>`,
	} {
		if _, _, err := Decode([]byte(source)); !errors.Is(err, ErrTooLarge) {
			t.Fatalf("excessive dashed geometry accepted: %v", err)
		}
	}
}

func TestSVGDashedGeometryFitsAfterDownscale(t *testing.T) {
	for _, source := range []string{
		`<svg width="16" height="16" viewBox="0 0 1600 1600"><path d="M0 0L1600 0" stroke="black" stroke-dasharray="0.02"/></svg>`,
		`<svg width="16" height="16"><path transform="scale(0.00001,1)" d="M0 0L1000000 0" stroke="black" stroke-dasharray="0.02"/></svg>`,
	} {
		if _, _, err := Decode([]byte(source)); err != nil {
			t.Fatalf("bounded transformed dashes rejected: %v", err)
		}
	}
}

func TestSVGDrawingPanicReturnsError(t *testing.T) {
	source := `<svg width="16" height="16"><path d="M0 0 Q0 0 10 10" stroke="black" stroke-linejoin="arc"/></svg>`
	if _, _, err := Decode([]byte(source)); !errors.Is(err, ErrUnsupportedSVG) {
		t.Fatalf("drawing panic was not converted to an error: %v", err)
	}
}

func TestSVGNonDashedGeometryHasPreflightBudget(t *testing.T) {
	for _, source := range []string{
		`<svg width="16" height="16"><g transform="scale(1000,1000)"><path d="M0 0 Q1000000 1000000 0 0" stroke="black"/></g></svg>`,
		`<svg width="16" height="16"><path d="M0 0L10 10" stroke="black" stroke-width="1000000" stroke-linecap="round"/></svg>`,
	} {
		root, err := parseStaticSVG([]byte(source))
		if err != nil {
			t.Fatal(err)
		}
		ancestors := []*svgNode{root}
		node := root.children[0]
		if node.name == "g" {
			ancestors = append(ancestors, node)
			node = node.children[0]
		}
		icon, err := staticSVGShape(node, ancestors, [4]float64{0, 0, 16, 16}, 16, 16)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svgDashWork(icon, node, ancestors, rasterx.Identity); !errors.Is(err, ErrTooLarge) {
			t.Fatalf("unbounded solid geometry passed preflight: %v", err)
		}
	}
}

func TestSVGSolidGeometryBudgetIsSharedAcrossNodes(t *testing.T) {
	source := `<svg width="16" height="16">` + strings.Repeat(`<path d="M0 0L1000 0" stroke="black"/>`, 300) + `</svg>`
	if _, _, err := Decode([]byte(source)); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("aggregate solid geometry accepted: %v", err)
	}
}

func TestSVGNormalSolidCurvesRemainAvailable(t *testing.T) {
	for _, join := range []string{"round", "bevel", "miter", "arc"} {
		source := `<svg width="32" height="32"><path d="M0 0Q10 20 20 10C24 10 24 20 30 20" fill="none" stroke="black" stroke-width="2" stroke-linejoin="` + join + `"/></svg>`
		if _, _, err := Decode([]byte(source)); err != nil {
			t.Fatalf("normal %s solid curve rejected: %v", join, err)
		}
	}
}

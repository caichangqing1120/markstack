package mathrender

import (
	"strings"
	"testing"

	"markstack/internal/vectorrender"
)

func TestEditorialMathTypographyAndEnvironments(t *testing.T) {
	// 1. Calligraphic, Blackboard Bold, Bold, Text, Binom, Accents
	samples := []struct {
		latex string
		want  string
	}{
		{`\mathcal{O}(n \log n)`, "𝒪"},
		{`x \in \mathbb{R}^d`, "ℝ"},
		{`\mathbf{W}\vec{x} + \hat{b}`, "→"},
		{`\binom{n}{k} = \frac{n!}{k!(n-k)!}`, "n"},
		{`\begin{aligned} f(x) &= x^2 + 1 \\ &= (x+0)^2 + 1 \end{aligned}`, "f"},
		{`f(x) = \begin{cases} 0 & x < 0 \\ 1 & \text{otherwise} \end{cases}`, "otherwise"},
	}
	for _, tc := range samples {
		scene, err := Layout(tc.latex, 16, nil)
		if err != nil || len(scene.Ops) == 0 {
			t.Fatalf("Layout(%q) failed: %v", tc.latex, err)
		}
		var glyphs strings.Builder
		for _, op := range scene.Ops {
			glyphs.WriteString(op.Text)
		}
		if !strings.Contains(glyphs.String(), tc.want) {
			t.Fatalf("Layout(%q) glyphs=%q missing %q", tc.latex, glyphs.String(), tc.want)
		}
	}

	// 2. Variables default to Italic while operators stay upright, and relational = gets spacing.
	einstein, err := Layout(`E = \sin x`, 16, nil)
	if err != nil {
		t.Fatal(err)
	}
	var eOp, eqOp, sinOp vectorrender.Op
	for _, op := range einstein.Ops {
		switch op.Text {
		case "E":
			eOp = op
		case "=":
			eqOp = op
		case "sin":
			sinOp = op
		}
	}
	if !eOp.Italic {
		t.Fatal("expected variable E to render Italic")
	}
	if sinOp.Italic {
		t.Fatal("expected operator \\sin to render upright")
	}
	if eqOp.At.X <= eOp.At.X+eOp.Width {
		t.Fatalf("expected relational operator spacing before '=': E ends %.2f, '=' at %.2f", eOp.At.X+eOp.Width, eqOp.At.X)
	}
}

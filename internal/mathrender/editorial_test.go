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
		{`\mathbf{W}\vec{x} + \hat{b}`, "W"},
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

func TestAcademicLongTailMacrosAndLimits(t *testing.T) {
	cases := []struct {
		latex    string
		wantText []string
		minLines int
	}{
		{
			latex:    `\sum_{\substack{1 \le i \le n \\ i \ne j}} a_{ij}`,
			wantText: []string{"∑", "≤", "≠", "a"},
		},
		{
			latex:    `\sum\limits_{k=1}^{n} x_k`,
			wantText: []string{"∑", "k", "n", "x"},
		},
		{
			latex:    `f(x) \overset{\text{def}}{=} g(x) \stackrel{p}{\to} \underset{\theta \in \Theta}{\min} \mathcal{L}(\theta)`,
			wantText: []string{"def", "=", "→", "min", "ℒ"},
		},
		{
			latex:    `\overbrace{x_1 + \cdots + x_n}^{n\text{项}} = \underbrace{a + b + c}_{3}`,
			wantText: []string{"x", "n项", "3"},
			minLines: 2,
		},
		{
			latex:    `\frac{\cancel{(x+1)}(x-1)}{\bcancel{x+1}} + \xcancel{z}`,
			wantText: []string{"x", "z"},
			minLines: 5,
		},
		{
			latex:    `\theta^* = \operatorname*{argmin}_{\theta \in \mathbb{R}^d} \|A\theta - b\|_2`,
			wantText: []string{"argmin", "ℝ", "‖"},
		},
	}

	for _, tc := range cases {
		scene, err := Layout(tc.latex, 16, nil)
		if err != nil || len(scene.Ops) == 0 {
			t.Fatalf("Layout(%q) failed: %v", tc.latex, err)
		}
		var glyphs strings.Builder
		lines := 0
		for _, op := range scene.Ops {
			glyphs.WriteString(op.Text)
			if op.Kind == vectorrender.Line {
				lines++
			}
		}
		for _, w := range tc.wantText {
			if !strings.Contains(glyphs.String(), w) {
				t.Fatalf("Layout(%q) glyphs=%q missing %q", tc.latex, glyphs.String(), w)
			}
		}
		if lines < tc.minLines {
			t.Fatalf("Layout(%q) lines=%d, want >= %d", tc.latex, lines, tc.minLines)
		}
	}

	// Verify \operatorname*{argmin}_{\theta} places \theta centered below argmin (not to the right).
	argminScene, err := Layout(`\operatorname*{argmin}_{\theta}`, 16, nil)
	if err != nil {
		t.Fatal(err)
	}
	var firstOp, lastOp, subBox vectorrender.Op
	for _, op := range argminScene.Ops {
		switch op.Text {
		case "a":
			firstOp = op
		case "n":
			lastOp = op
		case "θ":
			subBox = op
		}
	}
	if firstOp.Text == "" || lastOp.Text == "" || subBox.Text == "" || firstOp.Italic {
		t.Fatalf("missing or italic argmin/theta ops: %+v", argminScene.Ops)
	}
	if subBox.At.X <= firstOp.At.X || subBox.At.X >= lastOp.At.X+lastOp.Width || subBox.At.Y <= firstOp.At.Y {
		t.Fatalf("expected theta centered below argmin: argmin=(%.2f..%.2f, y=%.2f), theta=(%.2f, y=%.2f)",
			firstOp.At.X, lastOp.At.X+lastOp.Width, firstOp.At.Y, subBox.At.X, subBox.At.Y)
	}

	// Malformed long-tail macros must fail closed cleanly.
	for _, bad := range []string{`\substack{}`, `\overset{a}`, `\underset{a}`, `\overbrace{x`, `\cancel{`} {
		if scene, err := Layout(bad, 16, nil); err == nil || len(scene.Ops) != 0 {
			t.Fatalf("expected fail-closed on malformed %q, got err=%v ops=%d", bad, err, len(scene.Ops))
		}
	}
}

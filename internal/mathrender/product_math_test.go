package mathrender

import (
	"errors"
	"math"
	"strings"
	"testing"

	"markstack/internal/vectorrender"
)

func productMath(t *testing.T, source string) vectorrender.Scene {
	t.Helper()
	scene, err := Layout(source, 16, nil)
	if err != nil {
		t.Fatalf("Layout(%q): %v", source, err)
	}
	return scene
}

func mathText(t *testing.T, scene vectorrender.Scene, value string) vectorrender.Op {
	t.Helper()
	for _, op := range scene.Ops {
		if op.Kind == vectorrender.Text && op.Text == value {
			return op
		}
	}
	t.Fatalf("formula lost %q", value)
	return vectorrender.Op{}
}

func TestProductMathFractionAndBinomialAliases(t *testing.T) {
	for _, command := range []string{"cfrac", "dbinom", "tbinom"} {
		t.Run(command, func(t *testing.T) {
			scene := productMath(t, `\`+command+`{a}{b}`)
			a, b := mathText(t, scene, "a"), mathText(t, scene, "b")
			if a.At.Y >= b.At.Y {
				t.Fatal("numerator must be above denominator")
			}
			lines := 0
			for _, op := range scene.Ops {
				if op.Kind == vectorrender.Line {
					lines++
				}
			}
			if command == "cfrac" && lines != 1 || command != "cfrac" && lines != 0 {
				t.Fatalf("fraction/binomial rule mismatch: lines=%d", lines)
			}
		})
	}
}

func TestProductMathTextStylesPreserveSpaces(t *testing.T) {
	for _, tc := range []struct {
		command, text      string
		bold, italic, mono bool
	}{
		{"textbf", "hello world", true, false, false},
		{"textit", "hello world", false, true, false},
		{"texttt", "a b", false, false, true},
		{"mathtt", "x", false, false, true},
	} {
		t.Run(tc.command, func(t *testing.T) {
			scene := productMath(t, `\`+tc.command+`{`+tc.text+`}`)
			op := mathText(t, scene, tc.text)
			if op.Bold != tc.bold || op.Italic != tc.italic || op.Mono != tc.mono {
				t.Fatalf("style lost: %+v", op)
			}
		})
	}
	scene := productMath(t, `\mathscr{ABC}`)
	var glyphs strings.Builder
	for _, op := range scene.Ops {
		glyphs.WriteString(op.Text)
	}
	if glyphs.String() != "𝒜ℬ𝒞" {
		t.Fatalf("script alphabet lost: %q", glyphs.String())
	}
}

func TestProductMathLargeOperators(t *testing.T) {
	for _, tc := range []struct{ command, glyph string }{
		{"coprod", "∐"}, {"bigcup", "⋃"}, {"bigcap", "⋂"}, {"bigoplus", "⨁"}, {"bigotimes", "⨂"}, {"bigvee", "⋁"}, {"bigwedge", "⋀"}, {"iint", "∬"}, {"iiint", "∭"},
	} {
		t.Run(tc.command, func(t *testing.T) {
			scene := productMath(t, `\`+tc.command+`\limits_{k=1}^{n} x`)
			op, lower, upper := mathText(t, scene, tc.glyph), mathText(t, scene, "k"), mathText(t, scene, "n")
			if op.Size <= 16 || lower.At.Y <= op.At.Y || upper.At.Y >= op.At.Y {
				t.Fatalf("large operator/limits lost: %+v %+v %+v", op, lower, upper)
			}
		})
	}
	for _, command := range []string{"limsup", "liminf"} {
		scene := productMath(t, `\`+command+`_{n\to\infty} x_n`)
		if op := mathText(t, scene, strings.Replace(command, "lim", "lim ", 1)); op.Italic {
			t.Fatal("limit operator must be upright")
		}
	}
}

func TestProductMathArrayAlignmentAndBracedEnvironments(t *testing.T) {
	scene := productMath(t, `\begin{array}{l|r}\text{a}&\text{x}\\\text{wide}&\text{long}\end{array}`)
	a, wide := mathText(t, scene, "a"), mathText(t, scene, "wide")
	x, long := mathText(t, scene, "x"), mathText(t, scene, "long")
	if a.At.X != wide.At.X || math.Abs(x.At.X+x.Width-long.At.X-long.Width) > .001 || a.At.Y >= wide.At.Y {
		t.Fatal("array did not preserve declared column alignment/row order")
	}
	rule := false
	for _, op := range scene.Ops {
		if op.Kind == vectorrender.Line && len(op.Points) == 2 && op.Points[0].X == op.Points[1].X && op.Points[0].X > wide.At.X+wide.Width && op.Points[0].X < long.At.X {
			rule = true
		}
	}
	if !rule {
		t.Fatal("array column separator was dropped")
	}
	for _, source := range []string{`\begin{Bmatrix}a&b\\c&d\end{Bmatrix}`, `\begin{dcases}x&x>0\\0&\text{otherwise}\end{dcases}`} {
		scene := productMath(t, source)
		mathText(t, scene, "{")
	}
	for _, source := range []string{`\begin{array}{q}a\end{array}`, `\begin{array}{cc}a&b&c\end{array}`, `\begin{dcases}x`, `\cfrac{a}`, `\texttt{unterminated`} {
		if scene, err := Layout(source, 16, nil); !errors.Is(err, ErrUnsupported) || len(scene.Ops) != 0 {
			t.Fatalf("malformed extension accepted: %q %v", source, err)
		}
	}
}

func TestProductMathStyleReachesMatrixCells(t *testing.T) {
	scene := productMath(t, `\mathtt{\begin{matrix}a&b\end{matrix}}`)
	for _, value := range []string{"a", "b"} {
		if op := mathText(t, scene, value); !op.Mono || op.Italic {
			t.Fatalf("matrix cell lost surrounding monospace style: %+v", op)
		}
	}
}

func TestProductMathDoubleArrayRulesAreDistinct(t *testing.T) {
	scene := productMath(t, `\begin{array}{c||c}a&b\end{array}`)
	var positions []float64
	for _, op := range scene.Ops {
		if op.Kind == vectorrender.Line && len(op.Points) == 2 {
			positions = append(positions, op.Points[0].X)
		}
	}
	if len(positions) != 2 || positions[0] >= positions[1] {
		t.Fatalf("double array separator collapsed: %v", positions)
	}
}

func TestProductMathAdditionalSymbolAliases(t *testing.T) {
	for _, tc := range []struct{ command, glyph string }{
		{"vert", "|"}, {"Vert", "‖"}, {"lbrace", "{"}, {"rbrace", "}"}, {"ast", "∗"}, {"odot", "⊙"}, {"setminus", "∖"}, {"longrightarrow", "⟶"}, {"Longrightarrow", "⟹"}, {"degree", "°"}, {"therefore", "∴"}, {"because", "∵"},
	} {
		scene := productMath(t, `\`+tc.command)
		mathText(t, scene, tc.glyph)
	}
}

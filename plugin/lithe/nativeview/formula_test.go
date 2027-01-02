package main

import (
	"strings"
	"testing"

	"markstack/internal/editorhost"
	"markstack/internal/editorhost/protocol"
)

func TestFormulaProjection(t *testing.T) {
	for _, tc := range []struct {
		src     string
		display bool
		body    string
	}{
		{"$$x^2$$", true, "x^2"},
		{"$$\r\n\\frac{1}{3}\r\n$$", true, "\\frac{1}{3}"},
		{"\\[a+b\\]", true, "a+b"},
		{"相对论 $E=mc^2$ 例子", false, "E=mc^2"},
		{"**相对论** \\(E=mc^2\\) 例子", false, "E=mc^2"},
		{"价格 $5 and $10", false, ""},
		{"```go\n$$x^2$$\n```", false, ""},
		{"`$x^2$`", false, ""},
		{"$$\\notSupported{x}$$", true, ""},
	} {
		b := editorhost.Buffer{Source: tc.src}
		rows, err := b.Canvas(false)
		if err != nil || len(rows) != 1 {
			t.Fatalf("%q -> %v %v", tc.src, rows, err)
		}
		row := rows[0]
		if isDisplayMath(row) != tc.display {
			t.Errorf("display %q", tc.src)
		}
		tokens := formulaTokens(row, row.Text, 16, nil)
		if tc.body == "" {
			if len(tokens) > 0 {
				t.Errorf("unexpected math in %q", tc.src)
			}
			continue
		}
		if len(tokens) != 1 || len(tokens[0].scene.Ops) == 0 || row.Text[tokens[0].a:tokens[0].z] != tc.body {
			t.Fatalf("bad formula in %q: %+v", tc.src, tokens)
		}
		change, err := b.Change(editorhost.Change{Text: strings.Replace(row.Text, tc.body, tc.body+"+k", 1)})
		if err != nil || change.Next != strings.Replace(tc.src, tc.body, tc.body+"+k", 1) {
			t.Errorf("projection damaged %q: %q %v", tc.src, change.Next, err)
		}
	}
}

func TestFormulaStaleRanges(t *testing.T) {
	b := protocol.Block{Text: "$a$", Styles: []protocol.Style{{Start: 1, End: 2, Kind: "math"}}}
	for _, s := range []string{"新$b$", "$", "a", "", strings.Repeat("a", 9000)} {
		if len(formulaTokens(b, s, 16, nil)) != 0 {
			t.Errorf("reused obsolete offsets on %.10q", s)
		}
	}
}

func TestFormulaAdjacentTyping(t *testing.T) {
	b := editorhost.Buffer{Source: "甲 $x^2$ 与 $y_1$"}
	blocks, err := b.Canvas(false)
	if err != nil || len(blocks) != 1 {
		t.Fatal(blocks, err)
	}
	row := blocks[0]
	for _, tc := range []struct {
		input  string
		bodies string
	}{
		{"甲 $x^2$ 与 $y_1$ni", "x^2;y_1"},
		{"前甲 $x^2$ 与 $y_1$", "x^2;y_1"},
		{"甲 $x^2$ 和 $y_1$", "x^2;y_1"},
		{"甲 $x^20$ 与 $y_1$", "y_1"},
		{"甲 $x^2$ 与 $ya_1$", "x^2"},
		{"甲 \\$x^2$ 与 $y_1$", "y_1"},
		{"甲 $x^2$ 与 $y_1$3", "x^2"},
	} {
		var bodies []string
		for _, token := range formulaTokens(row, tc.input, 16, nil) {
			bodies = append(bodies, tc.input[token.a:token.z])
		}
		if got := strings.Join(bodies, ";"); got != tc.bodies {
			t.Errorf("%q: %q want %q", tc.input, got, tc.bodies)
		}
	}
}

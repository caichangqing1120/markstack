package exportdocx

import (
	"bytes"
	"encoding/xml"
	"strings"
	"testing"
)

// Follow namespace-qualified children so a misplaced run, detached script or
// missing declaration in an individual DOCX part fails the test.
type equationXML struct {
	XMLName  xml.Name
	Text     string        `xml:",chardata"`
	Children []equationXML `xml:",any"`
}

func (x equationXML) child(t *testing.T, path string) equationXML {
	t.Helper()
	for _, name := range strings.Split(path, "/") {
		ns := "http://schemas.openxmlformats.org/officeDocument/2006/math"
		if strings.HasPrefix(name, "w:") {
			ns, name = wordNS, name[2:]
		}
		found := false
		for _, c := range x.Children {
			if c.XMLName == (xml.Name{Space: ns, Local: name}) {
				x, found = c, true
				break
			}
		}
		if !found {
			t.Fatalf("missing %s under %s in %s", name, x.XMLName.Local, path)
		}
	}
	return x
}

func (x equationXML) text() string {
	var s strings.Builder
	s.WriteString(x.Text)
	for _, c := range x.Children {
		s.WriteString(c.text())
	}
	return s.String()
}

func renderEquations(t *testing.T, source string) (equationXML, map[string][]byte) {
	t.Helper()
	data, err := RenderMarkdown([]byte(source), nil)
	if err != nil {
		t.Fatal(err)
	}
	parts := readParts(t, data)
	var root equationXML
	if err := xml.Unmarshal(parts["word/document.xml"], &root); err != nil {
		t.Fatal(err)
	}
	return root.child(t, "w:body"), parts
}

func TestDOCXEditableMathInlineAndDisplay(t *testing.T) {
	body, parts := renderEquations(t, `测量 $x_i^2+\alpha\times\beta-\gamma\div\pi$ 的值。

$$
\frac{\sqrt[3]{a+b}}{\sqrt{x_2}}
$$
`)
	inline := body.Children[0]
	if got := inline.text(); got != "测量 xi2+α×β−γ÷π 的值。" {
		t.Errorf("inline formula lost adjacent text or symbols: %q", got)
	}
	script := inline.child(t, "oMath/sSubSup")
	for name, want := range map[string]string{"e": "x", "sub": "i", "sup": "2"} {
		if got := script.child(t, name).text(); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	frac := body.Children[1].child(t, "oMathPara/oMath/f")
	for path, want := range map[string]string{
		"num/rad/deg": "3", "num/rad/e": "a+b", "den/rad/deg": "", "den/rad/e/sSub/e": "x", "den/rad/e/sSub/sub": "2",
	} {
		if got := frac.child(t, path).text(); got != want {
			t.Errorf("%s = %q, want %q", path, got, want)
		}
	}
	requireXML(t, parts["word/document.xml"], `w:ascii="Cambria Math"`, `<m:degHide m:val="1"/>`, `w:jc w:val="center"`)
	requireXML(t, parts["word/styles.xml"], `w:eastAsia="Noto Sans SC"`)
	for name := range parts {
		if strings.HasPrefix(name, "word/media/") {
			t.Errorf("unnecessary formula image %s", name)
		}
	}
	if bytes.Contains(parts["word/_rels/document.xml.rels"], []byte("/image")) {
		t.Error("unexpected formula image relationship")
	}
}

func TestDOCXEditableMathNaryAndLimits(t *testing.T) {
	body, parts := renderEquations(t, `$$
\sum_{k=1}^{n} k^2 = \lim_{x\to\infty}\frac{1}{x}
$$`)
	eq := body.child(t, "w:p/oMathPara/oMath")
	for path, want := range map[string]string{"nary/sub": "k=1", "nary/sup": "n", "nary/e/sSup/e": "k", "nary/e/sSup/sup": "2", "limLow/e": "lim", "limLow/lim": "x→∞", "f/num": "1", "f/den": "x"} {
		if got := eq.child(t, path).text(); got != want {
			t.Errorf("%s = %q, want %q", path, got, want)
		}
	}
	requireXML(t, parts["word/document.xml"], `<m:chr m:val="∑"/>`)
}

func TestDOCXEditableMathEscapesAndFootnotes(t *testing.T) {
	body, parts := renderEquations(t, `比较 $x<y>z$ 和 `+" `$a$` "+`尾注[^1]。

[^1]: 结果 $\delta^2$。`)
	if got := body.child(t, "w:p/oMath").text(); got != "x<y>z" {
		t.Errorf("comparison = %q", got)
	}
	requireXML(t, parts["word/document.xml"], "$a$", "&lt;", "&gt;")
	var notes equationXML
	if err := xml.Unmarshal(parts["word/footnotes.xml"], &notes); err != nil {
		t.Fatal(err)
	}
	footnote := notes.Children[len(notes.Children)-1]
	if got := footnote.child(t, "w:p/oMath/sSup").text(); got != "δ2" {
		t.Errorf("footnote superscript = %q", got)
	}
}

func TestDOCXEditableMathFallbackIsAtomic(t *testing.T) {
	body, parts := renderEquations(t, `$a^2$ and $\frac{1}{\begin{matrix}a&b\\c&d\end{matrix}}$ then $\unknown{<bad>}$.`)
	if got := body.child(t, "w:p/oMath/sSup").text(); got != "a2" {
		t.Errorf("power = %q", got)
	}
	doc := parts["word/document.xml"]
	requireXML(t, doc, `$\unknown{&lt;bad&gt;}$`, `<asvg:svgBlip`)
	if bytes.Count(doc, []byte("<m:oMath>")) != 1 || bytes.Count(doc, []byte("<w:drawing>")) != 1 || bytes.Contains(doc, []byte("<m:f>")) {
		t.Errorf("unsupported input must use the whole previous fallback: %s", doc)
	}
	if len(parts["word/media/image1.png"]) == 0 || len(parts["word/media/image2.svg"]) == 0 {
		t.Error("missing original matrix image pair")
	}
}

func TestDOCXEquationScriptAppliesToFullDelimitedBase(t *testing.T) {
	for _, expr := range []string{`(a+b)^2`, `\left(\frac{a+b}{1}\right)^2`} {
		t.Run(expr, func(t *testing.T) {
			body, _ := renderEquations(t, "$"+expr+"$")
			power := body.child(t, "w:p/oMath/sSup")
			base := power.child(t, "e/d/e")
			if strings.Contains(expr, `\frac`) {
				base = base.child(t, "f/num")
			}
			if base.text() != "a+b" || power.child(t, "sup").text() != "2" {
				t.Fatalf("power must apply to the complete group in %q", expr)
			}
		})
	}
}

func TestDOCXEquationRejectsMalformedOrUnboundedInput(t *testing.T) {
	for _, expr := range []string{
		"", "a^", "a^3^2", "a_i_k", `\frac{1}`, `\sqrt[3{x}`, `\lim\limitsExtra`, `\sum\nolimitsExtra_{k=1}x`,
		`\left(x`, `\right)`, `\begin{aligned}a&=b\end{aligned}`, `\`, "x\u0000y", "x\xffy", strings.Repeat("a", 4097),
		strings.Repeat("{", 25) + "x" + strings.Repeat("}", 25),
	} {
		if got := wordEquation(expr, true); got != "" {
			t.Errorf("unexpected partial or changed equation for %.40q", expr)
		}
	}
}

func TestDOCXStandaloneSumAndIntegralLimits(t *testing.T) {
	body, parts := renderEquations(t, `符号 $\sum_{i=0}^{n}$。

$$
\int\limits_0^1 (x+1)^2\,dx
$$`)
	sum := body.Children[0].child(t, "oMath/nary")
	if sum.child(t, "sub").text() != "i=0" || sum.child(t, "sup").text() != "n" || sum.child(t, "e").text() != "" {
		t.Fatal("standalone sum must retain both editable limits")
	}
	integral := body.Children[1].child(t, "oMathPara/oMath/nary")
	if integral.child(t, "e/sSup/e/d/e").text() != "x+1" {
		t.Fatal("missing integral operand")
	}
	requireXML(t, parts["word/document.xml"], `<m:chr m:val="∫"/><m:limLoc m:val="undOvr"/>`)
}

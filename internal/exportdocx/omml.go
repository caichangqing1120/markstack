package exportdocx

const mathNS = "http://schemas.openxmlformats.org/officeDocument/2006/math"

// Build separately so a single unsupported term falls back as a whole. Never
// mix partial equation markup with a vector image or a literal source label.
func wordEquation(body string, inline bool) string {
	root := parseEquation(body)
	if root == nil {
		return ""
	}
	var out limitedBuffer
	if !inline {
		out.write(`<m:oMathPara><m:oMathParaPr><m:jc m:val="center"/></m:oMathParaPr>`)
	}
	out.write(`<m:oMath>`)
	root.write(&out)
	out.write(`</m:oMath>`)
	if !inline {
		out.write(`</m:oMathPara>`)
	}
	if out.err != nil {
		return ""
	}
	return out.data.String()
}

func (n *equationNode) argument(out *limitedBuffer, tag string) {
	out.write("<m:" + tag + ">")
	if n != nil {
		n.write(out)
	}
	out.write("</m:" + tag + ">")
}

func (n *equationNode) write(out *limitedBuffer) {
	if n.kind == "nary" {
		n.writeNary(out)
		return
	}
	var tag string
	switch {
	case n.sub != nil && n.sup != nil:
		tag = "sSubSup"
	case n.kind == "limit" && n.limits && n.sub != nil:
		tag = "limLow"
	case n.sub != nil:
		tag = "sSub"
	case n.sup != nil:
		tag = "sSup"
	default:
		n.writeBase(out)
		return
	}
	out.write("<m:" + tag + "><m:e>")
	n.writeBase(out)
	out.write("</m:e>")
	if tag == "limLow" {
		n.sub.argument(out, "lim")
	} else if n.sub != nil {
		n.sub.argument(out, "sub")
	}
	if n.sup != nil {
		n.sup.argument(out, "sup")
	}
	out.write("</m:" + tag + ">")
}

func (n *equationNode) writeNary(out *limitedBuffer) {
	out.write(`<m:nary><m:naryPr><m:chr m:val="`)
	out.escape(n.text)
	out.write(`"/>`)
	if n.limits {
		out.write(`<m:limLoc m:val="undOvr"/>`)
	} else {
		out.write(`<m:limLoc m:val="subSup"/>`)
	}
	if n.sub == nil {
		out.write(`<m:subHide m:val="1"/>`)
	}
	if n.sup == nil {
		out.write(`<m:supHide m:val="1"/>`)
	}
	out.write(`</m:naryPr>`)
	n.sub.argument(out, "sub")
	n.sup.argument(out, "sup")
	n.children[0].argument(out, "e")
	out.write(`</m:nary>`)
}

func (n *equationNode) writeBase(out *limitedBuffer) {
	switch n.kind {
	case "row":
		for _, child := range n.children {
			child.write(out)
		}
	case "delimited":
		out.write(`<m:d><m:dPr><m:begChr m:val="`)
		out.escape(n.text[:1])
		out.write(`"/><m:endChr m:val="`)
		out.escape(n.text[1:])
		out.write(`"/></m:dPr>`)
		n.children[0].argument(out, "e")
		out.write(`</m:d>`)
	case "frac":
		out.write(`<m:f>`)
		n.children[0].argument(out, "num")
		n.children[1].argument(out, "den")
		out.write(`</m:f>`)
	case "sqrt":
		out.write(`<m:rad>`)
		if len(n.children) == 1 {
			out.write(`<m:radPr><m:degHide m:val="1"/></m:radPr><m:deg/>`)
		} else {
			n.children[1].argument(out, "deg")
		}
		n.children[0].argument(out, "e")
		out.write(`</m:rad>`)
	default:
		out.write(`<m:r>`)
		if n.kind == "limit" || n.kind == "operator" {
			out.write(`<m:rPr><m:sty m:val="p"/></m:rPr>`)
		}
		out.write(`<w:rPr><w:rFonts w:ascii="Cambria Math" w:hAnsi="Cambria Math"/></w:rPr><m:t xml:space="preserve">`)
		out.escape(n.text)
		out.write(`</m:t></m:r>`)
	}
}

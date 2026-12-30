package exportdocx

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Only accept the subset that can be represented by native Word objects.
// mathrender's public output is a drawing, which loses grouping and scripts.
type equationNode struct {
	kind, text string
	children   []*equationNode
	sub, sup   *equationNode
	limits     bool
}

type equationParser struct {
	rest string
}

func parseEquation(body string) *equationNode {
	// Match mathrender's source length and nesting limits.
	if len(body) > 4096 || !utf8.ValidString(body) {
		return nil
	}
	p := equationParser{rest: body}
	return p.row(0, "")
}

func (p *equationParser) take(prefix string) bool {
	p.rest = strings.TrimLeft(p.rest, " \t\r\n")
	if !strings.HasPrefix(p.rest, prefix) {
		return false
	}
	p.rest = p.rest[len(prefix):]
	return true
}

func (p *equationParser) takeCommand(command string) bool {
	before := p.rest
	if p.take(`\`) && p.command() == command {
		return true
	}
	p.rest = before
	return false
}

func (p *equationParser) row(depth int, end string) *equationNode {
	row := &equationNode{kind: "row"}
	for {
		p.rest = strings.TrimLeft(p.rest, " \t\r\n")
		if end == "" && p.rest == "" || end != "" && p.take(end) {
			if len(row.children) == 0 {
				return nil
			}
			return row
		}
		term := p.term(depth)
		if term == nil {
			return nil
		}
		row.children = append(row.children, term)
	}
}

func (p *equationParser) term(depth int) *equationNode {
	base := p.atom(depth)
	if base == nil {
		return nil
	}
	if base.kind == "nary" || base.kind == "limit" {
		switch {
		case p.takeCommand("limits"):
			base.limits = true
		case p.takeCommand("nolimits"):
			base.limits = false
		}
	}
	for {
		var slot **equationNode
		switch {
		case p.take("_"):
			slot = &base.sub
		case p.take("^"):
			slot = &base.sup
		}
		if slot == nil {
			break
		}
		if *slot != nil {
			return nil
		}
		arg := p.atom(depth + 1)
		if arg == nil || arg.kind == "nary" {
			return nil
		}
		*slot = arg
	}
	if base.kind == "nary" {
		// A standalone operator still needs m:e, which can be empty.
		var body *equationNode
		if p.rest != "" && !strings.ContainsRune("})]", rune(p.rest[0])) {
			body = p.term(depth + 1)
			if body == nil {
				return nil
			}
		}
		base.children = []*equationNode{body}
	}
	return base
}

func (p *equationParser) group(depth int) *equationNode {
	if !p.take("{") {
		return nil
	}
	return p.row(depth+1, "}")
}

func (p *equationParser) atom(depth int) *equationNode {
	p.rest = strings.TrimLeft(p.rest, " \t\r\n")
	if depth > 24 || p.rest == "" {
		return nil
	}
	if p.take("{") {
		return p.row(depth+1, "}")
	}
	delimited := p.takeCommand("left")
	if delimited || p.rest[0] == '(' || p.rest[0] == '[' {
		return p.delimited(depth, delimited)
	}
	if !p.take(`\`) {
		r, size := utf8.DecodeRuneInString(p.rest)
		if r >= 0xfffe || unicode.IsControl(r) || strings.ContainsRune("})]$^_&#%", r) {
			return nil
		}
		p.rest = p.rest[size:]
		switch r {
		case '-':
			r = '−'
		case '~':
			r = ' '
		}
		return &equationNode{text: string(r)}
	}
	name := p.command()
	switch name {
	case "frac", "dfrac", "tfrac", "cfrac":
		num := p.group(depth)
		if num == nil {
			return nil
		}
		den := p.group(depth)
		if den == nil {
			return nil
		}
		return &equationNode{kind: "frac", children: []*equationNode{num, den}}
	case "sqrt":
		var degree *equationNode
		if p.take("[") {
			degree = p.row(depth+1, "]")
			if degree == nil {
				return nil
			}
		}
		body := p.group(depth)
		if body == nil {
			return nil
		}
		radical := &equationNode{kind: "sqrt", children: []*equationNode{body}}
		if degree != nil {
			radical.children = append(radical.children, degree)
		}
		return radical
	case "sum", "prod", "int", "oint", "iint", "iiint":
		return &equationNode{kind: "nary", text: equationSymbols[name], limits: name == "sum" || name == "prod"}
	case "lim", "limsup", "liminf":
		return &equationNode{kind: "limit", text: equationSymbols[name], limits: true}
	case "sin", "cos", "tan", "cot", "sec", "csc", "arcsin", "arccos", "arctan", "sinh", "cosh", "tanh", "ln", "log", "exp", "max", "min", "sup", "inf":
		return &equationNode{kind: "operator", text: name}
	}
	if symbol, ok := equationSymbols[name]; ok {
		return &equationNode{text: symbol}
	}
	return nil
}

// Preserve the base of (a+b)^2 as a single editable object. Also keep
// explicit LaTeX delimiter sizing for expressions such as \left(\frac{a}{b}\right).
func (p *equationParser) delimited(depth int, explicit bool) *equationNode {
	var pair string
	switch {
	case p.take("("):
		pair = "()"
	case p.take("["):
		pair = "[]"
	case explicit && p.take("|"):
		pair = "||"
	default:
		return nil
	}
	end := pair[1:]
	if explicit {
		end = `\right`
	}
	body := p.row(depth+1, end)
	if body == nil || explicit && !p.take(pair[1:]) {
		return nil
	}
	return &equationNode{kind: "delimited", text: pair, children: []*equationNode{body}}
}

func (p *equationParser) command() string {
	i := 0
	for i < len(p.rest) && (p.rest[i] >= 'a' && p.rest[i] <= 'z' || p.rest[i] >= 'A' && p.rest[i] <= 'Z') {
		i++
	}
	if i == 0 {
		_, i = utf8.DecodeRuneInString(p.rest)
	}
	name := p.rest[:i]
	p.rest = p.rest[i:]
	return name
}

var equationSymbols = map[string]string{
	"alpha": "α", "beta": "β", "gamma": "γ", "delta": "δ", "epsilon": "ϵ", "varepsilon": "ε", "zeta": "ζ",
	"eta": "η", "theta": "θ", "vartheta": "ϑ", "iota": "ι", "kappa": "κ", "lambda": "λ", "mu": "μ", "nu": "ν",
	"xi": "ξ", "omicron": "ο", "pi": "π", "varpi": "ϖ", "rho": "ρ", "varrho": "ϱ", "sigma": "σ", "varsigma": "ς",
	"tau": "τ", "upsilon": "υ", "phi": "ϕ", "varphi": "φ", "chi": "χ", "psi": "ψ", "omega": "ω",
	"Alpha": "Α", "Beta": "Β", "Gamma": "Γ", "Delta": "Δ", "Epsilon": "Ε", "Zeta": "Ζ", "Eta": "Η", "Theta": "Θ",
	"Iota": "Ι", "Kappa": "Κ", "Lambda": "Λ", "Mu": "Μ", "Nu": "Ν", "Xi": "Ξ", "Omicron": "Ο", "Pi": "Π",
	"Rho": "Ρ", "Sigma": "Σ", "Tau": "Τ", "Upsilon": "Υ", "Phi": "Φ", "Chi": "Χ", "Psi": "Ψ", "Omega": "Ω",
	"sum": "∑", "prod": "∏", "int": "∫", "oint": "∮", "iint": "∬", "iiint": "∭", "lim": "lim", "limsup": "lim sup", "liminf": "lim inf",
	"infty": "∞", "partial": "∂", "nabla": "∇", "to": "→", "rightarrow": "→", "leftarrow": "←", "Rightarrow": "⇒", "leftrightarrow": "↔",
	"times": "×", "div": "÷", "pm": "±", "mp": "∓", "cdot": "·", "cdots": "⋯", "dots": "…", "ldots": "…",
	"ne": "≠", "neq": "≠", "le": "≤", "leq": "≤", "ge": "≥", "geq": "≥", "approx": "≈", "equiv": "≡", "sim": "∼", "in": "∈", "notin": "∉",
	"{": "{", "}": "}", "&": "&", "%": "%", "#": "#", "$": "$", "_": "_", ",": " ", ":": " ", ";": "  ", " ": " ", "quad": "   ", "qquad": "     ",
}

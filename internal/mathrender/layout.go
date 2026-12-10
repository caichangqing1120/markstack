package mathrender

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"markstack/internal/vectorrender"
)

var ErrUnsupported = errors.New("unsupported or malformed LaTeX")

const maxFormula = 4096

type expression struct {
	kind                  string
	value, accent         string
	italic, bold, upright bool
	mono                  bool
	columnSpec            string
	limits                bool
	children              []expression
	upper, lower          *expression
	rows                  [][]expression
}

type parser struct {
	source string
	pos    int
	failed bool
}

var commands = map[string]string{
	"alpha": "α", "beta": "β", "gamma": "γ", "delta": "δ", "epsilon": "ϵ", "varepsilon": "ε", "zeta": "ζ",
	"eta": "η", "theta": "θ", "vartheta": "ϑ", "iota": "ι", "kappa": "κ", "lambda": "λ", "mu": "μ", "nu": "ν",
	"xi": "ξ", "omicron": "ο", "pi": "π", "varpi": "ϖ", "rho": "ρ", "varrho": "ϱ", "sigma": "σ", "varsigma": "ς",
	"tau": "τ", "upsilon": "υ", "phi": "ϕ", "varphi": "φ", "chi": "χ", "psi": "ψ", "omega": "ω",
	"Alpha": "Α", "Beta": "Β", "Gamma": "Γ", "Delta": "Δ", "Epsilon": "Ε", "Zeta": "Ζ", "Eta": "Η", "Theta": "Θ",
	"Iota": "Ι", "Kappa": "Κ", "Lambda": "Λ", "Mu": "Μ", "Nu": "Ν", "Xi": "Ξ", "Omicron": "Ο", "Pi": "Π",
	"Rho": "Ρ", "Sigma": "Σ", "Tau": "Τ", "Upsilon": "Υ", "Phi": "Φ", "Chi": "Χ", "Psi": "Ψ", "Omega": "Ω",
	"sum": "∑", "int": "∫", "prod": "∏", "oint": "∮",
	"coprod": "∐", "bigcup": "⋃", "bigcap": "⋂", "bigoplus": "⨁", "bigotimes": "⨂", "bigvee": "⋁", "bigwedge": "⋀", "iint": "∬", "iiint": "∭",
	"limsup": "lim sup", "liminf": "lim inf",
	"le": "≤", "leq": "≤", "ge": "≥", "geq": "≥", "ne": "≠", "neq": "≠",
	"approx": "≈", "equiv": "≡", "sim": "∼", "simeq": "≃", "cong": "≅", "propto": "∝",
	"infty": "∞", "to": "→", "rightarrow": "→", "leftarrow": "←", "gets": "←", "leftrightarrow": "↔",
	"Rightarrow": "⇒", "Leftarrow": "⇐", "Leftrightarrow": "⇔", "implies": "⇒", "impliedby": "⇐", "iff": "⇔", "mapsto": "↦",
	"times": "×", "cdot": "·", "pm": "±", "mp": "∓", "div": "÷",
	"ldots": "…", "dots": "…", "dotsc": "…", "cdots": "⋯", "dotsb": "⋯", "dotsm": "⋯", "vdots": "⋮", "ddots": "⋱",
	"sin": "sin", "cos": "cos", "tan": "tan", "cot": "cot", "sec": "sec", "csc": "csc",
	"arcsin": "arcsin", "arccos": "arccos", "arctan": "arctan", "sinh": "sinh", "cosh": "cosh", "tanh": "tanh",
	"log": "log", "lim": "lim", "ln": "ln", "exp": "exp", "max": "max", "min": "min", "sup": "sup", "inf": "inf",
	"arg": "arg", "det": "det", "dim": "dim", "ker": "ker", "deg": "deg", "gcd": "gcd", "lcm": "lcm", "Pr": "Pr", "hom": "hom",
	"bmod": "mod", "mod": "mod", "sgn": "sgn", "rank": "rank", "tr": "tr", "diag": "diag",
	"partial": "∂", "nabla": "∇", "forall": "∀", "exists": "∃", "nexists": "∄",
	"emptyset": "∅", "varnothing": "∅", "in": "∈", "notin": "∉", "ni": "∋",
	"subset": "⊂", "subseteq": "⊆", "supset": "⊃", "supseteq": "⊇",
	"cup": "∪", "cap": "∩", "oplus": "⊕", "otimes": "⊗", "wedge": "∧", "land": "∧", "vee": "∨", "lor": "∨", "neg": "¬", "lnot": "¬", "not": "¬",
	"hbar": "ℏ", "ell": "ℓ", "Re": "ℜ", "Im": "ℑ", "wp": "℘", "aleph": "ℵ",
	"angle": "∠", "perp": "⊥", "top": "⊤", "bot": "⊥", "parallel": "∥", "triangle": "△", "prime": "′", "star": "⋆", "circ": "∘", "bullet": "•",
	"dagger": "†", "ddagger": "‡", "ll": "≪", "gg": "≫", "prec": "≺", "succ": "≻", "preceq": "≼", "succeq": "≽", "leqslant": "≤", "geqslant": "≥",
	"mid": "∣", "nmid": "∤", "vdash": "⊢", "dashv": "⊣", "models": "⊨", "argmin": "argmin", "argmax": "argmax", "colon": ":",
	"langle": "⟨", "rangle": "⟩", "lfloor": "⌊", "rfloor": "⌋", "lceil": "⌈", "rceil": "⌉",
	"vert": "|", "Vert": "‖", "lbrace": "{", "rbrace": "}", "ast": "∗", "odot": "⊙", "setminus": "∖", "longrightarrow": "⟶", "Longrightarrow": "⟹", "degree": "°", "therefore": "∴", "because": "∵",
	"{": "{", "}": "}", "$": "$", "_": "_", "%": "%", "#": "#", "&": "&", "|": "‖",
	",": " ", ":": " ", ";": "  ", "!": "", " ": " ", "quad": "   ", "qquad": "     ",
}

var uprightOperatorCommands = map[string]bool{
	"sin": true, "cos": true, "tan": true, "cot": true, "sec": true, "csc": true,
	"arcsin": true, "arccos": true, "arctan": true, "sinh": true, "cosh": true, "tanh": true,
	"log": true, "lim": true, "ln": true, "exp": true, "max": true, "min": true, "sup": true, "inf": true,
	"arg": true, "det": true, "dim": true, "ker": true, "deg": true, "gcd": true, "lcm": true, "Pr": true, "hom": true, "argmin": true, "argmax": true,
	"bmod": true, "mod": true, "sgn": true, "rank": true, "tr": true, "diag": true,
	"limsup": true, "liminf": true,
}

var blackboardMap = map[rune]string{
	'A': "𝔸", 'B': "𝔹", 'C': "ℂ", 'D': "𝔻", 'E': "𝔼", 'F': "𝔽", 'G': "𝔾", 'H': "ℍ", 'I': "𝕀",
	'J': "𝕁", 'K': "𝕂", 'L': "𝕃", 'M': "𝕄", 'N': "ℕ", 'O': "𝕆", 'P': "ℙ", 'Q': "ℚ", 'R': "ℝ",
	'S': "𝕊", 'T': "𝕋", 'U': "𝕌", 'V': "𝕍", 'W': "𝕎", 'X': "𝕏", 'Y': "𝕐", 'Z': "ℤ",
}

var calligraphicMap = map[rune]string{
	'A': "𝒜", 'B': "ℬ", 'C': "𝒞", 'D': "𝒟", 'E': "ℰ", 'F': "ℱ", 'G': "𝒢", 'H': "ℋ", 'I': "ℐ",
	'J': "𝒥", 'K': "𝒦", 'L': "ℒ", 'M': "ℳ", 'N': "𝒩", 'O': "𝒪", 'P': "𝒫", 'Q': "𝒬", 'R': "ℛ",
	'S': "𝒮", 'T': "𝒯", 'U': "𝒰", 'V': "𝒱", 'W': "𝒲", 'X': "𝒳", 'Y': "𝒴", 'Z': "𝒵",
}

var accentGlyphs = map[string]string{
	"hat": "^", "widehat": "^", "bar": "¯", "tilde": "~", "widetilde": "~",
	"vec": "→", "dot": "˙", "ddot": "¨",
}

func Layout(source string, size float64, measure vectorrender.Measure) (vectorrender.Scene, error) {
	if len(source) > maxFormula || size <= 0 || !utf8.ValidString(source) {
		return vectorrender.Scene{}, ErrUnsupported
	}
	parse := parser{source: source}
	root := parse.row(0, "")
	if parse.failed || parse.pos != len(source) || len(root.children) == 0 {
		return vectorrender.Scene{}, ErrUnsupported
	}
	if measure == nil {
		measure = vectorrender.Approximate
	}
	box := place(root, size, measure)
	const padX = 2.2
	scene := vectorrender.Scene{Width: box.width + 2*padX, Height: box.up + box.down + 2, Baseline: box.up + 1}
	box.position(&scene.Ops, padX, scene.Baseline)
	return scene, nil
}

func (parse *parser) rest() string { return parse.source[parse.pos:] }

func (parse *parser) take(prefix string) bool {
	if !strings.HasPrefix(parse.rest(), prefix) {
		return false
	}
	parse.pos += len(prefix)
	return true
}

func (parse *parser) skip() {
	for parse.pos < len(parse.source) && strings.ContainsRune(" \t\r\n", rune(parse.source[parse.pos])) {
		parse.pos++
	}
}

func (parse *parser) row(depth int, stop string) expression {
	result := expression{kind: "row"}
	for !parse.failed {
		parse.skip()
		remaining := parse.rest()
		if remaining == "" || stop == "}" && remaining[0] == '}' || stop == "]" && remaining[0] == ']' || stop == `\right` && strings.HasPrefix(remaining, stop) ||
			stop == "substack" && (remaining[0] == '}' || strings.HasPrefix(remaining, `\\`)) ||
			stop == "matrix" && (remaining[0] == '&' || strings.HasPrefix(remaining, `\\`) || strings.HasPrefix(remaining, `\end`)) {
			break
		}
		atom := parse.atom(depth)
		for !parse.failed {
			parse.skip()
			if parse.take(`\limits`) {
				atom.limits = true
				continue
			}
			if parse.take(`\nolimits`) {
				atom.limits = false
				continue
			}
			var target **expression
			switch {
			case parse.take("^"):
				target = &atom.upper
			case parse.take("_"):
				target = &atom.lower
			default:
			}
			if target == nil {
				break
			}
			if *target != nil {
				parse.failed = true
				break
			}
			argument := parse.atom(depth + 1)
			*target = &argument
		}
		result.children = append(result.children, atom)
	}
	return result
}

func (parse *parser) group(depth int) expression {
	parse.skip()
	if !parse.take("{") {
		parse.failed = true
		return expression{}
	}
	result := parse.row(depth, "}")
	if !parse.take("}") {
		parse.failed = true
	}
	return result
}

func (parse *parser) command() string {
	start := parse.pos
	for parse.pos < len(parse.source) {
		character := parse.source[parse.pos]
		if character < 'a' || character > 'z' {
			if character < 'A' || character > 'Z' {
				break
			}
		}
		parse.pos++
	}
	if parse.pos == start && start < len(parse.source) {
		_, length := utf8.DecodeRuneInString(parse.rest())
		parse.pos += length
	}
	return parse.source[start:parse.pos]
}

func (parse *parser) delimiter() expression {
	parse.skip()
	if parse.take("\\") {
		cmd := parse.command()
		if value := commands[cmd]; value == "{" || value == "}" || value == "‖" || value == "⟨" || value == "⟩" || value == "⌊" || value == "⌋" || value == "⌈" || value == "⌉" {
			return expression{value: value}
		}
	} else if rest := parse.rest(); rest != "" && strings.ContainsRune("()[]|.", rune(rest[0])) {
		parse.pos++
		if rest[0] != '.' {
			return expression{value: rest[:1]}
		}
		return expression{}
	}
	parse.failed = true
	return expression{}
}

func (parse *parser) rawTextGroup() expression {
	parse.skip()
	if !parse.take("{") {
		parse.failed = true
		return expression{}
	}
	var buf strings.Builder
	depth := 1
	for parse.pos < len(parse.source) && depth > 0 {
		r, width := utf8.DecodeRuneInString(parse.rest())
		if r == '\\' && parse.pos+1 < len(parse.source) {
			next, nw := utf8.DecodeRuneInString(parse.source[parse.pos+1:])
			if strings.ContainsRune("{}#$%&_", next) {
				buf.WriteRune(next)
				parse.pos += 1 + nw
				continue
			}
		}
		if r == '{' {
			depth++
			buf.WriteRune(r)
		} else if r == '}' {
			depth--
			if depth == 0 {
				parse.pos += width
				return expression{value: buf.String(), upright: true}
			}
			buf.WriteRune(r)
		} else if unicode.IsControl(r) && r != ' ' && r != '\t' {
			buf.WriteByte(' ')
		} else {
			buf.WriteRune(r)
		}
		parse.pos += width
	}
	parse.failed = true
	return expression{}
}

func applyMathStyle(expr expression, italic, bold, upright, mono bool, table map[rune]string) expression {
	if table != nil && expr.value != "" {
		var mapped strings.Builder
		for _, r := range expr.value {
			if rep, ok := table[r]; ok {
				mapped.WriteString(rep)
			} else {
				mapped.WriteRune(r)
			}
		}
		expr.value = mapped.String()
	}
	expr.italic = italic
	expr.bold = bold
	expr.upright = upright
	expr.mono = mono
	for i := range expr.children {
		expr.children[i] = applyMathStyle(expr.children[i], italic, bold, upright, mono, table)
	}
	for i := range expr.rows {
		for j := range expr.rows[i] {
			expr.rows[i][j] = applyMathStyle(expr.rows[i][j], italic, bold, upright, mono, table)
		}
	}
	if expr.upper != nil {
		u := applyMathStyle(*expr.upper, italic, bold, upright, mono, table)
		expr.upper = &u
	}
	if expr.lower != nil {
		l := applyMathStyle(*expr.lower, italic, bold, upright, mono, table)
		expr.lower = &l
	}
	return expr
}

func (parse *parser) substack(depth int) expression {
	parse.skip()
	if !parse.take("{") {
		parse.failed = true
		return expression{}
	}
	result := expression{kind: "substack"}
	nonEmpty := false
	for !parse.failed && len(result.rows) < 16 {
		row := parse.row(depth, "substack")
		if len(row.children) > 0 {
			nonEmpty = true
		}
		result.rows = append(result.rows, []expression{row})
		if parse.take(`\\`) {
			continue
		}
		if parse.take("}") {
			if !nonEmpty {
				parse.failed = true
				return expression{}
			}
			return result
		}
		parse.failed = true
		break
	}
	parse.failed = true
	return expression{}
}

func (parse *parser) atom(depth int) expression {
	parse.skip()
	if depth > 24 || parse.rest() == "" {
		parse.failed = true
		return expression{}
	}
	if strings.HasPrefix(parse.rest(), "{") {
		return parse.group(depth + 1)
	}
	if parse.take("\\") {
		command := parse.command()
		switch command {
		case "frac", "dfrac", "tfrac", "cfrac":
			return expression{kind: "frac", children: []expression{parse.group(depth + 1), parse.group(depth + 1)}}
		case "binom", "dbinom", "tbinom":
			inner := expression{kind: "binom", children: []expression{parse.group(depth + 1), parse.group(depth + 1)}}
			return expression{kind: "delimiters", children: []expression{{value: "("}, inner, {value: ")"}}}
		case "sqrt":
			parse.skip()
			if parse.take("[") {
				deg := parse.row(depth+1, "]")
				if !parse.take("]") {
					parse.failed = true
					return expression{}
				}
				return expression{kind: "sqrt", children: []expression{parse.group(depth + 1), deg}}
			}
			return expression{kind: "sqrt", children: []expression{parse.group(depth + 1)}}
		case "overline":
			return expression{kind: "overline", children: []expression{parse.group(depth + 1)}}
		case "underline":
			return expression{kind: "underline", children: []expression{parse.group(depth + 1)}}
		case "overbrace":
			return expression{kind: "overbrace", limits: true, children: []expression{parse.group(depth + 1)}}
		case "underbrace":
			return expression{kind: "underbrace", limits: true, children: []expression{parse.group(depth + 1)}}
		case "overset", "stackrel":
			top := parse.group(depth + 1)
			base := parse.group(depth + 1)
			return expression{kind: "overset", children: []expression{base, top}}
		case "underset":
			bot := parse.group(depth + 1)
			base := parse.group(depth + 1)
			return expression{kind: "underset", children: []expression{base, bot}}
		case "cancel", "bcancel", "xcancel":
			return expression{kind: command, children: []expression{parse.group(depth + 1)}}
		case "substack":
			return parse.substack(depth + 1)
		case "hat", "widehat", "bar", "tilde", "widetilde", "vec", "dot", "ddot":
			arg := parse.atom(depth + 1)
			return expression{kind: "accent", accent: accentGlyphs[command], children: []expression{arg}}
		case "text", "textrm", "mbox":
			return parse.rawTextGroup()
		case "textbf":
			return applyMathStyle(parse.rawTextGroup(), false, true, true, false, nil)
		case "textit":
			return applyMathStyle(parse.rawTextGroup(), true, false, false, false, nil)
		case "texttt":
			return applyMathStyle(parse.rawTextGroup(), false, false, true, true, nil)
		case "mathtt":
			return applyMathStyle(parse.group(depth+1), false, false, true, true, nil)
		case "mathrm":
			return applyMathStyle(parse.group(depth+1), false, false, true, false, nil)
		case "operatorname":
			starred := parse.take("*")
			op := applyMathStyle(parse.group(depth+1), false, false, true, false, nil)
			op.limits = starred
			return op
		case "mathbf", "boldsymbol", "bm":
			return applyMathStyle(parse.group(depth+1), false, true, true, false, nil)
		case "mathit":
			return applyMathStyle(parse.group(depth+1), true, false, false, false, nil)
		case "mathbb":
			return applyMathStyle(parse.group(depth+1), false, false, true, false, blackboardMap)
		case "mathcal", "mathscr":
			return applyMathStyle(parse.group(depth+1), true, false, false, false, calligraphicMap)
		case "left":
			left := parse.delimiter()
			body := parse.row(depth+1, `\right`)
			if !parse.take(`\right`) {
				parse.failed = true
			}
			return expression{kind: "delimiters", children: []expression{left, body, parse.delimiter()}}
		case "big", "Big", "bigg", "Bigg", "bigl", "bigr", "Bigl", "Bigr", "biggl", "biggr", "Biggl", "Biggr", "bigm", "Bigm", "biggm", "Biggm":
			return parse.delimiter()
		case "pmod":
			arg := parse.atom(depth + 1)
			inner := expression{kind: "row", children: []expression{{value: "mod", upright: true}, {value: " ", upright: true}, arg}}
			return expression{kind: "row", children: []expression{
				{value: " ", upright: true},
				{kind: "delimiters", children: []expression{{value: "("}, inner, {value: ")"}}},
			}}
		case "begin":
			return parse.matrix(depth + 1)
		case "label":
			_ = parse.rawTextGroup()
			return expression{kind: "row"}
		case "tag":
			inner := parse.rawTextGroup()
			return expression{kind: "row", children: []expression{
				{value: " ", upright: true},
				{kind: "delimiters", children: []expression{{value: "("}, inner, {value: ")"}}},
			}}
		default:
			if value, ok := commands[command]; ok {
				return expression{value: value, upright: uprightOperatorCommands[command]}
			}
		}
	} else {
		value, length := utf8.DecodeRuneInString(parse.rest())
		if value <= 0xffff && !unicode.IsControl(value) && value != 0xfffe && value != 0xffff && !strings.ContainsRune("}$^_&#%", value) {
			parse.pos += length
			if value == '~' {
				return expression{value: " ", upright: true}
			}
			if value == '-' {
				value = '−'
			}
			isVar := (value >= 'a' && value <= 'z') || (value >= 'A' && value <= 'Z')
			return expression{value: string(value), italic: isVar}
		}
	}
	parse.failed = true
	return expression{}
}

func (parse *parser) matrix(depth int) expression {
	var environment string
	for _, name := range []string{"matrix", "pmatrix", "bmatrix", "Bmatrix", "vmatrix", "Vmatrix", "aligned", "align*", "align", "split", "cases", "dcases", "array", "equation*", "equation", "gather*", "gather"} {
		if parse.take("{" + name + "}") {
			environment = name
			break
		}
	}
	flexible := environment == "aligned" || environment == "align" || environment == "align*" || environment == "split" || environment == "cases" || environment == "dcases" ||
		environment == "equation" || environment == "equation*" || environment == "gather" || environment == "gather*"
	kind := "matrix"
	if environment == "cases" || environment == "dcases" {
		kind = "cases"
	} else if flexible {
		kind = "aligned"
	}
	result := expression{kind: kind}
	arrayColumns := 0
	if environment == "array" {
		spec := parse.rawTextGroup()
		for _, r := range spec.value {
			if unicode.IsSpace(r) {
				continue
			}
			if r != 'l' && r != 'c' && r != 'r' && r != '|' {
				parse.failed = true
				return expression{}
			}
			if r != '|' {
				arrayColumns++
			}
			result.columnSpec += string(r)
		}
		if arrayColumns == 0 || arrayColumns > 16 || len(result.columnSpec) > 48 {
			parse.failed = true
			return expression{}
		}
	}
	maxCols := 0
	for environment != "" && !parse.failed && len(result.rows) < 24 {
		var row []expression
		for len(row) < 16 {
			row = append(row, parse.row(depth, "matrix"))
			if !parse.take("&") {
				break
			}
		}
		if environment == "array" {
			if len(row) > arrayColumns {
				break
			}
			for len(row) < arrayColumns {
				row = append(row, expression{kind: "row"})
			}
		}
		if !flexible && len(result.rows) > 0 && len(row) != len(result.rows[0]) {
			break
		}
		maxCols = max(maxCols, len(row))
		result.rows = append(result.rows, row)
		if parse.take(`\end{` + environment + `}`) {
			if flexible {
				for ri := range result.rows {
					for len(result.rows[ri]) < maxCols {
						result.rows[ri] = append(result.rows[ri], expression{kind: "row"})
					}
				}
			}
			switch environment {
			case "pmatrix":
				return expression{kind: "delimiters", children: []expression{{value: "("}, result, {value: ")"}}}
			case "bmatrix":
				return expression{kind: "delimiters", children: []expression{{value: "["}, result, {value: "]"}}}
			case "Bmatrix":
				return expression{kind: "delimiters", children: []expression{{value: "{"}, result, {value: "}"}}}
			case "vmatrix":
				return expression{kind: "delimiters", children: []expression{{value: "|"}, result, {value: "|"}}}
			case "Vmatrix":
				return expression{kind: "delimiters", children: []expression{{value: "‖"}, result, {value: "‖"}}}
			case "cases", "dcases":
				return expression{kind: "delimiters", children: []expression{{value: "{"}, result, {}}}
			default:
				return result
			}
		}
		if !parse.take(`\\`) {
			break
		}
	}
	parse.failed = true
	return expression{}
}

type box struct {
	width, up, down float64
	position        func(*[]vectorrender.Op, float64, float64)
}

func place(expr expression, size float64, measure vectorrender.Measure) box {
	base := placeBase(expr, size, measure)
	if expr.upper == nil && expr.lower == nil {
		return base
	}
	upper, lower := box{}, box{}
	if expr.upper != nil {
		upper = place(*expr.upper, size*.68, measure)
	}
	if expr.lower != nil {
		lower = place(*expr.lower, size*.68, measure)
	}
	if expr.limits {
		width := max(base.width, max(upper.width, lower.width))
		up, down := base.up, base.down
		upperY, lowerY := 0.0, 0.0
		if upper.position != nil {
			gap := size * .11
			upperY = -(base.up + gap + upper.down)
			up = base.up + gap + upper.up + upper.down
		}
		if lower.position != nil {
			gap := size * .13
			lowerY = base.down + gap + lower.up
			down = base.down + gap + lower.up + lower.down
		}
		return box{width, up, down, func(ops *[]vectorrender.Op, left, baseline float64) {
			base.position(ops, left+(width-base.width)/2, baseline)
			if upper.position != nil {
				upper.position(ops, left+(width-upper.width)/2, baseline+upperY)
			}
			if lower.position != nil {
				lower.position(ops, left+(width-lower.width)/2, baseline+lowerY)
			}
		}}
	}
	upperY, lowerY := -max(size*.57, base.up-size*.27), max(size*.33, base.down+size*.12)
	if containsSubstack(expr.upper) && upper.down > size*.35 {
		upperY = min(upperY, -upper.down-size*.22)
	}
	if containsSubstack(expr.lower) && lower.up > size*.60 {
		lowerY = max(lowerY, lower.up-size*.18)
	}
	x := base.width + size*.05
	return box{x + max(upper.width, lower.width), max(base.up, upper.up-upperY), max(base.down, lowerY+lower.down), func(ops *[]vectorrender.Op, left, baseline float64) {
		base.position(ops, left, baseline)
		if upper.position != nil {
			upper.position(ops, left+x, baseline+upperY)
		}
		if lower.position != nil {
			lower.position(ops, left+x, baseline+lowerY)
		}
	}}
}

func containsSubstack(expr *expression) bool {
	if expr == nil {
		return false
	}
	if expr.kind == "substack" {
		return true
	}
	for i := range expr.children {
		if containsSubstack(&expr.children[i]) {
			return true
		}
	}
	return false
}

func mathAtomClass(expr expression) byte {
	if (expr.kind == "overset" || expr.kind == "underset") && expr.upper == nil && expr.lower == nil && len(expr.children) > 0 {
		return mathAtomClass(expr.children[0])
	}
	if expr.kind != "" || expr.upper != nil || expr.lower != nil {
		return 'o'
	}
	switch expr.value {
	case "=", "<", ">", "≤", "≥", "≠", "≈", "≡", "∼", "≃", "≅", "∝", "∈", "∉", "∋", "⊂", "⊆", "⊃", "⊇", "→", "←", "↔", "⇒", "⇐", "⇔", "↦", ":", "∣", "∤", "⊢", "⊣", "⊨", "≼", "≽", "≺", "≻", "≪", "≫":
		return 'r'
	case "+", "−", "±", "∓", "×", "·", "÷", "∪", "∩", "⊕", "⊗", "∧", "∨":
		return 'b'
	case "(", "[", "{", "⟨", "⌊", "⌈":
		return '('
	case ",", ";":
		return 'p'
	default:
		if expr.upright && expr.value == "mod" {
			return 'b'
		}
		if expr.upright && expr.value != "" {
			return 'f'
		}
		return 'o'
	}
}

func mathInterGap(prevClass, curClass byte, size float64) float64 {
	switch {
	case curClass == 'r' || prevClass == 'r':
		if prevClass == '(' || (prevClass == 'r' && curClass == 'r') {
			return 0
		}
		return size * 0.22
	case curClass == 'b':
		if prevClass == 0 || prevClass == '(' || prevClass == 'r' || prevClass == 'b' || prevClass == 'p' {
			return 0 // unary prefix e.g. -x
		}
		return size * 0.16
	case prevClass == 'b':
		if prevClass == 'b' {
			return size * 0.16
		}
	case prevClass == 'p':
		return size * 0.14
	case prevClass == 'f' && curClass == 'o':
		return size * 0.12
	}
	return 0
}

func placeBase(expr expression, size float64, measure vectorrender.Measure) box {
	switch expr.kind {
	case "row":
		parts := make([]box, len(expr.children))
		gaps := make([]float64, len(expr.children))
		result := box{up: size * .8, down: size * .23}
		var prevClass byte
		for index, child := range expr.children {
			curClass := mathAtomClass(child)
			if index > 0 {
				if prevClass == 'b' {
					// Check if previous binary operator was actually unary!
					prevWasUnary := index == 1
					if index >= 2 {
						beforePrev := mathAtomClass(expr.children[index-2])
						prevWasUnary = beforePrev == '(' || beforePrev == 'r' || beforePrev == 'b' || beforePrev == 'p'
					}
					if !prevWasUnary {
						gaps[index] = size * 0.16
					}
				} else {
					gaps[index] = mathInterGap(prevClass, curClass, size)
				}
			}
			part := place(child, size, measure)
			parts[index] = part
			result.width += gaps[index] + part.width
			result.up, result.down = max(result.up, part.up), max(result.down, part.down)
			prevClass = curClass
		}
		result.position = func(ops *[]vectorrender.Op, x, y float64) {
			for i, part := range parts {
				x += gaps[i]
				part.position(ops, x, y)
				x += part.width
			}
		}
		return result
	case "frac":
		above := place(expr.children[0], size*.83, measure)
		below := place(expr.children[1], size*.83, measure)
		width := max(above.width, below.width) + size*.32
		axis, gap := -size*.28, size*.16
		return box{width, -axis + gap + above.down + above.up, axis + gap + below.up + below.down, func(ops *[]vectorrender.Op, x, y float64) {
			above.position(ops, x+(width-above.width)/2, y+axis-gap-above.down)
			below.position(ops, x+(width-below.width)/2, y+axis+gap+below.up)
			line(ops, max(.6, size*.065), vectorrender.Point{X: x, Y: y + axis}, vectorrender.Point{X: x + width, Y: y + axis})
		}}
	case "binom":
		above := place(expr.children[0], size*.83, measure)
		below := place(expr.children[1], size*.83, measure)
		width := max(above.width, below.width) + size*.24
		axis, gap := -size*.28, size*.16
		return box{width, -axis + gap + above.down + above.up, axis + gap + below.up + below.down, func(ops *[]vectorrender.Op, x, y float64) {
			above.position(ops, x+(width-above.width)/2, y+axis-gap-above.down)
			below.position(ops, x+(width-below.width)/2, y+axis+gap+below.up)
		}}
	case "overline":
		body := place(expr.children[0], size, measure)
		top := -body.up - size*.12
		return box{body.width + size*.08, -top + 1, body.down, func(ops *[]vectorrender.Op, x, y float64) {
			body.position(ops, x+size*.04, y)
			line(ops, max(.6, size*.065), vectorrender.Point{X: x, Y: y + top}, vectorrender.Point{X: x + body.width + size*.08, Y: y + top})
		}}
	case "underline":
		body := place(expr.children[0], size, measure)
		bot := body.down + size*.14
		return box{body.width + size*.08, body.up, bot + 1, func(ops *[]vectorrender.Op, x, y float64) {
			body.position(ops, x+size*.04, y)
			line(ops, max(.6, size*.065), vectorrender.Point{X: x, Y: y + bot}, vectorrender.Point{X: x + body.width + size*.08, Y: y + bot})
		}}
	case "overbrace":
		body := place(expr.children[0], size, measure)
		pad := size * .08
		width := max(body.width+2*pad, size*.72)
		tip := max(1.4, size*.11)
		barY := -body.up - size*.14
		strokeW := max(.65, size*.065)
		return box{width, body.up + size*.14 + tip + 1, body.down, func(ops *[]vectorrender.Op, x, y float64) {
			body.position(ops, x+(width-body.width)/2, y)
			cx := x + width/2
			line(ops, strokeW,
				vectorrender.Point{X: x, Y: y + barY + tip},
				vectorrender.Point{X: x + tip*.7, Y: y + barY},
				vectorrender.Point{X: cx - tip*.7, Y: y + barY},
				vectorrender.Point{X: cx, Y: y + barY - tip},
				vectorrender.Point{X: cx + tip*.7, Y: y + barY},
				vectorrender.Point{X: x + width - tip*.7, Y: y + barY},
				vectorrender.Point{X: x + width, Y: y + barY + tip},
			)
		}}
	case "underbrace":
		body := place(expr.children[0], size, measure)
		pad := size * .08
		width := max(body.width+2*pad, size*.72)
		tip := max(1.4, size*.11)
		barY := body.down + size*.16
		strokeW := max(.65, size*.065)
		return box{width, body.up, body.down + size*.16 + tip + 1, func(ops *[]vectorrender.Op, x, y float64) {
			body.position(ops, x+(width-body.width)/2, y)
			cx := x + width/2
			line(ops, strokeW,
				vectorrender.Point{X: x, Y: y + barY - tip},
				vectorrender.Point{X: x + tip*.7, Y: y + barY},
				vectorrender.Point{X: cx - tip*.7, Y: y + barY},
				vectorrender.Point{X: cx, Y: y + barY + tip},
				vectorrender.Point{X: cx + tip*.7, Y: y + barY},
				vectorrender.Point{X: x + width - tip*.7, Y: y + barY},
				vectorrender.Point{X: x + width, Y: y + barY - tip},
			)
		}}
	case "overset":
		base := place(expr.children[0], size, measure)
		top := place(expr.children[1], size*.68, measure)
		width := max(base.width, top.width)
		gap := size * .10
		topY := -(base.up + gap + top.down)
		return box{width, base.up + gap + top.up + top.down, base.down, func(ops *[]vectorrender.Op, x, y float64) {
			base.position(ops, x+(width-base.width)/2, y)
			top.position(ops, x+(width-top.width)/2, y+topY)
		}}
	case "underset":
		base := place(expr.children[0], size, measure)
		bot := place(expr.children[1], size*.68, measure)
		width := max(base.width, bot.width)
		gap := size * .12
		botY := base.down + gap + bot.up
		return box{width, base.up, base.down + gap + bot.up + bot.down, func(ops *[]vectorrender.Op, x, y float64) {
			base.position(ops, x+(width-base.width)/2, y)
			bot.position(ops, x+(width-bot.width)/2, y+botY)
		}}
	case "cancel", "bcancel", "xcancel":
		body := place(expr.children[0], size, measure)
		padX, padY := size*.06, size*.06
		width := body.width + 2*padX
		up, down := body.up+padY, body.down+padY
		strokeW := max(.65, size*.065)
		return box{width, up, down, func(ops *[]vectorrender.Op, x, y float64) {
			body.position(ops, x+padX, y)
			if expr.kind == "cancel" || expr.kind == "xcancel" {
				line(ops, strokeW, vectorrender.Point{X: x, Y: y + down}, vectorrender.Point{X: x + width, Y: y - up})
			}
			if expr.kind == "bcancel" || expr.kind == "xcancel" {
				line(ops, strokeW, vectorrender.Point{X: x, Y: y - up}, vectorrender.Point{X: x + width, Y: y + down})
			}
		}}
	case "accent":
		body := place(expr.children[0], size, measure)
		width := max(body.width, size*.46)
		strokeW := max(.7, size*.068)
		top := -body.up - size*.22
		mid := -body.up - size*.13
		low := -body.up - size*.06
		return box{width, body.up + size*.28, body.down, func(ops *[]vectorrender.Op, x, y float64) {
			body.position(ops, x+(width-body.width)/2, y)
			cx := x + width/2
			hw := min(width*.44, max(size*.18, body.width*.42))
			switch expr.accent {
			case "^":
				line(ops, strokeW,
					vectorrender.Point{X: cx - hw, Y: y + low},
					vectorrender.Point{X: cx, Y: y + top},
					vectorrender.Point{X: cx + hw, Y: y + low},
				)
			case "→":
				ah := max(1.6, size*.11)
				line(ops, strokeW, vectorrender.Point{X: cx - hw, Y: y + mid}, vectorrender.Point{X: cx + hw, Y: y + mid})
				line(ops, strokeW,
					vectorrender.Point{X: cx + hw - ah, Y: y + mid - ah*.75},
					vectorrender.Point{X: cx + hw, Y: y + mid},
					vectorrender.Point{X: cx + hw - ah, Y: y + mid + ah*.75},
				)
			case "~":
				line(ops, strokeW,
					vectorrender.Point{X: cx - hw, Y: y + mid + size*.03},
					vectorrender.Point{X: cx - hw*.33, Y: y + mid - size*.04},
					vectorrender.Point{X: cx + hw*.33, Y: y + mid + size*.04},
					vectorrender.Point{X: cx + hw, Y: y + mid - size*.03},
				)
			case "˙":
				r := max(.9, size*.045)
				line(ops, strokeW*1.35, vectorrender.Point{X: cx - r, Y: y + mid}, vectorrender.Point{X: cx + r, Y: y + mid})
			case "¨":
				r := max(.8, size*.04)
				sep := max(1.8, size*.11)
				line(ops, strokeW*1.35, vectorrender.Point{X: cx - sep - r, Y: y + mid}, vectorrender.Point{X: cx - sep + r, Y: y + mid})
				line(ops, strokeW*1.35, vectorrender.Point{X: cx + sep - r, Y: y + mid}, vectorrender.Point{X: cx + sep + r, Y: y + mid})
			default:
				line(ops, strokeW, vectorrender.Point{X: cx - hw, Y: y + mid}, vectorrender.Point{X: cx + hw, Y: y + mid})
			}
		}}
	case "sqrt":
		body := place(expr.children[0], size, measure)
		lead, top := size*.7, -body.up-size*.12
		var deg box
		extraLead := 0.0
		if len(expr.children) > 1 {
			deg = place(expr.children[1], size*.58, measure)
			extraLead = max(0, deg.width-lead*.45)
		}
		totalLead := lead + extraLead
		return box{totalLead + body.width + size*.12, max(-top+1, deg.up+size*.35), body.down, func(ops *[]vectorrender.Op, x, y float64) {
			if deg.position != nil {
				deg.position(ops, x+extraLead*.3, y-size*.36)
			}
			rx := x + extraLead
			body.position(ops, totalLead+x, y)
			line(ops, max(.6, size*.065), vectorrender.Point{X: rx, Y: y - size*.18}, vectorrender.Point{X: rx + lead*.28, Y: y - size*.28}, vectorrender.Point{X: rx + lead*.55, Y: y + body.down}, vectorrender.Point{X: rx + lead*.92, Y: y + top}, vectorrender.Point{X: rx + lead + body.width + size*.1, Y: y + top})
		}}
	case "matrix", "aligned", "cases", "substack":
		return placeGrid(expr.rows, expr.kind, expr.columnSpec, size, measure)
	case "delimiters":
		body := place(expr.children[1], size, measure)
		fontSize := max(size, (body.up+body.down)*.88)
		left, right := place(expr.children[0], fontSize, measure), place(expr.children[2], fontSize, measure)
		shiftL := (body.down - body.up + left.up - left.down) / 2
		shiftR := (body.down - body.up + right.up - right.down) / 2
		return box{left.width + body.width + right.width, max(body.up, max(left.up-shiftL, right.up-shiftR)), max(body.down, max(left.down+shiftL, right.down+shiftR)), func(ops *[]vectorrender.Op, x, y float64) {
			left.position(ops, x, y+shiftL)
			body.position(ops, x+left.width, y)
			right.position(ops, x+left.width+body.width, y+shiftR)
		}}
	default:
		if strings.Contains("∑∫∏∮∐⋃⋂⨁⨂⋁⋀∬∭", expr.value) && expr.value != "" {
			size *= 1.25
		}
		width := measure(expr.value, size)
		if expr.mono && strings.IndexFunc(expr.value, func(r rune) bool { return r >= utf8.RuneSelf }) < 0 {
			// Courier, Go Mono and Viva's reference monospace cell use .6 em.
			// Proportional advances put a wide glyph over the cell after an i.
			const asciiMonoAdvance = .6
			width = float64(len(expr.value)) * size * asciiMonoAdvance
		}
		up, down := size*.8, size*.23
		outlineWidth, outlineUp, outlineDown, outline := vectorrender.OutlineMathText(expr.value, size)
		if len(outline) > 0 {
			width, up, down = outlineWidth, max(up, outlineUp), max(down, outlineDown)
		}
		return box{width, up, down, func(ops *[]vectorrender.Op, x, y float64) {
			if expr.value != "" {
				var points []vectorrender.Point
				if len(outline) > 0 {
					points = make([]vectorrender.Point, len(outline))
					for i, point := range outline {
						points[i] = vectorrender.Point{X: x + point.X, Y: y + point.Y}
					}
				}
				*ops = append(*ops, vectorrender.Op{
					Kind:   vectorrender.Text,
					At:     vectorrender.Point{X: x, Y: y},
					Width:  width,
					Size:   size,
					Text:   expr.value,
					Points: points,
					Italic: expr.italic,
					Bold:   expr.bold,
					Mono:   expr.mono,
				})
			}
		}}
	}
}

func placeGrid(rows [][]expression, kind, columnSpec string, size float64, measure vectorrender.Measure) box {
	columnWidths := make([]float64, len(rows[0]))
	type matrixRow struct {
		cells    []box
		up, down float64
	}
	var layout []matrixRow
	var height, width float64
	cellScale := .88
	gap := size * .36
	if kind == "aligned" {
		cellScale = .95
		gap = size * .24
	} else if kind == "cases" {
		cellScale = .92
		gap = size * .48
	} else if kind == "substack" {
		cellScale = .82
		gap = size * .16
	}
	for _, row := range rows {
		var line matrixRow
		for column, cell := range row {
			value := place(cell, size*cellScale, measure)
			line.cells = append(line.cells, value)
			line.up, line.down = max(line.up, value.up), max(line.down, value.down)
			columnWidths[column] = max(columnWidths[column], value.width)
		}
		layout = append(layout, line)
		height += line.up + line.down + gap
	}
	for col, column := range columnWidths {
		colGap := gap
		if kind == "aligned" && col%2 == 0 && col+1 < len(columnWidths) {
			colGap = size * .08
		}
		width += column + colGap
		if col == len(columnWidths)-1 {
			width -= colGap
		}
	}
	alignments := strings.ReplaceAll(columnSpec, "|", "")
	leading, trailing := 0.0, 0.0
	if strings.HasPrefix(columnSpec, "|") {
		leading = gap
	}
	if strings.HasSuffix(columnSpec, "|") {
		trailing = gap
	}
	width += leading + trailing
	up := (height-gap)/2 + size*.25
	return box{max(0, width), up, height - gap - up, func(ops *[]vectorrender.Op, x, y float64) {
		rowTop := y - up
		for _, row := range layout {
			left := x + leading
			for column, cell := range row.cells {
				offsetX := (columnWidths[column] - cell.width) / 2
				if kind == "cases" {
					offsetX = 0
				} else if kind == "aligned" {
					if column%2 == 0 {
						offsetX = columnWidths[column] - cell.width
					} else {
						offsetX = 0
					}
				}
				if alignments != "" {
					switch alignments[column] {
					case 'l':
						offsetX = 0
					case 'r':
						offsetX = columnWidths[column] - cell.width
					}
				}
				cell.position(ops, left+offsetX, rowTop+row.up)
				colGap := gap
				if kind == "aligned" && column%2 == 0 && column+1 < len(columnWidths) {
					colGap = size * .08
				}
				left += columnWidths[column] + colGap
			}
			rowTop += row.up + row.down + gap
		}
		column := 0
		for index := 0; index < len(columnSpec); {
			if columnSpec[index] != '|' {
				column++
				index++
				continue
			}
			rules := 1
			for index+rules < len(columnSpec) && columnSpec[index+rules] == '|' {
				rules++
			}
			ruleX := x + leading/2
			if column == len(columnWidths) {
				ruleX = x + width - trailing/2
			} else if column > 0 {
				ruleX = x + leading + gap*(float64(column)-.5)
				for _, w := range columnWidths[:column] {
					ruleX += w
				}
			}
			separation := min(size*.1, gap/float64(rules+1))
			for rule := range rules {
				x := ruleX + (float64(rule)-float64(rules-1)/2)*separation
				line(ops, max(.6, size*.045), vectorrender.Point{X: x, Y: y - up}, vectorrender.Point{X: x, Y: y + height - gap - up})
			}
			index += rules
		}
	}}
}

func line(ops *[]vectorrender.Op, width float64, points ...vectorrender.Point) {
	*ops = append(*ops, vectorrender.Op{Kind: vectorrender.Line, Size: width, Points: points})
}

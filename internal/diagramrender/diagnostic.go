package diagramrender

import "fmt"

// Diagnostic points into the original fence body, including blank lines and
// comments. Reasons are stable localization keys and never include source text.
type Diagnostic struct {
	Line   int
	Reason string
}

func (d *Diagnostic) Unwrap() error { return ErrUnsupported }

func (d *Diagnostic) Error() string {
	return fmt.Sprintf("Mermaid line %d: %s", d.Line, diagnosticReasons[d.Reason])
}

var diagnosticReasons = map[string]string{
	"header":    "unknown or unsupported diagram type",
	"direction": "expected TD, TB, BT, LR or RL",
	"body":      "missing diagram content",
	"limit":     "diagram exceeds the rendering limit",
	"end":       "missing end for this block",
	"flow":      "check the node and arrow syntax",
	"bracket":   "check the closing bracket and quotes",
	"sequence":  "check the participant, arrow or message",
	"statement": "invalid or unsupported diagram statement",
}

type diagramLine struct {
	number int
	text   string
}

func (line diagramLine) problem(reason string) *Diagnostic {
	return &Diagnostic{Line: line.number, Reason: reason}
}

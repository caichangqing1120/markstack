package editproposal

import (
	"errors"
	"strings"

	"markstack/internal/diagramrender"
)

func ValidateMermaidOutput(output string, isMermaidAction bool) (string, error) {
	blocks := MermaidFencedBodies(output)
	if len(blocks) > 0 {
		for _, body := range blocks {
			if _, err := diagramrender.Layout(body, nil); err != nil {
				return body, err
			}
		}
		return "", nil
	}
	if !isMermaidAction {
		return "", nil
	}
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return "", errors.New("empty Mermaid output")
	}
	if _, err := diagramrender.Layout(trimmed, nil); err != nil {
		return trimmed, err
	}
	return "", nil
}

func MermaidFencedBodies(source string) []string {
	var bodies []string
	normalized := strings.ReplaceAll(source, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimLeft(lines[i], " \t")
		if len(trimmed) < 3 || (trimmed[0] != '`' && trimmed[0] != '~') {
			continue
		}
		ch := trimmed[0]
		n := 0
		for n < len(trimmed) && trimmed[n] == ch {
			n++
		}
		info := strings.ToLower(strings.TrimSpace(trimmed[n:]))
		if info != "mermaid" {
			continue
		}
		var body []string
		closed := false
		for j := i + 1; j < len(lines); j++ {
			closeTrimmed := strings.TrimLeft(lines[j], " \t")
			if len(closeTrimmed) >= n && strings.TrimSpace(closeTrimmed[n:]) == "" && strings.Count(closeTrimmed[:n], string(ch)) == n {
				bodies = append(bodies, strings.Join(body, "\n"))
				i = j
				closed = true
				break
			}
			body = append(body, lines[j])
		}
		if !closed {
			bodies = append(bodies, strings.Join(body, "\n"))
			break
		}
	}
	return bodies
}

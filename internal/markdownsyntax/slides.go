package markdownsyntax

import "strings"

func SplitSlides(raw string) []string {
	stripped := string(StripMetadata([]byte(raw)))
	normalized := strings.ReplaceAll(stripped, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	var slides []string
	var cur []string
	inFence := false
	var fenceMarker byte
	fenceLen := 0
	foundHR := false

	flush := func() {
		chunk := strings.TrimSpace(strings.Join(cur, "\n"))
		cur = cur[:0]
		if chunk != "" {
			slides = append(slides, chunk)
		}
	}

	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if marker, n, ok := DetectFenceDelimiter(trimmed); ok {
			if !inFence {
				inFence = true
				fenceMarker = marker
				fenceLen = n
			} else if marker == fenceMarker && n >= fenceLen && strings.TrimLeft(trimmed, string(marker)) == "" {
				inFence = false
			}
			cur = append(cur, line)
			continue
		}
		if !inFence && IsSlideBreakRule(lines, i) {
			foundHR = true
			flush()
			continue
		}
		cur = append(cur, line)
	}
	flush()

	if foundHR && len(slides) > 0 {
		return slides
	}

	// Fallback: split on top-level "# " or "## " headings when >= 2 sections exist.
	var byHeading []string
	cur = cur[:0]
	inFence = false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if marker, n, ok := DetectFenceDelimiter(trimmed); ok {
			if !inFence {
				inFence = true
				fenceMarker = marker
				fenceLen = n
			} else if marker == fenceMarker && n >= fenceLen && strings.TrimLeft(trimmed, string(marker)) == "" {
				inFence = false
			}
			cur = append(cur, line)
			continue
		}
		if !inFence && (strings.HasPrefix(line, "# ") || strings.HasPrefix(line, "## ")) && len(cur) > 0 {
			chunk := strings.TrimSpace(strings.Join(cur, "\n"))
			if chunk != "" {
				byHeading = append(byHeading, chunk)
			}
			cur = cur[:0]
		}
		cur = append(cur, line)
	}
	if chunk := strings.TrimSpace(strings.Join(cur, "\n")); chunk != "" {
		byHeading = append(byHeading, chunk)
	}
	if len(byHeading) >= 2 {
		return byHeading
	}
	if len(slides) > 0 {
		return slides
	}
	return []string{strings.TrimSpace(normalized)}
}

func DetectFenceDelimiter(trimmed string) (byte, int, bool) {
	if len(trimmed) < 3 {
		return 0, 0, false
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0, false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	return ch, n, true
}

func IsSlideBreakRule(lines []string, idx int) bool {
	trimmed := strings.TrimSpace(lines[idx])
	if len(trimmed) < 3 {
		return false
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] != '-' && trimmed[i] != ' ' {
			return false
		}
	}
	if strings.Count(trimmed, "-") < 3 {
		return false
	}
	// Avoid treating Setext H2 underline ("Title\n---") as a slide break unless preceded by a blank line.
	if idx > 0 && strings.TrimSpace(lines[idx-1]) != "" {
		return false
	}
	return true
}

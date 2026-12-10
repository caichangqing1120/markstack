package workspace

import (
	"bytes"
	"os"
	"path"
	"path/filepath"
	"strings"

	"markstack/internal/markdownsyntax"
)

// IsImageExtension reports whether name ends with a supported raster/vector image extension.
func IsImageExtension(name string) bool {
	switch strings.ToLower(path.Ext(strings.TrimSpace(name))) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".bmp", ".ico", ".avif":
		return true
	default:
		return false
	}
}

// ExpandTransclusions expands standalone Markdown note embeds (`![[note]]` and `![[note#Section]]`)
// into quoted callout blocks for reading, presentation, and export views while leaving original
// files on disk 100% untouched and guarding against cyclic transclusions.
func ExpandTransclusions(root, sourceRel string, raw []byte, maxDepth int) []byte {
	if strings.TrimSpace(root) == "" || maxDepth <= 0 || !bytes.Contains(raw, []byte("![[")) {
		return raw
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return raw
	}
	if eval, evalErr := filepath.EvalSymlinks(absRoot); evalErr == nil {
		absRoot = eval
	}
	rootHandle, err := os.OpenRoot(absRoot)
	if err != nil {
		return raw
	}
	defer rootHandle.Close()

	visited := map[string]bool{}
	if sourceRel != "" {
		visited[strings.ToLower(filepath.ToSlash(sourceRel))] = true
	}
	return expandTransclusionsRec(absRoot, rootHandle, filepath.ToSlash(sourceRel), raw, maxDepth, visited)
}

func expandTransclusionsRec(absRoot string, rootHandle *os.Root, fromRel string, raw []byte, depth int, visited map[string]bool) []byte {
	if depth <= 0 || !bytes.Contains(raw, []byte("![[")) {
		return raw
	}
	norm := strings.ReplaceAll(string(raw), "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	var out strings.Builder
	out.Grow(len(norm) + 256)
	inFence := false
	changed := false

	for idx, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
		}
		if !inFence && strings.HasPrefix(trimmed, "![[") && strings.HasSuffix(trimmed, "]]") {
			spans := ParseWikiLinks([]byte(trimmed))
			if len(spans) == 1 && spans[0].Embed && spans[0].Start == 0 && spans[0].End == len(trimmed) && spans[0].Target != "" && !IsImageExtension(spans[0].Target) {
				if resolved, ok := ResolveWikiLinkTarget(absRoot, fromRel, spans[0].Target); ok && IsMarkdown(resolved) {
					key := strings.ToLower(resolved)
					if !visited[key] {
						if targetRaw, readErr := rootHandle.ReadFile(filepath.FromSlash(resolved)); readErr == nil && len(targetRaw) <= 512<<10 {
							decoded, decodeErr := DecodeText(targetRaw)
							if decodeErr != nil {
								out.WriteString(line)
								if idx+1 < len(lines) {
									out.WriteByte('\n')
								}
								continue
							}
							visited[key] = true
							clean := markdownsyntax.StripMetadata([]byte(decoded.Text))
							excerpt := string(clean)
							if spans[0].Fragment != "" {
								if sec, foundSec := extractMarkdownHeadingSection(excerpt, spans[0].Fragment); foundSec {
									excerpt = sec
								}
							}
							nested := expandTransclusionsRec(absRoot, rootHandle, resolved, []byte(excerpt), depth-1, visited)
							delete(visited, key)

							headerLabel := spans[0].Alias
							if headerLabel == "" {
								headerLabel = strings.TrimSuffix(path.Base(resolved), path.Ext(resolved))
								if spans[0].Fragment != "" {
									headerLabel += " § " + spans[0].Fragment
								}
							}
							out.WriteString("> **")
							out.WriteString(headerLabel)
							out.WriteString("**\n>\n")
							for _, bodyLine := range strings.Split(strings.TrimSpace(string(nested)), "\n") {
								if strings.TrimSpace(bodyLine) == "" {
									out.WriteString(">\n")
								} else {
									out.WriteString("> ")
									out.WriteString(bodyLine)
									out.WriteByte('\n')
								}
							}
							changed = true
							continue
						}
					}
				}
			}
		}
		out.WriteString(line)
		if idx+1 < len(lines) {
			out.WriteByte('\n')
		}
	}
	if !changed {
		return raw
	}
	return []byte(out.String())
}

// ExtractMarkdownSection extracts a heading section matching fragment (case-insensitive title or GitHub slug).
func ExtractMarkdownSection(markdownText, fragment string) (string, bool) {
	return extractMarkdownHeadingSection(markdownText, fragment)
}

func extractMarkdownHeadingSection(src, fragment string) (string, bool) {
	want := normalizeHeadingKey(fragment)
	if want == "" {
		return "", false
	}
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	inFence := false
	capturing := false
	captureLevel := 0
	var captured []string

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
		}
		if !inFence && strings.HasPrefix(trimmed, "#") {
			lvl := 0
			for lvl < len(trimmed) && trimmed[lvl] == '#' {
				lvl++
			}
			if lvl >= 1 && lvl <= 6 && lvl < len(trimmed) && trimmed[lvl] == ' ' {
				headingTitle := strings.TrimSpace(trimmed[lvl+1:])
				if capturing {
					if lvl <= captureLevel {
						break
					}
				} else if normalizeHeadingKey(headingTitle) == want {
					capturing = true
					captureLevel = lvl
					captured = append(captured, line)
					continue
				}
			}
		}
		if capturing {
			captured = append(captured, line)
		}
	}
	if !capturing {
		return "", false
	}
	return strings.TrimSpace(strings.Join(captured, "\n")), true
}

func normalizeHeadingKey(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if r == ' ' || r == '-' || r == '_' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

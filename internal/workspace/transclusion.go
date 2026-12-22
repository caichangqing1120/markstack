package workspace

import (
	"bytes"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"markstack/internal/markdownsyntax"
)

// DocumentReferenceRoot resolves standalone tabs relative to their own
// directory, even when an unrelated workspace is open.
func DocumentReferenceRoot(root, path string) (string, string) {
	if path == "" {
		return root, ""
	}
	if root != "" {
		base := physicalSystemPath(root)
		if rel, err := filepath.Rel(base, physicalSystemPath(path)); err == nil && filepath.IsLocal(rel) {
			return root, filepath.ToSlash(rel)
		}
		// The session resolves its workspace root, but a document opened by
		// filename can still use a Windows short name or another parent alias.
		// Only recognize the alias when its resolved parent is in this workspace.
		if location, err := CanonicalLocation(path); err == nil {
			if rel, err := filepath.Rel(base, location); err == nil && filepath.IsLocal(rel) {
				return root, filepath.ToSlash(rel)
			}
		}
	}
	return filepath.Dir(path), filepath.Base(path)
}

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
	expanded, _ := ExpandTransclusionsMapped(root, sourceRel, raw, maxDepth)
	return expanded
}

// ExpandTransclusionsMapped retains the original ranges of top-level embeds.
// Nested text belongs to the outer reference and cannot be edited from here.
func ExpandTransclusionsMapped(root, sourceRel string, raw []byte, maxDepth int) ([]byte, ExpansionMap) {
	if strings.TrimSpace(root) == "" || maxDepth <= 0 || !bytes.Contains(raw, []byte("![[")) {
		return raw, nil
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return raw, nil
	}
	if eval, evalErr := filepath.EvalSymlinks(absRoot); evalErr == nil {
		absRoot = eval
	}
	rootHandle, err := os.OpenRoot(absRoot)
	if err != nil {
		return raw, nil
	}
	defer rootHandle.Close()

	visited := map[string]bool{}
	if sourceRel != "" {
		visited[strings.ToLower(filepath.ToSlash(sourceRel))] = true
	}
	var positions ExpansionMap
	expanded := expandTransclusionsRec(absRoot, rootHandle, filepath.ToSlash(sourceRel), raw, maxDepth, visited, &positions)
	return expanded, positions
}

// ReadEmbeddedNote applies the same file size, encoding and path checks to
// inline cards and to the expanded reading and export projections.
func ReadEmbeddedNote(root *os.Root, name string) (string, error) {
	raw, err := readNoteBytes(root, name, 512<<10)
	if err != nil {
		return "", err
	}
	decoded, err := DecodeText(raw)
	return decoded.Text, err
}

// ReadNotePreview accepts only bounded UTF-8 notes under the current root.
// Hover previews keep their own 1 MiB limit, distinct from embedded notes.
func ReadNotePreview(root *os.Root, name string) (string, error) {
	raw, err := readNoteBytes(root, name, 1<<20)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(raw) {
		return "", os.ErrInvalid
	}
	return string(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))), nil
}

func readNoteBytes(root *os.Root, name string, limit int64) ([]byte, error) {
	name = filepath.FromSlash(name)
	if !filepath.IsLocal(name) || !IsMarkdown(name) {
		return nil, ErrOutsideWorkspace
	}
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, os.ErrInvalid
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !SameFileRevision(info, opened) {
		return nil, ErrConflict
	}
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) != info.Size() {
		return nil, ErrConflict
	}
	return raw, nil
}

func expandTransclusionsRec(absRoot string, rootHandle *os.Root, fromRel string, raw []byte, depth int, visited map[string]bool, positions *ExpansionMap) []byte {
	if depth <= 0 || !bytes.Contains(raw, []byte("![[")) {
		return raw
	}
	lines := strings.Split(string(raw), "\n")
	var out strings.Builder
	out.Grow(len(raw) + 256)
	inFence := false
	changed := false

	next := 0
	for idx, line := range lines {
		start := next
		next = min(len(raw), start+len(line)+1)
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
						if text, readErr := ReadEmbeddedNote(rootHandle, resolved); readErr == nil {
							visited[key] = true
							clean := markdownsyntax.StripMetadata([]byte(text))
							excerpt := string(clean)
							if spans[0].Fragment != "" {
								if sec, foundSec := extractMarkdownHeadingSection(excerpt, spans[0].Fragment); foundSec {
									excerpt = sec
								}
							}
							nested := expandTransclusionsRec(absRoot, rootHandle, resolved, []byte(excerpt), depth-1, visited, nil)
							delete(visited, key)

							headerLabel := spans[0].Alias
							if headerLabel == "" {
								headerLabel = strings.TrimSuffix(path.Base(resolved), path.Ext(resolved))
								if spans[0].Fragment != "" {
									headerLabel += " § " + spans[0].Fragment
								}
							}
							before := out.Len()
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
							if positions != nil {
								*positions = append(*positions, expansion{start, next, before, out.Len()})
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

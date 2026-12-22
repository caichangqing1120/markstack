package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

type ExtractedSectionRange struct {
	StartByte int
	EndByte   int
	Title     string
	Body      string
}

func FindSectionRangeAtByte(src string, caretByte int) (ExtractedSectionRange, bool) {
	if src == "" {
		return ExtractedSectionRange{}, false
	}
	if caretByte < 0 {
		caretByte = 0
	}
	if caretByte > len(src) {
		caretByte = len(src)
	}
	type headingPos struct {
		start int
		level int
		title string
	}
	var headings []headingPos
	inFence := false
	lineStart := 0
	for lineStart <= len(src) {
		nl := strings.IndexByte(src[lineStart:], '\n')
		lineEnd := len(src)
		if nl >= 0 {
			lineEnd = lineStart + nl
		}
		line := strings.TrimSuffix(src[lineStart:lineEnd], "\r")
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
		} else if !inFence && strings.HasPrefix(trimmed, "#") {
			lvl := 0
			for lvl < len(trimmed) && trimmed[lvl] == '#' {
				lvl++
			}
			if lvl >= 1 && lvl <= 6 && lvl < len(trimmed) && trimmed[lvl] == ' ' {
				title := strings.TrimSpace(trimmed[lvl+1:])
				if title != "" {
					headings = append(headings, headingPos{start: lineStart, level: lvl, title: title})
				}
			}
		}
		if nl < 0 {
			break
		}
		lineStart = lineEnd + 1
	}
	if len(headings) == 0 {
		return ExtractedSectionRange{}, false
	}

	activeIdx := 0
	for i, h := range headings {
		if h.start <= caretByte {
			activeIdx = i
		} else {
			break
		}
	}
	target := headings[activeIdx]
	endByte := len(src)
	for i := activeIdx + 1; i < len(headings); i++ {
		if headings[i].level <= target.level {
			endByte = headings[i].start
			break
		}
	}
	return ExtractedSectionRange{
		StartByte: target.start,
		EndByte:   endByte,
		Title:     target.title,
		Body:      src[target.start:endByte],
	}, true
}

func SanitizeNoteFileStem(title string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.TrimSpace(title) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			lastDash = false
		case r == '-' || r == '_' || r == ' ':
			if b.Len() > 0 && !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	stem := strings.Trim(b.String(), "-_")
	if stem == "" {
		return "extracted-note"
	}
	return stem
}

const maxExtractedNoteSuffix = 9999

func CreateUniqueExtractedNote(root, dir, baseStem string, data []byte) (string, error) {
	relDir := ""
	useWorkspace := false
	if root != "" {
		if r, err := filepath.Rel(CleanResolvedPath(root), CleanResolvedPath(dir)); err == nil && (r == "." || filepath.IsLocal(r)) {
			relDir = r
			useWorkspace = true
		}
	}
	for suffix := 1; suffix <= maxExtractedNoteSuffix; suffix++ {
		stem := baseStem
		if suffix > 1 {
			stem = fmt.Sprintf("%s-%d", baseStem, suffix)
		}
		destPath := filepath.Join(dir, stem+".md")
		if _, err := os.Lstat(destPath); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		if useWorkspace {
			relPath := stem + ".md"
			if relDir != "." && relDir != "" {
				relPath = filepath.Join(relDir, relPath)
			}
			_, err := CreateMarkdown(root, relPath, data)
			if errors.Is(err, ErrConflict) || errors.Is(err, os.ErrExist) {
				continue
			}
			if err != nil {
				return "", err
			}
			return stem, nil
		}
		f, err := os.OpenFile(destPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if _, wErr := f.Write(data); wErr != nil {
			_ = f.Close()
			_ = os.Remove(destPath)
			return "", wErr
		}
		if sErr := f.Sync(); sErr != nil {
			_ = f.Close()
			_ = os.Remove(destPath)
			return "", sErr
		}
		if cErr := f.Close(); cErr != nil {
			_ = os.Remove(destPath)
			return "", cErr
		}
		return stem, nil
	}
	return "", ErrConflict
}

func CleanResolvedPath(p string) string {
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return filepath.Clean(resolved)
	}
	return filepath.Clean(p)
}

package workspace

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	DefaultMaxReplaceFiles   = 200
	DefaultMaxReplaceMatches = 10000
)

type ReplaceOptions struct {
	Query         string
	Replacement   string
	CaseSensitive bool
	Regex         bool
	MarkdownOnly  bool
	MaxFiles      int
	MaxMatches    int
	OpenBuffers   map[string]OpenBufferSnapshot
}

type ReplaceFilePlan struct {
	RelSlash    string
	AbsPath     string
	Original    string
	Proposed    string
	Patches     []TextPatch
	Matches     int
	FromBuffer  bool
	Fingerprint [sha256.Size]byte
}

type ReplacePlan struct {
	Files           []ReplaceFilePlan
	TotalMatches    int
	SkippedRichHTML int
	SkippedBinary   int
	Truncated       bool
}

var errStopReplace = errors.New("stop workspace replace")

// PlanWorkspaceReplace scans workspace Markdown and plain/code text files (plus any
// supplied OpenBuffers overrides) and produces lossless per-file TextPatch plans.
// Rich HTML (.mh) documents are explicitly skipped to protect structured markup.
func PlanWorkspaceReplace(ctx context.Context, root string, options ReplaceOptions) (ReplacePlan, error) {
	var plan ReplacePlan
	if err := ctx.Err(); err != nil {
		return plan, err
	}
	if options.Query == "" {
		return plan, errors.New("replace query is required")
	}
	if !utf8.ValidString(options.Replacement) || strings.ContainsRune(options.Replacement, '\x00') {
		return plan, errors.New("replacement text contains invalid UTF-8 or NUL byte")
	}
	pattern := options.Query
	if !options.Regex {
		pattern = regexp.QuoteMeta(pattern)
	}
	if !options.CaseSensitive {
		pattern = "(?i)" + pattern
	}
	matcher, err := regexp.Compile(pattern)
	if err != nil {
		return plan, fmt.Errorf("invalid search expression: %w", err)
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return plan, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return plan, err
	}
	info, err := os.Stat(root)
	if err != nil {
		return plan, err
	}
	if !info.IsDir() {
		return plan, fmt.Errorf("not a directory: %s", root)
	}
	rootHandle, err := os.OpenRoot(root)
	if err != nil {
		return plan, err
	}
	defer rootHandle.Close()

	maxFiles := options.MaxFiles
	if maxFiles <= 0 {
		maxFiles = DefaultMaxReplaceFiles
	}
	maxMatches := options.MaxMatches
	if maxMatches <= 0 {
		maxMatches = DefaultMaxReplaceMatches
	}
	openBuffers := normalizeOpenBuffers(options.OpenBuffers)

	walkErr := fs.WalkDir(rootHandle.FS(), ".", func(relative string, entry fs.DirEntry, err error) error {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if err != nil {
			if replaced, statErr := rootHandle.Lstat(relative); statErr == nil && replaced.Mode()&os.ModeSymlink != 0 {
				return nil
			}
			return err
		}
		if relative == "." {
			return nil
		}
		path := filepath.Join(root, filepath.FromSlash(relative))
		name := entry.Name()
		if entry.IsDir() {
			if strings.HasPrefix(name, ".") || ShouldSkipDir(name) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(name, ".") || entry.Type()&os.ModeSymlink != 0 || !entry.Type().IsRegular() {
			return nil
		}
		kind := KindOf(path)
		if kind == RichHTMLKind {
			if !options.MarkdownOnly {
				plan.SkippedRichHTML++
			}
			return nil
		}
		if kind == UnsupportedKind {
			return nil
		}
		if options.MarkdownOnly && kind != MarkdownKind {
			return nil
		}
		fileInfo, statErr := rootHandle.Lstat(relative)
		if statErr != nil {
			if errors.Is(statErr, os.ErrNotExist) {
				return nil
			}
			return statErr
		}
		if !fileInfo.Mode().IsRegular() {
			return nil
		}

		var (
			original    string
			fromBuffer  bool
			fingerprint [sha256.Size]byte
		)
		if buf, ok := openBuffers[path]; ok {
			if len(buf.Text) > MaxDocumentSize || !utf8.ValidString(buf.Text) || strings.ContainsRune(buf.Text, '\x00') {
				plan.SkippedBinary++
				return nil
			}
			original = buf.Text
			fromBuffer = true
			if buf.Fingerprint != ([sha256.Size]byte{}) {
				fingerprint = buf.Fingerprint
			} else {
				fingerprint = sha256.Sum256([]byte(original))
			}
		} else {
			if fileInfo.Size() > MaxDocumentSize {
				return nil
			}
			raw, readErr := rootHandle.ReadFile(relative)
			if readErr != nil {
				return readErr
			}
			decoded, decodeErr := DecodeText(raw)
			if decodeErr != nil {
				plan.SkippedBinary++
				return nil
			}
			original = decoded.Text
			fingerprint = sha256.Sum256(raw)
		}

		remaining := maxMatches - plan.TotalMatches
		patches, matches, truncated, patchErr := planTextReplacePatches(ctx, original, matcher, options.Replacement, options.Regex, remaining)
		if patchErr != nil {
			return patchErr
		}
		if len(patches) == 0 {
			if truncated {
				plan.Truncated = true
				return errStopReplace
			}
			return nil
		}
		if len(plan.Files) >= maxFiles {
			plan.Truncated = true
			return errStopReplace
		}
		proposed, matErr := materializeReplacePatches(original, patches)
		if matErr != nil {
			return matErr
		}
		if proposed == original {
			return nil
		}
		plan.Files = append(plan.Files, ReplaceFilePlan{
			RelSlash:    filepath.ToSlash(relative),
			AbsPath:     path,
			Original:    original,
			Proposed:    proposed,
			Patches:     patches,
			Matches:     matches,
			FromBuffer:  fromBuffer,
			Fingerprint: fingerprint,
		})
		plan.TotalMatches += matches
		if truncated {
			plan.Truncated = true
			return errStopReplace
		}
		return nil
	})
	if errors.Is(walkErr, errStopReplace) {
		walkErr = nil
	}
	if walkErr != nil {
		return ReplacePlan{}, walkErr
	}
	slices.SortFunc(plan.Files, func(a, b ReplaceFilePlan) int {
		return strings.Compare(a.RelSlash, b.RelSlash)
	})
	return plan, nil
}

func planTextReplacePatches(ctx context.Context, source string, matcher *regexp.Regexp, replacement string, isRegex bool, maxMatches int) ([]TextPatch, int, bool, error) {
	newline := "\n"
	if strings.Contains(source, "\r\n") {
		newline = "\r\n"
	}
	literalReplacement := ""
	if !isRegex {
		literalReplacement = normalizeReplaceNewlines(replacement, newline)
	}
	var patches []TextPatch
	matches := 0
	truncated := false

	at := 0
	for at < len(source) {
		if err := ctx.Err(); err != nil {
			return nil, 0, false, err
		}
		lineEnd := len(source)
		hasNewline := false
		if rel := strings.IndexByte(source[at:], '\n'); rel >= 0 {
			lineEnd = at + rel
			hasNewline = true
		}
		bodyEnd := lineEnd
		if bodyEnd > at && source[bodyEnd-1] == '\r' {
			bodyEnd--
		}
		line := source[at:bodyEnd]
		budget := maxMatches - matches
		if budget <= 0 {
			if isRegex {
				for _, loc := range matcher.FindAllStringSubmatchIndex(line, -1) {
					expanded := normalizeReplaceNewlines(string(matcher.ExpandString(nil, replacement, line, loc)), newline)
					if line[loc[0]:loc[1]] != expanded {
						truncated = true
						break
					}
				}
			} else {
				for _, loc := range matcher.FindAllStringIndex(line, -1) {
					if line[loc[0]:loc[1]] != literalReplacement {
						truncated = true
						break
					}
				}
			}
			if truncated || !hasNewline {
				break
			}
			at = lineEnd + 1
			continue
		}
		if isRegex {
			locs := matcher.FindAllStringSubmatchIndex(line, -1)
			for _, loc := range locs {
				start, end := loc[0], loc[1]
				expanded := normalizeReplaceNewlines(string(matcher.ExpandString(nil, replacement, line, loc)), newline)
				if line[start:end] == expanded {
					continue
				}
				if matches >= maxMatches {
					truncated = true
					break
				}
				patches = append(patches, TextPatch{
					Start: at + start,
					End:   at + end,
					Text:  expanded,
				})
				matches++
			}
		} else {
			locs := matcher.FindAllStringIndex(line, -1)
			for _, loc := range locs {
				start, end := loc[0], loc[1]
				if line[start:end] == literalReplacement {
					continue
				}
				if matches >= maxMatches {
					truncated = true
					break
				}
				patches = append(patches, TextPatch{
					Start: at + start,
					End:   at + end,
					Text:  literalReplacement,
				})
				matches++
			}
		}
		if truncated || !hasNewline {
			break
		}
		at = lineEnd + 1
	}
	return patches, matches, truncated, nil
}

func normalizeReplaceNewlines(value, newline string) string {
	value = strings.ReplaceAll(strings.ReplaceAll(value, "\r\n", "\n"), "\r", "\n")
	if newline == "\r\n" {
		value = strings.ReplaceAll(value, "\n", "\r\n")
	}
	return value
}

func materializeReplacePatches(source string, patches []TextPatch) (string, error) {
	if len(patches) == 0 {
		return source, nil
	}
	delta := 0
	for _, patch := range patches {
		delta += len(patch.Text) - (patch.End - patch.Start)
	}
	if len(source)+delta > MaxDocumentSize {
		return "", ErrDocumentTooLarge
	}
	var out strings.Builder
	out.Grow(max(0, len(source)+delta))
	position := 0
	for _, patch := range patches {
		if patch.Start < position || patch.End < patch.Start || patch.End > len(source) {
			return "", ErrSourceProvenance
		}
		out.WriteString(source[position:patch.Start])
		out.WriteString(patch.Text)
		position = patch.End
	}
	out.WriteString(source[position:])
	return out.String(), nil
}

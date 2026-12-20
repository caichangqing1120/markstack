package workspace

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	DefaultMaxReplaceFiles   = 200
	DefaultMaxReplaceMatches = 10000
	maxRegexReplaceScanCap   = 65536
	literalReplaceChunkBytes = 64 << 10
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
	literalNeedle := ""
	if !options.Regex {
		literalNeedle = normalizeReplaceNewlines(pattern, "\n")
		pattern = regexp.QuoteMeta(literalNeedle)
	} else {
		pattern = "(?m)" + pattern
	}
	if !options.CaseSensitive {
		pattern = "(?i)" + pattern
	}
	matcher, err := regexp.Compile(pattern)
	if err != nil {
		return plan, fmt.Errorf("invalid search expression: %w", err)
	}
	skipTrailingEOF := options.Regex && regexSkipsTrailingNewlineEOF(pattern)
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
		patches, matches, truncated, patchErr := planTextReplacePatches(ctx, original, matcher, literalNeedle, options.Replacement, options.Regex, options.CaseSensitive, skipTrailingEOF, remaining)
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

func regexSkipsTrailingNewlineEOF(pattern string) bool {
	parsed, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return false
	}
	hasLineAnchor := false
	hasEndTextAnchor := false
	var walk func(*syntax.Regexp)
	walk = func(re *syntax.Regexp) {
		switch re.Op {
		case syntax.OpBeginLine, syntax.OpEndLine:
			hasLineAnchor = true
		case syntax.OpEndText:
			hasEndTextAnchor = true
		}
		for _, sub := range re.Sub {
			walk(sub)
		}
	}
	walk(parsed)
	return hasLineAnchor && !hasEndTextAnchor
}

type ctxRuneReader struct {
	ctx   context.Context
	s     string
	pos   int
	reads int
}

func (r *ctxRuneReader) ReadRune() (rune, int, error) {
	if r.reads&1023 == 0 {
		if err := r.ctx.Err(); err != nil {
			return 0, 0, err
		}
	}
	r.reads++
	if r.pos >= len(r.s) {
		if err := r.ctx.Err(); err != nil {
			return 0, 0, err
		}
		return 0, 0, io.EOF
	}
	ru, size := utf8.DecodeRuneInString(r.s[r.pos:])
	r.pos += size
	return ru, size, nil
}

func planTextReplacePatches(
	ctx context.Context,
	source string,
	matcher *regexp.Regexp,
	literalNeedle string,
	replacement string,
	isRegex bool,
	caseSensitive bool,
	skipTrailingEOF bool,
	maxMatches int,
) ([]TextPatch, int, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, false, err
	}
	lfSource, lfToOrig, newline := normalizeSourceForReplace(source)
	literalReplacement := ""
	if !isRegex {
		literalReplacement = normalizeReplaceNewlines(replacement, newline)
		if caseSensitive {
			return planLiteralCaseSensitivePatches(ctx, source, lfSource, lfToOrig, literalNeedle, literalReplacement, maxMatches)
		}
	}

	// Probe cancelable contexts via a chunk-checked RuneReader so 0-match scans
	// on large files honor cancellation promptly and avoid a second full pass.
	if ctx.Done() != nil {
		probe := &ctxRuneReader{ctx: ctx, s: lfSource}
		first := matcher.FindReaderSubmatchIndex(probe)
		if err := ctx.Err(); err != nil {
			return nil, 0, false, err
		}
		if first == nil {
			return nil, 0, false, nil
		}
	}

	hardCap := max(maxMatches+2, maxRegexReplaceScanCap)
	limit := min(maxMatches+2, hardCap)
	if limit < 2 {
		limit = 2
	}

	var patches []TextPatch
	matches := 0
	truncated := false
	processed := 0
	minNextLF := 0
	lastOrigEnd := 0
	hasTrailingLF := len(lfSource) > 0 && lfSource[len(lfSource)-1] == '\n'

	for {
		if err := ctx.Err(); err != nil {
			return nil, 0, false, err
		}
		var locs [][]int
		if isRegex {
			locs = matcher.FindAllStringSubmatchIndex(lfSource, limit)
		} else {
			locs = matcher.FindAllStringIndex(lfSource, limit)
		}
		if err := ctx.Err(); err != nil {
			return nil, 0, false, err
		}
		if len(locs) == 0 {
			return nil, 0, false, nil
		}

		for i := processed; i < len(locs); i++ {
			if (i-processed)&255 == 0 {
				if err := ctx.Err(); err != nil {
					return nil, 0, false, err
				}
			}
			loc := locs[i]
			if len(loc) < 2 {
				continue
			}
			start, end := loc[0], loc[1]
			if start < 0 || end < start || end > len(lfSource) {
				continue
			}
			if start < minNextLF {
				continue
			}
			// Only multiline line anchors (^ / $) without explicit document-end (\z / (?-m)$)
			// treat a trailing newline as terminating the last line rather than starting an empty line.
			if skipTrailingEOF && hasTrailingLF && start == len(lfSource) && end == len(lfSource) {
				continue
			}
			if start == end {
				minNextLF = advanceUTF8RuneBoundary(lfSource, end)
			} else {
				minNextLF = end
			}

			origStart := mapLFOffsetToOrig(start, lfToOrig)
			origEnd := mapLFOffsetToOrig(end, lfToOrig)
			if origStart < lastOrigEnd || origEnd < origStart || origEnd > len(source) {
				continue
			}
			if (origStart < len(source) && !utf8.RuneStart(source[origStart])) || (origEnd < len(source) && !utf8.RuneStart(source[origEnd])) {
				continue
			}

			expanded := literalReplacement
			if isRegex {
				expanded = normalizeReplaceNewlines(string(matcher.ExpandString(nil, replacement, lfSource, loc)), newline)
			}
			if source[origStart:origEnd] == expanded {
				continue
			}
			if matches >= maxMatches {
				truncated = true
				break
			}
			patches = append(patches, TextPatch{
				Start: origStart,
				End:   origEnd,
				Text:  expanded,
			})
			lastOrigEnd = origEnd
			matches++
		}

		processed = len(locs)
		if truncated || len(locs) < limit {
			break
		}
		if limit >= hardCap {
			truncated = true
			break
		}
		limit = min(limit*2, hardCap)
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, false, err
	}
	return patches, matches, truncated, nil
}

func planLiteralCaseSensitivePatches(
	ctx context.Context,
	source string,
	lfSource string,
	lfToOrig []int,
	needle string,
	literalReplacement string,
	maxMatches int,
) ([]TextPatch, int, bool, error) {
	if needle == "" {
		return nil, 0, false, ctx.Err()
	}
	var patches []TextPatch
	matches := 0
	truncated := false
	pos := 0
	lastOrigEnd := 0
	steps := 0

	for pos <= len(lfSource)-len(needle) {
		if steps&255 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, 0, false, err
			}
		}
		steps++
		windowEnd := min(len(lfSource), pos+literalReplaceChunkBytes+len(needle)-1)
		idx := strings.Index(lfSource[pos:windowEnd], needle)
		if idx < 0 {
			if windowEnd >= len(lfSource) {
				break
			}
			pos += literalReplaceChunkBytes
			if err := ctx.Err(); err != nil {
				return nil, 0, false, err
			}
			continue
		}
		start := pos + idx
		end := start + len(needle)
		pos = end

		origStart := mapLFOffsetToOrig(start, lfToOrig)
		origEnd := mapLFOffsetToOrig(end, lfToOrig)
		if origStart < lastOrigEnd || origEnd < origStart || origEnd > len(source) {
			continue
		}
		if (origStart < len(source) && !utf8.RuneStart(source[origStart])) || (origEnd < len(source) && !utf8.RuneStart(source[origEnd])) {
			continue
		}
		if source[origStart:origEnd] == literalReplacement {
			continue
		}
		if matches >= maxMatches {
			truncated = true
			break
		}
		patches = append(patches, TextPatch{
			Start: origStart,
			End:   origEnd,
			Text:  literalReplacement,
		})
		lastOrigEnd = origEnd
		matches++
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, false, err
	}
	return patches, matches, truncated, nil
}

func normalizeSourceForReplace(source string) (lf string, lfToOrig []int, newline string) {
	if !strings.Contains(source, "\r\n") {
		return source, nil, "\n"
	}
	var out strings.Builder
	out.Grow(len(source))
	mapping := make([]int, 0, len(source)+1)
	for i := 0; i < len(source); {
		if source[i] == '\r' && i+1 < len(source) && source[i+1] == '\n' {
			out.WriteByte('\n')
			mapping = append(mapping, i)
			i += 2
			continue
		}
		out.WriteByte(source[i])
		mapping = append(mapping, i)
		i++
	}
	mapping = append(mapping, len(source))
	return out.String(), mapping, "\r\n"
}

func mapLFOffsetToOrig(offset int, lfToOrig []int) int {
	if lfToOrig == nil {
		return offset
	}
	return lfToOrig[offset]
}

func advanceUTF8RuneBoundary(text string, offset int) int {
	if offset >= len(text) {
		return len(text) + 1
	}
	_, width := utf8.DecodeRuneInString(text[offset:])
	if width <= 0 {
		width = 1
	}
	return offset + width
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

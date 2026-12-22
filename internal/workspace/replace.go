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
	MaxAllowedReplaceMatches = 65536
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
	profile := inspectRegexProfile(pattern, options.Regex)
	var afterStartMatcher *regexp.Regexp
	if profile.hasLeftContext {
		afterStartMatcher, err = regexp.Compile("^(?s:.)(?s:.*?)(" + pattern + ")")
		if err != nil {
			return plan, fmt.Errorf("invalid search expression: %w", err)
		}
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
	if maxMatches > MaxAllowedReplaceMatches {
		maxMatches = MaxAllowedReplaceMatches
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
		patches, matches, truncated, patchErr := planTextReplacePatches(ctx, original, matcher, afterStartMatcher, literalNeedle, options.Replacement, options.Regex, options.CaseSensitive, profile, remaining)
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

type regexScanProfile struct {
	skipTrailingEOF bool
	hasLeftContext  bool
}

func inspectRegexProfile(pattern string, isRegex bool) regexScanProfile {
	if !isRegex {
		return regexScanProfile{}
	}
	parsed, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return regexScanProfile{hasLeftContext: true}
	}
	var p regexScanProfile
	hasLineAnchor := false
	hasEndTextAnchor := false
	var walk func(*syntax.Regexp)
	walk = func(re *syntax.Regexp) {
		switch re.Op {
		case syntax.OpBeginLine:
			hasLineAnchor = true
			p.hasLeftContext = true
		case syntax.OpEndLine:
			hasLineAnchor = true
		case syntax.OpBeginText:
			p.hasLeftContext = true
		case syntax.OpEndText:
			hasEndTextAnchor = true
		case syntax.OpWordBoundary, syntax.OpNoWordBoundary:
			p.hasLeftContext = true
		}
		for _, sub := range re.Sub {
			walk(sub)
		}
	}
	walk(parsed)
	p.skipTrailingEOF = hasLineAnchor && !hasEndTextAnchor
	return p
}

type ctxRuneReader struct {
	ctx       context.Context
	hasPrefix bool
	prefix    byte
	s         string
	pos       int
	reads     int
}

func (r *ctxRuneReader) ReadRune() (rune, int, error) {
	if r.reads&1023 == 0 {
		if err := r.ctx.Err(); err != nil {
			return 0, 0, err
		}
	}
	r.reads++
	if r.hasPrefix {
		r.hasPrefix = false
		return rune(r.prefix), 1, nil
	}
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

func isASCIIWordByte(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || b == '_'
}

func leftContextPrefixByte(prev byte) byte {
	if prev == '\n' {
		return '\n'
	}
	if isASCIIWordByte(prev) {
		return 'a'
	}
	return ' '
}

func planTextReplacePatches(
	ctx context.Context,
	source string,
	matcher *regexp.Regexp,
	afterStartMatcher *regexp.Regexp,
	literalNeedle string,
	replacement string,
	isRegex bool,
	caseSensitive bool,
	profile regexScanProfile,
	maxMatches int,
) ([]TextPatch, int, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, false, err
	}
	if maxMatches > MaxAllowedReplaceMatches {
		maxMatches = MaxAllowedReplaceMatches
	}
	lfSource, lfToOrig, newline := normalizeSourceForReplace(source)
	literalReplacement := ""
	expandGroups := isRegex && strings.Contains(replacement, "$")
	if !expandGroups {
		literalReplacement = normalizeReplaceNewlines(replacement, newline)
		if !isRegex && caseSensitive {
			return planLiteralCaseSensitivePatches(ctx, source, lfSource, lfToOrig, literalNeedle, literalReplacement, maxMatches)
		}
	}

	return planStreamingRegexPatches(ctx, source, lfSource, lfToOrig, newline, matcher, afterStartMatcher, replacement, literalReplacement, expandGroups, profile.skipTrailingEOF, maxMatches)
}

func planStreamingRegexPatches(
	ctx context.Context,
	source string,
	lfSource string,
	lfToOrig []int32,
	newline string,
	matcher *regexp.Regexp,
	afterStartMatcher *regexp.Regexp,
	replacement string,
	literalReplacement string,
	expandGroups bool,
	skipTrailingEOF bool,
	maxMatches int,
) ([]TextPatch, int, bool, error) {
	var patches []TextPatch
	matches := 0
	truncated := false
	pos := 0
	prevNonEmptyEnd := -1
	lastOrigEnd, outputBytes := 0, 0
	hasTrailingLF := len(lfSource) > 0 && lfSource[len(lfSource)-1] == '\n'

	for pos <= len(lfSource) {
		if err := ctx.Err(); err != nil {
			return nil, 0, false, err
		}
		var loc []int
		if pos == 0 || afterStartMatcher == nil {
			reader := &ctxRuneReader{ctx: ctx, s: lfSource[pos:]}
			raw := matcher.FindReaderSubmatchIndex(reader)
			if err := ctx.Err(); err != nil {
				return nil, 0, false, err
			}
			if len(raw) >= 2 {
				for k := range raw {
					if raw[k] >= 0 {
						raw[k] += pos
					}
				}
				loc = raw
			}
		} else {
			// Feed a single synthetic prefix byte encoding the exact RE2 left-context class
			// ('\n', ASCII word char, or non-word char) so \A is false, ^ matches iff prev=='\n',
			// and \b/\B match lfSource[pos-1] with O(1) memory and full ctx cancellation.
			reader := &ctxRuneReader{
				ctx:       ctx,
				hasPrefix: true,
				prefix:    leftContextPrefixByte(lfSource[pos-1]),
				s:         lfSource[pos:],
			}
			raw := afterStartMatcher.FindReaderSubmatchIndex(reader)
			if err := ctx.Err(); err != nil {
				return nil, 0, false, err
			}
			if len(raw) >= 4 {
				sub := raw[2:]
				for k := range sub {
					if sub[k] >= 0 {
						sub[k] = sub[k] - 1 + pos
					}
				}
				loc = sub
			}
		}
		if len(loc) < 2 {
			break
		}
		start, end := loc[0], loc[1]
		if start < pos || end < start || end > len(lfSource) {
			break
		}
		// Match RE2 allMatches semantics: do not emit a zero-width match immediately
		// at the end offset of a preceding non-empty match.
		if start == end && start == prevNonEmptyEnd {
			pos = advanceUTF8RuneBoundary(lfSource, end)
			continue
		}
		if skipTrailingEOF && hasTrailingLF && start == len(lfSource) && end == len(lfSource) {
			break
		}
		if start == end {
			pos = advanceUTF8RuneBoundary(lfSource, end)
		} else {
			prevNonEmptyEnd = end
			pos = end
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
		if expandGroups {
			var err error
			expanded, err = expandReplaceTemplate(ctx, matcher, replacement, lfSource, loc, newline)
			if err != nil {
				return nil, 0, false, err
			}
		}
		if source[origStart:origEnd] == expanded {
			continue
		}
		if matches >= maxMatches {
			truncated = true
			break
		}
		outputBytes += origStart - lastOrigEnd + len(expanded)
		if outputBytes > MaxDocumentSize {
			return nil, 0, false, ErrDocumentTooLarge
		}
		patches = append(patches, TextPatch{
			Start: origStart,
			End:   origEnd,
			Text:  expanded,
		})
		lastOrigEnd = origEnd
		matches++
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
	lfToOrig []int32,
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
	lastOrigEnd, outputBytes := 0, 0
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
		outputBytes += origStart - lastOrigEnd + len(literalReplacement)
		if outputBytes > MaxDocumentSize {
			return nil, 0, false, ErrDocumentTooLarge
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

func normalizeSourceForReplace(source string) (lf string, lfToOrig []int32, newline string) {
	count := strings.Count(source, "\r\n")
	if count == 0 {
		return source, nil, "\n"
	}
	// Store only collapsed CRLF positions. The document byte ceiling fits
	// int32, even for a file where every character is a newline.
	var out strings.Builder
	out.Grow(len(source) - count)
	breaks := make([]int32, 0, count)
	for {
		i := strings.Index(source, "\r\n")
		if i < 0 {
			out.WriteString(source)
			break
		}
		out.WriteString(source[:i])
		breaks = append(breaks, int32(out.Len()))
		out.WriteByte('\n')
		source = source[i+2:]
	}
	return out.String(), breaks, "\r\n"
}

func mapLFOffsetToOrig(offset int, breaks []int32) int {
	previous, _ := slices.BinarySearch(breaks, int32(offset))
	return offset + previous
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

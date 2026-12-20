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
	maxRegexReplaceScanCap   = MaxAllowedReplaceMatches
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
		patches, matches, truncated, patchErr := planTextReplacePatches(ctx, original, matcher, literalNeedle, options.Replacement, options.Regex, options.CaseSensitive, profile, remaining)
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
	hasBeginText    bool
	hasEndText      bool
	canMatchNewline bool
}

func inspectRegexProfile(pattern string, isRegex bool) regexScanProfile {
	if !isRegex {
		return regexScanProfile{}
	}
	parsed, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return regexScanProfile{hasLeftContext: true, canMatchNewline: true}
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
			p.hasBeginText = true
			p.hasLeftContext = true
		case syntax.OpEndText:
			hasEndTextAnchor = true
			p.hasEndText = true
		case syntax.OpWordBoundary, syntax.OpNoWordBoundary:
			p.hasLeftContext = true
		case syntax.OpAnyChar:
			p.canMatchNewline = true
		case syntax.OpLiteral:
			for _, r := range re.Rune {
				if r == '\n' {
					p.canMatchNewline = true
					break
				}
			}
		case syntax.OpCharClass:
			for i := 0; i+1 < len(re.Rune); i += 2 {
				if re.Rune[i] <= '\n' && '\n' <= re.Rune[i+1] {
					p.canMatchNewline = true
					break
				}
			}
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
	if !isRegex {
		literalReplacement = normalizeReplaceNewlines(replacement, newline)
		if caseSensitive {
			return planLiteralCaseSensitivePatches(ctx, source, lfSource, lfToOrig, literalNeedle, literalReplacement, maxMatches)
		}
	}

	// Fast streaming path: patterns without left-context anchors (^, \A, \b, \B)
	// can be scanned match-by-match with ctxRuneReader in O(1) scan memory and
	// respond to ctx cancellation at every 1024 runes throughout the entire file.
	if !profile.hasLeftContext {
		return planStreamingRegexPatches(ctx, source, lfSource, lfToOrig, newline, matcher, replacement, literalReplacement, isRegex, profile.skipTrailingEOF, maxMatches)
	}

	// Line-scoped path: left-context anchors that cannot match '\n' and do not use
	// document-start (\A / (?-m)^) or document-end (\z / (?-m)$) can be scanned
	// line-by-line with prompt cancellation.
	if !profile.canMatchNewline && !profile.hasBeginText && !profile.hasEndText {
		return planLineScopedAnchorRegexPatches(ctx, source, lfSource, lfToOrig, newline, matcher, replacement, profile.skipTrailingEOF, maxMatches)
	}

	// Fallback path for rare combinations of left-context anchors + multiline matching
	// or document-start (\A): probe with ctxRuneReader first and cap all batches strictly
	// at the fixed constant maxRegexReplaceScanCap (never growing with caller MaxMatches).
	return planBoundedWholeTextRegexPatches(ctx, source, lfSource, lfToOrig, newline, matcher, replacement, literalReplacement, isRegex, profile.skipTrailingEOF, maxMatches)
}

func planStreamingRegexPatches(
	ctx context.Context,
	source string,
	lfSource string,
	lfToOrig []int,
	newline string,
	matcher *regexp.Regexp,
	replacement string,
	literalReplacement string,
	isRegex bool,
	skipTrailingEOF bool,
	maxMatches int,
) ([]TextPatch, int, bool, error) {
	var patches []TextPatch
	matches := 0
	truncated := false
	pos := 0
	prevNonEmptyEnd := -1
	lastOrigEnd := 0
	hasTrailingLF := len(lfSource) > 0 && lfSource[len(lfSource)-1] == '\n'

	for pos <= len(lfSource) {
		if err := ctx.Err(); err != nil {
			return nil, 0, false, err
		}
		reader := &ctxRuneReader{ctx: ctx, s: lfSource[pos:]}
		loc := matcher.FindReaderSubmatchIndex(reader)
		if err := ctx.Err(); err != nil {
			return nil, 0, false, err
		}
		if len(loc) < 2 {
			break
		}
		for k := range loc {
			if loc[k] >= 0 {
				loc[k] += pos
			}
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
	if err := ctx.Err(); err != nil {
		return nil, 0, false, err
	}
	return patches, matches, truncated, nil
}

func planLineScopedAnchorRegexPatches(
	ctx context.Context,
	source string,
	lfSource string,
	lfToOrig []int,
	newline string,
	matcher *regexp.Regexp,
	replacement string,
	skipTrailingEOF bool,
	maxMatches int,
) ([]TextPatch, int, bool, error) {
	var patches []TextPatch
	matches := 0
	truncated := false
	lastOrigEnd := 0

	lineStart := 0
	for {
		if err := ctx.Err(); err != nil {
			return nil, 0, false, err
		}
		relNL := strings.IndexByte(lfSource[lineStart:], '\n')
		hasNL := relNL >= 0
		lineEnd := len(lfSource)
		if hasNL {
			lineEnd = lineStart + relNL
		}
		line := lfSource[lineStart:lineEnd]

		if ctx.Done() != nil && len(line) > 4096 {
			probe := &ctxRuneReader{ctx: ctx, s: line}
			first := matcher.FindReaderSubmatchIndex(probe)
			if err := ctx.Err(); err != nil {
				return nil, 0, false, err
			}
			if first == nil {
				if !hasNL {
					break
				}
				lineStart = lineEnd + 1
				if skipTrailingEOF && lineStart == len(lfSource) {
					break
				}
				continue
			}
		}

		remaining := max(0, maxMatches-matches)
		hardCap := maxRegexReplaceScanCap + 2
		limit := min(remaining+2, hardCap)
		if limit < 2 {
			limit = 2
		}
		processed := 0
		minNext := 0
		for {
			if err := ctx.Err(); err != nil {
				return nil, 0, false, err
			}
			locs := matcher.FindAllStringSubmatchIndex(line, limit)
			if err := ctx.Err(); err != nil {
				return nil, 0, false, err
			}
			if len(locs) == 0 {
				break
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
				if start < minNext || end < start || end > len(line) {
					continue
				}
				if start == end {
					minNext = advanceUTF8RuneBoundary(line, end)
				} else {
					minNext = end
				}
				origStart := mapLFOffsetToOrig(lineStart+start, lfToOrig)
				origEnd := mapLFOffsetToOrig(lineStart+end, lfToOrig)
				if origStart < lastOrigEnd || origEnd < origStart || origEnd > len(source) {
					continue
				}
				if (origStart < len(source) && !utf8.RuneStart(source[origStart])) || (origEnd < len(source) && !utf8.RuneStart(source[origEnd])) {
					continue
				}
				expanded := normalizeReplaceNewlines(string(matcher.ExpandString(nil, replacement, line, loc)), newline)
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
		if truncated || !hasNL {
			break
		}
		lineStart = lineEnd + 1
		if skipTrailingEOF && lineStart == len(lfSource) {
			break
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, false, err
	}
	return patches, matches, truncated, nil
}

func planBoundedWholeTextRegexPatches(
	ctx context.Context,
	source string,
	lfSource string,
	lfToOrig []int,
	newline string,
	matcher *regexp.Regexp,
	replacement string,
	literalReplacement string,
	isRegex bool,
	skipTrailingEOF bool,
	maxMatches int,
) ([]TextPatch, int, bool, error) {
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

	hardCap := maxRegexReplaceScanCap + 2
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

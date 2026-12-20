package workspace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"markstack/internal/richedit"
)

type OpenBufferSnapshot struct {
	Text        string
	Fingerprint [sha256.Size]byte
}

type SearchOptions struct {
	Query         string
	CaseSensitive bool
	Regex         bool
	MarkdownOnly  bool
	MaxResults    int
	OpenBuffers   map[string]OpenBufferSnapshot
}

type SearchHit struct {
	Path         string
	Relative     string
	FileName     bool
	Line         int
	Column       int
	Preview      string
	PreviewStart int
	PreviewEnd   int
	ByteOffset   int
	MatchBytes   int
	Rich         bool
	RichBlock    int
	RichStart    int
	RichEnd      int
	FromBuffer   bool
	Fingerprint  [sha256.Size]byte
}

type SearchSummary struct {
	Emitted   int
	Truncated bool
}

var (
	errStopSearch = errors.New("stop workspace search")
	searchSHA256  = sha256.Sum256
)

func Search(ctx context.Context, root string, options SearchOptions, emit func(SearchHit) bool) (SearchSummary, error) {
	return searchWorkspace(ctx, root, options, emit, false)
}

func searchWorkspace(ctx context.Context, root string, options SearchOptions, emit func(SearchHit) bool, forceRegex bool) (SearchSummary, error) {
	var summary SearchSummary
	if err := ctx.Err(); err != nil {
		return summary, err
	}
	if strings.TrimSpace(options.Query) == "" || emit == nil {
		return summary, errors.New("search query and result handler are required")
	}
	var structured StructuredQuery
	effectiveQuery := options.Query
	if !options.Regex {
		structured = ParseStructuredQuery(options.Query)
		if structured.HasFilters() {
			effectiveQuery = structured.FreeText
		}
	}
	hasQuery := effectiveQuery != "" || options.Regex
	isLiteral := !forceRegex && !options.Regex && effectiveQuery != "" && utf8.ValidString(effectiveQuery)
	literalCaseSensitive := isLiteral && options.CaseSensitive
	literalASCIIFold := isLiteral && !options.CaseSensitive && isAllASCIIString(effectiveQuery)
	literalHasNewline := isLiteral && strings.IndexByte(effectiveQuery, '\n') >= 0

	var (
		needleBytes      []byte
		needleLowerStr   string
		needleLowerBytes []byte
	)
	if literalCaseSensitive {
		needleBytes = []byte(effectiveQuery)
	} else if literalASCIIFold {
		needleLowerStr = asciiLowerString(effectiveQuery)
		needleLowerBytes = []byte(needleLowerStr)
	}

	var matcher *regexp.Regexp
	var pattern string
	var err error
	if hasQuery {
		pattern = effectiveQuery
		if !options.Regex {
			pattern = regexp.QuoteMeta(effectiveQuery)
		}
		if !options.CaseSensitive {
			pattern = "(?i)" + pattern
		}
		if !literalCaseSensitive && !literalASCIIFold {
			matcher, err = regexp.Compile(pattern)
			if err != nil {
				return summary, fmt.Errorf("invalid search expression: %w", err)
			}
		}
	}
	ensureMatcher := func() *regexp.Regexp {
		if matcher == nil && hasQuery {
			matcher = regexp.MustCompile(pattern)
		}
		return matcher
	}
	windowOverlap, widthChecked := -1, false
	root, err = filepath.Abs(root)
	if err != nil {
		return summary, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return summary, err
	}
	info, err := os.Stat(root)
	if err != nil {
		return summary, err
	}
	if !info.IsDir() {
		return summary, fmt.Errorf("not a directory: %s", root)
	}
	rootHandle, err := os.OpenRoot(root)
	if err != nil {
		return summary, err
	}
	defer rootHandle.Close()
	limit := options.MaxResults
	if limit <= 0 {
		limit = 500
	}
	openBuffers := normalizeOpenBuffers(options.OpenBuffers)
	offer := func(hit SearchHit) error {
		if summary.Emitted >= limit {
			summary.Truncated = true
			return errStopSearch
		}
		if !emit(hit) {
			return errStopSearch
		}
		summary.Emitted++
		return nil
	}
	err = fs.WalkDir(rootHandle.FS(), ".", func(relative string, entry fs.DirEntry, walkErr error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if walkErr != nil {
			if replaced, err := rootHandle.Lstat(relative); err == nil && replaced.Mode()&os.ModeSymlink != 0 {
				return nil
			}
			return walkErr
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
		if strings.HasPrefix(name, ".") || entry.Type()&os.ModeSymlink != 0 || !entry.Type().IsRegular() || options.MarkdownOnly && !IsMarkdown(path) {
			return nil
		}
		info, err := rootHandle.Lstat(relative)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		var (
			raw          []byte
			content      []byte
			contentASCII bool
			fromBuffer   bool
			presetFinger [sha256.Size]byte
			hasPreset    bool
		)
		if buf, ok := openBuffers[path]; ok {
			if len(buf.Text) > MaxDocumentSize {
				return nil
			}
			fromBuffer = true
			content = []byte(buf.Text)
			if literalASCIIFold {
				contentASCII = isAllASCIIBytes(content)
			}
			if buf.Fingerprint != ([sha256.Size]byte{}) {
				presetFinger = buf.Fingerprint
				hasPreset = true
			}
		} else {
			if info.Size() > MaxDocumentSize {
				return nil
			}
			raw, err = rootHandle.ReadFile(relative)
			if err != nil {
				return err
			}
			if len(raw) > MaxDocumentSize {
				return nil
			}
			if isAllASCIIBytes(raw) {
				if bytes.IndexByte(raw, 0) >= 0 {
					return nil
				}
				content = raw
				contentASCII = true
			} else if !bytes.HasPrefix(raw, []byte{0xff, 0xfe}) && !bytes.HasPrefix(raw, []byte{0xfe, 0xff}) && utf8.Valid(raw) {
				if bytes.IndexByte(raw, 0) >= 0 {
					return nil
				}
				content = bytes.TrimPrefix(raw, utf8BOM)
			} else {
				decoded, decodeErr := DecodeText(raw)
				if decodeErr != nil {
					return nil
				}
				content = []byte(decoded.Text)
			}
		}
		if structured.HasFilters() && !MatchesMetadataFilters(relative, name, content, structured) {
			return nil
		}
		relative = filepath.FromSlash(relative)
		var fingerprint [sha256.Size]byte
		hasFingerprint := false
		fileFingerprint := func() [sha256.Size]byte {
			if !hasFingerprint {
				switch {
				case hasPreset:
					fingerprint = presetFinger
				case fromBuffer:
					fingerprint = searchSHA256(content)
				default:
					fingerprint = searchSHA256(raw)
				}
				hasFingerprint = true
			}
			return fingerprint
		}
		rich := KindOf(path) == RichHTMLKind
		if !hasQuery {
			return offer(SearchHit{
				Path:        path,
				Relative:    relative,
				FileName:    true,
				Line:        1,
				Column:      1,
				Preview:     firstNonEmptyPreview(content),
				FromBuffer:  fromBuffer,
				Fingerprint: fileFingerprint(),
				Rich:        rich,
			})
		}
		nameMatchStart := -1
		if literalCaseSensitive {
			nameMatchStart = strings.Index(name, effectiveQuery)
		} else if literalASCIIFold && isAllASCIIString(name) {
			nameMatchStart = indexASCIIFoldString(name, needleLowerStr)
		} else if found := ensureMatcher().FindStringIndex(name); found != nil {
			nameMatchStart = found[0]
		}
		if nameMatchStart >= 0 {
			if err := offer(SearchHit{Path: path, Relative: relative, FileName: true, Column: utf8.RuneCountInString(name[:nameMatchStart]) + 1, FromBuffer: fromBuffer, Fingerprint: fileFingerprint(), Rich: rich}); err != nil {
				return err
			}
		}
		if rich {
			document, err := richedit.ParseContext(ctx, content)
			if err != nil {
				return err
			}
			for blockIndex, block := range document.Blocks {
				if err := ctx.Err(); err != nil {
					return err
				}
				blockASCII := literalASCIIFold && isAllASCIIString(block.Visible)
				for cursor := 0; cursor <= len(block.Visible); {
					sub := block.Visible[cursor:]
					start, end := -1, -1
					if literalCaseSensitive {
						if idx := strings.Index(sub, effectiveQuery); idx >= 0 {
							start, end = cursor+idx, cursor+idx+len(effectiveQuery)
						}
					} else if blockASCII {
						if idx := indexASCIIFoldString(sub, needleLowerStr); idx >= 0 {
							start, end = cursor+idx, cursor+idx+len(needleLowerStr)
						}
					} else {
						if found := ensureMatcher().FindStringIndex(sub); found != nil {
							start, end = cursor+found[0], cursor+found[1]
						}
					}
					if start < 0 {
						break
					}
					preview, previewStart, previewEnd := searchPreviewWithRange([]byte(block.Visible), start, end)
					hit := SearchHit{
						Path: path, Relative: relative, Rich: true, RichBlock: blockIndex, RichStart: start, RichEnd: end,
						Line: bytes.Count(content[:block.Start], []byte{'\n'}) + 1, Column: utf8.RuneCountInString(block.Visible[:start]) + 1,
						Preview: preview, PreviewStart: previewStart, PreviewEnd: previewEnd,
						ByteOffset: block.Start, FromBuffer: fromBuffer, Fingerprint: fileFingerprint(),
					}
					if err := offer(hit); err != nil {
						return err
					}
					if end > start {
						cursor = end
					} else if end < len(block.Visible) {
						_, size := utf8.DecodeRuneInString(block.Visible[end:])
						cursor = end + size
					} else {
						break
					}
				}
			}
			return nil
		}
		if literalHasNewline {
			return nil
		}
		// Whole-file fast rejection: any trimmed line is a contiguous subslice of content,
		// so if the literal does not appear anywhere in content it cannot match any line.
		if len(content) <= searchRegexWindow || ctx.Done() == nil {
			if literalCaseSensitive {
				if bytes.Index(content, needleBytes) < 0 {
					return nil
				}
			} else if literalASCIIFold && contentASCII {
				if indexASCIIFoldBytes(content, needleLowerBytes) < 0 {
					return nil
				}
			}
		}
		offset, lineNumber := 0, 0
		for rawLine := range bytes.SplitSeq(content, []byte{'\n'}) {
			if err := ctx.Err(); err != nil {
				return err
			}
			lineNumber++
			line := bytes.TrimSuffix(rawLine, []byte{'\r'})
			foundStart, foundEnd := -1, -1
			longCancelableLine := len(line) > searchRegexWindow && ctx.Done() != nil
			if literalCaseSensitive {
				if longCancelableLine {
					idx, matchErr := findCancelableBytesIndex(ctx, line, needleBytes)
					if matchErr != nil {
						return matchErr
					}
					if idx >= 0 {
						foundStart, foundEnd = idx, idx+len(needleBytes)
					}
				} else if idx := bytes.Index(line, needleBytes); idx >= 0 {
					foundStart, foundEnd = idx, idx+len(needleBytes)
				}
			} else if literalASCIIFold && (contentASCII || isAllASCIIBytes(line)) {
				if longCancelableLine {
					idx, matchErr := findCancelableASCIIFold(ctx, line, needleLowerBytes)
					if matchErr != nil {
						return matchErr
					}
					if idx >= 0 {
						foundStart, foundEnd = idx, idx+len(needleLowerBytes)
					}
				} else if idx := indexASCIIFoldBytes(line, needleLowerBytes); idx >= 0 {
					foundStart, foundEnd = idx, idx+len(needleLowerBytes)
				}
			} else {
				re := ensureMatcher()
				var found []int
				if longCancelableLine {
					if !widthChecked {
						windowOverlap = boundedSearchRegexWidth(pattern)
						widthChecked = true
					}
					if windowOverlap >= 0 {
						var matchErr error
						found, matchErr = findBoundedSearchLine(ctx, re, line, windowOverlap)
						if matchErr != nil {
							return matchErr
						}
					} else {
						found = re.FindIndex(line)
						if err := ctx.Err(); err != nil {
							return err
						}
					}
				} else {
					found = re.FindIndex(line)
				}
				if found != nil {
					foundStart, foundEnd = found[0], found[1]
				}
			}
			if foundStart >= 0 {
				preview, previewStart, previewEnd := searchPreviewWithRange(line, foundStart, foundEnd)
				hit := SearchHit{
					Path: path, Relative: relative, Line: lineNumber,
					Column:  utf8.RuneCount(line[:foundStart]) + 1,
					Preview: preview, PreviewStart: previewStart, PreviewEnd: previewEnd,
					ByteOffset: offset + foundStart, MatchBytes: foundEnd - foundStart,
					FromBuffer: fromBuffer, Fingerprint: fileFingerprint(),
				}
				if longCancelableLine {
					if err := ctx.Err(); err != nil {
						return err
					}
				}
				if err := offer(hit); err != nil {
					return err
				}
			}
			offset += len(rawLine) + 1
		}
		return nil
	})
	if errors.Is(err, errStopSearch) {
		return summary, nil
	}
	return summary, err
}

func isAllASCIIBytes(b []byte) bool {
	i := 0
	for ; i+8 <= len(b); i += 8 {
		if binary.LittleEndian.Uint64(b[i:])&0x8080808080808080 != 0 {
			return false
		}
	}
	for ; i < len(b); i++ {
		if b[i] >= 0x80 {
			return false
		}
	}
	return true
}

func isAllASCIIString(s string) bool {
	i := 0
	for ; i+8 <= len(s); i += 8 {
		word := uint64(s[i]) | uint64(s[i+1])<<8 | uint64(s[i+2])<<16 | uint64(s[i+3])<<24 |
			uint64(s[i+4])<<32 | uint64(s[i+5])<<40 | uint64(s[i+6])<<48 | uint64(s[i+7])<<56
		if word&0x8080808080808080 != 0 {
			return false
		}
	}
	for ; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func asciiLowerString(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			if b.Len() == 0 {
				b.Grow(len(s))
				b.WriteString(s[:i])
			}
			b.WriteByte(c + ('a' - 'A'))
		} else if b.Len() > 0 {
			b.WriteByte(c)
		}
	}
	if b.Len() == 0 {
		return s
	}
	return b.String()
}

func asciiMatchFoldTailBytes(haystack, needleLower []byte) bool {
	for j := 1; j < len(needleLower); j++ {
		b := haystack[j]
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		if b != needleLower[j] {
			return false
		}
	}
	return true
}

func asciiMatchFoldTailString(haystack, needleLower string) bool {
	for j := 1; j < len(needleLower); j++ {
		b := haystack[j]
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		if b != needleLower[j] {
			return false
		}
	}
	return true
}

func indexASCIIFoldBytes(haystack, needleLower []byte) int {
	n := len(needleLower)
	if n == 0 {
		return 0
	}
	if n > len(haystack) {
		return -1
	}
	c0 := needleLower[0]
	limit := len(haystack) - n
	if c0 < 'a' || c0 > 'z' {
		for i := 0; i <= limit; {
			off := bytes.IndexByte(haystack[i:limit+1], c0)
			if off < 0 {
				return -1
			}
			pos := i + off
			if n == 1 || asciiMatchFoldTailBytes(haystack[pos:], needleLower) {
				return pos
			}
			i = pos + 1
		}
		return -1
	}
	const (
		loBits  = uint64(0x0101010101010101)
		hiBits  = uint64(0x8080808080808080)
		caseBit = uint64(0x2020202020202020)
	)
	target := uint64(c0) * loBits
	i := 0
	for i+8 <= limit+1 {
		word := binary.LittleEndian.Uint64(haystack[i:])
		x := (word | caseBit) ^ target
		if (x-loBits)&^x&hiBits != 0 {
			for k := 0; k < 8; k++ {
				if (haystack[i+k]|0x20) == c0 && (n == 1 || asciiMatchFoldTailBytes(haystack[i+k:], needleLower)) {
					return i + k
				}
			}
		}
		i += 8
	}
	for ; i <= limit; i++ {
		if (haystack[i]|0x20) == c0 && (n == 1 || asciiMatchFoldTailBytes(haystack[i:], needleLower)) {
			return i
		}
	}
	return -1
}

func indexASCIIFoldString(haystack, needleLower string) int {
	n := len(needleLower)
	if n == 0 {
		return 0
	}
	if n > len(haystack) {
		return -1
	}
	c0 := needleLower[0]
	limit := len(haystack) - n
	if c0 < 'a' || c0 > 'z' {
		for i := 0; i <= limit; {
			off := strings.IndexByte(haystack[i:limit+1], c0)
			if off < 0 {
				return -1
			}
			pos := i + off
			if n == 1 || asciiMatchFoldTailString(haystack[pos:], needleLower) {
				return pos
			}
			i = pos + 1
		}
		return -1
	}
	const (
		loBits  = uint64(0x0101010101010101)
		hiBits  = uint64(0x8080808080808080)
		caseBit = uint64(0x2020202020202020)
	)
	target := uint64(c0) * loBits
	i := 0
	for i+8 <= limit+1 {
		word := uint64(haystack[i]) | uint64(haystack[i+1])<<8 | uint64(haystack[i+2])<<16 | uint64(haystack[i+3])<<24 |
			uint64(haystack[i+4])<<32 | uint64(haystack[i+5])<<40 | uint64(haystack[i+6])<<48 | uint64(haystack[i+7])<<56
		x := (word | caseBit) ^ target
		if (x-loBits)&^x&hiBits != 0 {
			for k := 0; k < 8; k++ {
				if (haystack[i+k]|0x20) == c0 && (n == 1 || asciiMatchFoldTailString(haystack[i+k:], needleLower)) {
					return i + k
				}
			}
		}
		i += 8
	}
	for ; i <= limit; i++ {
		if (haystack[i]|0x20) == c0 && (n == 1 || asciiMatchFoldTailString(haystack[i:], needleLower)) {
			return i
		}
	}
	return -1
}

func findCancelableBytesIndex(ctx context.Context, line, needle []byte) (int, error) {
	n := len(needle)
	if n == 0 {
		return 0, ctx.Err()
	}
	chunkLen := max(searchRegexWindow, n*2)
	for start := 0; start+n <= len(line); {
		if err := ctx.Err(); err != nil {
			return -1, err
		}
		end := min(len(line), start+chunkLen)
		if idx := bytes.Index(line[start:end], needle); idx >= 0 {
			return start + idx, nil
		}
		if end == len(line) {
			break
		}
		start = end - (n - 1)
	}
	return -1, ctx.Err()
}

func findCancelableASCIIFold(ctx context.Context, line, needleLower []byte) (int, error) {
	n := len(needleLower)
	if n == 0 {
		return 0, ctx.Err()
	}
	chunkLen := max(searchRegexWindow, n*2)
	for start := 0; start+n <= len(line); {
		if err := ctx.Err(); err != nil {
			return -1, err
		}
		end := min(len(line), start+chunkLen)
		if idx := indexASCIIFoldBytes(line[start:end], needleLower); idx >= 0 {
			return start + idx, nil
		}
		if end == len(line) {
			break
		}
		start = end - (n - 1)
	}
	return -1, ctx.Err()
}

func excludedSearchDir(name string) bool {
	return ShouldSkipDir(name)
}

func normalizeOpenBuffers(buffers map[string]OpenBufferSnapshot) map[string]OpenBufferSnapshot {
	if len(buffers) == 0 {
		return nil
	}
	normalized := make(map[string]OpenBufferSnapshot, len(buffers)*2)
	for path, snapshot := range buffers {
		if path == "" {
			continue
		}
		cleaned := filepath.Clean(path)
		normalized[cleaned] = snapshot
		if abs, err := filepath.Abs(cleaned); err == nil {
			normalized[abs] = snapshot
			if resolved, err := filepath.EvalSymlinks(abs); err == nil {
				normalized[resolved] = snapshot
			}
		}
	}
	return normalized
}

func searchPreview(line []byte, match int) string {
	preview, _, _ := searchPreviewWithRange(line, match, match)
	return preview
}

func clampUTF8Boundary(line []byte, offset int, roundUp bool) int {
	if offset <= 0 {
		return 0
	}
	if offset >= len(line) {
		return len(line)
	}
	if roundUp {
		for offset < len(line) && !utf8.RuneStart(line[offset]) {
			offset++
		}
		return offset
	}
	for offset > 0 && !utf8.RuneStart(line[offset]) {
		offset--
	}
	return offset
}

func searchPreviewWithRange(line []byte, matchStart, matchEnd int) (string, int, int) {
	matchStart = clampUTF8Boundary(line, matchStart, false)
	matchEnd = clampUTF8Boundary(line, max(matchStart, matchEnd), true)
	const maxPreviewRunes = 160
	totalRunes := utf8.RuneCount(line)
	if totalRunes <= maxPreviewRunes {
		return string(line), matchStart, matchEnd
	}
	runeOffsets := make([]int, totalRunes+1)
	matchStartRune, matchEndRune := 0, 0
	runeIndex := 0
	for bytePos := 0; bytePos < len(line); {
		runeOffsets[runeIndex] = bytePos
		if bytePos == matchStart {
			matchStartRune = runeIndex
		}
		if bytePos == matchEnd {
			matchEndRune = runeIndex
		}
		_, size := utf8.DecodeRune(line[bytePos:])
		if size <= 0 {
			size = 1
		}
		bytePos += size
		runeIndex++
	}
	runeOffsets[totalRunes] = len(line)
	if matchStart >= len(line) {
		matchStartRune = totalRunes
	}
	if matchEnd >= len(line) {
		matchEndRune = totalRunes
	}
	if matchEndRune < matchStartRune {
		matchEndRune = matchStartRune
	}
	matchLenRunes := matchEndRune - matchStartRune
	lead := 40
	if matchLenRunes > maxPreviewRunes-lead {
		if matchLenRunes < maxPreviewRunes {
			lead = (maxPreviewRunes - matchLenRunes) / 2
		} else {
			lead = 0
		}
	}
	start := max(0, matchStartRune-lead)
	end := min(totalRunes, start+maxPreviewRunes)
	if end-start < maxPreviewRunes && start > 0 {
		start = max(0, end-maxPreviewRunes)
	}
	segStart := runeOffsets[start]
	segEnd := runeOffsets[end]
	var b strings.Builder
	prefixBytes := 0
	if start > 0 {
		b.WriteString("…")
		prefixBytes = len("…")
	}
	b.Write(line[segStart:segEnd])
	if end < totalRunes {
		b.WriteString("…")
	}
	clampedStart := min(max(matchStart, segStart), segEnd)
	clampedEnd := min(max(matchEnd, clampedStart), segEnd)
	return b.String(), prefixBytes + (clampedStart - segStart), prefixBytes + (clampedEnd - segStart)
}

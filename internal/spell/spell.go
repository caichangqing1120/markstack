// Package spell provides cross-platform Latin spell checking that skips CJK
// characters, code blocks, inline code, math formulas, URLs, wikilinks, HTML
// tags/entities, and YAML front matter keys.
package spell

import (
	"bufio"
	"context"
	"hash/fnv"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Misspelling locates a single misspelled word by UTF-8 byte offsets in the input text.
type Misspelling struct {
	Start int
	End   int
	Word  string
}

// Token locates a candidate Latin word extracted from Markdown text.
type Token struct {
	Start int
	End   int
	Word  string
}

// Checker defines the platform-agnostic spell-checking contract.
type Checker interface {
	Available() bool
	Backend() string
	Check(ctx context.Context, text string, lang string) []Misspelling
	Suggest(word, lang string) []string
	Learn(word string) error
	Ignore(word string)
}

// NewRawSystemChecker constructs the best available platform spell checker
// without wrapping it in the legacy CachedChecker. Callers such as
// internal/spellservice provide their own bounded, collision-safe cache layer.
func NewRawSystemChecker(dictPath string) Checker {
	dict := newUserDictionary(dictPath)
	return newPlatformChecker(dict)
}

// NewSystemChecker constructs the best available platform spell checker, optionally
// persisting learned words inside dictPath (0600 permissions).
func NewSystemChecker(dictPath string) Checker {
	return NewCachedChecker(NewRawSystemChecker(dictPath), 256)
}

// ExtractLatinTokens yields candidate Latin words from Markdown prose while skipping
// YAML front matter keys, fenced/inline code, math ($...$, $$...$$), URLs, Markdown
// link targets, [[wikilinks]], HTML tags/entities, footnote references, CJK text,
// acronyms, and identifiers containing digits or underscores.
func ExtractLatinTokens(text string) []Token {
	if text == "" {
		return nil
	}
	n := len(text)
	i := 0
	var out []Token

	// Skip UTF-8 BOM if present.
	if strings.HasPrefix(text, "\xef\xbb\xbf") {
		i = 3
	}

	// Skip YAML front matter keys (check nothing in front matter headers to avoid noisy metadata flags).
	if i == 0 || i == 3 {
		rest := text[i:]
		if strings.HasPrefix(rest, "---\n") || strings.HasPrefix(rest, "---\r\n") {
			if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
				pos := nl + 1
				for pos < len(rest) {
					nextNL := strings.IndexByte(rest[pos:], '\n')
					var line string
					var advance int
					if nextNL < 0 {
						line = rest[pos:]
						advance = len(rest)
					} else {
						line = rest[pos : pos+nextNL]
						advance = pos + nextNL + 1
					}
					trimmed := strings.TrimRight(line, "\r")
					if trimmed == "---" || trimmed == "..." {
						i += advance
						break
					}
					pos = advance
				}
			}
		}
	}

	inFence := false
	var fenceChar byte
	fenceLen := 0
	inDisplayMath := false
	lineStart := true

	for i < n {
		b := text[i]
		if b == '\n' {
			i++
			lineStart = true
			continue
		}
		if b == '\r' {
			i++
			continue
		}
		if lineStart {
			ws := i
			for ws < n && (text[ws] == ' ' || text[ws] == '\t') {
				ws++
			}
			// Fenced code blocks (``` or ~~~)
			if ws < n && (text[ws] == '`' || text[ws] == '~') {
				ch := text[ws]
				run := 0
				for ws+run < n && text[ws+run] == ch {
					run++
				}
				if run >= 3 {
					if !inFence {
						inFence = true
						fenceChar = ch
						fenceLen = run
					} else if ch == fenceChar && run >= fenceLen {
						inFence = false
					}
					for i < n && text[i] != '\n' {
						i++
					}
					continue
				}
			}
			// Display math delimiter $$ on its own line
			if !inFence && ws+1 < n && text[ws] == '$' && text[ws+1] == '$' {
				after := strings.TrimSpace(lineRest(text, ws+2))
				if after == "" {
					inDisplayMath = !inDisplayMath
					for i < n && text[i] != '\n' {
						i++
					}
					continue
				}
			}
			lineStart = false
		}
		if inFence || inDisplayMath {
			for i < n && text[i] != '\n' {
				i++
			}
			continue
		}

		// Inline code `...`
		if b == '`' {
			ticks := 0
			for i+ticks < n && text[i+ticks] == '`' {
				ticks++
			}
			i += ticks
			for i < n {
				if text[i] == '`' {
					closeTicks := 0
					for i+closeTicks < n && text[i+closeTicks] == '`' {
						closeTicks++
					}
					i += closeTicks
					if closeTicks == ticks {
						break
					}
					continue
				}
				if text[i] == '\n' {
					break
				}
				i++
			}
			continue
		}

		// Inline math $$...$$ or $...$
		if b == '$' {
			if i+1 < n && text[i+1] == '$' {
				i += 2
				if end := strings.Index(text[i:], "$$"); end >= 0 {
					i += end + 2
				} else {
					for i < n && text[i] != '\n' {
						i++
					}
				}
				continue
			}
			if i+1 < n && text[i+1] != ' ' && text[i+1] != '\t' && text[i+1] != '\n' {
				end := i + 1
				found := false
				for end < n && text[end] != '\n' {
					if text[end] == '\\' && end+1 < n {
						end += 2
						continue
					}
					if text[end] == '$' {
						found = true
						end++
						break
					}
					end++
				}
				if found {
					i = end
					continue
				}
			}
			i++
			continue
		}

		// [[wikilinks]]
		if b == '[' && i+1 < n && text[i+1] == '[' {
			if end := strings.Index(text[i+2:], "]]"); end >= 0 {
				if !strings.ContainsRune(text[i+2:i+2+end], '\n') {
					i += 2 + end + 2
					continue
				}
			}
		}

		// Footnote ref [^id]
		if b == '[' && i+1 < n && text[i+1] == '^' {
			if end := strings.IndexByte(text[i+2:], ']'); end >= 0 && !strings.ContainsRune(text[i+2:i+2+end], '\n') {
				i += 2 + end + 1
				continue
			}
		}

		// Markdown link destination ](url)
		if b == ']' && i+1 < n && text[i+1] == '(' {
			depth := 1
			j := i + 2
			for j < n && depth > 0 && text[j] != '\n' {
				if text[j] == '\\' && j+1 < n {
					j += 2
					continue
				}
				if text[j] == '(' {
					depth++
				} else if text[j] == ')' {
					depth--
				}
				j++
			}
			if depth == 0 {
				i = j
				continue
			}
		}

		// HTML tag <tag ...>
		if b == '<' && i+1 < n && (isASCIILetter(text[i+1]) || text[i+1] == '/' || text[i+1] == '!') {
			if end := strings.IndexByte(text[i+1:], '>'); end >= 0 && !strings.ContainsRune(text[i+1:i+1+end], '\n') {
				i += 1 + end + 1
				continue
			}
		}

		// HTML entity &nbsp; / &#123;
		if b == '&' {
			j := i + 1
			for j < n && j-i <= 12 && (isASCIILetter(text[j]) || (text[j] >= '0' && text[j] <= '9') || text[j] == '#') {
				j++
			}
			if j > i+1 && j < n && text[j] == ';' {
				i = j + 1
				continue
			}
		}

		// URLs & emails
		if hasURLPrefix(text[i:]) {
			for i < n && !isURLStop(text[i]) {
				i++
			}
			continue
		}

		// Candidate Latin word
		if isASCIILetter(b) {
			start := i
			hasDigitOrUnder := false
			hasInternalUpper := false
			for i < n {
				c := text[i]
				if isASCIILetter(c) {
					if i > start && c >= 'A' && c <= 'Z' && text[i-1] >= 'a' && text[i-1] <= 'z' {
						hasInternalUpper = true
					}
					i++
					continue
				}
				if (c >= '0' && c <= '9') || c == '_' {
					hasDigitOrUnder = true
					i++
					continue
				}
				if c == '\'' && i+1 < n && isASCIILetter(text[i+1]) {
					i++
					continue
				}
				// Handle UTF-8 right single quotation mark ’ inside contractions.
				if strings.HasPrefix(text[i:], "’") && i+len("’") < n && isASCIILetter(text[i+len("’")]) {
					i += len("’")
					continue
				}
				break
			}
			// Skip email addresses like user@example.com
			if i < n && text[i] == '@' {
				for i < n && !isURLStop(text[i]) {
					i++
				}
				continue
			}
			// Skip if immediately preceded by digit or underscore or backslash (LaTeX command).
			if start > 0 && (text[start-1] == '_' || (text[start-1] >= '0' && text[start-1] <= '9') || text[start-1] == '\\') {
				continue
			}
			word := text[start:i]
			if !hasDigitOrUnder && !hasInternalUpper && len(word) >= 2 && !isAllUpperAcronym(word) {
				out = append(out, Token{Start: start, End: i, Word: word})
			}
			continue
		}

		_, size := utf8.DecodeRuneInString(text[i:])
		if size <= 0 {
			size = 1
		}
		i += size
	}
	return out
}

func lineRest(s string, pos int) string {
	end := strings.IndexByte(s[pos:], '\n')
	if end < 0 {
		return s[pos:]
	}
	return s[pos : pos+end]
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isAllUpperAcronym(w string) bool {
	if len(w) > 6 {
		return false
	}
	for i := range len(w) {
		if w[i] < 'A' || w[i] > 'Z' {
			return false
		}
	}
	return true
}

func hasURLPrefix(s string) bool {
	return strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "mailto:") || strings.HasPrefix(s, "www.")
}

func isURLStop(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == ')' || b == ']' || b == '>' || b == '"' || b == '\'' || b == '<'
}

// userDictionary tracks learned (persisted) and session-ignored words (case-insensitive).
type userDictionary struct {
	mu      sync.RWMutex
	path    string
	learned map[string]struct{}
	ignored map[string]struct{}
}

func newUserDictionary(path string) *userDictionary {
	d := &userDictionary{
		path:    path,
		learned: make(map[string]struct{}),
		ignored: make(map[string]struct{}),
	}
	if path != "" {
		if f, err := os.Open(path); err == nil {
			sc := bufio.NewScanner(f)
			for sc.Scan() {
				w := normalizeWord(sc.Text())
				if w != "" {
					d.learned[w] = struct{}{}
				}
			}
			_ = f.Close()
		}
	}
	return d
}

func normalizeWord(w string) string {
	w = strings.TrimSpace(w)
	w = strings.ReplaceAll(w, "’", "'")
	return strings.ToLower(w)
}

func (d *userDictionary) contains(word string) bool {
	if d == nil {
		return false
	}
	key := normalizeWord(word)
	d.mu.RLock()
	_, ok := d.learned[key]
	if !ok {
		_, ok = d.ignored[key]
	}
	d.mu.RUnlock()
	return ok
}

func (d *userDictionary) ignore(word string) {
	if d == nil {
		return
	}
	key := normalizeWord(word)
	if key == "" {
		return
	}
	d.mu.Lock()
	d.ignored[key] = struct{}{}
	d.mu.Unlock()
}

func (d *userDictionary) learn(word string) error {
	if d == nil {
		return nil
	}
	key := normalizeWord(word)
	if key == "" {
		return nil
	}
	d.mu.Lock()
	d.learned[key] = struct{}{}
	path := d.path
	var lines []string
	if path != "" {
		for w := range d.learned {
			lines = append(lines, w)
		}
	}
	d.mu.Unlock()
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data := []byte(strings.Join(lines, "\n") + "\n")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// CachedChecker caches block-level Check results keyed by FNV-1a 64-bit hash + lang.
type CachedChecker struct {
	inner Checker
	max   int
	mu    sync.Mutex
	gen   uint64
	cache map[uint64][]Misspelling
}

// NewCachedChecker wraps inner with a bounded hash cache invalidated on Learn/Ignore.
func NewCachedChecker(inner Checker, maxEntries int) *CachedChecker {
	if maxEntries <= 0 {
		maxEntries = 256
	}
	return &CachedChecker{
		inner: inner,
		max:   maxEntries,
		cache: make(map[uint64][]Misspelling, min(maxEntries, 64)),
	}
}

func (c *CachedChecker) Available() bool { return c.inner != nil && c.inner.Available() }
func (c *CachedChecker) Backend() string {
	if c.inner == nil {
		return "none"
	}
	return c.inner.Backend()
}

func (c *CachedChecker) Check(ctx context.Context, text string, lang string) []Misspelling {
	if c.inner == nil || !c.inner.Available() || text == "" {
		return nil
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(lang))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(text))
	key := h.Sum64()

	c.mu.Lock()
	gen := c.gen
	if hit, ok := c.cache[key]; ok {
		c.mu.Unlock()
		return append([]Misspelling(nil), hit...)
	}
	c.mu.Unlock()

	res := c.inner.Check(ctx, text, lang)
	if ctx != nil && ctx.Err() != nil {
		return nil
	}
	c.mu.Lock()
	if c.gen == gen {
		if len(c.cache) >= c.max {
			clear(c.cache)
		}
		c.cache[key] = append([]Misspelling(nil), res...)
	}
	c.mu.Unlock()
	return res
}

func (c *CachedChecker) Suggest(word, lang string) []string {
	if c.inner == nil || !c.inner.Available() {
		return nil
	}
	return c.inner.Suggest(word, lang)
}

func (c *CachedChecker) Learn(word string) error {
	if c.inner == nil {
		return nil
	}
	err := c.inner.Learn(word)
	c.mu.Lock()
	c.gen++
	clear(c.cache)
	c.mu.Unlock()
	return err
}

func (c *CachedChecker) Ignore(word string) {
	if c.inner == nil {
		return
	}
	c.inner.Ignore(word)
	c.mu.Lock()
	c.gen++
	clear(c.cache)
	c.mu.Unlock()
}

// MockChecker is an in-memory Checker for deterministic cross-platform tests.
type MockChecker struct {
	known       map[string]bool
	suggestions map[string][]string
	dict        *userDictionary
}

// NewMockChecker creates a Checker treating keys in known as valid words.
func NewMockChecker(known map[string]bool, suggestions map[string][]string) *MockChecker {
	k := make(map[string]bool, len(known))
	for w, ok := range known {
		if ok {
			k[normalizeWord(w)] = true
		}
	}
	s := make(map[string][]string, len(suggestions))
	for w, list := range suggestions {
		s[normalizeWord(w)] = append([]string(nil), list...)
	}
	return &MockChecker{known: k, suggestions: s, dict: newUserDictionary("")}
}

func (m *MockChecker) Available() bool { return true }
func (m *MockChecker) Backend() string { return "mock" }
func (m *MockChecker) Check(ctx context.Context, text string, _ string) []Misspelling {
	tokens := ExtractLatinTokens(text)
	var out []Misspelling
	for _, tok := range tokens {
		if ctx != nil && ctx.Err() != nil {
			return out
		}
		norm := normalizeWord(tok.Word)
		if m.known[norm] || m.dict.contains(norm) {
			continue
		}
		out = append(out, Misspelling{Start: tok.Start, End: tok.End, Word: tok.Word})
	}
	return out
}
func (m *MockChecker) Suggest(word, _ string) []string {
	return append([]string(nil), m.suggestions[normalizeWord(word)]...)
}
func (m *MockChecker) Learn(word string) error { return m.dict.learn(word) }
func (m *MockChecker) Ignore(word string)      { m.dict.ignore(word) }

// unavailableChecker cleanly reports unavailable spell checking (e.g. Linux without hunspell).
type unavailableChecker struct {
	reason string
	dict   *userDictionary
}

func (u *unavailableChecker) Available() bool                                           { return false }
func (u *unavailableChecker) Backend() string                                           { return u.reason }
func (u *unavailableChecker) Check(_ context.Context, _ string, _ string) []Misspelling { return nil }
func (u *unavailableChecker) Suggest(_, _ string) []string                              { return nil }
func (u *unavailableChecker) Learn(word string) error                                   { return u.dict.learn(word) }
func (u *unavailableChecker) Ignore(word string)                                        { u.dict.ignore(word) }

// IsLatinOnlyWord returns true if word consists purely of ASCII letters/apostrophes.
func IsLatinOnlyWord(word string) bool {
	if word == "" {
		return false
	}
	for _, r := range word {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '\'' || r == '’' || unicode.Is(unicode.Latin, r)) {
			return false
		}
	}
	return true
}

package updater

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"markstack/internal/sysproxy"
)

const maxReleaseNotesBytes = 64 << 10

func (client *Client) fetchReleaseNotes(ctx context.Context, version, notesURL, primaryReleaseBase, secondaryReleaseBase string) (notes, resolvedURL string) {
	resolvedURL = strings.TrimSpace(notesURL)
	if ctx.Err() != nil {
		return "", resolvedURL
	}
	httpCli := client.httpClient
	notesTimeout := 3500 * time.Millisecond
	if client.attemptTimeout > 0 && client.attemptTimeout < notesTimeout {
		notesTimeout = client.attemptTimeout
	}
	if httpCli == nil {
		httpCli = sysproxy.NewHTTPClient(notesTimeout)
	}

	// 1. Primary + Mirror: try rewritten NotesURL on active source first, then secondary mirror, then raw NotesURL.
	if resolvedURL != "" {
		var candidates []string
		addCandidate := func(u string) {
			if u == "" {
				return
			}
			for _, existing := range candidates {
				if existing == u {
					return
				}
			}
			candidates = append(candidates, u)
		}
		if rewritten, ok := rewriteReleaseDownloadURL(resolvedURL, primaryReleaseBase); ok {
			addCandidate(rewritten)
		}
		if rewritten, ok := rewriteReleaseDownloadURL(resolvedURL, secondaryReleaseBase); ok {
			addCandidate(rewritten)
		}
		addCandidate(resolvedURL)

		for _, candidate := range candidates {
			if ctx.Err() != nil {
				return "", resolvedURL
			}
			subCtx, cancel := context.WithTimeout(ctx, notesTimeout)
			body, ok := fetchTextDocument(subCtx, httpCli, candidate)
			cancel()
			if ok {
				return body, candidate
			}
		}
	}

	// 2. Fallback: fetch public GitHub Release body when an endpoint is hosted on github.com/<owner>/<repo>/releases/...
	if ctx.Err() == nil {
		if owner, repo, ok := client.githubRepo(); ok {
			tag := "v" + strings.TrimPrefix(strings.TrimSpace(version), "v")
			if client.channel == "beta" && !strings.HasPrefix(version, "beta-") {
				tag = "beta-" + tag
			}
			apiURL := "https://api.github.com/repos/" + owner + "/" + repo + "/releases/tags/" + url.PathEscape(tag)
			subCtx, cancel := context.WithTimeout(ctx, notesTimeout)
			req, err := http.NewRequestWithContext(subCtx, http.MethodGet, apiURL, nil)
			if err == nil {
				req.Header.Set("Accept", "application/vnd.github+json")
				req.Header.Set("User-Agent", "MarkStack-Updater")
				resp, doErr := httpCli.Do(req)
				if doErr == nil {
					raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxReleaseNotesBytes))
					_ = resp.Body.Close()
					if resp.StatusCode == http.StatusOK && len(raw) > 0 {
						var ghRel struct {
							Body    string `json:"body"`
							HTMLURL string `json:"html_url"`
						}
						if json.Unmarshal(raw, &ghRel) == nil {
							if resolvedURL == "" && ghRel.HTMLURL != "" {
								resolvedURL = ghRel.HTMLURL
							}
							if trimmed := strings.TrimSpace(ghRel.Body); trimmed != "" {
								cancel()
								return trimmed, resolvedURL
							}
						}
					}
				}
			}
			cancel()
		}
	}
	return "", resolvedURL
}

func (client *Client) githubRepo() (owner, repo string, ok bool) {
	for _, ep := range client.endpoints {
		if owner, repo, ok := parseGitHubRepoFromFeedURL(ep.feedURL); ok {
			return owner, repo, true
		}
	}
	return "", "", false
}

func fetchTextDocument(ctx context.Context, httpCli *http.Client, targetURL string) (string, bool) {
	parsed, err := url.Parse(targetURL)
	if err != nil || !strings.EqualFold(parsed.Scheme, "https") {
		return "", false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return "", false
	}
	req.Header.Set("User-Agent", "MarkStack-Updater")
	resp, err := httpCli.Do(req)
	if err != nil {
		return "", false
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxReleaseNotesBytes))
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || len(raw) == 0 {
		return "", false
	}
	ctype := strings.ToLower(resp.Header.Get("Content-Type"))
	text := strings.TrimSpace(string(raw))
	if strings.Contains(ctype, "text/html") || strings.HasPrefix(strings.ToLower(text), "<!doctype html") || strings.HasPrefix(strings.ToLower(text), "<html") {
		return "", false
	}
	return text, text != ""
}

func parseGitHubRepoFromFeedURL(feedURL string) (owner, repo string, ok bool) {
	u, err := url.Parse(strings.TrimSpace(feedURL))
	if err != nil || !strings.EqualFold(u.Hostname(), "github.com") {
		return "", "", false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) >= 3 && parts[2] == "releases" && parts[0] != "" && parts[1] != "" {
		return parts[0], parts[1], true
	}
	return "", "", false
}

// ExtractReleaseHighlights parses Markdown release notes (including bilingual "---"-separated notes)
// into clean, concise highlight items tailored to the user's preferred language.
func ExtractReleaseHighlights(raw string, preferEnglish bool, maxItems int) []string {
	norm := strings.TrimSpace(strings.ReplaceAll(raw, "\r\n", "\n"))
	if norm == "" || maxItems <= 0 {
		return nil
	}
	sections := splitThematicSections(norm)
	chosen := norm
	if len(sections) >= 2 {
		bestScore := -1
		for _, sec := range sections {
			hasCJK := containsCJKRune(sec)
			score := 0
			if preferEnglish && !hasCJK {
				score = 2
			} else if !preferEnglish && hasCJK {
				score = 2
			} else if len(strings.TrimSpace(sec)) > 20 {
				score = 1
			}
			if score > bestScore {
				bestScore = score
				chosen = sec
			}
		}
	}

	var items []string
	inFence := false
	for _, line := range strings.Split(chosen, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence || trimmed == "" || trimmed == "---" {
			continue
		}
		// Skip top-level release title headings like "## 墨栈 MarkStack v0.6.0 正式发布" or "### Highlights"
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		isBullet := false
		for _, pfx := range []string{"- ", "* ", "• "} {
			if strings.HasPrefix(trimmed, pfx) {
				trimmed = strings.TrimSpace(trimmed[len(pfx):])
				isBullet = true
				break
			}
		}
		if !isBullet && len(trimmed) > 3 && unicode.IsDigit(rune(trimmed[0])) {
			dotIdx := strings.Index(trimmed, ". ")
			if dotIdx > 0 && dotIdx <= 3 {
				trimmed = strings.TrimSpace(trimmed[dotIdx+2:])
				isBullet = true
			}
		}
		cleaned := stripInlineMarkdownFormatting(trimmed)
		if cleaned == "" {
			continue
		}
		if isBullet || len(items) == 0 {
			items = append(items, cleaned)
			if len(items) >= maxItems {
				break
			}
		}
	}
	return items
}

func splitThematicSections(src string) []string {
	var parts []string
	var cur []string
	for _, line := range strings.Split(src, "\n") {
		if strings.TrimSpace(line) == "---" {
			chunk := strings.TrimSpace(strings.Join(cur, "\n"))
			if chunk != "" {
				parts = append(parts, chunk)
			}
			cur = cur[:0]
			continue
		}
		cur = append(cur, line)
	}
	if chunk := strings.TrimSpace(strings.Join(cur, "\n")); chunk != "" {
		parts = append(parts, chunk)
	}
	return parts
}

func containsCJKRune(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func stripInlineMarkdownFormatting(s string) string {
	s = strings.ReplaceAll(s, "**", "")
	s = strings.ReplaceAll(s, "__", "")
	s = strings.ReplaceAll(s, "`", "")
	// Simplify [label](url) -> label
	for {
		openB := strings.IndexByte(s, '[')
		if openB < 0 {
			break
		}
		closeB := strings.IndexByte(s[openB+1:], ']')
		if closeB < 0 {
			break
		}
		parenPos := openB + 1 + closeB + 1
		if parenPos >= len(s) || s[parenPos] != '(' {
			break
		}
		closeP := strings.IndexByte(s[parenPos+1:], ')')
		if closeP < 0 {
			break
		}
		label := s[openB+1 : openB+1+closeB]
		s = s[:openB] + label + s[parenPos+1+closeP+1:]
	}
	return strings.TrimSpace(strings.TrimSuffix(s, "；"))
}

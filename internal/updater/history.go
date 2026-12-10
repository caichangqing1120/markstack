package updater

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

// ReleaseSummary contains display metadata only. It cannot authorize an install.
type ReleaseSummary struct {
	Version, Date, Notes, URL string
	Prerelease                bool
}

const maxReleaseHistoryBytes = 2 << 20

// History reads public release notes from the preferred source with mirror fallback.
// Installation still requires an Offer obtained from the signed manifest.
func (client *Client) History(ctx context.Context, limit int) ([]ReleaseSummary, error) {
	endpoints := client.orderedEndpoints()
	if len(endpoints) == 0 {
		return nil, ErrNotConfigured
	}
	limit = max(1, min(limit, 12))
	var failures []error
	for _, endpoint := range endpoints {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		timeout := client.attemptTimeout
		if timeout <= 0 {
			timeout = defaultAttemptTimeout
		}
		attempt, cancel := context.WithTimeout(ctx, timeout)
		items, err := fetchReleaseHistory(attempt, client.httpClient, endpoint, client.channel, limit)
		cancel()
		if err == nil {
			return items, nil
		}
		failures = append(failures, fmt.Errorf("%s: %w", endpoint.source, err))
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, errors.Join(failures...)
}

func fetchReleaseHistory(ctx context.Context, httpClient *http.Client, endpoint updateEndpoint, channel string, limit int) ([]ReleaseSummary, error) {
	var target string
	if endpoint.source == SourceCNB {
		target = strings.TrimRight(endpoint.releaseBase, "/") + "?page=1&page_size=20"
	} else if owner, repo, ok := parseGitHubRepoFromFeedURL(endpoint.feedURL); ok {
		target = "https://api.github.com/repos/" + owner + "/" + repo + "/releases?per_page=20"
	} else {
		return nil, ErrNotConfigured
	}
	parsed, err := url.Parse(target)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
		return nil, errors.New("invalid release history URL")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "MarkStack-Updater")
	if httpClient == nil {
		return nil, ErrNotConfigured
	}
	response, err := httpClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("release history HTTP %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxReleaseHistoryBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxReleaseHistoryBytes {
		return nil, errors.New("release history response exceeds 2 MiB")
	}
	return parseReleaseHistory(data, channel, limit)
}

func parseReleaseHistory(data []byte, channel string, limit int) ([]ReleaseSummary, error) {
	// Explicit wire names also cover CNB's API variants; assets are never read.
	type wireRelease struct {
		TagName      string `json:"tag_name"`
		TagRef       string `json:"tag_ref"`
		Body         string `json:"body"`
		HTMLURL      string `json:"html_url"`
		PublishedAt  string `json:"published_at"`
		CreatedAt    string `json:"created_at"`
		Draft        bool   `json:"draft"`
		IsDraft      bool   `json:"is_draft"`
		Prerelease   bool   `json:"prerelease"`
		IsPrerelease bool   `json:"is_prerelease"`
	}
	var releases []wireRelease
	if err := json.Unmarshal(data, &releases); err != nil {
		var envelope struct {
			Data, Releases json.RawMessage
		}
		if err := json.Unmarshal(data, &envelope); err != nil {
			return nil, err
		}
		payload := envelope.Data
		if len(payload) == 0 {
			payload = envelope.Releases
		}
		if len(payload) == 0 || string(payload) == "null" {
			return nil, errors.New("release history has no release list")
		}
		if err := json.Unmarshal(payload, &releases); err != nil {
			return nil, err
		}
	}
	seen := make(map[string]bool)
	items := make([]ReleaseSummary, 0, min(len(releases), limit))
	for _, item := range releases {
		tag := strings.TrimSpace(item.TagName)
		if tag == "" {
			tag = strings.TrimPrefix(strings.TrimSpace(item.TagRef), "refs/tags/")
		}
		if tag == "" || item.Draft || item.IsDraft {
			continue
		}
		version := strings.TrimPrefix(tag, "v")
		prerelease := item.Prerelease || item.IsPrerelease || strings.Contains(version, "-")
		if channel != "beta" && prerelease || seen[version] {
			continue
		}
		seen[version] = true
		date := item.PublishedAt
		if date == "" {
			date = item.CreatedAt
		}
		if len(date) > 10 {
			date = date[:10]
		}
		link := item.HTMLURL
		if parsed, err := url.Parse(link); err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
			link = ""
		}
		items = append(items, ReleaseSummary{Version: version, Date: date, Notes: item.Body, URL: link, Prerelease: prerelease})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Date > items[j].Date })
	if len(items) > limit {
		items = items[:limit]
	}
	return items, nil
}

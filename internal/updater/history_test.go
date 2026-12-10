package updater

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type historyTransport func(*http.Request) (*http.Response, error)

func (transport historyTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func TestReleaseHistoryFiltersDraftsAndPrereleasesWithoutAssets(t *testing.T) {
	for _, envelope := range []string{"%s", `{"data":%s}`, `{"releases":%s}`} {
		t.Run(envelope, func(t *testing.T) {
			payload := `[{"tag_name":"v2.0.0","published_at":"2026-12-10T12:00:00Z","body":"New writing tools","html_url":"https://github.com/example/app/releases/tag/v2.0.0","assets":[{"browser_download_url":"https://evil.invalid/unsigned.exe"}]},{"tag_ref":"refs/tags/v2.1.0-beta.1","is_prerelease":true,"body":"Preview"},{"tag_name":"v9.0.0","is_draft":true}]`
			client := &Client{channel: "stable", source: SourceGitHub, endpoints: []updateEndpoint{{source: SourceGitHub, feedURL: "https://github.com/example/app/releases/latest/download/latest.json", releaseBase: "https://github.com/example/app/releases"}}, httpClient: &http.Client{Transport: historyTransport(func(request *http.Request) (*http.Response, error) {
				if request.URL.String() != "https://api.github.com/repos/example/app/releases?per_page=20" || request.Header.Get("Authorization") != "" {
					t.Fatalf("history request=%s headers=%v", request.URL, request.Header)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(fmt.Sprintf(envelope, payload)))}, nil
			})}}
			items, err := client.History(context.Background(), 12)
			if err != nil || len(items) != 1 || items[0].Version != "2.0.0" || items[0].Date != "2026-12-10" || items[0].Notes != "New writing tools" {
				t.Fatalf("stable history=%+v err=%v", items, err)
			}
			client.channel = "beta"
			items, err = client.History(context.Background(), 1)
			if err != nil || len(items) != 1 {
				t.Fatalf("bounded history=%+v err=%v", items, err)
			}
		})
	}
}

func TestReleaseHistoryUsesSelectedSourceAndCancelsFallback(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var requests []string
	client := &Client{source: SourceCNB, channel: "stable", endpoints: []updateEndpoint{
		{source: SourceGitHub, feedURL: "https://github.com/example/app/releases/latest/download/latest.json", releaseBase: "https://github.com/example/app/releases"},
		{source: SourceCNB, releaseBase: "https://cnb.cool/example/app/-/releases"},
	}, httpClient: &http.Client{Transport: historyTransport(func(request *http.Request) (*http.Response, error) {
		requests = append(requests, request.URL.String())
		cancel()
		return nil, request.Context().Err()
	})}}
	if _, err := client.History(ctx, 12); !errors.Is(err, context.Canceled) || len(requests) != 1 || requests[0] != "https://cnb.cool/example/app/-/releases?page=1&page_size=20" {
		t.Fatalf("requests=%v err=%v", requests, err)
	}
}

func TestReleaseHistoryRejectsOversizedAndMalformedResponses(t *testing.T) {
	for _, payload := range []string{`{"unexpected":[]}`, `not JSON`, strings.Repeat(" ", (2<<20)+1)} {
		client := &Client{endpoints: []updateEndpoint{{source: SourceCNB, releaseBase: "https://cnb.cool/example/app/-/releases"}}, httpClient: &http.Client{Transport: historyTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(payload))}, nil
		})}}
		if _, err := client.History(context.Background(), 12); err == nil {
			t.Fatal("invalid history response was reported as a successful empty list")
		}
	}
}

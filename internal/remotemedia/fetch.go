package remotemedia

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"markstack/internal/aiclient"
	"markstack/internal/imagecodec"
)

type clientFactory func(time.Duration, string) (*http.Client, error)

func fetchURL(ctx context.Context, raw string) ([]byte, error) {
	return fetchWith(ctx, raw, aiclient.NewSafeMediaHTTPClient)
}

// Each hop gets a new guarded client. No credential, cookie or referrer is
// copied from the document, AI providers, image host, or a preceding response.
func fetchWith(ctx context.Context, raw string, clientFor clientFactory) ([]byte, error) {
	for redirects := 0; redirects <= 3; redirects++ {
		parsed, err := aiclient.ValidateMediaURL(raw)
		if err != nil {
			return nil, err
		}
		client, err := clientFor(20*time.Second, parsed.String())
		if err != nil {
			return nil, err
		}
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
		if err != nil {
			return nil, errors.New("invalid remote image request")
		}
		request.Header.Set("Accept", "image/png,image/jpeg,image/gif,image/webp,image/svg+xml")
		response, err := client.Do(request)
		if err != nil {
			client.CloseIdleConnections()
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, errors.New("remote image connection failed")
		}
		if response.StatusCode >= 300 && response.StatusCode <= 399 {
			location, locationErr := response.Location()
			response.Body.Close()
			client.CloseIdleConnections()
			if locationErr != nil {
				return nil, errors.New("remote image redirect has no valid location")
			}
			raw = location.String()
			continue
		}
		if response.StatusCode != http.StatusOK {
			response.Body.Close()
			client.CloseIdleConnections()
			return nil, fmt.Errorf("remote image server returned HTTP %d", response.StatusCode)
		}
		if response.ContentLength > imagecodec.MaxBytes {
			response.Body.Close()
			client.CloseIdleConnections()
			return nil, imagecodec.ErrTooLarge
		}
		data, err := io.ReadAll(io.LimitReader(response.Body, imagecodec.MaxBytes+1))
		response.Body.Close()
		client.CloseIdleConnections()
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, errors.New("remote image download was interrupted")
		}
		if len(data) > imagecodec.MaxBytes {
			return nil, imagecodec.ErrTooLarge
		}
		return data, nil
	}
	return nil, errors.New("remote image redirect limit exceeded")
}

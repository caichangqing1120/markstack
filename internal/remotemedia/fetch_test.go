package remotemedia

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"markstack/internal/imagecodec"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) { return fn(request) }

func TestFetchRevalidatesRedirectsAndIsolatesHeaders(t *testing.T) {
	data := tinyPNG(t, 42)
	var hosts []string
	client := func(_ time.Duration, raw string) (*http.Client, error) {
		return &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			hosts = append(hosts, request.URL.Host)
			if request.Header.Get("Authorization") != "" || request.Header.Get("Cookie") != "" || request.Header.Get("Referer") != "" {
				t.Fatal("credentials crossed media request")
			}
			if request.URL.Host == "first.example" {
				return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://second.example/b?token=signed"}}, Body: io.NopCloser(strings.NewReader("")), Request: request}, nil
			}
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(data)), ContentLength: int64(len(data)), Request: request}, nil
		})}, nil
	}
	got, err := fetchWith(context.Background(), "https://first.example/a", client)
	if err != nil || !bytes.Equal(got, data) || len(hosts) != 2 {
		t.Fatalf("redirect failed: hosts=%v err=%v", hosts, err)
	}
	client = func(_ time.Duration, raw string) (*http.Client, error) {
		return &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://127.0.0.1/private"}}, Body: io.NopCloser(strings.NewReader("")), Request: request}, nil
		})}, nil
	}
	if _, err := fetchWith(context.Background(), "https://first.example/a", client); err == nil {
		t.Fatal("private redirect accepted")
	}
}

func TestFetchBoundsStatusUnknownLengthAndRedirectCount(t *testing.T) {
	for _, test := range []struct {
		name          string
		status        int
		location      string
		contentLength int64
		body          io.Reader
		want          error
	}{
		{"declared-size", 200, "", imagecodec.MaxBytes + 1, strings.NewReader(""), imagecodec.ErrTooLarge},
		{"unknown-size", 200, "", -1, io.LimitReader(zeroReader{}, imagecodec.MaxBytes+1), imagecodec.ErrTooLarge},
		{"status", 403, "", 0, strings.NewReader(""), nil},
		{"loop", 302, "/again", 0, strings.NewReader(""), nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			factory := func(_ time.Duration, _ string) (*http.Client, error) {
				return &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
					calls++
					return &http.Response{StatusCode: test.status, Header: http.Header{"Location": {test.location}}, ContentLength: test.contentLength, Body: io.NopCloser(test.body), Request: request}, nil
				})}, nil
			}
			_, err := fetchWith(context.Background(), "https://images.example/a", factory)
			if err == nil || test.want != nil && !errors.Is(err, test.want) {
				t.Fatalf("want bounded failure, got %v", err)
			}
			if calls > 4 {
				t.Fatalf("redirect count %d", calls)
			}
		})
	}
}

type zeroReader struct{}

func (zeroReader) Read(data []byte) (int, error) { clear(data); return len(data), nil }

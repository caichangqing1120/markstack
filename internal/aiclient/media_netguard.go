package aiclient

import (
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// ValidateMediaURL permits signed image queries without reusing AI credentials.
// Markdown remote images can never target loopback or private network literals.
// DNS results are independently checked and pinned by the existing guarded dial.
func ValidateMediaURL(raw string) (*url.URL, error) {
	if len(raw) > 8192 || !utf8.ValidString(raw) || strings.ContainsFunc(raw, unicode.IsControl) {
		return nil, errors.New("invalid remote image URL")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil {
		return nil, errors.New("remote images require an HTTPS URL without credentials")
	}
	if _, err := url.QueryUnescape(parsed.RawQuery); err != nil {
		return nil, errors.New("invalid remote image query")
	}
	checked := *parsed
	checked.RawQuery, checked.Fragment = "", ""
	if _, loopback, err := ValidateEndpointURL(checked.String(), false); err != nil || loopback || explicitLoopback(strings.TrimSuffix(checked.Hostname(), ".")) {
		return nil, errors.New("remote images require a public HTTPS host")
	}
	if ip, err := netip.ParseAddr(checked.Hostname()); err == nil {
		ip = ip.Unmap()
		if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || cgnat.Contains(ip) || thisNetwork.Contains(ip) || nat64Well.Contains(ip) || nat64Local.Contains(ip) {
			return nil, errors.New("remote image targets a forbidden network address")
		}
	}
	return parsed, nil
}

func NewSafeMediaHTTPClient(timeout time.Duration, rawURL string) (*http.Client, error) {
	return newSafeHTTPClientWithPolicy(timeout, 0, rawURL, false, nil, nil, func(raw string, _ bool) (*url.URL, bool, error) {
		parsed, err := ValidateMediaURL(raw)
		return parsed, false, err
	})
}

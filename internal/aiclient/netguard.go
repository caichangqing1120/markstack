package aiclient

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"markstack/internal/sysproxy"
)

func ValidateEndpointURL(raw string, allowLoopbackHTTP bool) (*url.URL, bool, error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Hostname() == "" || parsed.Opaque != "" || strings.Contains(parsed.Hostname(), "%") {
		return nil, false, errors.New("invalid endpoint URL")
	}
	if port := parsed.Port(); port != "" {
		if number, err := strconv.ParseUint(port, 10, 16); err != nil || number == 0 {
			return nil, false, errors.New("invalid endpoint port")
		}
	}
	if parsed.User != nil {
		return nil, false, errors.New("endpoint URL cannot contain credentials")
	}
	query, err := url.ParseQuery(parsed.RawQuery)
	if err != nil {
		return nil, false, errors.New("invalid endpoint query")
	}
	for name := range query {
		lower := strings.ToLower(name)
		if strings.Contains(lower, "key") || strings.Contains(lower, "token") || strings.Contains(lower, "secret") {
			return nil, false, errors.New("endpoint URL cannot contain credential parameters")
		}
	}
	loopback := explicitLoopback(parsed.Hostname())
	if parsed.Scheme != "https" && !(parsed.Scheme == "http" && loopback && allowLoopbackHTTP) {
		return nil, false, errors.New("endpoint URL must use HTTPS unless loopback HTTP is allowed")
	}
	return parsed, loopback, nil
}

func explicitLoopback(host string) bool {
	return strings.EqualFold(host, "localhost") || host == "127.0.0.1" || host == "::1"
}

func NewSafeHTTPClient(timeout time.Duration, rawURL string, allowLoopbackHTTP bool) (*http.Client, error) {
	return newSafeHTTPClient(timeout, 0, rawURL, allowLoopbackHTTP)
}

// NewSafeStreamingHTTPClient returns an SSRF-guarded HTTP client suited for SSE
// and NDJSON streams: it enforces ResponseHeaderTimeout without capping total
// streaming body lifetime, so callers pair it with a per-read idle timeout.
func NewSafeStreamingHTTPClient(headerTimeout time.Duration, rawURL string, allowLoopbackHTTP bool) (*http.Client, error) {
	return newSafeHTTPClient(0, headerTimeout, rawURL, allowLoopbackHTTP)
}

func newSafeHTTPClient(clientTimeout, headerTimeout time.Duration, rawURL string, allowLoopbackHTTP bool) (*http.Client, error) {
	return newSafeHTTPClientWith(clientTimeout, headerTimeout, rawURL, allowLoopbackHTTP, nil, nil)
}

func newSafeHTTPClientWith(
	clientTimeout, headerTimeout time.Duration,
	rawURL string,
	allowLoopbackHTTP bool,
	lookup func(context.Context, string) ([]net.IPAddr, error),
	dial func(context.Context, string, string) (net.Conn, error),
) (*http.Client, error) {
	return newSafeHTTPClientWithPolicy(clientTimeout, headerTimeout, rawURL, allowLoopbackHTTP, lookup, dial, ValidateEndpointURL)
}

func newSafeHTTPClientWithPolicy(
	clientTimeout, headerTimeout time.Duration,
	rawURL string,
	allowLoopbackHTTP bool,
	lookup func(context.Context, string) ([]net.IPAddr, error),
	dial func(context.Context, string, string) (net.Conn, error),
	validateURL func(string, bool) (*url.URL, bool, error),
) (*http.Client, error) {
	initial, _, err := validateURL(rawURL, allowLoopbackHTTP)
	if err != nil {
		return nil, err
	}
	checkURL := func(target *url.URL) error {
		parsed, _, err := validateURL(target.String(), allowLoopbackHTTP)
		if err != nil {
			return err
		}
		if !strings.EqualFold(parsed.Host, initial.Host) || initial.Scheme == "https" && parsed.Scheme != "https" {
			return errors.New("endpoint host change or HTTPS downgrade is forbidden")
		}
		return nil
	}
	dialTimeout := 10 * time.Second
	if headerTimeout > 0 && headerTimeout < dialTimeout {
		dialTimeout = headerTimeout
	}
	tlsTimeout := 10 * time.Second
	if headerTimeout > 0 && headerTimeout < tlsTimeout {
		tlsTimeout = headerTimeout
	}
	dialer := &net.Dialer{Timeout: dialTimeout}
	if lookup == nil {
		lookup = net.DefaultResolver.LookupIPAddr
	}
	if dial == nil {
		dial = dialer.DialContext
	}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			ctx, cancel := context.WithTimeout(ctx, dialTimeout)
			defer cancel()
			if explicitLoopback(initial.Hostname()) {
				return guardedDial(ctx, network, address, lookup, dial)
			}
			proxyURL, err := sysproxy.FromEnvironmentOrSystem(&http.Request{URL: initial})
			if err != nil {
				return nil, err
			}
			if proxyURL == nil {
				return guardedDial(ctx, network, address, lookup, dial)
			}
			// Validate the target first, then tunnel its pinned IP; the proxy never resolves it.
			return guardedDial(ctx, network, address, lookup, func(ctx context.Context, _, target string) (net.Conn, error) {
				return dialProxy(ctx, proxyURL, target, dial)
			})
		},
		TLSClientConfig:        &tls.Config{ServerName: initial.Hostname(), MinVersion: tls.VersionTLS12},
		ForceAttemptHTTP2:      true,
		TLSHandshakeTimeout:    tlsTimeout,
		ResponseHeaderTimeout:  headerTimeout,
		IdleConnTimeout:        90 * time.Second,
		MaxIdleConns:           10,
		MaxResponseHeaderBytes: 64 << 10,
	}
	return &http.Client{
		Timeout:   clientTimeout,
		Transport: &endpointTransport{Transport: transport, checkURL: checkURL},
		CheckRedirect: func(request *http.Request, via []*http.Request) error {
			if len(via) > 3 {
				return errors.New("endpoint redirect limit exceeded")
			}
			if len(via) > 0 && via[len(via)-1].URL.Scheme == "https" && request.URL.Scheme != "https" {
				return errors.New("HTTPS redirect downgrade is forbidden")
			}
			return checkURL(request.URL)
		},
	}, nil
}

type endpointTransport struct {
	*http.Transport
	checkURL func(*url.URL) error
}

func (transport *endpointTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	err := transport.checkURL(request.URL)
	if err == nil && request.Host != "" && !strings.EqualFold(request.Host, request.URL.Host) {
		err = errors.New("endpoint Host override is forbidden")
	}
	if err != nil {
		if request.Body != nil {
			request.Body.Close()
		}
		return nil, err
	}
	return transport.Transport.RoundTrip(request)
}

var (
	cgnat       = netip.MustParsePrefix("100.64.0.0/10")
	thisNetwork = netip.MustParsePrefix("0.0.0.0/8")
	nat64Well   = netip.MustParsePrefix("64:ff9b::/96")
	nat64Local  = netip.MustParsePrefix("64:ff9b:1::/48")
)

func guardedDial(ctx context.Context, network, address string, lookup func(context.Context, string) ([]net.IPAddr, error), dial func(context.Context, string, string) (net.Conn, error)) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, errors.New("invalid endpoint address")
	}
	addresses, err := lookup(ctx, host)
	if err != nil || len(addresses) == 0 {
		return nil, errors.New("could not resolve endpoint host")
	}
	validated := make([]netip.Addr, 0, len(addresses))
	for _, address := range addresses {
		ip, ok := netip.AddrFromSlice(address.IP)
		ip = ip.Unmap()
		if !ok || address.Zone != "" || ip.IsLoopback() != explicitLoopback(host) || (!ip.IsLoopback() && (!ip.IsGlobalUnicast() || ip.IsPrivate() || cgnat.Contains(ip) || thisNetwork.Contains(ip) || nat64Well.Contains(ip) || nat64Local.Contains(ip))) {
			return nil, errors.New("endpoint resolves to a forbidden network address")
		}
		validated = append(validated, ip)
	}
	for _, ip := range validated {
		connection, dialErr := dial(ctx, network, net.JoinHostPort(ip.String(), port))
		if dialErr == nil {
			return connection, nil
		}
		err = dialErr
	}
	return nil, err
}

var (
	credentialHeader = regexp.MustCompile(`(?i)\b(?:x-api-key|x-goog-api-key|api[-_ ]?key|(?:proxy-)?authorization)\b["']?[\t ]*[:=][\t ]*(?:"(?:\\.|[^"\\])*"|'[^'\r\n]*'|(?:bearer|basic)[\t ]+[^\s,;\]}"]+|[^\s,;\]}"]+)`)
	bearerFragment   = regexp.MustCompile(`(?i)\bbearer[\t ]+[^\s,;\]}"]+`)
)

func RedactError(err error, secrets ...string) string {
	if err == nil {
		return ""
	}
	message := credentialHeader.ReplaceAllString(err.Error(), "[redacted]")
	message = bearerFragment.ReplaceAllString(message, "[redacted]")
	var variants []string
	for _, secret := range secrets {
		if secret != "" {
			variants = append(variants, secret, url.QueryEscape(secret), url.PathEscape(secret))
		}
	}
	slices.SortFunc(variants, func(first, second string) int { return len(second) - len(first) })
	for _, secret := range variants {
		message = strings.ReplaceAll(message, secret, "[redacted]")
	}
	return message
}

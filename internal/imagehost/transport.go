package imagehost

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"time"

	"markstack/internal/sysproxy"
)

// Image hosts are explicitly configured by the user, including private MinIO.
// Resolve once locally and pin each connection, without imposing the public-IP
// policy used for document-supplied remote media. net/http retains the original
// request host for TLS SNI and HTTP Host.
func imageHostTransport(target *url.URL) *http.Transport {
	transport := sysproxy.NewTransport()
	dial := transport.DialContext
	if dial == nil {
		dial = (&net.Dialer{Timeout: 10 * time.Second}).DialContext
	}
	transport.Proxy = nil
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		addresses, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		proxyURL, err := sysproxy.FromEnvironmentOrSystem(&http.Request{URL: target})
		if err != nil {
			return nil, err
		}
		lastError := errors.New("image host has no IP addresses")
		for _, resolved := range addresses {
			pinned := net.JoinHostPort(resolved.String(), port)
			var connection net.Conn
			if proxyURL == nil {
				connection, err = dial(ctx, network, pinned)
			} else {
				connection, err = sysproxy.DialProxy(ctx, proxyURL, pinned, dial)
			}
			if err == nil {
				return connection, nil
			}
			lastError = err
		}
		return nil, lastError
	}
	return transport
}

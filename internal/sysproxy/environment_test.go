package sysproxy

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAllProxyFallbackAndNoProxyPrecedence(t *testing.T) {
	for _, name := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(name, "")
	}
	t.Setenv("ALL_PROXY", "socks5h://user:fixture-password@127.0.0.1:1080")
	for _, raw := range []string{"http://remote.example/file", "https://remote.example/file"} {
		req, _ := http.NewRequest(http.MethodGet, raw, nil)
		proxyURL, err := FromEnvironmentOrSystem(req)
		if err != nil || proxyURL == nil || proxyURL.Scheme != "socks5" || proxyURL.Host != "127.0.0.1:1080" || proxyURL.User.Username() != "user" {
			t.Fatalf("ALL_PROXY not consumed for %s: proxy=%v err=%v", raw, proxyURL, err)
		}
	}
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:9999")
	req, _ := http.NewRequest(http.MethodGet, "https://remote.example/file", nil)
	proxyURL, err := FromEnvironmentOrSystem(req)
	if err != nil || proxyURL == nil || proxyURL.Host != "127.0.0.1:9999" {
		t.Fatalf("scheme-specific proxy did not override ALL_PROXY: %v, %v", proxyURL, err)
	}
	t.Setenv("NO_PROXY", "remote.example")
	if proxyURL, err = FromEnvironmentOrSystem(req); err != nil || proxyURL != nil {
		t.Fatalf("NO_PROXY did not bypass environment routing: %v, %v", proxyURL, err)
	}
}

func TestAllProxyRoutesUpdaterStyleClient(t *testing.T) {
	for _, name := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(name, "")
	}
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.String() != "http://updates.example.invalid/latest.json" {
			t.Errorf("proxy received wrong update route: %s", r.URL)
		}
		io.WriteString(w, "manifest-via-proxy")
	}))
	defer proxy.Close()
	t.Setenv("ALL_PROXY", proxy.URL)
	client := NewHTTPClient(0)
	transport := client.Transport.(*http.Transport)
	dialer := &net.Dialer{}
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if address != proxy.Listener.Addr().String() {
			return nil, errors.New("request bypassed the fixture proxy")
		}
		return dialer.DialContext(ctx, network, address)
	}
	defer client.CloseIdleConnections()
	response, err := client.Get("http://updates.example.invalid/latest.json")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil || string(body) != "manifest-via-proxy" {
		t.Fatalf("update/notes-style client lost ALL_PROXY: body=%q err=%v", body, err)
	}
}

func TestNoProxyBypassesSystemWhenNoEnvironmentProxy(t *testing.T) {
	for _, name := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(name, "")
	}
	previous := detectFunc
	detectFunc = func() Config { return Config{HTTPSProxy: "http://127.0.0.1:7890"} }
	resetCacheForTest()
	t.Cleanup(func() { detectFunc = previous; resetCacheForTest() })
	t.Setenv("NO_PROXY", "skip.example:443")
	req, _ := http.NewRequest(http.MethodGet, "https://skip.example:443/file", nil)
	if proxyURL, err := FromEnvironmentOrSystem(req); err != nil || proxyURL != nil {
		t.Fatalf("NO_PROXY must also apply to a system proxy: %v, %v", proxyURL, err)
	}
}

func TestProxyInvalidExplicitEnvironmentDoesNotSilentlyConnectDirect(t *testing.T) {
	for _, name := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(name, "")
	}
	req, _ := http.NewRequest(http.MethodGet, "https://remote.example/file", nil)
	for _, invalid := range []string{"http://%invalid", "ftp://127.0.0.1:1080", "http://127.0.0.1:0"} {
		t.Setenv("ALL_PROXY", invalid)
		if proxyURL, err := FromEnvironmentOrSystem(req); err == nil {
			t.Fatalf("invalid explicit proxy silently routed as %v", proxyURL)
		}
	}
}

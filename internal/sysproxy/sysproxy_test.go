package sysproxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestParseDarwinScutilProxy(t *testing.T) {
	sample := `<dictionary> {
  ExceptionsList : <array> {
    0 : 127.0.0.1
    1 : localhost
    2 : *.local
    3 : 192.168.0.0/16
  }
  HTTPEnable : 1
  HTTPPort : 6152
  HTTPProxy : 127.0.0.1
  HTTPSEnable : 1
  HTTPSPort : 6152
  HTTPSProxy : 127.0.0.1
  SOCKSEnable : 1
  SOCKSPort : 6153
  SOCKSProxy : 127.0.0.1
}`
	cfg := parseDarwinScutilProxy(sample)
	if cfg.HTTPProxy != "http://127.0.0.1:6152" {
		t.Fatalf("HTTPProxy = %q, want http://127.0.0.1:6152", cfg.HTTPProxy)
	}
	if cfg.HTTPSProxy != "http://127.0.0.1:6152" {
		t.Fatalf("HTTPSProxy = %q, want http://127.0.0.1:6152", cfg.HTTPSProxy)
	}
	if cfg.SOCKSProxy != "socks5://127.0.0.1:6153" {
		t.Fatalf("SOCKSProxy = %q, want socks5://127.0.0.1:6153", cfg.SOCKSProxy)
	}
	if len(cfg.Bypass) != 4 || cfg.Bypass[2] != "*.local" || cfg.Bypass[3] != "192.168.0.0/16" {
		t.Fatalf("unexpected Bypass = %#v", cfg.Bypass)
	}
}

func TestParseWindowsInternetSettings(t *testing.T) {
	// Disabled returns empty config.
	if cfg := parseWindowsInternetSettings(0, "127.0.0.1:7890", "<local>"); cfg.HTTPSProxy != "" || cfg.HTTPProxy != "" {
		t.Fatalf("disabled proxy should be empty: %+v", cfg)
	}

	// Single proxy string applies to both HTTP and HTTPS.
	single := parseWindowsInternetSettings(1, "127.0.0.1:7890", "localhost;127.*;10.*;<local>")
	if single.HTTPProxy != "http://127.0.0.1:7890" || single.HTTPSProxy != "http://127.0.0.1:7890" {
		t.Fatalf("single proxy = %+v", single)
	}
	if len(single.Bypass) != 4 || single.Bypass[3] != "<local>" {
		t.Fatalf("single bypass = %#v", single.Bypass)
	}

	// Per-protocol Windows proxy syntax.
	multi := parseWindowsInternetSettings(1, "http=127.0.0.1:7890;https=127.0.0.1:7891;socks=127.0.0.1:7892", "*.corp.local;<local>")
	if multi.HTTPProxy != "http://127.0.0.1:7890" || multi.HTTPSProxy != "http://127.0.0.1:7891" || multi.SOCKSProxy != "socks5://127.0.0.1:7892" {
		t.Fatalf("multi proxy = %+v", multi)
	}
}

func TestParseLinuxGSettings(t *testing.T) {
	if cfg := parseLinuxGSettings("'none'", "'127.0.0.1'", "7890", "'127.0.0.1'", "7890", "", "0", "[]"); cfg.HTTPSProxy != "" {
		t.Fatalf("mode=none should be empty: %+v", cfg)
	}
	cfg := parseLinuxGSettings("'manual'", "'127.0.0.1'", "7890", "'127.0.0.1'", "7891", "'127.0.0.1'", "7892", "['localhost', '127.0.0.0/8', '*.local']")
	if cfg.HTTPProxy != "http://127.0.0.1:7890" || cfg.HTTPSProxy != "http://127.0.0.1:7891" || cfg.SOCKSProxy != "socks5://127.0.0.1:7892" {
		t.Fatalf("linux gsettings = %+v", cfg)
	}
	if len(cfg.Bypass) != 3 || cfg.Bypass[2] != "*.local" {
		t.Fatalf("linux bypass = %#v", cfg.Bypass)
	}
}

func TestResolveFromConfigAndBypassRules(t *testing.T) {
	cfg := Config{
		HTTPProxy:  "http://127.0.0.1:6152",
		HTTPSProxy: "http://127.0.0.1:6152",
		SOCKSProxy: "socks5://127.0.0.1:6153",
		Bypass:     []string{"*.local", "10.*", "192.168.0.0/16", "<local>", "intranet.example.com"},
	}

	cases := []struct {
		rawURL string
		want   string
	}{
		{"https://cnb.cool/caichangqing1120/markstack/-/releases/latest/download/latest.json", "http://127.0.0.1:6152"},
		{"https://github.com/caichangqing1120/markstack/releases/latest/download/latest.json", "http://127.0.0.1:6152"},
		{"http://example.com/file", "http://127.0.0.1:6152"},
		{"https://127.0.0.1:8443/local", ""},
		{"https://localhost/local", ""},
		{"https://printer.local/status", ""},
		{"https://10.20.30.40/api", ""},
		{"https://192.168.1.10/api", ""},
		{"https://buildbox/api", ""},
		{"https://intranet.example.com/api", ""},
	}
	for _, tc := range cases {
		u, err := url.Parse(tc.rawURL)
		if err != nil {
			t.Fatal(err)
		}
		got, err := resolveFromConfig(cfg, u)
		if err != nil {
			t.Fatalf("resolveFromConfig(%s): %v", tc.rawURL, err)
		}
		gotStr := ""
		if got != nil {
			gotStr = got.String()
		}
		if gotStr != tc.want {
			t.Fatalf("resolveFromConfig(%s) = %q, want %q", tc.rawURL, gotStr, tc.want)
		}
	}

	// SOCKS-only config falls back cleanly to socks5://.
	socksOnly := Config{SOCKSProxy: "127.0.0.1:1080"}
	u, _ := url.Parse("https://cnb.cool/test")
	got, err := resolveFromConfig(socksOnly, u)
	if err != nil || got == nil || got.String() != "socks5://127.0.0.1:1080" {
		t.Fatalf("socks fallback = %v, err=%v", got, err)
	}
}

func TestFromEnvironmentOrSystemPrecedenceAndLiveProxy(t *testing.T) {
	prevDetect := detectFunc
	prevNow := nowFunc
	t.Cleanup(func() {
		detectFunc = prevDetect
		nowFunc = prevNow
		resetCacheForTest()
	})

	// Clear env proxy vars for deterministic testing.
	for _, key := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(key, "")
	}

	// Start a local stub HTTP proxy server and verify NewHTTPClient routes external HTTP through it.
	var proxiedTarget string
	proxyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxiedTarget = r.URL.String()
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "via-system-proxy")
	}))
	defer proxyServer.Close()

	detectCalls := 0
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	nowFunc = func() time.Time { return now }
	detectFunc = func() Config {
		detectCalls++
		return Config{HTTPProxy: proxyServer.URL, HTTPSProxy: proxyServer.URL}
	}
	resetCacheForTest()

	client := NewHTTPClient(3 * time.Second)
	resp, err := client.Get("http://cnb.cool/ping")
	if err != nil {
		t.Fatalf("client.Get via system proxy failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "via-system-proxy" || proxiedTarget != "http://cnb.cool/ping" {
		t.Fatalf("unexpected proxy result: body=%q target=%q", string(body), proxiedTarget)
	}

	// Second call within cache TTL reuses cached system proxy without re-detecting.
	req, _ := http.NewRequest(http.MethodGet, "https://github.com/", nil)
	got, err := FromEnvironmentOrSystem(req)
	if err != nil || got == nil || got.String() != proxyServer.URL {
		t.Fatalf("cached system proxy = %v, err=%v", got, err)
	}
	if detectCalls != 1 {
		t.Fatalf("expected 1 detect call within TTL, got %d", detectCalls)
	}

	// Explicit HTTPS_PROXY env var overrides system proxy.
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:9999")
	gotEnv, err := FromEnvironmentOrSystem(req)
	if err != nil || gotEnv == nil || gotEnv.String() != "http://127.0.0.1:9999" {
		t.Fatalf("env override = %v, err=%v", gotEnv, err)
	}
}

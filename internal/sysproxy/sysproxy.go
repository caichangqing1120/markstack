package sysproxy

import (
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// Config represents OS-level proxy settings when environment variables are absent.
type Config struct {
	HTTPProxy  string
	HTTPSProxy string
	SOCKSProxy string
	Bypass     []string
}

const cacheTTL = 5 * time.Second

var (
	cacheMu     sync.Mutex
	cachedCfg   Config
	cachedUntil time.Time
	nowFunc     = time.Now
	detectFunc  = detectSystemProxy
)

// NewTransport clones http.DefaultTransport and installs FromEnvironmentOrSystem
// so desktop-launched apps automatically inherit macOS, Windows, and Linux system
// proxies whenever HTTP_PROXY / HTTPS_PROXY / ALL_PROXY are not set.
func NewTransport() *http.Transport {
	if base, ok := http.DefaultTransport.(*http.Transport); ok && base != nil {
		tr := base.Clone()
		tr.Proxy = FromEnvironmentOrSystem
		return tr
	}
	return &http.Transport{
		Proxy: FromEnvironmentOrSystem,
	}
}

// NewHTTPClient returns an http.Client backed by NewTransport.
func NewHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Transport: NewTransport(),
		Timeout:   timeout,
	}
}

// FromEnvironmentOrSystem resolves the proxy URL for req.
// Standard environment variables (HTTP_PROXY, HTTPS_PROXY, ALL_PROXY, NO_PROXY)
// always take precedence; when none are set, OS system proxy settings are used.
func FromEnvironmentOrSystem(req *http.Request) (*url.URL, error) {
	if req == nil || req.URL == nil {
		return nil, nil
	}
	if hasEnvProxy() {
		return http.ProxyFromEnvironment(req)
	}
	return resolveFromConfig(cachedSystemProxy(), req.URL)
}

func hasEnvProxy() bool {
	for _, key := range []string{
		"HTTPS_PROXY", "https_proxy",
		"HTTP_PROXY", "http_proxy",
		"ALL_PROXY", "all_proxy",
	} {
		if strings.TrimSpace(os.Getenv(key)) != "" {
			return true
		}
	}
	return false
}

func cachedSystemProxy() Config {
	now := nowFunc()
	cacheMu.Lock()
	if now.Before(cachedUntil) {
		cfg := cachedCfg
		cacheMu.Unlock()
		return cfg
	}
	cacheMu.Unlock()

	cfg := detectFunc()
	cacheMu.Lock()
	cachedCfg = cfg
	cachedUntil = nowFunc().Add(cacheTTL)
	cacheMu.Unlock()
	return cfg
}

func resetCacheForTest() {
	cacheMu.Lock()
	cachedCfg = Config{}
	cachedUntil = time.Time{}
	cacheMu.Unlock()
}

func resolveFromConfig(cfg Config, target *url.URL) (*url.URL, error) {
	if target == nil {
		return nil, nil
	}
	host := strings.ToLower(strings.TrimSpace(target.Hostname()))
	if host == "" {
		return nil, nil
	}
	if shouldBypass(host, target.Port(), cfg.Bypass) {
		return nil, nil
	}
	var raw string
	switch strings.ToLower(target.Scheme) {
	case "http":
		raw = firstNonEmpty(cfg.HTTPProxy, cfg.HTTPSProxy, cfg.SOCKSProxy)
	default:
		raw = firstNonEmpty(cfg.HTTPSProxy, cfg.HTTPProxy, cfg.SOCKSProxy)
	}
	if raw == "" {
		return nil, nil
	}
	return parseProxyURL(raw, raw == cfg.SOCKSProxy && cfg.HTTPSProxy == "" && cfg.HTTPProxy == "")
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func parseProxyURL(raw string, defaultSOCKS bool) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	if !strings.Contains(trimmed, "://") {
		if defaultSOCKS {
			trimmed = "socks5://" + trimmed
		} else {
			trimmed = "http://" + trimmed
		}
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" {
		return nil, nil
	}
	switch strings.ToLower(parsed.Scheme) {
	case "socks", "socks5h":
		parsed.Scheme = "socks5"
	}
	return parsed, nil
}

func shouldBypass(host, port string, patterns []string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	if ip != nil && ip.IsLoopback() {
		return true
	}
	for _, raw := range patterns {
		rule := strings.ToLower(strings.TrimSpace(raw))
		if rule == "" {
			continue
		}
		if rule == "*" {
			return true
		}
		if rule == "<local>" {
			if !strings.Contains(host, ".") {
				return true
			}
			continue
		}
		if strings.Contains(rule, "/") {
			if ip != nil {
				if _, cidr, err := net.ParseCIDR(rule); err == nil && cidr.Contains(ip) {
					return true
				}
			}
			continue
		}
		ruleHost, rulePort := splitRuleHostPort(rule)
		if rulePort != "" && port != "" && rulePort != port {
			continue
		}
		if matchHostPattern(host, ruleHost) {
			return true
		}
	}
	return false
}

func splitRuleHostPort(rule string) (host, port string) {
	if strings.HasPrefix(rule, "[") {
		if h, p, err := net.SplitHostPort(rule); err == nil {
			return h, p
		}
		return strings.Trim(rule, "[]"), ""
	}
	if strings.Count(rule, ":") == 1 {
		if h, p, err := net.SplitHostPort(rule); err == nil {
			return h, p
		}
	}
	return rule, ""
}

func matchHostPattern(host, pattern string) bool {
	if pattern == "" {
		return false
	}
	if host == pattern {
		return true
	}
	if strings.HasPrefix(pattern, "*.") {
		suffix := pattern[1:] // ".example.com"
		return strings.HasSuffix(host, suffix) || host == pattern[2:]
	}
	if strings.HasPrefix(pattern, ".") {
		return strings.HasSuffix(host, pattern) || host == pattern[1:]
	}
	if strings.HasSuffix(pattern, ".*") {
		prefix := pattern[:len(pattern)-1] // "192.168."
		return strings.HasPrefix(host, prefix)
	}
	return false
}

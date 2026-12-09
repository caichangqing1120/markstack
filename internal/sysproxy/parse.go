package sysproxy

import (
	"net"
	"strings"
)

// parseDarwinScutilProxy parses the output of `scutil --proxy`.
func parseDarwinScutilProxy(output string) Config {
	var (
		httpEnabled, httpsEnabled, socksEnabled bool
		httpHost, httpPort                      string
		httpsHost, httpsPort                    string
		socksHost, socksPort                    string
		bypass                                  []string
		inExceptions                            bool
	)

	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if inExceptions {
			if strings.HasPrefix(line, "}") {
				inExceptions = false
				continue
			}
			if _, val, ok := strings.Cut(line, ":"); ok {
				if item := strings.TrimSpace(val); item != "" {
					bypass = append(bypass, item)
				}
			}
			continue
		}
		if strings.HasPrefix(line, "ExceptionsList") && strings.Contains(line, "{") {
			inExceptions = true
			continue
		}
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		switch key {
		case "HTTPEnable":
			httpEnabled = val == "1"
		case "HTTPProxy":
			httpHost = val
		case "HTTPPort":
			httpPort = val
		case "HTTPSEnable":
			httpsEnabled = val == "1"
		case "HTTPSProxy":
			httpsHost = val
		case "HTTPSPort":
			httpsPort = val
		case "SOCKSEnable":
			socksEnabled = val == "1"
		case "SOCKSProxy":
			socksHost = val
		case "SOCKSPort":
			socksPort = val
		}
	}

	var cfg Config
	if httpEnabled && httpHost != "" {
		cfg.HTTPProxy = formatProxyHostPort("http", httpHost, httpPort)
	}
	if httpsEnabled && httpsHost != "" {
		cfg.HTTPSProxy = formatProxyHostPort("http", httpsHost, httpsPort)
	}
	if socksEnabled && socksHost != "" {
		cfg.SOCKSProxy = formatProxyHostPort("socks5", socksHost, socksPort)
	}
	cfg.Bypass = bypass
	return cfg
}

// parseWindowsInternetSettings parses WinINET registry values under
// HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings.
func parseWindowsInternetSettings(enabled uint64, server, override string) Config {
	if enabled == 0 {
		return Config{}
	}
	server = strings.TrimSpace(server)
	if server == "" {
		return Config{}
	}
	var cfg Config
	if strings.Contains(server, "=") {
		for _, part := range strings.Split(server, ";") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			proto, addr, ok := strings.Cut(part, "=")
			if !ok {
				continue
			}
			proto = strings.ToLower(strings.TrimSpace(proto))
			addr = strings.TrimSpace(addr)
			if addr == "" {
				continue
			}
			switch proto {
			case "http":
				cfg.HTTPProxy = ensureScheme(addr, "http")
			case "https":
				cfg.HTTPSProxy = ensureScheme(addr, "http")
			case "socks":
				cfg.SOCKSProxy = ensureScheme(addr, "socks5")
			}
		}
	} else {
		addr := ensureScheme(server, "http")
		cfg.HTTPProxy = addr
		cfg.HTTPSProxy = addr
	}

	for _, raw := range strings.Split(override, ";") {
		if item := strings.TrimSpace(raw); item != "" {
			cfg.Bypass = append(cfg.Bypass, item)
		}
	}
	return cfg
}

// parseLinuxGSettings parses GNOME `gsettings` proxy values.
func parseLinuxGSettings(mode, httpHost, httpPort, httpsHost, httpsPort, socksHost, socksPort, ignoreHosts string) Config {
	if strings.Trim(strings.TrimSpace(mode), "'\"") != "manual" {
		return Config{}
	}
	cleanStr := func(s string) string { return strings.Trim(strings.TrimSpace(s), "'\"") }
	cleanPort := func(s string) string {
		p := cleanStr(s)
		if p == "" || p == "0" {
			return ""
		}
		return p
	}
	var cfg Config
	if h, p := cleanStr(httpHost), cleanPort(httpPort); h != "" && p != "" {
		cfg.HTTPProxy = formatProxyHostPort("http", h, p)
	}
	if h, p := cleanStr(httpsHost), cleanPort(httpsPort); h != "" && p != "" {
		cfg.HTTPSProxy = formatProxyHostPort("http", h, p)
	}
	if h, p := cleanStr(socksHost), cleanPort(socksPort); h != "" && p != "" {
		cfg.SOCKSProxy = formatProxyHostPort("socks5", h, p)
	}
	trimmed := strings.TrimSpace(ignoreHosts)
	if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
		inner := strings.TrimSpace(trimmed[1 : len(trimmed)-1])
		for _, part := range strings.Split(inner, ",") {
			if item := cleanStr(part); item != "" {
				cfg.Bypass = append(cfg.Bypass, item)
			}
		}
	}
	return cfg
}

func formatProxyHostPort(scheme, host, port string) string {
	host = strings.TrimSpace(host)
	port = strings.TrimSpace(port)
	if host == "" {
		return ""
	}
	if strings.Contains(host, "://") {
		return host
	}
	if port != "" && port != "0" {
		return scheme + "://" + net.JoinHostPort(host, port)
	}
	return scheme + "://" + host
}

func ensureScheme(addr, scheme string) string {
	addr = strings.TrimSpace(addr)
	if addr == "" || strings.Contains(addr, "://") {
		return addr
	}
	return scheme + "://" + addr
}

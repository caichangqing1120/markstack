//go:build !darwin && !windows

package sysproxy

import (
	"context"
	"os/exec"
	"time"
)

func detectSystemProxy() Config {
	bin, err := exec.LookPath("gsettings")
	if err != nil {
		return Config{}
	}
	readKey := func(schema, key string) string {
		ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
		defer cancel()
		out, err := exec.CommandContext(ctx, bin, "get", schema, key).Output()
		if err != nil {
			return ""
		}
		return string(out)
	}
	mode := readKey("org.gnome.system.proxy", "mode")
	if mode == "" {
		return Config{}
	}
	return parseLinuxGSettings(
		mode,
		readKey("org.gnome.system.proxy.http", "host"),
		readKey("org.gnome.system.proxy.http", "port"),
		readKey("org.gnome.system.proxy.https", "host"),
		readKey("org.gnome.system.proxy.https", "port"),
		readKey("org.gnome.system.proxy.socks", "host"),
		readKey("org.gnome.system.proxy.socks", "port"),
		readKey("org.gnome.system.proxy", "ignore-hosts"),
	)
}

//go:build darwin

package sysproxy

import (
	"context"
	"os/exec"
	"time"
)

func detectSystemProxy() Config {
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/sbin/scutil", "--proxy").Output()
	if err != nil {
		return Config{}
	}
	return parseDarwinScutilProxy(string(out))
}

//go:build !(darwin && cgo) && !windows

package main

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"
)

func osReadClipboardHTML() string {
	if os.Getenv("VIVA_HEADLESS") != "" || testing.Testing() {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	for _, cmdArgs := range [][]string{
		{"wl-paste", "--no-newline", "--type", "text/html"},
		{"xclip", "-selection", "clipboard", "-t", "text/html", "-o"},
	} {
		out, err := exec.CommandContext(ctx, cmdArgs[0], cmdArgs[1:]...).Output()
		if err == nil && len(out) > 0 && len(out) <= 4<<20 {
			return string(out)
		}
	}
	return ""
}

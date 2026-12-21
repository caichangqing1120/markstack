package desktopintegration

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLinuxFolderActionsInstallAndRemove(t *testing.T) {
	data := t.TempDir()
	launch := filepath.Join(data, "编 辑器's $100%")
	target := filepath.Join(data, "folder with spaces")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(launch, []byte("#!/bin/sh\nprintf '%s' \"$1\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	actions, err := linuxFolderActions(data, launch)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := updateFolderActions(actions, true); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(data, "applications")); !os.IsNotExist(err) {
		t.Fatal("modified global directory handlers")
	}
	for _, a := range actions {
		if ok, err := a.installed(); err != nil || !ok {
			t.Fatalf("action missing: %v", err)
		}
	}
	out, err := exec.Command(actions[0].path, target).Output()
	if err != nil || string(out) != target {
		t.Fatalf("Nautilus target=%q err=%v", out, err)
	}
	if !strings.Contains(actions[1].data, "Type=Service\n") || !strings.Contains(actions[1].data, "MimeType=inode/directory;") || !strings.Contains(actions[1].data, "100%%") || !strings.Contains(actions[1].data, " %f") {
		t.Fatalf("Dolphin service: %s", actions[1].data)
	}
	for range 2 {
		if err := updateFolderActions(actions, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(actions[1].path, []byte("custom"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := updateFolderActions(actions, true); !errors.Is(err, os.ErrExist) {
		t.Fatalf("overwrote custom action: %v", err)
	}
	if _, err := os.Lstat(actions[0].path); !os.IsNotExist(err) {
		t.Fatal("left partial installation")
	}
	if data, err := os.ReadFile(actions[1].path); err != nil || string(data) != "custom" {
		t.Fatal("foreign action lost")
	}
	if _, err := linuxFolderActions(data, "/tmp/bad\nname"); err == nil {
		t.Fatal("multiline desktop entry accepted")
	}
}

package desktopintegration

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLinuxMarkdownDefaultCandidate(t *testing.T) {
	data := t.TempDir()
	exe := filepath.Join(data, "应用 $5%", "MarkStack.AppImage")
	var got []string
	run := func(args ...string) (string, error) {
		got = append(got, strings.Join(args, " "))
		if args[0] == "query" {
			return markdownDesktopID, nil
		}
		return "", nil
	}
	if err := setLinuxMarkdownDefault(data, exe, run); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(data, "applications", markdownDesktopID)
	body, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"[Desktop Entry]", "MimeType=text/markdown;text/x-markdown;", " %U", "5%%", "MarkStack.AppImage"} {
		if !strings.Contains(string(body), want) {
			t.Fatalf("missing %q in %s", want, body)
		}
	}
	if strings.Contains(string(body), "inode/directory") || strings.Contains(string(body), "text/plain") {
		t.Fatal("unrelated MIME handler registered")
	}
	if len(got) != 3 || got[0] != "default "+markdownDesktopID+" text/markdown text/x-markdown" {
		t.Fatalf("xdg-mime calls %v", got)
	}
	for _, name := range []string{"text-markdown.svg", "text-x-markdown.svg"} {
		if _, err := os.Stat(filepath.Join(data, "icons", "hicolor", "scalable", "mimetypes", name)); err != nil {
			t.Fatal(err)
		}
	}
	icon := filepath.Join(data, "icons", "hicolor", "scalable", "mimetypes", "text-markdown.svg")
	if err := os.WriteFile(icon, []byte("user icon"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := setLinuxMarkdownDefault(data, exe, func(...string) (string, error) { return "Other.desktop", nil }); err == nil {
		t.Fatal("reported success despite an unchanged default")
	}
	if body, err := os.ReadFile(icon); err != nil || string(body) != "user icon" {
		t.Fatal("changed user icon")
	}
	if err := os.WriteFile(file, []byte("existing"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := setLinuxMarkdownDefault(data, exe, run); err == nil {
		t.Fatal("overwrote foreign launcher")
	}
	if bytes, _ := os.ReadFile(file); string(bytes) != "existing" {
		t.Fatal("changed launcher")
	}
}

func TestLinuxMarkdownDefaultXDG(t *testing.T) {
	bin, err := exec.LookPath("xdg-mime")
	if runtime.GOOS != "linux" || err != nil {
		t.Skip("requires Linux xdg-utils")
	}
	data, config := t.TempDir(), t.TempDir()
	run := func(args ...string) (string, error) {
		cmd := exec.Command(bin, args...)
		cmd.Env = []string{"PATH=/usr/bin:/bin", "XDG_CURRENT_DESKTOP=X-Generic", "XDG_DATA_HOME=" + data, "XDG_CONFIG_HOME=" + config}
		out, err := cmd.Output()
		return strings.TrimSpace(string(out)), err
	}
	if err := setLinuxMarkdownDefault(data, "/usr/bin/true", run); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(config, "mimeapps.list"))
	if err != nil || !strings.Contains(string(b), "text/markdown="+markdownDesktopID) || strings.Contains(string(b), "text/plain=") {
		t.Fatalf("unexpected default associations %s: %v", b, err)
	}
}

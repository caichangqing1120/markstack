package desktopintegration

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"markstack/internal/documenticon"
)

const markdownDesktopID = "dev.markstack.app-markdown.desktop"
const packagedDesktopID = "dev.markstack.app.desktop"
const launcherMarker = "X-MarkStack-Managed=true\n"

func ChooseMarkdownDefault() error {
	data, exe, err := linuxDesktopPaths()
	if err != nil {
		return err
	}
	bin, err := exec.LookPath("xdg-mime")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return setLinuxMarkdownDefault(data, exe, func(args ...string) (string, error) {
		out, err := exec.CommandContext(ctx, bin, args...).Output()
		return strings.TrimSpace(string(out)), err
	})
}

func setLinuxMarkdownDefault(data, exe string, run func(...string) (string, error)) error {
	if !filepath.IsAbs(data) || !filepath.IsAbs(exe) || strings.ContainsAny(exe, "\r\n\x00") {
		return os.ErrInvalid
	}
	id, err := markdownLauncher(data, exe)
	if err != nil {
		return err
	}
	if _, err := run("default", id, "text/markdown", "text/x-markdown"); err != nil {
		return err
	}
	for _, mime := range []string{"text/markdown", "text/x-markdown"} {
		actual, err := run("query", "default", mime)
		if err != nil {
			return err
		}
		if actual != id {
			return fmt.Errorf("xdg-mime %s: %s", mime, actual)
		}
	}
	return nil
}

func markdownLauncher(data, exe string) (string, error) {
	if exe == "/usr/bin/markstack" {
		// Use the installed launcher unless a user-local entry shadows it.
		_, localErr := os.Lstat(filepath.Join(data, "applications", packagedDesktopID))
		info, err := os.Stat(filepath.Join("/usr/share/applications", packagedDesktopID))
		if os.IsNotExist(localErr) && err == nil && info.Mode().IsRegular() {
			return packagedDesktopID, nil
		}
	}
	launcher := `[Desktop Entry]
Type=Application
Name=MarkStack
Name[zh_CN]=墨栈
Terminal=false
NoDisplay=true
Icon=markstack
MimeType=text/markdown;text/x-markdown;
Exec="` + escapeDesktopExec(exe) + `" %U
` + launcherMarker
	// Portable installations may move. Only replace our managed launcher.
	path := filepath.Join(data, "applications", markdownDesktopID)
	if err := installDesktopFile(path, []byte(launcher), true); err != nil {
		return "", err
	}
	for _, kind := range []string{"text-markdown", "text-x-markdown"} {
		path := filepath.Join(data, "icons", "hicolor", "scalable", "mimetypes", kind+".svg")
		if err := installDesktopFile(path, documenticon.SVG, false); err != nil {
			return "", err
		}
	}
	return markdownDesktopID, nil
}

func installDesktopFile(path string, data []byte, launcher bool) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	switch {
	case err == nil:
		if !launcher {
			return nil // Respect the user's existing MIME icon, including symlinks.
		}
		if !info.Mode().IsRegular() || info.Size() > 64<<10 {
			return os.ErrExist
		}
		current, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if bytes.Equal(current, data) {
			return nil
		}
		if !bytes.HasSuffix(current, []byte(launcherMarker)) {
			return os.ErrExist
		}
	case !errors.Is(err, os.ErrNotExist):
		return err
	}
	file, err := os.CreateTemp(dir, ".markstack-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	if info == nil {
		return os.Link(file.Name(), path)
	}
	return os.Rename(file.Name(), path)
}

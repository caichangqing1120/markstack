package desktopintegration

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// A file-manager action is scoped to the menu. Registering inode/directory
// on an application launcher can make it the fallback file manager.
type folderAction struct {
	path, data string
}

func linuxFolderActions(data, exe string) ([]folderAction, error) {
	if !filepath.IsAbs(data) || !filepath.IsAbs(exe) || strings.ContainsAny(exe, "\r\n\x00") {
		return nil, os.ErrInvalid
	}
	// Nautilus supplies local selections relative to the current directory.
	quoted := "'" + strings.ReplaceAll(exe, "'", "'\\''") + "'"
	script := `#!/bin/sh
dir=${1:-.}
case "$dir" in
    /*) ;;
    *) dir="$PWD/$dir" ;;
esac
[ -d "$dir" ] || exit 0
exec ` + quoted + ` "$dir"
`
	// Exec uses Desktop Entry escaping on top of its argument quoting.
	escaped := escapeDesktopExec(exe)
	service := `[Desktop Entry]
Type=Service
X-KDE-ServiceTypes=KonqPopupMenu/Plugin
MimeType=inode/directory;
X-KDE-Protocol=file
Actions=markstack;

[Desktop Action markstack]
Name=Open with MarkStack
Name[zh_CN]=使用墨栈打开
Name[zh_TW]=使用墨棧開啟
Name[ja]=MarkStack で開く
Name[ko]=MarkStack으로 열기
Icon=markstack
Exec="` + escaped + `" %f
`
	return []folderAction{
		{filepath.Join(data, "nautilus", "scripts", "Open with MarkStack"), script},
		{filepath.Join(data, "kio", "servicemenus", "markstack-open-folder.desktop"), service},
	}, nil
}

func escapeDesktopExec(exe string) string {
	return strings.NewReplacer("\\", "\\\\\\\\", "\"", "\\\\\"", "$", "\\\\$", "`", "\\\\`", "%", "%%").Replace(exe)
}

func linuxDesktopPaths() (string, string, error) {
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", "", err
		}
		data = filepath.Join(home, ".local", "share")
	}
	exe, err := os.Executable()
	if err != nil {
		return "", "", err
	}
	if image, mount := os.Getenv("APPIMAGE"), os.Getenv("APPDIR"); filepath.IsAbs(image) && filepath.IsAbs(mount) && exe == filepath.Join(mount, "usr", "bin", "markstack") {
		exe = image
	}
	return data, exe, nil
}

func userFolderActions() ([]folderAction, error) {
	data, exe, err := linuxDesktopPaths()
	if err != nil {
		return nil, err
	}
	return linuxFolderActions(data, exe)
}

func (a folderAction) installed() (bool, error) {
	info, err := os.Lstat(a.path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() || info.Size() != int64(len(a.data)) {
		return false, os.ErrExist
	}
	data, err := os.ReadFile(a.path)
	if err != nil {
		return false, err
	}
	if string(data) != a.data {
		return false, os.ErrExist
	}
	return true, nil
}

func (a folderAction) install() error {
	if err := os.MkdirAll(filepath.Dir(a.path), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(a.path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if _, err = f.WriteString(a.data); err == nil {
		err = f.Chmod(0700)
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return errors.Join(err, os.Remove(a.path))
	}
	return nil
}

func (a folderAction) remove() error {
	ok, err := a.installed()
	if err != nil || !ok {
		return err
	}
	return os.Remove(a.path)
}

func updateFolderActions(actions []folderAction, enabled bool) (err error) {
	for _, a := range actions {
		exists, checkErr := a.installed()
		if checkErr != nil {
			return checkErr
		}
		if exists == enabled {
			continue
		}
		apply, revert := a.install, a.remove
		if !enabled {
			apply, revert = revert, apply
		}
		if err = apply(); err != nil {
			return err
		}
		defer func() {
			if err != nil {
				err = errors.Join(err, revert())
			}
		}()
	}
	return nil
}

func FolderMenuEnabled() bool {
	actions, err := userFolderActions()
	if err != nil {
		return false
	}
	for _, a := range actions {
		if ok, err := a.installed(); err != nil || !ok {
			return false
		}
	}
	return true
}

func SetFolderMenu(enabled bool, _ string) error {
	actions, err := userFolderActions()
	if err != nil {
		return err
	}
	return updateFolderActions(actions, enabled)
}

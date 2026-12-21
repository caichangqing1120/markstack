package desktopintegration

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"markstack/internal/documenticon"
	"markstack/internal/privatefile"
)

func CanRegisterOSFileAssociations() bool { return true }

// Register a user-scoped candidate. Windows owns the actual UserChoice.
func registerFileTypes(root registry.Key, exe, icon string) error {
	set := func(path, name, value string) error {
		k, _, err := registry.CreateKey(root, path, registry.SET_VALUE)
		if err != nil {
			return err
		}
		defer k.Close()
		return k.SetStringValue(name, value)
	}
	const caps = "Software\\MarkStack\\Capabilities"
	const application = "Software\\Classes\\Applications\\markstack.exe"
	command := fmt.Sprintf("\"%s\" \"%%1\"", exe)
	for _, kind := range []struct {
		id, label, icon string
		extensions      []string
	}{
		{"MarkStack.Document", "MarkStack Markdown Document", icon, []string{".md", ".markdown", ".mdx", ".mdown"}},
		{"MarkStack.Table", "MarkStack Table", exe, []string{".csv", ".tsv"}},
	} {
		path := "Software\\Classes\\" + kind.id
		if err := set(path, "", kind.label); err != nil {
			return err
		}
		if err := set(path+"\\DefaultIcon", "", fmt.Sprintf("\"%s\",0", kind.icon)); err != nil {
			return err
		}
		if err := set(path+"\\shell\\open\\command", "", command); err != nil {
			return err
		}
		for _, ext := range kind.extensions {
			if err := registerOpenWith(root, ext, kind.id); err != nil {
				return err
			}
			if err := set(application+"\\SupportedTypes", ext, ""); err != nil {
				return err
			}
			if err := set(caps+"\\FileAssociations", ext, kind.id); err != nil {
				return err
			}
		}
	}
	for _, entry := range [][3]string{
		{application, "FriendlyAppName", "MarkStack"},
		{application + "\\shell\\open\\command", "", command},
		{caps, "ApplicationName", "MarkStack"},
		{caps, "ApplicationDescription", "MarkStack Markdown Editor"},
		{caps, "ApplicationIcon", fmt.Sprintf("\"%s\",0", exe)},
		{"Software\\RegisteredApplications", "MarkStack", caps},
	} {
		if err := set(entry[0], entry[1], entry[2]); err != nil {
			return err
		}
	}
	return nil
}

func registerOpenWith(root registry.Key, ext, id string) error {
	k, _, err := registry.CreateKey(root, "Software\\Classes\\"+ext+"\\OpenWithProgids", registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.SetStringValue(id, ""); err != nil {
		return err
	}
	if id == "MarkStack.Table" {
		// Older builds advertised MarkStack.Document for CSV and TSV too.
		// Retire only our old candidate. Windows preserves the user's choice.
		if err := k.DeleteValue("MarkStack.Document"); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
	}
	return nil
}

func RegisterOSFileAssociations() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cache, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(cache, "MarkStack", "icons")
	data, err := documenticon.ICO()
	if err != nil {
		return err
	}
	root, err := privatefile.OpenRoot(dir, true)
	if err != nil {
		return err
	}
	defer root.Close()
	const name = "Markdown.ico"
	if err := privatefile.Replace(root, name, data); err != nil {
		return err
	}
	if err := registerFileTypes(registry.CURRENT_USER, exe, filepath.Join(dir, name)); err != nil {
		return err
	}
	notifyWindowsFileAssociations()
	return nil
}

func ChooseMarkdownDefault() error {
	if err := RegisterOSFileAssociations(); err != nil {
		return err
	}
	open := func(uri string) error {
		target, err := windows.UTF16PtrFromString(uri)
		if err != nil {
			return err
		}
		return windows.ShellExecute(0, nil, target, nil, nil, windows.SW_SHOWNORMAL)
	}
	if err := open("ms-settings:defaultapps?registeredAppUser=MarkStack"); err != nil {
		return open("ms-settings:defaultapps")
	}
	return nil
}

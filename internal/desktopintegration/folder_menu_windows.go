package desktopintegration

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

type folderVerb struct{ path, argument string }

var explorerFolderVerbs = []folderVerb{
	{"Software\\Classes\\Directory\\shell\\MarkStack.OpenFolder", "%1"},
	{"Software\\Classes\\Directory\\Background\\shell\\MarkStack.OpenFolder", "%V"},
}

func (verb folderVerb) command(exe string) string {
	// A root path can end in a backslash. Append a dot segment so the slash
	// cannot escape the closing quote. filepath.Abs cleans the segment.
	return fmt.Sprintf("\"%s\" \"%s\\.\"", exe, verb.argument)
}

// Only the installation owning both the key and its command may remove it.
func (verb folderVerb) read(root registry.Key, exe string) (string, error) {
	key, err := registry.OpenKey(root, verb.path, registry.READ)
	if errors.Is(err, registry.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer key.Close()
	label, _, err := key.GetStringValue("")
	if err != nil {
		return "", err
	}
	icon, _, err := key.GetStringValue("Icon")
	if err != nil {
		return "", err
	}
	command, err := registry.OpenKey(key, "command", registry.READ)
	if err != nil {
		return "", err
	}
	defer command.Close()
	value, _, err := command.GetStringValue("")
	if err != nil {
		return "", err
	}
	if label == "" || !strings.EqualFold(value, verb.command(exe)) || !strings.EqualFold(icon, fmt.Sprintf("\"%s\",0", exe)) {
		return "", os.ErrExist
	}
	// Do not partially remove a verb that has acquired other shell handlers.
	parent, err := key.Stat()
	if err != nil {
		return "", err
	}
	child, err := command.Stat()
	if err != nil {
		return "", err
	}
	if parent.SubKeyCount != 1 || parent.ValueCount != 2 || child.SubKeyCount != 0 || child.ValueCount != 1 {
		return "", os.ErrExist
	}
	return label, nil
}

func (verb folderVerb) remove(root registry.Key) error {
	if err := registry.DeleteKey(root, verb.path+"\\command"); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return registry.DeleteKey(root, verb.path)
}

func (verb folderVerb) install(root registry.Key, exe, label string) (err error) {
	if strings.TrimSpace(label) == "" {
		return os.ErrInvalid
	}
	key, existing, err := registry.CreateKey(root, verb.path, registry.WRITE)
	if err != nil {
		return err
	}
	defer key.Close()
	if existing {
		return os.ErrExist
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, verb.remove(root))
		}
	}()
	if err = key.SetStringValue("", label); err != nil {
		return err
	}
	if err = key.SetStringValue("Icon", fmt.Sprintf("\"%s\",0", exe)); err != nil {
		return err
	}
	command, _, err := registry.CreateKey(key, "command", registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer command.Close()
	return command.SetStringValue("", verb.command(exe))
}

func updateFolderMenu(root registry.Key, verbs []folderVerb, exe, label string, enabled bool) (err error) {
	for _, verb := range verbs {
		previous, readErr := verb.read(root, exe)
		if readErr != nil {
			return readErr
		}
		if (previous != "") == enabled {
			continue
		}
		if enabled {
			err = verb.install(root, exe, label)
		} else {
			err = verb.remove(root)
		}
		if err != nil {
			return err
		}
		// Undo a successful first change if the second verb fails.
		defer func() {
			if err != nil {
				if enabled {
					err = errors.Join(err, verb.remove(root))
				} else {
					err = errors.Join(err, verb.install(root, exe, previous))
				}
			}
		}()
	}
	return nil
}

func FolderMenuEnabled() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	for _, verb := range explorerFolderVerbs {
		if label, err := verb.read(registry.CURRENT_USER, exe); err != nil || label == "" {
			return false
		}
	}
	return true
}

func SetFolderMenu(enabled bool, label string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := updateFolderMenu(registry.CURRENT_USER, explorerFolderVerbs, exe, label, enabled); err != nil {
		return err
	}
	notifyWindowsFileAssociations()
	return nil
}

func notifyWindowsFileAssociations() {
	// SHCNE_ASSOCCHANGED makes Explorer refresh its per-user shell verbs.
	notify := windows.NewLazySystemDLL("shell32.dll").NewProc("SHChangeNotify")
	notify.Call(0x08000000, 0, 0, 0)
}

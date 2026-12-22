package publication

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"sync"

	"markstack/internal/privatefile"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

var profileLock sync.Mutex

// File moves originate from the session after a successful filesystem rename.
// The profile contains no paths, so a folder move uses the pre-rename node list.
func MoveProfiles(store *session.PreferencesStore, from, to string, nodes []workspace.Node) {
	if store == nil || from == "" || to == "" || from == to {
		return
	}
	dir, err := store.Directory()
	if err != nil {
		return
	}
	root, err := privatefile.OpenRoot(filepath.Join(dir, "publication"), false)
	if err != nil {
		return
	}
	defer root.Close()
	profileLock.Lock()
	defer profileLock.Unlock()
	move := func(oldPath, newPath string) {
		oldName, newName := ProfileName(oldPath), ProfileName(newPath)
		if oldName == newName {
			return
		}
		data, err := privatefile.Read(root, oldName, 16<<10)
		var opts Settings
		if err == nil && json.Unmarshal(data, &opts) == nil && opts.Valid() {
			// A single rename keeps the old profile intact on failure.
			_ = root.Rename(oldName, newName)
		}
	}
	move(from, to)
	for _, node := range nodes {
		if !node.Dir && node.Path != from && workspace.HasPathPrefix(node.Path, from) {
			move(node.Path, workspace.RebasePath(node.Path, from, to))
		}
	}
}

func LoadProfile(store *session.PreferencesStore, prefs session.Preferences, d *session.Document) Settings {
	defaults := DefaultSettings(prefs)
	if d == nil || d.Path == "" || store == nil {
		return defaults
	}
	dir, err := store.Directory()
	if err != nil {
		return defaults
	}
	root, err := privatefile.OpenRoot(filepath.Join(dir, "publication"), false)
	if err != nil {
		return defaults
	}
	defer root.Close()
	data, err := privatefile.Read(root, ProfileName(d.Path), 16<<10)
	var s Settings
	if err != nil || json.Unmarshal(data, &s) != nil || !s.Valid() {
		return defaults
	}
	target := s.Target
	for _, format := range []Target{PDF, HTML, DOCX} {
		s.Target = format
		*s.TemplateName() = s.Template(prefs.ExportTemplates).Name
	}
	s.Target = target
	if d.Kind == workspace.RichHTMLKind && s.Channel() {
		s.Target = PDF
	}
	return s
}

func SaveProfile(store *session.PreferencesStore, d *session.Document, s Settings) error {
	if d == nil || d.Path == "" || store == nil {
		return nil
	}
	if !s.Valid() {
		return fmt.Errorf("invalid publication settings")
	}
	dir, err := store.Directory()
	if err != nil {
		return err
	}
	root, err := privatefile.OpenRoot(filepath.Join(dir, "publication"), true)
	if err != nil {
		return err
	}
	defer root.Close()
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	profileLock.Lock()
	defer profileLock.Unlock()
	return privatefile.Replace(root, ProfileName(d.Path), data)
}

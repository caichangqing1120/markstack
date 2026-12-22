package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"sync"

	"markstack/internal/privatefile"
	"markstack/internal/publication"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

type publicationSettings = publication.Settings

var profileLock sync.Mutex

func defaultPublicationSettings(prefs session.Preferences) publicationSettings {
	return publication.DefaultSettings(prefs)
}

// File moves originate from the session after a successful filesystem rename.
// The profile contains no paths, so a folder move uses the pre-rename node list.
func movePublicationSettings(state *model, from, to string, nodes []workspace.Node) {
	if state.settingsStore == nil || from == "" || to == "" || from == to {
		return
	}
	dir, err := state.settingsStore.Directory()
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
		oldName, newName := publication.ProfileName(oldPath), publication.ProfileName(newPath)
		if oldName == newName {
			return
		}
		data, err := privatefile.Read(root, oldName, 16<<10)
		var opts publicationSettings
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

func loadPublicationSettings(state *model, d *session.Document) publicationSettings {
	defaults := defaultPublicationSettings(state.preferences)
	if d == nil || d.Path == "" || state.settingsStore == nil {
		return defaults
	}
	dir, err := state.settingsStore.Directory()
	if err != nil {
		return defaults
	}
	root, err := privatefile.OpenRoot(filepath.Join(dir, "publication"), false)
	if err != nil {
		return defaults
	}
	defer root.Close()
	data, err := privatefile.Read(root, publication.ProfileName(d.Path), 16<<10)
	var s publicationSettings
	if err != nil || json.Unmarshal(data, &s) != nil || !s.Valid() {
		return defaults
	}
	target := s.Target
	for _, format := range []publication.Target{publication.PDF, publication.HTML, publication.DOCX} {
		s.Target = format
		*s.TemplateName() = s.Template(state.preferences.ExportTemplates).Name
	}
	s.Target = target
	if d.Kind == workspace.RichHTMLKind && s.Channel() {
		s.Target = publication.PDF
	}
	return s
}

func savePublicationSettings(state *model, d *session.Document, s publicationSettings) error {
	if d == nil || d.Path == "" || state.settingsStore == nil {
		return nil
	}
	if !s.Valid() {
		return fmt.Errorf("invalid publication settings")
	}
	dir, err := state.settingsStore.Directory()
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
	return privatefile.Replace(root, publication.ProfileName(d.Path), data)
}
